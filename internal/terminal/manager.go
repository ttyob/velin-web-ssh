package terminal

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/ttyob/velin-web-ssh/internal/netdial"
	"github.com/ttyob/velin-web-ssh/internal/security"
	"github.com/ttyob/velin-web-ssh/internal/sshkey"
	"github.com/ttyob/velin-web-ssh/internal/store"
	"golang.org/x/crypto/ssh"
)

var (
	ErrHostKeyUnknown     = errors.New("host key is not trusted")
	ErrHostKeyChanged     = errors.New("host key changed")
	ErrNotController      = errors.New("terminal is controlled by another client")
	ErrNormalSessionEnded = errors.New("normal SSH sessions cannot be restored after the Jeex Terminal service restarts")
)

const (
	tmuxHistoryLimit       = 100000
	terminalOutputBufferMB = 64
)

type HostKeyError struct{ Kind, Fingerprint, PublicKey, HostName, Address string }

func (e *HostKeyError) Error() string { return e.Kind + ": " + e.Fingerprint }

type CreateRequest struct {
	Host               store.Host
	Credential         store.Credential
	Secret, Passphrase string
	TrustFingerprint   string
	Name               string
	SessionMode        string
}
type TestResult struct {
	LatencyMS    int64  `json:"latencyMs"`
	TmuxVersion  string `json:"tmuxVersion"`
	SessionMode  string `json:"sessionMode"`
	Platform     string `json:"platform"`
	Distribution string `json:"distribution"`
	Fingerprint  string `json:"fingerprint,omitempty"`
}

type Manager struct {
	store        *store.Store
	vault        *security.Vault
	sshKeys      *sshkey.Manager
	deploymentID string
	dialer       netdial.Dialer
	mu           sync.RWMutex
	tmuxLocks    sync.Map
	sessions     map[string]*Session
	activityMu   sync.RWMutex
	activity     []func(userID, sessionID string)
}

// SubscribeActivity receives an ID-only signal after accepted terminal input or
// output. It never exposes terminal contents, and callbacks run outside locks.
func (m *Manager) SubscribeActivity(listener func(userID, sessionID string)) func() {
	if listener == nil {
		return func() {}
	}
	m.activityMu.Lock()
	index := len(m.activity)
	m.activity = append(m.activity, listener)
	m.activityMu.Unlock()
	return func() {
		m.activityMu.Lock()
		defer m.activityMu.Unlock()
		if index < len(m.activity) {
			m.activity[index] = nil
		}
	}
}

func (s *Session) notifyActivity() {
	if s.manager == nil {
		return
	}
	meta := s.Meta()
	s.manager.activityMu.RLock()
	listeners := append([]func(string, string){}, s.manager.activity...)
	s.manager.activityMu.RUnlock()
	for _, listener := range listeners {
		if listener != nil {
			listener(meta.UserID, meta.ID)
		}
	}
}

func (m *Manager) DialSaved(ctx context.Context, userID, hostID string) (*ssh.Client, store.Host, error) {
	host, err := m.store.Host(userID, hostID)
	if err != nil {
		return nil, host, err
	}
	var credential store.Credential
	if host.CredentialID != "" {
		credential, err = m.store.Credential(userID, host.CredentialID)
		if err != nil {
			return nil, host, err
		}
	}
	client, err := m.dial(ctx, userID, host, credential, "", "", "")
	return client, host, err
}

type Session struct {
	meta                  store.TerminalSession
	manager               *Manager
	mu                    sync.RWMutex
	broadcastMu           sync.Mutex
	outputRedactor        *terminalOutputRedactor
	historyScrollMu       sync.Mutex
	commandMu             sync.Mutex
	inputMu               sync.Mutex
	aiIdentityGeneration  uint64
	aiIdentityInput       []byte
	mobileInputs          map[string]mobileInputReceipt
	gridRows              int
	gridCols              int
	gridVersion           uint64
	sshClient             *ssh.Client
	sshSession            *ssh.Session
	local                 localProcess
	commandRunner         *commandRunner
	stdin                 io.WriteCloser
	subs                  map[string]*terminalSubscriber
	controller            string
	controllerSeen        time.Time
	pendingControl        string
	buffer                *ringBuffer
	streamID              string
	lastOutputAt          time.Time
	lastInputAt           time.Time
	tmuxCaptureSafe       bool
	platform              string
	startDir              string
	tmuxHistoryMode       bool
	tmuxHistoryPos        int
	tmuxHistoryKnown      bool
	historyScrollPending  bool
	historyScrollRunning  bool
	historyScrollClient   string
	historyScrollPosition int
	appScrollPendingLines int
	appScrollRunning      bool
	appScrollClient       string
	appScrollRow          int
	appScrollCol          int
	historyScrollEnd      int
	historyScrollSequence uint64
	historySize           int
	alternateScreen       bool
	mouseCapture          bool
	historySizeUpdated    time.Time
	closed                bool
	connectCancel         context.CancelFunc
}

type terminalSubscriber struct {
	events       chan Event
	rawEvents    chan Event
	done         chan struct{}
	doneOnce     sync.Once
	reconnectKey string
	canControl   bool
	raw          bool
}

func newTerminalSubscriber(reconnectKey string, canControl bool) *terminalSubscriber {
	return &terminalSubscriber{events: make(chan Event, 256), rawEvents: make(chan Event, 256), done: make(chan struct{}), reconnectKey: reconnectKey, canControl: canControl}
}

func (s *terminalSubscriber) close() {
	s.doneOnce.Do(func() { close(s.done) })
}

type Event struct {
	Type            string `json:"type"`
	Data            string `json:"data,omitempty"`
	Status          string `json:"status,omitempty"`
	Message         string `json:"message,omitempty"`
	ClientID        string `json:"clientID,omitempty"`
	Controller      string `json:"controller,omitempty"`
	Truncated       bool   `json:"truncated,omitempty"`
	Requester       string `json:"requester,omitempty"`
	ReplayFinal     bool   `json:"replayFinal,omitempty"`
	StreamID        string `json:"streamID,omitempty"`
	Offset          uint64 `json:"offset,omitempty"`
	HistorySize     int    `json:"historySize,omitempty"`
	AlternateScreen bool   `json:"alternateScreen,omitempty"`
	MouseCapture    bool   `json:"mouseCapture,omitempty"`
	Position        int    `json:"position,omitempty"`
	Sequence        uint64 `json:"sequence,omitempty"`
	DurationMS      int64  `json:"durationMs,omitempty"`
	Error           string `json:"error,omitempty"`
	Fingerprint     string `json:"fingerprint,omitempty"`
	HostName        string `json:"hostName,omitempty"`
	HostAddress     string `json:"hostAddress,omitempty"`
	Rows            int    `json:"rows,omitempty"`
	Cols            int    `json:"cols,omitempty"`
	GeometryVersion uint64 `json:"geometryVersion,omitempty"`
}

type Replay struct {
	StreamID  string
	Offset    uint64
	Segments  [][]byte
	Truncated bool
}

// Size is the number of replay bytes.
func (r Replay) Size() int {
	total := 0
	for _, segment := range r.Segments {
		total += len(segment)
	}
	return total
}

// Tail keeps only the newest whole segments that cover at least n bytes, so a
// client that opens a long session downloads its last screens instead of the
// whole buffer. Offset still names the end of the stream.
func (r Replay) Tail(n int) Replay {
	if n <= 0 {
		return r
	}
	total, keep := 0, len(r.Segments)
	for keep > 0 && total < n {
		keep--
		total += len(r.Segments[keep])
	}
	r.Segments = r.Segments[keep:]
	return r
}

func NewManager(s *store.Store, vault *security.Vault, deploymentID string, dialers ...netdial.Dialer) *Manager {
	_ = s.EndStaleNormalSessions(ErrNormalSessionEnded.Error())
	manager := &Manager{store: s, vault: vault, deploymentID: deploymentID, dialer: netdial.Direct{}, sessions: make(map[string]*Session)}
	if len(dialers) > 0 && dialers[0] != nil {
		manager.dialer = dialers[0]
	}
	return manager
}

func (m *Manager) SetSSHKeyManager(keys *sshkey.Manager) {
	m.sshKeys = keys
}

func (m *Manager) tmuxLock(meta store.TerminalSession) *sync.Mutex {
	key := meta.HostID + "\x00" + meta.TmuxSocket
	lock, _ := m.tmuxLocks.LoadOrStore(key, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

func (s *Session) runCommand(client *ssh.Client, command string) ([]byte, error) {
	s.commandMu.Lock()
	runner := s.commandRunner
	if runner == nil && client != nil {
		var err error
		runner, err = newCommandRunner(client)
		if err == nil {
			s.commandRunner = runner
		}
	}
	s.commandMu.Unlock()
	if runner == nil {
		return run(client, command)
	}
	out, err := runner.Run(command)
	if err != nil {
		s.commandMu.Lock()
		if s.commandRunner == runner {
			s.commandRunner = nil
		}
		s.commandMu.Unlock()
		_ = runner.Close()
	}
	return out, err
}

func normalizeSessionMode(preferred, fallback string) string {
	if preferred == "normal" || (preferred == "" && fallback == "normal") {
		return "normal"
	}
	return "tmux"
}

// sessionModeForHost keeps Windows hosts on plain sessions: tmux is a POSIX
// tool and its absence would only surface after a successful SSH handshake.
func sessionModeForHost(preferred, fallback string, host store.Host) string {
	if strings.EqualFold(strings.TrimSpace(host.Platform), "windows") {
		return "normal"
	}
	return normalizeSessionMode(preferred, fallback)
}

func (m *Manager) ActiveCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.sessions)
}

func (m *Manager) CloseAll() {
	m.mu.RLock()
	sessions := make([]*Session, 0, len(m.sessions))
	for _, session := range m.sessions {
		sessions = append(sessions, session)
	}
	m.mu.RUnlock()
	for _, session := range sessions {
		if session.Meta().HostID == LocalHostID {
			session.close("ended", "service operation")
		} else {
			session.close("background", "service operation")
		}
	}
}

func (m *Manager) Create(ctx context.Context, userID string, req CreateRequest) (store.TerminalSession, error) {
	id := uuid.NewString()
	mode := sessionModeForHost(req.SessionMode, req.Host.SessionMode, req.Host)
	meta := store.TerminalSession{ID: id, UserID: userID, HostID: req.Host.ID, CredentialID: req.Credential.ID, Name: req.Name, RemoteUser: req.Host.Username, SessionMode: mode, TmuxSocket: "velin-webssh-" + m.deploymentID, TmuxName: "ws_" + strings.ReplaceAll(id, "-", ""), OwnerMarker: m.deploymentID + ":" + userID + ":" + id, Status: "creating"}
	if meta.Name == "" {
		meta.Name = req.Host.Name
	}
	if err := m.store.SaveTerminal(meta); err != nil {
		return meta, err
	}
	sess := &Session{meta: meta, manager: m, subs: make(map[string]*terminalSubscriber), buffer: newRingBuffer(terminalOutputBufferMB << 20), streamID: uuid.NewString()}
	connectCtx, cancel := context.WithCancel(context.Background())
	sess.connectCancel = cancel
	m.mu.Lock()
	m.sessions[id] = sess
	m.mu.Unlock()
	go func() {
		if err := sess.connect(connectCtx, req.Host, req.Credential, req.Secret, req.Passphrase, req.TrustFingerprint, true); err != nil {
			if sess.Meta().Status == "ended" && errors.Is(err, context.Canceled) {
				return
			}
			status := "unreachable"
			var hostKeyErr *HostKeyError
			switch {
			case errors.As(err, &hostKeyErr):
				status = "host_key_required"
			case strings.Contains(strings.ToLower(err.Error()), "credential required"):
				status = "auth_required"
			}
			sess.closeWithDetails(status, err.Error(), hostKeyErr)
		}
	}()
	return sess.Meta(), nil
}

func (m *Manager) Test(ctx context.Context, userID string, host store.Host, credential store.Credential, secret, passphrase, trust string) (TestResult, error) {
	started := time.Now()
	client, err := m.dial(ctx, userID, host, credential, secret, passphrase, trust)
	if err != nil {
		return TestResult{}, err
	}
	defer client.Close()
	platform, distribution := detectHostSystem(client)
	if platform != "" {
		_ = m.store.UpdateHostSystem(userID, host.ID, platform, distribution)
	}
	mode := sessionModeForHost("", host.SessionMode, host)
	if platform == "windows" {
		mode = "normal"
	}
	if mode == "normal" {
		return TestResult{LatencyMS: time.Since(started).Milliseconds(), SessionMode: mode, Platform: platform, Distribution: distribution}, nil
	}
	out, err := run(client, "command -v tmux >/dev/null 2>&1 && tmux -V")
	if err != nil {
		return TestResult{}, fmt.Errorf("tmux is required on the remote host: %s", cleanOutput(out, err))
	}
	return TestResult{LatencyMS: time.Since(started).Milliseconds(), TmuxVersion: strings.TrimSpace(string(out)), SessionMode: mode, Platform: platform, Distribution: distribution}, nil
}

func (m *Manager) Restore(ctx context.Context, userID, id, secret, passphrase, trust string) (*Session, error) {
	m.mu.RLock()
	existing := m.sessions[id]
	m.mu.RUnlock()
	if existing != nil {
		if existing.meta.UserID != userID {
			return nil, sql.ErrNoRows
		}
		return existing, nil
	}
	meta, err := m.store.Terminal(userID, id)
	if err != nil {
		return nil, err
	}
	if meta.Status == "ended" {
		return nil, errors.New("terminal session has ended")
	}
	if meta.HostID == LocalHostID {
		_ = m.store.UpdateTerminalStatus(userID, id, "ended", errLocalSessionEnded.Error())
		return nil, errLocalSessionEnded
	}
	if meta.SessionMode == "normal" {
		_ = m.store.UpdateTerminalStatus(userID, id, "ended", ErrNormalSessionEnded.Error())
		return nil, ErrNormalSessionEnded
	}
	host, err := m.store.Host(userID, meta.HostID)
	if err != nil {
		return nil, err
	}
	var cred store.Credential
	if meta.CredentialID != "" {
		cred, err = m.store.Credential(userID, meta.CredentialID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	sess := &Session{meta: meta, manager: m, subs: make(map[string]*terminalSubscriber), buffer: newRingBuffer(terminalOutputBufferMB << 20), streamID: uuid.NewString()}
	m.mu.Lock()
	if prior := m.sessions[id]; prior != nil {
		m.mu.Unlock()
		if prior.meta.UserID != userID {
			return nil, sql.ErrNoRows
		}
		return prior, nil
	}
	m.sessions[id] = sess
	m.mu.Unlock()
	if err = sess.connect(ctx, host, cred, secret, passphrase, trust, false); err != nil {
		m.mu.Lock()
		delete(m.sessions, id)
		m.mu.Unlock()
		status := "unreachable"
		if secret == "" && cred.ID == "" {
			status = "auth_required"
		}
		_ = m.store.UpdateTerminalStatus(userID, id, status, err.Error())
		return nil, err
	}
	return sess, nil
}

func (m *Manager) Get(userID, id string) (*Session, error) {
	m.mu.RLock()
	s := m.sessions[id]
	m.mu.RUnlock()
	if s == nil || s.meta.UserID != userID {
		return nil, sql.ErrNoRows
	}
	return s, nil
}

func (s *Session) WriteTask(data []byte) error {
	s.inputMu.Lock()
	defer s.inputMu.Unlock()
	s.mu.RLock()
	w, closed := s.stdin, s.closed
	s.mu.RUnlock()
	if closed || w == nil {
		return errors.New("terminal not attached")
	}
	n, err := w.Write(data)
	s.recordInputActivity(n, data)
	return err
}

func (s *Session) recordInputActivity(n int, data ...[]byte) {
	if n <= 0 {
		return
	}
	s.mu.Lock()
	s.lastInputAt = time.Now().UTC()
	if len(data) > 0 {
		s.noteAIIdentityInput(data[0][:min(n, len(data[0]))])
	}
	s.mu.Unlock()
	s.notifyActivity()
}

func (m *Manager) Rename(userID, id, name string) error {
	if err := m.store.RenameTerminal(userID, id, name); err != nil {
		return err
	}
	m.mu.RLock()
	s := m.sessions[id]
	m.mu.RUnlock()
	if s != nil && s.meta.UserID == userID {
		s.mu.Lock()
		s.meta.Name = name
		s.mu.Unlock()
	}
	return nil
}

type TerminationResult struct {
	OK               bool   `json:"ok"`
	RemoteTerminated bool   `json:"remoteTerminated"`
	Warning          string `json:"warning,omitempty"`
}

const remoteTerminationWarning = "本地会话已关闭，但无法确认远程任务已终止。"

func (m *Manager) Terminate(ctx context.Context, userID, id string, secret, passphrase string) (TerminationResult, error) {
	meta, err := m.store.Terminal(userID, id)
	if err != nil {
		return TerminationResult{}, err
	}
	result := TerminationResult{OK: true, RemoteTerminated: true}
	if meta.Status == "ended" {
		if strings.HasPrefix(meta.LastError, remoteTerminationWarning) {
			result.RemoteTerminated = false
			result.Warning = remoteTerminationWarning
		}
		return result, nil
	}
	// Remote cleanup is best effort. A stale host or SSH transport must not
	// prevent the user from ending the local session, including after restart.
	cleanupCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	s, _ := m.Get(userID, id)
	if s != nil {
		if client := s.SSHClient(); client != nil {
			stop := context.AfterFunc(cleanupCtx, func() { _ = client.Close() })
			defer stop()
		}
	}
	remoteErr := m.terminateRemote(cleanupCtx, meta, s, secret, passphrase)
	message := "Terminated by user"
	if remoteErr != nil {
		result.RemoteTerminated = false
		result.Warning = remoteTerminationWarning
		message = remoteTerminationWarning + " " + remoteErr.Error()
	}
	if s != nil {
		s.close("ended", message)
	}
	if err = m.store.UpdateTerminalStatus(userID, id, "ended", message); err != nil {
		return TerminationResult{}, err
	}
	return result, nil
}

func (m *Manager) terminateRemote(ctx context.Context, meta store.TerminalSession, s *Session, secret, passphrase string) error {
	if meta.HostID == LocalHostID {
		return nil
	}
	if s != nil {
		return s.killRemote(ctx)
	}
	if meta.SessionMode == "normal" {
		return nil
	}
	host, err := m.store.Host(meta.UserID, meta.HostID)
	if err != nil {
		return err
	}
	var cred store.Credential
	if meta.CredentialID != "" {
		cred, _ = m.store.Credential(meta.UserID, meta.CredentialID)
	}
	client, err := m.dial(ctx, meta.UserID, host, cred, secret, passphrase, "")
	if err != nil {
		return err
	}
	defer client.Close()
	stop := context.AfterFunc(ctx, func() { _ = client.Close() })
	defer stop()
	if err = validateOwnership(client, meta); err != nil {
		if isTmuxTargetMissing(err.Error()) || isTmuxMissing(err.Error()) {
			return nil
		}
		return err
	}
	cmd := fmt.Sprintf("tmux -L %s kill-session -t %s", meta.TmuxSocket, meta.TmuxName)
	if out, e := run(client, cmd); e != nil && !isTmuxTargetMissing(cleanOutput(out, e)) {
		return fmt.Errorf("terminate tmux: %s", cleanOutput(out, e))
	}
	return nil
}

func (s *Session) Meta() store.TerminalSession { s.mu.RLock(); defer s.mu.RUnlock(); return s.meta }

func (s *Session) SSHClient() *ssh.Client {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sshClient
}

func (s *Session) CurrentDirectory() (string, error) {
	s.mu.RLock()
	client, meta := s.sshClient, s.meta
	s.mu.RUnlock()
	if client == nil {
		return "", errors.New("terminal connection is not available")
	}
	if s.windowsHost() {
		return s.windowsShellDirectory(client)
	}
	if meta.SessionMode == "normal" {
		return s.normalShellDirectory(client, meta)
	}
	out, err := s.runCommand(client, fmt.Sprintf("tmux -L %s display-message -p -t %s '#{pane_current_path}'", meta.TmuxSocket, meta.TmuxName))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// normalShellDirectory finds the foreground shell process by the unique user
// marker placed in its environment at startup. Reading /proc avoids injecting
// escape sequences or commands into the interactive shell and works even when
// the login shell does not emit OSC 7. Unsupported hosts fail predictably so
// callers can show a directory prompt instead of opening a relative path.
func (s *Session) normalShellDirectory(client *ssh.Client, meta store.TerminalSession) (string, error) {
	// Use a fresh SSH command channel here. The persistent control runner is
	// optimized for tmux polling, while directory inspection is a one-off
	// operation and must not disturb its framing or wait behind a monitor query.
	out, err := run(client, normalShellDirectoryCommand(meta.ID))
	if err != nil {
		return "", fmt.Errorf("shell did not report a readable current directory: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	directory := strings.TrimSpace(string(out))
	if !path.IsAbs(directory) {
		return "", errors.New("shell did not report an absolute current directory")
	}
	return directory, nil
}

func normalShellDirectoryCommand(id string) string {
	marker := "VELIN_SESSION_ID=" + shellQuote(id)
	command := "directory=''; self=$$; for e in /proc/[0-9]*/environ; do " +
		// /proc/environ is a NUL-delimited byte string. BusyBox grep treats
		// NUL as a line terminator while GNU grep treats the file as one
		// record, so -x cannot match portably. The random session UUID makes
		// a fixed-string occurrence test safe on both userlands.
		"grep -a -F -q -- " + marker + " \"$e\" >/dev/null 2>&1 || continue; " +
		"p=${e#/proc/}; p=${p%/environ}; [ \"$p\" = \"$self\" ] && continue; " +
		"directory=$(readlink \"/proc/$p/cwd\" 2>/dev/null) || continue; " +
		"[ -n \"$directory\" ] && break; " +
		"done; [ -n \"$directory\" ] && printf '%s\\n' \"$directory\""
	return command
}

func (m *Manager) DockerInstalled(ctx context.Context, userID, sessionID string) (bool, error) {
	session, err := m.Get(userID, sessionID)
	if err != nil {
		return false, err
	}
	session.mu.RLock()
	client := session.sshClient
	session.mu.RUnlock()
	if client == nil {
		return false, errors.New("terminal connection is not available")
	}
	out, err := session.runCommand(client, "command -v docker 2>/dev/null || true")
	if err != nil {
		return false, fmt.Errorf("check Docker installation: %w", err)
	}
	return strings.TrimSpace(string(out)) != "", nil
}

func (s *Session) ForegroundCommand() (string, error) {
	s.mu.RLock()
	client, meta := s.sshClient, s.meta
	s.mu.RUnlock()
	if client == nil {
		return "", errors.New("terminal connection is not available")
	}
	if meta.SessionMode == "normal" {
		// A normal shell has no tmux pane metadata. The unique session marker in
		// the shell environment lets the private command channel inspect its
		// foreground process without injecting input into the interactive PTY.
		out, err := run(client, normalShellForegroundCommand(meta.ID))
		if err != nil {
			return "", fmt.Errorf("inspect normal shell foreground process: %w", err)
		}
		return strings.TrimSpace(string(out)), nil
	}
	out, err := s.runCommand(client, fmt.Sprintf("tmux -L %s display-message -p -t %s '#{pane_current_command}'", meta.TmuxSocket, meta.TmuxName))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func normalShellForegroundCommand(id string) string {
	marker := "VELIN_SESSION_ID=" + shellQuote(id)
	// Find the interactive shell by its unique environment marker, then read
	// the foreground process from tty_nr. Login shells without /proc support
	// return no value, which callers treat as an unconfirmed foreground state.
	command := "self=$$; shell=''; for e in /proc/[0-9]*/environ; do " +
		"grep -a -F -q -- " + marker + " \"$e\" >/dev/null 2>&1 || continue; " +
		"p=${e#/proc/}; p=${p%/environ}; [ \"$p\" = \"$self\" ] && continue; " +
		"shell=$p; break; " +
		"done; [ -n \"$shell\" ] || exit 0; " +
		"tty_nr=$(awk '{print $7}' \"/proc/$shell/stat\" 2>/dev/null) || exit 0; " +
		"[ -n \"$tty_nr\" ] && [ \"$tty_nr\" -gt 0 ] 2>/dev/null || exit 0; " +
		"found=''; for e in /proc/[0-9]*/stat; do " +
		"p=${e#/proc/}; p=${p%/stat}; [ \"$p\" = \"$shell\" ] && continue; " +
		"tty=$(awk '{print $7}' \"$e\" 2>/dev/null) || continue; " +
		"[ \"$tty\" = \"$tty_nr\" ] && { found=$p; break; }; " +
		"done; if [ -n \"$found\" ]; then cat \"/proc/$found/comm\" 2>/dev/null; " +
		"else cat \"/proc/$shell/comm\" 2>/dev/null; fi"
	return command
}

func (s *Session) Snapshot(maxLines int) []byte {
	if maxLines < 1 {
		return nil
	}
	if maxLines > 500 {
		maxLines = 500
	}
	s.mu.RLock()
	client, meta, closed, captureSafe := s.sshClient, s.meta, s.closed, s.tmuxCaptureSafe
	buffered := s.buffer.TailLines(maxLines, terminalOutputBufferMB<<20)
	s.mu.RUnlock()
	if len(buffered) > 0 {
		return prepareTerminalSnapshot(buffered)
	}
	if closed || meta.SessionMode == "normal" {
		return nil
	}
	if !captureSafe {
		return nil
	}
	if client == nil {
		return nil
	}
	cmd := fmt.Sprintf("tmux -L %s capture-pane -p -e -t %s -S -%d", meta.TmuxSocket, meta.TmuxName, maxLines)
	lock := s.manager.tmuxLock(meta)
	lock.Lock()
	data, err := s.runCommand(client, cmd)
	lock.Unlock()
	if err != nil || len(data) == 0 {
		return nil
	}
	return prepareTerminalSnapshot(data)
}

func prepareTerminalSnapshot(data []byte) []byte {
	if len(data) == 0 {
		return nil
	}
	data = normalizeTerminalLines(data)
	out := make([]byte, 0, len(data)+32)
	out = append(out, []byte("\x1b[0m\x1b[2J\x1b[H")...)
	out = append(out, data...)
	out = append(out, []byte("\x1b[0m")...)
	return out
}

func tailTerminalLines(data []byte, maxLines int) []byte {
	if maxLines < 1 || len(data) == 0 {
		return nil
	}
	end := len(data)
	index := end - 1
	if data[index] == '\n' {
		index--
		if index >= 0 && data[index] == '\r' {
			index--
		}
	}
	lines := 0
	for ; index >= 0; index-- {
		if data[index] != '\n' {
			continue
		}
		lines++
		if lines == maxLines {
			return bytes.Clone(data[index+1 : end])
		}
	}
	return bytes.Clone(data[:end])
}

func tmuxCaptureSupported(version string) bool {
	version = strings.ToLower(strings.TrimSpace(version))
	return strings.HasPrefix(version, "tmux ") && !strings.Contains(version, "next-")
}

func (s *Session) connect(ctx context.Context, host store.Host, cred store.Credential, secret, passphrase, trust string, create bool) error {
	client, err := s.manager.dial(ctx, s.meta.UserID, host, cred, secret, passphrase, trust)
	if err != nil {
		return err
	}
	platform, distribution := detectHostSystem(client)
	if platform == "" {
		// The SSH banner is the only signal available before a shell exists.
		// Fall back to the host form so a saved Windows host never degrades to
		// a tmux attempt just because detection came back empty.
		platform = strings.ToLower(strings.TrimSpace(host.Platform))
	}
	if platform != "" {
		_ = s.manager.store.UpdateHostSystem(s.meta.UserID, host.ID, platform, distribution)
	}
	s.mu.Lock()
	s.platform = platform
	s.mu.Unlock()
	tmuxMode := s.meta.SessionMode != "normal" && platform != "windows"
	if tmuxMode {
		// Startup restores several workspace tabs concurrently. Serialize tmux
		// server mutations and capture-pane so older remote tmux versions do not
		// process competing configuration and history requests.
		lock := s.manager.tmuxLock(s.meta)
		lock.Lock()
		defer lock.Unlock()
		out, versionErr := run(client, "command -v tmux >/dev/null 2>&1 && tmux -V")
		if versionErr != nil {
			client.Close()
			return fmt.Errorf("tmux is required on the remote host: %s", cleanOutput(out, versionErr))
		}
		s.mu.Lock()
		s.tmuxCaptureSafe = tmuxCaptureSupported(strings.TrimSpace(string(out)))
		s.mu.Unlock()
		if create {
			startDir := ""
			if strings.TrimSpace(host.InitialDir) != "" {
				startDir = " -c " + shellQuote(strings.TrimSpace(host.InitialDir))
			}
			cmd := fmt.Sprintf("tmux -L %s new-session -d -s %s%s \\; set-option -t %s @velin_owner %s \\; set-option -t %s history-limit %d \\; set-option -t %s status off", s.meta.TmuxSocket, s.meta.TmuxName, startDir, s.meta.TmuxName, s.meta.OwnerMarker, s.meta.TmuxName, tmuxHistoryLimit, s.meta.TmuxName)
			if out, err := run(client, cmd); err != nil {
				client.Close()
				return fmt.Errorf("create tmux session: %s", cleanOutput(out, err))
			}
		} else if err := validateOwnership(client, s.meta); err != nil {
			client.Close()
			return err
		}
		if out, err := run(client, fmt.Sprintf("tmux -L %s set-option -t %s status off", s.meta.TmuxSocket, s.meta.TmuxName)); err != nil {
			client.Close()
			return fmt.Errorf("configure tmux session: %s", cleanOutput(out, err))
		}
		if out, err := run(client, fmt.Sprintf("tmux -L %s set-option -t %s history-limit %d", s.meta.TmuxSocket, s.meta.TmuxName, tmuxHistoryLimit)); err != nil {
			client.Close()
			return fmt.Errorf("configure tmux history: %s", cleanOutput(out, err))
		}
		if err := configureTmuxTerminal(s.meta, func(command string) ([]byte, error) {
			return run(client, command)
		}); err != nil {
			client.Close()
			return err
		}
	}
	sshSess, err := client.NewSession()
	if err != nil {
		client.Close()
		return err
	}
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 14400, ssh.TTY_OP_OSPEED: 14400}
	terminalType := host.TerminalType
	if terminalType == "" {
		terminalType = "xterm-256color"
	}
	if err = sshSess.RequestPty(terminalType, 30, 120, modes); err != nil {
		sshSess.Close()
		client.Close()
		return err
	}
	stdin, err := sshSess.StdinPipe()
	if err != nil {
		sshSess.Close()
		client.Close()
		return err
	}
	stdout, err := sshSess.StdoutPipe()
	if err != nil {
		sshSess.Close()
		client.Close()
		return err
	}
	sshSess.Stderr = sshSess.Stdout
	if tmuxMode {
		attach := fmt.Sprintf("exec tmux -L %s attach-session -t %s", s.meta.TmuxSocket, s.meta.TmuxName)
		err = sshSess.Start(attach)
	} else if platform == "windows" {
		err = s.startWindowsShell(sshSess, host)
	} else if strings.TrimSpace(host.InitialDir) != "" {
		start := fmt.Sprintf("cd %s && exec env VELIN_SESSION_ID=%s ${SHELL:-/bin/sh} -l", shellQuote(strings.TrimSpace(host.InitialDir)), shellQuote(s.meta.ID))
		err = sshSess.Start(start)
	} else {
		start := fmt.Sprintf("exec env VELIN_SESSION_ID=%s ${SHELL:-/bin/sh} -l", shellQuote(s.meta.ID))
		err = sshSess.Start(start)
	}
	if err != nil {
		sshSess.Close()
		client.Close()
		return err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		sshSess.Close()
		client.Close()
		return context.Canceled
	}
	s.sshClient = client
	s.sshSession = sshSess
	s.gridRows, s.gridCols = 0, 0
	s.stdin = stdin
	s.closed = false
	s.meta.Status = "attached"
	s.meta.LastError = ""
	_ = s.manager.store.UpdateTerminalStatus(s.meta.UserID, s.meta.ID, "attached", "")
	// A browser may already be subscribed while Create is still dialing.
	// Publish readiness before starting output, atomically with the metadata
	// transition so a concurrent close cannot be followed by stale success.
	for _, subscriber := range s.subs {
		select {
		case subscriber.events <- Event{Type: "status", Status: "attached"}:
		case <-subscriber.done:
		default:
			// Reconnect a stalled subscriber rather than leave it "creating".
			subscriber.close()
		}
	}
	s.mu.Unlock()
	go s.readLoop(stdout)
	if host.KeepaliveInterval > 0 {
		go keepalive(client, time.Duration(host.KeepaliveInterval)*time.Second)
	}
	return nil
}

func (m *Manager) dial(ctx context.Context, userID string, host store.Host, cred store.Credential, secret, passphrase, trust string) (*ssh.Client, error) {
	return m.dialHost(ctx, userID, host, cred, secret, passphrase, trust, make(map[string]bool), 0)
}

func (m *Manager) dialHost(ctx context.Context, userID string, host store.Host, cred store.Credential, secret, passphrase, trust string, visited map[string]bool, depth int) (*ssh.Client, error) {
	if depth > 8 {
		return nil, errors.New("跳板机链路不能超过 8 层")
	}
	hostKey := host.ID
	if hostKey == "" {
		hostKey = net.JoinHostPort(host.Address, fmt.Sprint(host.Port))
	}
	if visited[hostKey] {
		return nil, errors.New("检测到跳板机循环引用")
	}
	visited[hostKey] = true
	defer delete(visited, hostKey)

	var auth ssh.AuthMethod
	if host.AuthMode == "managed_key" {
		if m.sshKeys == nil {
			return nil, errors.New("Velin 专用 SSH 密钥管理未初始化")
		}
		signer, err := m.sshKeys.Signer()
		if err != nil {
			return nil, fmt.Errorf("invalid private key: %w", err)
		}
		auth = ssh.PublicKeys(signer)
	} else {
		if cred.ID != "" {
			var err error
			secret, err = m.vault.Decrypt(cred.Secret)
			if err != nil {
				return nil, err
			}
			if cred.Passphrase != "" {
				passphrase, err = m.vault.Decrypt(cred.Passphrase)
				if err != nil {
					return nil, err
				}
			}
		} else if secret == "" && host.PasswordEnc != "" {
			var err error
			secret, err = m.vault.Decrypt(host.PasswordEnc)
			if err != nil {
				return nil, err
			}
		}
		if secret == "" {
			return nil, errors.New("SSH credential required")
		}
		if cred.Kind == "key" || strings.Contains(secret, "PRIVATE KEY") {
			signer, err := parseKey([]byte(secret), []byte(passphrase))
			if err != nil {
				return nil, fmt.Errorf("invalid private key: %w", err)
			}
			auth = ssh.PublicKeys(signer)
		} else {
			auth = ssh.Password(secret)
		}
	}
	callback := func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		_, stored, err := m.store.KnownHost(userID, host.Address, host.Port)
		if errors.Is(err, sql.ErrNoRows) {
			if trust != fp {
				return &HostKeyError{Kind: "unknown_host_key", Fingerprint: fp, PublicKey: base64.StdEncoding.EncodeToString(key.Marshal()), HostName: host.Name, Address: net.JoinHostPort(host.Address, fmt.Sprint(host.Port))}
			}
			return m.store.TrustHost(userID, host.Address, host.Port, fp, base64.StdEncoding.EncodeToString(key.Marshal()))
		}
		if err != nil {
			return err
		}
		if stored != base64.StdEncoding.EncodeToString(key.Marshal()) {
			if trust == fp {
				return m.store.TrustHost(userID, host.Address, host.Port, fp, base64.StdEncoding.EncodeToString(key.Marshal()))
			}
			return &HostKeyError{Kind: "host_key_changed", Fingerprint: fp, PublicKey: base64.StdEncoding.EncodeToString(key.Marshal()), HostName: host.Name, Address: net.JoinHostPort(host.Address, fmt.Sprint(host.Port))}
		}
		return nil
	}
	timeout := time.Duration(host.ConnectTimeout) * time.Second
	if timeout <= 0 {
		timeout = 12 * time.Second
	}
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	config := &ssh.ClientConfig{User: host.Username, Auth: []ssh.AuthMethod{auth}, HostKeyCallback: callback, Timeout: timeout}
	addr := net.JoinHostPort(host.Address, fmt.Sprint(host.Port))
	var (
		conn       net.Conn
		jumpClient *ssh.Client
		err        error
	)
	if host.JumpHostID != "" {
		jumpHost, loadErr := m.store.Host(userID, host.JumpHostID)
		if loadErr != nil {
			return nil, errors.New("跳板机不存在或无权访问")
		}
		var jumpCredential store.Credential
		if jumpHost.CredentialID != "" {
			jumpCredential, loadErr = m.store.Credential(userID, jumpHost.CredentialID)
			if loadErr != nil {
				return nil, fmt.Errorf("读取跳板机“%s”的凭据失败: %w", jumpHost.Name, loadErr)
			}
		} else if jumpHost.AuthMode != "managed_key" && jumpHost.PasswordEnc == "" {
			return nil, fmt.Errorf("跳板机“%s”需要绑定已保存的凭据或主机密码", jumpHost.Name)
		}
		jumpClient, err = m.dialHost(dialCtx, userID, jumpHost, jumpCredential, "", "", trust, visited, depth+1)
		if err != nil {
			return nil, fmt.Errorf("连接跳板机“%s”失败: %w", jumpHost.Name, err)
		}
		conn, err = dialThroughJump(dialCtx, jumpClient, addr)
	} else {
		conn, err = m.dialer.DialContext(dialCtx, "tcp", addr)
	}
	if err != nil {
		if jumpClient != nil {
			_ = jumpClient.Close()
		}
		return nil, err
	}
	if deadline, ok := dialCtx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	c, chs, reqs, err := ssh.NewClientConn(conn, addr, config)
	if err != nil {
		_ = conn.Close()
		if jumpClient != nil {
			_ = jumpClient.Close()
		}
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	client := ssh.NewClient(c, chs, reqs)
	if jumpClient != nil {
		go func() {
			_ = client.Wait()
			_ = jumpClient.Close()
		}()
	}
	return client, nil
}

func dialThroughJump(ctx context.Context, client *ssh.Client, address string) (net.Conn, error) {
	type result struct {
		conn net.Conn
		err  error
	}
	ready := make(chan result, 1)
	go func() {
		conn, err := client.Dial("tcp", address)
		ready <- result{conn: conn, err: err}
	}()
	select {
	case <-ctx.Done():
		_ = client.Close()
		return nil, ctx.Err()
	case value := <-ready:
		return value.conn, value.err
	}
}

func keepalive(client *ssh.Client, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for range ticker.C {
		if _, _, err := client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
			return
		}
	}
}

func shellQuote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'" }

func parseKey(key, pass []byte) (ssh.Signer, error) {
	if len(pass) > 0 {
		return ssh.ParsePrivateKeyWithPassphrase(key, pass)
	}
	return ssh.ParsePrivateKey(key)
}

func validateOwnership(client *ssh.Client, meta store.TerminalSession) error {
	cmd := fmt.Sprintf("tmux -L %s show-options -t %s -v @velin_owner", meta.TmuxSocket, meta.TmuxName)
	out, err := run(client, cmd)
	if err != nil {
		message := cleanOutput(out, err)
		if isTmuxMissing(message) {
			return fmt.Errorf("tmux is required on the remote host: %s", message)
		}
		return fmt.Errorf("tmux session not found: %s", message)
	}
	if strings.TrimSpace(string(out)) != meta.OwnerMarker {
		return errors.New("tmux ownership marker mismatch")
	}
	return nil
}

func isTmuxTargetMissing(message string) bool {
	message = strings.ToLower(message)
	return strings.Contains(message, "can't find session") ||
		strings.Contains(message, "no such session") ||
		strings.Contains(message, "no server running on") ||
		(strings.Contains(message, "error connecting to ") && strings.Contains(message, "no such file or directory"))
}

func isTmuxMissing(message string) bool {
	message = strings.ToLower(message)
	return strings.Contains(message, "tmux: command not found") ||
		strings.Contains(message, "tmux: not found") ||
		strings.Contains(message, "command not found: tmux")
}

func run(client *ssh.Client, cmd string) ([]byte, error) {
	s, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	defer s.Close()
	return s.CombinedOutput(cmd)
}

func (s *Session) restoreTmuxHistory(client *ssh.Client) {
	cmd := fmt.Sprintf("tmux -L %s capture-pane -p -e -t %s -S - -E -1", s.meta.TmuxSocket, s.meta.TmuxName)
	data, err := run(client, cmd)
	if err != nil || len(data) == 0 {
		return
	}
	data = normalizeTerminalLines(data)
	s.mu.Lock()
	s.buffer.Write(data)
	s.mu.Unlock()
}

func normalizeTerminalLines(data []byte) []byte {
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	return bytes.ReplaceAll(data, []byte("\n"), []byte("\r\n"))
}

func detectHostSystem(client *ssh.Client) (string, string) {
	if strings.Contains(strings.ToLower(string(client.ServerVersion())), "windows") {
		return "windows", ""
	}
	out, err := run(client, `uname -s 2>/dev/null || true; if [ -r /etc/os-release ]; then . /etc/os-release; printf '%s\n%s\n' "$ID" "$ID_LIKE"; fi`)
	if err != nil {
		return "", ""
	}
	lines := strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")
	platform := platformFromName(valueAt(lines, 0))
	if platform != "linux" {
		return platform, ""
	}
	return platform, distributionFromRelease(valueAt(lines, 1), valueAt(lines, 2))
}

func valueAt(values []string, index int) string {
	if index >= len(values) {
		return ""
	}
	return strings.TrimSpace(values[index])
}

func distributionFromRelease(id, idLike string) string {
	id = strings.ToLower(strings.Trim(strings.TrimSpace(id), `"'`))
	idLike = strings.ToLower(strings.Trim(strings.TrimSpace(idLike), `"'`))
	aliases := map[string]string{
		"amzn": "amazon", "ol": "oracle", "opensuse-leap": "opensuse",
		"opensuse-tumbleweed": "opensuse", "sles": "opensuse",
		"rhel": "rhel", "redhat": "rhel", "redhatenterpriseserver": "rhel",
	}
	if canonical := aliases[id]; canonical != "" {
		return canonical
	}
	known := map[string]bool{
		"ubuntu": true, "debian": true, "linuxmint": true, "pop": true,
		"elementary": true, "centos": true, "rocky": true, "almalinux": true,
		"fedora": true, "arch": true, "manjaro": true, "endeavouros": true,
		"alpine": true, "opensuse": true, "gentoo": true, "kali": true,
		"raspbian": true, "nixos": true, "void": true, "amazon": true,
		"oracle": true, "proxmox": true,
	}
	if known[id] {
		return id
	}
	for _, family := range strings.Fields(idLike) {
		family = strings.Trim(family, `"'`)
		if canonical := aliases[family]; canonical != "" {
			return canonical
		}
		if known[family] {
			return family
		}
	}
	if id != "" && len(id) <= 32 {
		return id
	}
	return ""
}

func platformFromName(value string) string {
	name := strings.ToLower(strings.TrimSpace(value))
	switch {
	case strings.Contains(name, "darwin"):
		return "macos"
	case strings.Contains(name, "linux"):
		return "linux"
	case strings.Contains(name, "mingw"), strings.Contains(name, "msys"), strings.Contains(name, "cygwin"), strings.Contains(name, "windows"):
		return "windows"
	case strings.Contains(name, "freebsd"), strings.Contains(name, "openbsd"), strings.Contains(name, "netbsd"), strings.Contains(name, "dragonfly"):
		return "bsd"
	case name != "":
		return "unix"
	default:
		return ""
	}
}
func cleanOutput(out []byte, err error) string {
	msg := strings.TrimSpace(string(out))
	if msg == "" && err != nil {
		msg = err.Error()
	}
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return msg
}

func (s *Session) readLoop(r io.Reader) {
	buf := make([]byte, 32*1024)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			s.broadcastOutput(buf[:n])
		}
		if err != nil {
			status := "background"
			if s.Meta().SessionMode == "normal" {
				status = "ended"
			}
			s.close(status, err.Error())
			return
		}
	}
}
func (s *Session) broadcastOutput(raw []byte) {
	s.broadcastEvent(Event{Type: "output"}, raw)
}
func (s *Session) broadcast(ev Event) {
	raw := []byte(ev.Data)
	if ev.Type == "output" {
		ev.Data = base64.StdEncoding.EncodeToString(raw)
	}
	s.broadcastEventRaw(ev, raw, false)
}
func (s *Session) broadcastEvent(ev Event, raw []byte) {
	s.broadcastEventRaw(ev, raw, true)
}

func (s *Session) broadcastEventRaw(ev Event, raw []byte, encodeVisible bool) {
	s.broadcastMu.Lock()
	defer s.broadcastMu.Unlock()
	s.mu.Lock()
	rawEvent := ev
	if ev.Type == "output" {
		visible := raw
		if s.outputRedactor != nil {
			visible = s.outputRedactor.Filter(raw)
			if s.outputRedactor.Done() {
				s.outputRedactor = nil
			}
		}
		ev.Offset = s.buffer.Write(visible)
		if encodeVisible {
			ev.Data = base64.StdEncoding.EncodeToString(visible)
		} else {
			ev.Data = string(visible)
		}
		rawEvent.Offset = ev.Offset
		s.lastOutputAt = time.Now().UTC()
	}
	subs := make([]*terminalSubscriber, 0, len(s.subs))
	for _, sub := range s.subs {
		subs = append(subs, sub)
	}
	s.mu.Unlock()
	for _, sub := range subs {
		events := sub.events
		value := ev
		if ev.Type == "output" && sub.raw {
			events = sub.rawEvents
			value = rawEvent
		}
		select {
		case events <- value:
		case <-sub.done:
		}
	}
	if ev.Type == "output" {
		s.notifyActivity()
	}
}
func (s *Session) Subscribe(clientID, resumeStreamID string, resumeOffset uint64, reconnectKeys ...string) (<-chan Event, <-chan struct{}, Replay) {
	return s.subscribe(clientID, resumeStreamID, resumeOffset, true, true, reconnectKeys...)
}

func (s *Session) SubscribeReadOnly(clientID, resumeStreamID string, resumeOffset uint64) (<-chan Event, <-chan struct{}, Replay) {
	return s.subscribeWithRaw(clientID, resumeStreamID, resumeOffset, false, false, false)
}

func (s *Session) subscribe(clientID, resumeStreamID string, resumeOffset uint64, canControl, autoControl bool, reconnectKeys ...string) (<-chan Event, <-chan struct{}, Replay) {
	return s.subscribeWithRaw(clientID, resumeStreamID, resumeOffset, canControl, autoControl, false, reconnectKeys...)
}

// SubscribeRaw observes the unfiltered PTY stream. Only internal processing
// that already holds the session command lock may use it. Interactive clients
// continue to receive the sanitized stream and replay buffer.
func (s *Session) SubscribeRaw(clientID, resumeStreamID string, resumeOffset uint64) (<-chan Event, <-chan struct{}, Replay) {
	return s.subscribeWithRaw(clientID, resumeStreamID, resumeOffset, false, false, true)
}

func (s *Session) subscribeWithRaw(clientID, resumeStreamID string, resumeOffset uint64, canControl, autoControl, raw bool, reconnectKeys ...string) (<-chan Event, <-chan struct{}, Replay) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.streamID == "" {
		s.streamID = uuid.NewString()
	}
	reconnectKey := ""
	if len(reconnectKeys) > 0 {
		reconnectKey = reconnectKeys[0]
	}
	subscriber := newTerminalSubscriber(reconnectKey, canControl)
	subscriber.raw = raw
	s.subs[clientID] = subscriber
	controllerSubscriber := s.subs[s.controller]
	if autoControl && canControl && reconnectKey != "" && controllerSubscriber != nil && controllerSubscriber.reconnectKey == reconnectKey {
		controllerSubscriber.close()
		s.controller = clientID
		s.controllerSeen = time.Now()
		s.pendingControl = ""
	} else if autoControl && canControl && (s.controller == "" || time.Since(s.controllerSeen) > 20*time.Second) {
		s.controller = clientID
		s.controllerSeen = time.Now()
	}
	segments, truncated := s.buffer.Segments()
	offset := s.buffer.End()
	if resumeStreamID == s.streamID {
		segments, offset, truncated = s.buffer.SegmentsFrom(resumeOffset)
	}
	replay := Replay{StreamID: s.streamID, Offset: offset, Segments: segments, Truncated: truncated}
	events := subscriber.events
	if raw {
		events = subscriber.rawEvents
	}
	return events, subscriber.done, replay
}
func (s *Session) Unsubscribe(clientID string) {
	s.mu.Lock()
	if subscriber := s.subs[clientID]; subscriber != nil {
		delete(s.subs, clientID)
		subscriber.close()
	}
	if s.pendingControl == clientID {
		s.pendingControl = ""
	}
	grant := ""
	if s.controller == clientID {
		s.controller = ""
		if _, waiting := s.subs[s.pendingControl]; waiting {
			grant = s.pendingControl
			s.pendingControl = ""
			s.controller = grant
			s.controllerSeen = time.Now()
		}
	}
	s.mu.Unlock()
	if grant != "" {
		s.broadcast(Event{Type: "controller", Controller: grant})
	}
}
func (s *Session) RequestControl(clientID string) bool {
	s.mu.Lock()
	subscriber := s.subs[clientID]
	if subscriber == nil || !subscriber.canControl {
		s.mu.Unlock()
		return false
	}
	if s.controller == clientID {
		s.controllerSeen = time.Now()
		s.mu.Unlock()
		return true
	}
	if s.controller == "" || time.Since(s.controllerSeen) > 30*time.Second {
		s.controller = clientID
		s.controllerSeen = time.Now()
		s.pendingControl = ""
		s.mu.Unlock()
		s.broadcast(Event{Type: "controller", Controller: clientID})
		return true
	}
	controllerSubscriber := s.subs[s.controller]
	s.pendingControl = clientID
	if controllerSubscriber != nil {
		select {
		case controllerSubscriber.events <- Event{Type: "control_request", Requester: clientID}:
		case <-controllerSubscriber.done:
		default:
		}
	}
	s.mu.Unlock()
	return false
}

// ForceControl hands control to clientID without waiting for the current
// controller to approve. It is only reachable from the authenticated owner's
// own terminal socket (never from share links) and still requires a
// subscriber that is allowed to control, so view-only attachments cannot use it.
func (s *Session) ForceControl(clientID string) bool {
	s.mu.Lock()
	subscriber := s.subs[clientID]
	if subscriber == nil || !subscriber.canControl {
		s.mu.Unlock()
		return false
	}
	changed := s.controller != clientID
	s.controller = clientID
	s.controllerSeen = time.Now()
	s.pendingControl = ""
	s.mu.Unlock()
	if changed {
		s.broadcast(Event{Type: "controller", Controller: clientID})
	}
	return true
}

func (s *Session) RespondControl(clientID, requester string, approved bool) bool {
	s.mu.Lock()
	if s.controller != clientID || s.pendingControl != requester {
		s.mu.Unlock()
		return false
	}
	s.pendingControl = ""
	requesterSubscriber := s.subs[requester]
	if requesterSubscriber != nil && !requesterSubscriber.canControl {
		requesterSubscriber = nil
	}
	if approved && requesterSubscriber != nil {
		s.controller = requester
		s.controllerSeen = time.Now()
	}
	if approved && requesterSubscriber != nil {
		s.mu.Unlock()
		s.broadcast(Event{Type: "controller", Controller: requester})
		return true
	}
	if requesterSubscriber != nil {
		select {
		case requesterSubscriber.events <- Event{Type: "control_denied"}:
		case <-requesterSubscriber.done:
		default:
		}
	}
	s.mu.Unlock()
	return false
}
func (s *Session) ReleaseControl(clientID string) bool {
	s.mu.Lock()
	if s.controller != clientID {
		s.mu.Unlock()
		return false
	}
	s.controller = ""
	grant := s.pendingControl
	if _, exists := s.subs[grant]; !exists {
		grant = ""
	}
	s.pendingControl = ""
	if grant != "" {
		s.controller = grant
		s.controllerSeen = time.Now()
	}
	s.mu.Unlock()
	s.broadcast(Event{Type: "controller", Controller: grant})
	return true
}
func (s *Session) TouchControl(clientID string) {
	s.mu.Lock()
	if s.controller == clientID {
		s.controllerSeen = time.Now()
	}
	s.mu.Unlock()
}
func (s *Session) IsController(clientID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.controller == clientID {
		s.controllerSeen = time.Now()
		return true
	}
	return false
}
func (s *Session) Write(clientID string, data []byte) error {
	s.inputMu.Lock()
	defer s.inputMu.Unlock()
	_, err := s.writeBytes(clientID, data)
	return err
}

func (s *Session) writeBytes(clientID string, data []byte) (int, error) {
	if !s.IsController(clientID) {
		return 0, ErrNotController
	}
	if err := s.leaveTmuxHistoryMode(); err != nil {
		return 0, err
	}
	s.mu.RLock()
	if s.controller != clientID {
		s.mu.RUnlock()
		return 0, ErrNotController
	}
	w := s.stdin
	closed := s.closed
	s.mu.RUnlock()
	if closed || w == nil {
		return 0, errors.New("terminal not attached")
	}
	n, err := w.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	s.recordInputActivity(n, data)
	return n, err
}

func (s *Session) QueueApplicationScroll(clientID string, lines, row, column int) {
	if !s.IsController(clientID) || lines == 0 || row < 1 || row > 500 || column < 1 || column > 1000 {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	directStdin := s.meta.SessionMode == "normal" || s.mouseCapture
	s.mu.Unlock()
	if directStdin {
		if lines > 24 {
			lines = 24
		} else if lines < -24 {
			lines = -24
		}
		if data, err := applicationMouseInput("scroll", lines, row, column); err == nil {
			_ = s.Write(clientID, data)
		}
		return
	}
	s.mu.Lock()
	total := s.appScrollPendingLines + lines
	if total > 24 {
		total = 24
	} else if total < -24 {
		total = -24
	}
	s.appScrollPendingLines = total
	s.appScrollClient = clientID
	s.appScrollRow = row
	s.appScrollCol = column
	if s.appScrollRunning {
		s.mu.Unlock()
		return
	}
	s.appScrollRunning = true
	s.mu.Unlock()
	go s.drainApplicationScroll()
}

func (s *Session) drainApplicationScroll() {
	for {
		s.mu.Lock()
		if s.closed || s.appScrollPendingLines == 0 {
			s.appScrollPendingLines = 0
			s.appScrollRunning = false
			s.mu.Unlock()
			return
		}
		lines := s.appScrollPendingLines
		clientID := s.appScrollClient
		row := s.appScrollRow
		col := s.appScrollCol
		s.appScrollPendingLines = 0
		s.mu.Unlock()
		_ = s.SendApplicationMouse(clientID, "scroll", lines, row, col)
	}
}

func (s *Session) SendApplicationMouse(clientID, action string, lines, row, column int) error {
	if !s.IsController(clientID) {
		return ErrNotController
	}
	data, err := applicationMouseInput(action, lines, row, column)
	if err != nil {
		return err
	}
	meta := s.Meta()
	if meta.SessionMode == "normal" {
		return s.Write(clientID, data)
	}
	lock := s.manager.tmuxLock(meta)
	lock.Lock()
	defer lock.Unlock()
	s.mu.RLock()
	client, closed := s.sshClient, s.closed
	s.mu.RUnlock()
	if closed || client == nil {
		return errors.New("terminal not attached")
	}
	if out, err := s.runCommand(client, tmuxApplicationMouseCommand(meta, data)); err != nil {
		return fmt.Errorf("send application mouse: %s", cleanOutput(out, err))
	}
	return nil
}

func (s *Session) ScrollHistory(clientID string, lines int) error {
	if !s.IsController(clientID) {
		return ErrNotController
	}
	if lines < -100 || lines > 100 {
		return errors.New("invalid history scroll distance")
	}
	s.mu.RLock()
	mode := s.meta.SessionMode
	s.mu.RUnlock()
	if mode == "normal" {
		return nil
	}
	lock := s.manager.tmuxLock(s.Meta())
	lock.Lock()
	defer lock.Unlock()
	s.mu.RLock()
	client, meta, closed, inHistory := s.sshClient, s.meta, s.closed, s.tmuxHistoryMode
	s.mu.RUnlock()
	if closed || client == nil {
		return errors.New("terminal not attached")
	}
	if lines == 0 {
		if !inHistory {
			return nil
		}
		return s.leaveTmuxHistoryModeLocked(client, meta)
	}
	if lines < 0 {
		if !inHistory {
			if out, err := s.runCommand(client, fmt.Sprintf("tmux -L %s copy-mode -t %s", meta.TmuxSocket, meta.TmuxName)); err != nil {
				return fmt.Errorf("enter tmux history: %s", cleanOutput(out, err))
			}
			s.mu.Lock()
			s.tmuxHistoryMode = true
			s.mu.Unlock()
		}
		lines = -lines
		if out, err := s.runCommand(client, fmt.Sprintf("tmux -L %s send-keys -X -N %d -t %s scroll-up", meta.TmuxSocket, lines, meta.TmuxName)); err != nil {
			return fmt.Errorf("scroll tmux history: %s", cleanOutput(out, err))
		}
		s.mu.Lock()
		s.tmuxHistoryKnown = false
		s.mu.Unlock()
		return nil
	}
	if !inHistory {
		return nil
	}
	if out, err := s.runCommand(client, fmt.Sprintf("tmux -L %s send-keys -X -N %d -t %s scroll-down", meta.TmuxSocket, lines, meta.TmuxName)); err != nil {
		if strings.Contains(strings.ToLower(cleanOutput(out, err)), "not in a mode") {
			s.mu.Lock()
			s.tmuxHistoryMode = false
			s.tmuxHistoryPos = 0
			s.tmuxHistoryKnown = false
			s.mu.Unlock()
			return nil
		}
		return fmt.Errorf("scroll tmux history: %s", cleanOutput(out, err))
	}
	s.mu.Lock()
	s.tmuxHistoryKnown = false
	s.mu.Unlock()
	return nil
}

func (s *Session) HistoryState() (int, bool, bool) {
	s.mu.RLock()
	client, meta, closed := s.sshClient, s.meta, s.closed
	cached, updated := s.historySize, s.historySizeUpdated
	alternate, mouse := s.alternateScreen, s.mouseCapture
	s.mu.RUnlock()
	if closed || client == nil || meta.SessionMode == "normal" {
		return 0, false, false
	}
	if !updated.IsZero() && time.Since(updated) < 250*time.Millisecond {
		return cached, alternate, mouse
	}
	lock := s.manager.tmuxLock(meta)
	lock.Lock()
	defer lock.Unlock()
	s.mu.RLock()
	cached, updated = s.historySize, s.historySizeUpdated
	alternate, mouse = s.alternateScreen, s.mouseCapture
	s.mu.RUnlock()
	if !updated.IsZero() && time.Since(updated) < 250*time.Millisecond {
		return cached, alternate, mouse
	}
	out, err := s.runCommand(client, fmt.Sprintf("tmux -L %s display-message -p -t %s '#{history_size} #{alternate_on} #{mouse_any_flag}'", meta.TmuxSocket, meta.TmuxName))
	if err != nil {
		return cached, alternate, mouse
	}
	size, nextAlternate, nextMouse, err := parseTmuxHistoryState(string(out))
	if err != nil {
		return cached, alternate, mouse
	}
	s.mu.Lock()
	s.historySize = size
	s.alternateScreen = nextAlternate
	s.mouseCapture = nextMouse
	s.historySizeUpdated = time.Now()
	s.mu.Unlock()
	return size, nextAlternate, nextMouse
}

func (s *Session) CachedHistoryState() (int, bool, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed || s.meta.SessionMode == "normal" {
		return 0, false, false
	}
	return s.historySize, s.alternateScreen, s.mouseCapture
}

func (s *Session) SendHistoryState(clientID string) {
	size, alternate, mouse := s.HistoryState()
	s.mu.RLock()
	subscriber := s.subs[clientID]
	s.mu.RUnlock()
	if subscriber == nil {
		return
	}
	select {
	case subscriber.events <- Event{Type: "history_state", HistorySize: size, AlternateScreen: alternate, MouseCapture: mouse, Position: size}:
	case <-subscriber.done:
	default:
	}
}

func (s *Session) ScrollHistoryTo(clientID string, position, end int) error {
	if !s.IsController(clientID) {
		return ErrNotController
	}
	if position < 0 || end < 0 || position > tmuxHistoryLimit || end > tmuxHistoryLimit {
		return errors.New("invalid history position")
	}
	if position >= end {
		return s.leaveTmuxHistoryMode()
	}
	lock := s.manager.tmuxLock(s.Meta())
	lock.Lock()
	defer lock.Unlock()
	s.mu.RLock()
	client, meta, closed, inHistory := s.sshClient, s.meta, s.closed, s.tmuxHistoryMode
	currentPosition, positionKnown := s.tmuxHistoryPos, s.tmuxHistoryKnown
	s.mu.RUnlock()
	if closed || client == nil {
		return errors.New("terminal not attached")
	}
	if meta.SessionMode == "normal" {
		return nil
	}
	if !inHistory {
		return s.positionTmuxHistoryLocked(client, meta, position, end)
	}
	if !positionKnown {
		command := fmt.Sprintf("tmux -L %s send-keys -X -t %s history-top", meta.TmuxSocket, meta.TmuxName)
		if position > 0 {
			command += fmt.Sprintf(" \\; send-keys -X -N %d -t %s scroll-down", position, meta.TmuxName)
		}
		if out, err := s.runCommand(client, command); err != nil {
			if isTmuxModeMissing(cleanOutput(out, err)) {
				return s.positionTmuxHistoryLocked(client, meta, position, end)
			}
			return fmt.Errorf("position tmux history: %s", cleanOutput(out, err))
		}
		s.mu.Lock()
		s.tmuxHistoryPos = position
		s.tmuxHistoryKnown = true
		s.mu.Unlock()
		return nil
	}
	delta := position - currentPosition
	if delta == 0 {
		s.mu.Lock()
		s.tmuxHistoryPos = position
		s.tmuxHistoryKnown = true
		s.mu.Unlock()
		return nil
	}
	direction := "scroll-down"
	if delta < 0 {
		direction = "scroll-up"
		delta = -delta
	}
	if out, err := s.runCommand(client, fmt.Sprintf("tmux -L %s send-keys -X -N %d -t %s %s", meta.TmuxSocket, delta, meta.TmuxName, direction)); err != nil {
		if isTmuxModeMissing(cleanOutput(out, err)) {
			return s.positionTmuxHistoryLocked(client, meta, position, end)
		}
		return fmt.Errorf("position tmux history: %s", cleanOutput(out, err))
	}
	s.mu.Lock()
	s.tmuxHistoryPos = position
	s.tmuxHistoryKnown = true
	s.mu.Unlock()
	return nil
}

func (s *Session) positionTmuxHistoryLocked(client *ssh.Client, meta store.TerminalSession, position, end int) error {
	var cmd string
	if end > position && (end-position) <= position {
		// Closer to the bottom (the common wheel-up case): enter copy-mode and
		// scroll up directly in a single tmux invocation instead of jumping to
		// history-top and scrolling back down thousands of lines.
		cmd = fmt.Sprintf("tmux -L %s copy-mode -t %s \\; send-keys -X -N %d -t %s scroll-up", meta.TmuxSocket, meta.TmuxName, end-position, meta.TmuxName)
	} else if position > 0 {
		cmd = fmt.Sprintf("tmux -L %s copy-mode -t %s \\; send-keys -X -t %s history-top \\; send-keys -X -N %d -t %s scroll-down", meta.TmuxSocket, meta.TmuxName, meta.TmuxName, position, meta.TmuxName)
	} else {
		cmd = fmt.Sprintf("tmux -L %s copy-mode -t %s \\; send-keys -X -t %s history-top", meta.TmuxSocket, meta.TmuxName, meta.TmuxName)
	}
	if out, err := s.runCommand(client, cmd); err != nil {
		s.mu.Lock()
		s.tmuxHistoryMode = false
		s.tmuxHistoryKnown = false
		s.mu.Unlock()
		return fmt.Errorf("enter tmux history: %s", cleanOutput(out, err))
	}
	s.mu.Lock()
	s.tmuxHistoryMode = true
	s.tmuxHistoryPos = position
	s.tmuxHistoryKnown = true
	s.mu.Unlock()
	return nil
}

func isTmuxModeMissing(message string) bool {
	return strings.Contains(strings.ToLower(message), "not in a mode")
}

func (s *Session) QueueHistoryPosition(clientID string, position, end int, sequence uint64) {
	s.historyScrollMu.Lock()
	s.historyScrollClient = clientID
	s.historyScrollPosition = position
	s.historyScrollEnd = end
	s.historyScrollSequence = sequence
	s.historyScrollPending = true
	if s.historyScrollRunning {
		s.historyScrollMu.Unlock()
		return
	}
	s.historyScrollRunning = true
	s.historyScrollMu.Unlock()
	go s.runHistoryPositionQueue()
}

func (s *Session) runHistoryPositionQueue() {
	for {
		s.historyScrollMu.Lock()
		if !s.historyScrollPending {
			s.historyScrollRunning = false
			s.historyScrollMu.Unlock()
			return
		}
		clientID := s.historyScrollClient
		position := s.historyScrollPosition
		end := s.historyScrollEnd
		sequence := s.historyScrollSequence
		s.historyScrollPending = false
		s.historyScrollMu.Unlock()
		started := time.Now()
		err := s.ScrollHistoryTo(clientID, position, end)
		actual := position
		if err != nil {
			s.mu.RLock()
			if s.tmuxHistoryKnown {
				actual = s.tmuxHistoryPos
			} else if !s.tmuxHistoryMode {
				actual = end
			}
			s.mu.RUnlock()
		}
		s.sendHistoryPosition(clientID, Event{
			Type:        "history_position",
			HistorySize: end,
			Position:    actual,
			Sequence:    sequence,
			DurationMS:  time.Since(started).Milliseconds(),
			Error:       cleanOutput(nil, err),
		})
	}
}

func (s *Session) sendHistoryPosition(clientID string, event Event) {
	s.mu.RLock()
	subscriber := s.subs[clientID]
	s.mu.RUnlock()
	if subscriber == nil {
		return
	}
	select {
	case subscriber.events <- event:
	case <-subscriber.done:
	default:
	}
}

func (s *Session) leaveTmuxHistoryMode() error {
	s.mu.RLock()
	inHistory, client, meta := s.tmuxHistoryMode, s.sshClient, s.meta
	s.mu.RUnlock()
	if !inHistory || client == nil || meta.SessionMode == "normal" {
		return nil
	}
	lock := s.manager.tmuxLock(meta)
	lock.Lock()
	defer lock.Unlock()
	return s.leaveTmuxHistoryModeLocked(client, meta)
}

func (s *Session) leaveTmuxHistoryModeLocked(client *ssh.Client, meta store.TerminalSession) error {
	out, err := s.runCommand(client, fmt.Sprintf("tmux -L %s send-keys -X -t %s cancel", meta.TmuxSocket, meta.TmuxName))
	if err != nil && !strings.Contains(strings.ToLower(cleanOutput(out, err)), "not in a mode") {
		return fmt.Errorf("leave tmux history: %s", cleanOutput(out, err))
	}
	s.mu.Lock()
	s.tmuxHistoryMode = false
	s.tmuxHistoryPos = 0
	s.tmuxHistoryKnown = false
	s.mu.Unlock()
	return nil
}

func validTerminalColor(value string) bool {
	if len(value) != 7 || value[0] != '#' {
		return false
	}
	for _, ch := range value[1:] {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
			return false
		}
	}
	return true
}

func (s *Session) SetTerminalColors(clientID, foreground, background string) error {
	if !s.IsController(clientID) {
		return ErrNotController
	}
	if !validTerminalColor(foreground) || !validTerminalColor(background) {
		return errors.New("invalid terminal colors")
	}
	s.mu.RLock()
	client, meta, closed := s.sshClient, s.meta, s.closed
	s.mu.RUnlock()
	if !closed && meta.HostID == LocalHostID {
		return nil
	}
	if closed || client == nil {
		return errors.New("terminal not attached")
	}
	if meta.SessionMode == "normal" {
		return nil
	}
	cmd := tmuxDefaultColorsCommand(meta)
	lock := s.manager.tmuxLock(meta)
	lock.Lock()
	out, err := s.runCommand(client, cmd)
	lock.Unlock()
	if err != nil {
		return fmt.Errorf("configure terminal colors: %s", cleanOutput(out, err))
	}
	return nil
}

func (s *Session) Resize(clientID string, rows, cols int) error {
	if !s.IsController(clientID) {
		return ErrNotController
	}
	if rows < 2 || cols < 2 || rows > 500 || cols > 1000 {
		return errors.New("invalid terminal size")
	}
	// Order the geometry event before output produced by the new grid.
	s.broadcastMu.Lock()
	defer s.broadcastMu.Unlock()
	s.mu.RLock()
	ss, local, closed := s.sshSession, s.local, s.closed
	sameSize := s.gridRows == rows && s.gridCols == cols
	s.mu.RUnlock()
	if closed || (ss == nil && local == nil) {
		return errors.New("terminal not attached")
	}
	if sameSize {
		return nil
	}
	var resizeErr error
	if ss != nil {
		resizeErr = ss.WindowChange(rows, cols)
	} else {
		resizeErr = local.Resize(rows, cols)
	}
	if err := resizeErr; err != nil {
		return err
	}
	s.mu.Lock()
	s.gridRows, s.gridCols = rows, cols
	s.gridVersion++
	event := s.geometryLocked()
	subs := make([]*terminalSubscriber, 0, len(s.subs))
	for _, sub := range s.subs {
		subs = append(subs, sub)
	}
	s.mu.Unlock()
	for _, sub := range subs {
		select {
		case sub.events <- event:
		case <-sub.done:
		}
	}
	return nil
}
func (s *Session) killRemote(ctx context.Context) error {
	s.mu.RLock()
	client := s.sshClient
	meta := s.meta
	s.mu.RUnlock()
	if client == nil {
		if meta.Status == "creating" || meta.Status == "reconnecting" {
			return nil
		}
		return errors.New("SSH connection unavailable")
	}
	if meta.SessionMode == "normal" {
		return nil
	}
	if err := validateOwnership(client, meta); err != nil {
		if isTmuxTargetMissing(err.Error()) || isTmuxMissing(err.Error()) {
			return nil
		}
		return err
	}
	lock := s.manager.tmuxLock(meta)
	lock.Lock()
	out, err := s.runCommand(client, fmt.Sprintf("tmux -L %s kill-session -t %s", meta.TmuxSocket, meta.TmuxName))
	lock.Unlock()
	if err != nil && !isTmuxTargetMissing(cleanOutput(out, err)) {
		return fmt.Errorf("terminate tmux: %s", cleanOutput(out, err))
	}
	return nil
}
func (s *Session) close(status, msg string) {
	s.closeWithDetails(status, msg, nil)
}

func (s *Session) closeWithDetails(status, msg string, hostKeyErr *HostKeyError) {
	s.mu.Lock()
	if s.closed {
		if status == "ended" && s.meta.Status != "ended" {
			s.meta.Status = "ended"
			s.meta.LastError = msg
			s.mu.Unlock()
			_ = s.manager.store.UpdateTerminalStatus(s.meta.UserID, s.meta.ID, status, msg)
			s.manager.mu.Lock()
			delete(s.manager.sessions, s.meta.ID)
			s.manager.mu.Unlock()
			return
		}
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.meta.Status = status
	s.meta.LastError = msg
	s.commandMu.Lock()
	runner := s.commandRunner
	s.commandRunner = nil
	s.commandMu.Unlock()
	if runner != nil {
		_ = runner.Close()
	}
	if s.stdin != nil {
		_ = s.stdin.Close()
	}
	if s.sshSession != nil {
		_ = s.sshSession.Close()
	}
	if s.sshClient != nil {
		_ = s.sshClient.Close()
	}
	if s.connectCancel != nil {
		s.connectCancel()
		s.connectCancel = nil
	}
	event := Event{Type: "status", Status: status, Message: msg}
	if hostKeyErr != nil {
		event.Fingerprint = hostKeyErr.Fingerprint
		event.HostName = hostKeyErr.HostName
		event.HostAddress = hostKeyErr.Address
	}
	for id, subscriber := range s.subs {
		select {
		case subscriber.events <- event:
		case <-subscriber.done:
		default:
		}
		subscriber.close()
		delete(s.subs, id)
	}
	s.mu.Unlock()
	_ = s.manager.store.UpdateTerminalStatus(s.meta.UserID, s.meta.ID, status, msg)
	s.manager.mu.Lock()
	delete(s.manager.sessions, s.meta.ID)
	s.manager.mu.Unlock()
}

type ringBuffer struct {
	max       int
	segments  [][]byte
	size      int
	truncated bool
	end       uint64
}

func newRingBuffer(max int) *ringBuffer { return &ringBuffer{max: max} }
func (r *ringBuffer) Write(p []byte) uint64 {
	const chunkSize = 64 << 10
	r.end += uint64(len(p))
	for len(p) > 0 {
		take := len(p)
		if take > chunkSize {
			take = chunkSize
		}
		r.segments = append(r.segments, bytes.Clone(p[:take]))
		r.size += take
		p = p[take:]
	}
	overflow := r.size - r.max
	if overflow > 0 {
		r.truncated = true
		for overflow > 0 && len(r.segments) > 0 {
			first := r.segments[0]
			if len(first) <= overflow {
				overflow -= len(first)
				r.size -= len(first)
				r.segments[0] = nil
				r.segments = r.segments[1:]
				continue
			}
			r.segments[0] = first[overflow:]
			r.size -= overflow
			overflow = 0
		}
	}
	return r.end
}
func (r *ringBuffer) Bytes() ([]byte, bool) {
	return joinSegments(r.segments, r.size), r.truncated
}
func (r *ringBuffer) Segments() ([][]byte, bool) {
	return append([][]byte(nil), r.segments...), r.truncated
}
func (r *ringBuffer) End() uint64 { return r.end }
func (r *ringBuffer) BytesFrom(offset uint64) ([]byte, uint64, bool) {
	segments, end, truncated := r.SegmentsFrom(offset)
	size := 0
	for _, segment := range segments {
		size += len(segment)
	}
	return joinSegments(segments, size), end, truncated
}
func (r *ringBuffer) SegmentsFrom(offset uint64) ([][]byte, uint64, bool) {
	start := r.end - uint64(r.size)
	if offset < start || offset > r.end {
		segments, _ := r.Segments()
		return segments, r.end, true
	}
	skip := int(offset - start)
	segments := make([][]byte, 0, len(r.segments))
	for _, segment := range r.segments {
		if skip >= len(segment) {
			skip -= len(segment)
			continue
		}
		segments = append(segments, segment[skip:])
		skip = 0
	}
	return segments, r.end, false
}
func (r *ringBuffer) TailLines(maxLines, maxBytes int) []byte {
	if maxLines < 1 || maxBytes < 1 || r.size == 0 {
		return nil
	}
	remaining := maxLines
	scanned := 0
	startSegment, startOffset := 0, 0
	found := false
	skipTrailingNewline := len(r.segments) > 0 && len(r.segments[len(r.segments)-1]) > 0 && r.segments[len(r.segments)-1][len(r.segments[len(r.segments)-1])-1] == '\n'
	for segmentIndex := len(r.segments) - 1; segmentIndex >= 0; segmentIndex-- {
		segment := r.segments[segmentIndex]
		for index := len(segment) - 1; index >= 0; index-- {
			scanned++
			if segment[index] != '\n' {
				if scanned >= maxBytes {
					startSegment, startOffset, found = segmentIndex, index, true
					break
				}
				continue
			}
			if skipTrailingNewline {
				skipTrailingNewline = false
				continue
			}
			remaining--
			if remaining == 0 {
				startSegment, startOffset, found = segmentIndex, index+1, true
				break
			}
			if scanned >= maxBytes {
				startSegment, startOffset, found = segmentIndex, index, true
				break
			}
		}
		if found {
			break
		}
	}
	segments := r.segments
	if found {
		segments = append([][]byte{r.segments[startSegment][startOffset:]}, r.segments[startSegment+1:]...)
	}
	size := 0
	for _, segment := range segments {
		size += len(segment)
	}
	return joinSegments(segments, size)
}

func joinSegments(segments [][]byte, size int) []byte {
	if size == 0 {
		return nil
	}
	out := make([]byte, 0, size)
	for _, segment := range segments {
		out = append(out, segment...)
	}
	return out
}

// windowsHost reports whether this session was opened against Windows.
func (s *Session) windowsHost() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.platform == "windows"
}

// startWindowsShell opens the configured Windows shell. Win32-OpenSSH gives
// the session a ConPTY, so PowerShell and cmd stay interactive and
// window-change resizes keep working. An empty DefaultShell keeps sshd's own
// default shell.
func (s *Session) startWindowsShell(sshSess *ssh.Session, host store.Host) error {
	command, directory := windowsShellCommand(host.DefaultShell, host.InitialDir)
	s.mu.Lock()
	s.startDir = directory
	s.mu.Unlock()
	if command == "" {
		return sshSess.Shell()
	}
	return sshSess.Start(command)
}

// windowsShellCommand builds the line handed to Win32-OpenSSH, which runs it
// through cmd.exe /c. The start directory is applied inside the child shell
// that stays attached to the terminal.
func windowsShellCommand(shell, initialDir string) (string, string) {
	directory := strings.TrimSpace(initialDir)
	switch strings.ToLower(strings.TrimSpace(shell)) {
	case "cmd":
		prompt := "prompt $E]7;file:///$P$E\\$_$P$G"
		if directory == "" {
			return "cmd.exe /K \x22chcp 65001>nul & " + prompt + "\x22", ""
		}
		return "cmd.exe /K \x22chcp 65001>nul & " + prompt + " & cd /d " + cmdDirectoryArgument(directory) + "\x22", directory
	case "pwsh":
		return "pwsh.exe -NoLogo -NoExit -Command " + powershellStartup(directory), directory
	case "powershell":
		return "powershell.exe -NoLogo -NoExit -Command " + powershellStartup(directory), directory
	}
	if directory == "" {
		return "", ""
	}
	// Following the server default shell leaves no way to inject a startup
	// directory, so fall back to cmd.exe, which every Windows install ships.
	return "cmd.exe /K \x22chcp 65001>nul & prompt $E]7;file:///$P$E\\$_$P$G & cd /d " + cmdDirectoryArgument(directory) + "\x22", directory
}

func powershellStartup(directory string) string {
	script := "[Console]::OutputEncoding=[System.Text.Encoding]::UTF8; $OutputEncoding=[System.Text.Encoding]::UTF8; function global:prompt { $p=(Get-Location).Path; $u=[Uri]::new($p).AbsoluteUri; [Console]::Write(([string][char]27+']7;'+$u+[char]7)); 'PS '+$p+'> ' }"
	if directory != "" {
		script += "; Set-Location -LiteralPath '" + strings.ReplaceAll(directory, "'", "''") + "'"
	}
	return "\x22" + script + "\x22"
}

func cmdDirectoryArgument(directory string) string {
	if strings.ContainsAny(directory, " &|<>^\x22") {
		return "\x22" + strings.ReplaceAll(directory, "\x22", "") + "\x22"
	}
	return directory
}

// windowsShellDirectory reports the directory new tabs should open with. A
// Windows session cannot be probed through /proc, so the configured start
// directory wins and the user profile is the fallback.
func (s *Session) windowsShellDirectory(client *ssh.Client) (string, error) {
	s.mu.RLock()
	directory := s.startDir
	s.mu.RUnlock()
	if directory != "" {
		return windowsPath(directory), nil
	}
	out, err := run(client, "powershell.exe -NoProfile -Command \x22[Console]::Out.Write($env:USERPROFILE)\x22")
	if err != nil {
		return "", fmt.Errorf("windows session did not report a directory: %w", err)
	}
	value := strings.TrimSpace(string(out))
	if value == "" {
		return "", errors.New("windows session did not report a directory")
	}
	value = windowsPath(value)
	s.mu.Lock()
	s.startDir = value
	s.mu.Unlock()
	return value, nil
}

func windowsPath(value string) string {
	value = strings.ReplaceAll(strings.TrimSpace(value), "\x5c", "/")
	if len(value) >= 2 && value[1] == ':' && ((value[0] >= 'A' && value[0] <= 'Z') || (value[0] >= 'a' && value[0] <= 'z')) {
		value = "/" + value
	}
	return value
}
