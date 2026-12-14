package tailnet

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ttyob/velin-web-ssh/internal/config"
	"github.com/ttyob/velin-web-ssh/internal/security"
	"github.com/ttyob/velin-web-ssh/internal/store"
	"tailscale.com/tsnet"
)

const settingKey = "tailscale_config"

const maxInitialDialBudget = 6 * time.Second

type Settings struct {
	Enabled    bool
	Hostname   string
	ControlURL string
	AuthKey    string `json:"-"`
}

type Update struct {
	Enabled      bool   `json:"enabled"`
	Hostname     string `json:"hostname"`
	ControlURL   string `json:"controlURL"`
	AuthKey      string `json:"authKey"`
	ClearAuthKey bool   `json:"clearAuthKey"`
}

type storedSettings struct {
	Enabled          bool   `json:"enabled"`
	Hostname         string `json:"hostname"`
	ControlURL       string `json:"controlURL"`
	AuthKeyEncrypted string `json:"authKeyEncrypted"`
}

type Manager struct {
	mu          sync.RWMutex
	dir         string
	server      *tsnet.Server
	enabled     bool
	lastError   string
	ingressPort int
	onChange    func()
	directDial  dialFunc
	tailDial    dialFunc
}

type dialFunc func(context.Context, string, string) (net.Conn, error)

type Status struct {
	Enabled        bool     `json:"enabled"`
	State          string   `json:"state"`
	TUN            bool     `json:"tun"`
	IPs            []string `json:"ips,omitempty"`
	URLs           []string `json:"urls,omitempty"`
	MagicDNSSuffix string   `json:"magicDnsSuffix,omitempty"`
	Version        string   `json:"version,omitempty"`
	AuthURL        string   `json:"authUrl,omitempty"`
	Health         []string `json:"health,omitempty"`
	Error          string   `json:"error,omitempty"`
}

func New(cfg config.Config) (*Manager, error) {
	return &Manager{
		dir: filepath.Join(cfg.DataDir, "tailscale"),
		directDial: func(ctx context.Context, network, address string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, address)
		},
	}, nil
}

func LoadSettings(s *store.Store, vault *security.Vault) (Settings, error) {
	var stored storedSettings
	if err := s.SystemSetting(settingKey, &stored); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Settings{Hostname: "velin"}, nil
		}
		return Settings{}, err
	}
	settings := Settings{Enabled: stored.Enabled, Hostname: stored.Hostname, ControlURL: stored.ControlURL}
	if settings.Hostname == "" {
		settings.Hostname = "velin"
	}
	if stored.AuthKeyEncrypted != "" {
		var err error
		settings.AuthKey, err = vault.Decrypt(stored.AuthKeyEncrypted)
		if err != nil {
			return Settings{}, fmt.Errorf("decrypt Tailscale Auth Key: %w", err)
		}
	}
	return settings, nil
}

func SaveSettings(s *store.Store, vault *security.Vault, settings Settings) error {
	stored := storedSettings{Enabled: settings.Enabled, Hostname: settings.Hostname, ControlURL: settings.ControlURL}
	if strings.TrimSpace(settings.AuthKey) != "" {
		encrypted, err := vault.Encrypt(strings.TrimSpace(settings.AuthKey))
		if err != nil {
			return fmt.Errorf("encrypt Tailscale Auth Key: %w", err)
		}
		stored.AuthKeyEncrypted = encrypted
	}
	return s.SaveSystemSetting(settingKey, stored)
}

func (m *Manager) Apply(settings Settings) error {
	m.mu.Lock()
	defer func() {
		m.mu.Unlock()
		m.notifyChange()
	}()
	if m.server != nil {
		_ = m.server.Close()
		m.server = nil
	}
	m.tailDial = nil
	m.enabled = false
	m.lastError = ""
	if !settings.Enabled {
		return nil
	}
	hostname := strings.TrimSpace(settings.Hostname)
	if hostname == "" {
		hostname = "velin"
	}
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		err = fmt.Errorf("创建 Tailscale 状态目录失败（%s）: %w", m.dir, err)
		m.lastError = err.Error()
		return err
	}
	if err := os.Chmod(m.dir, 0o700); err != nil {
		err = fmt.Errorf("设置 Tailscale 状态目录权限失败（%s）: %w", m.dir, err)
		m.lastError = err.Error()
		return err
	}
	server := &tsnet.Server{
		Dir:        m.dir,
		Hostname:   hostname,
		AuthKey:    strings.TrimSpace(settings.AuthKey),
		ControlURL: strings.TrimSpace(settings.ControlURL),
		UserLogf: func(format string, args ...any) {
			slog.Info(fmt.Sprintf(format, args...))
		},
		Logf: func(format string, args ...any) {
			slog.Debug(fmt.Sprintf(format, args...))
		},
	}
	if err := server.Start(); err != nil {
		_ = server.Close()
		err = fmt.Errorf("启动内嵌 Tailscale 失败（状态目录：%s）: %w", m.dir, err)
		m.lastError = err.Error()
		return err
	}
	m.server = server
	m.tailDial = func(ctx context.Context, network, address string) (net.Conn, error) {
		return server.Dial(ctx, network, address)
	}
	m.enabled = true
	return nil
}

func (m *Manager) SetIngressPort(port int) {
	m.mu.Lock()
	if port > 0 && port <= 65535 {
		m.ingressPort = port
	}
	m.mu.Unlock()
}

func (m *Manager) SetOnChange(change func()) {
	m.mu.Lock()
	m.onChange = change
	m.mu.Unlock()
}

func (m *Manager) notifyChange() {
	m.mu.RLock()
	change := m.onChange
	m.mu.RUnlock()
	if change != nil {
		change()
	}
}

func (m *Manager) Listen(network, address string) (net.Listener, error) {
	m.mu.RLock()
	server := m.server
	enabled := m.enabled
	m.mu.RUnlock()
	if !enabled || server == nil {
		return nil, errors.New("Tailscale is not running")
	}
	return server.Listen(network, address)
}

func (m *Manager) Enabled() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.enabled && m.tailDial != nil
}

func (m *Manager) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	m.mu.RLock()
	direct := m.directDial
	tailscaleDial := m.tailDial
	enabled := m.enabled && tailscaleDial != nil
	m.mu.RUnlock()
	if !enabled {
		return direct(ctx, network, address)
	}
	first, fallback := direct, tailscaleDial
	if !isLocalAddress(address) {
		first, fallback = tailscaleDial, direct
	}
	conn, err := dialWithFallback(ctx, network, address, first, fallback)
	if err != nil {
		return nil, fmt.Errorf("连接 %s 失败（Tailscale 与直连均不可用）: %w", address, err)
	}
	return conn, nil
}

func (m *Manager) Status(ctx context.Context) (Status, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.lastError != "" {
		return Status{State: "error", Error: m.lastError}, errors.New(m.lastError)
	}
	if !m.enabled || m.server == nil {
		return Status{State: "disabled"}, nil
	}
	lc, err := m.server.LocalClient()
	if err != nil {
		return Status{Enabled: true, State: "error"}, err
	}
	value, err := lc.Status(ctx)
	if err != nil {
		return Status{Enabled: true, State: "error"}, err
	}
	out := Status{Enabled: true, State: value.BackendState, TUN: value.TUN, Version: value.Version, AuthURL: value.AuthURL}
	for _, ip := range value.TailscaleIPs {
		address := ip.String()
		out.IPs = append(out.IPs, address)
		if m.ingressPort > 0 {
			out.URLs = append(out.URLs, "http://"+net.JoinHostPort(address, fmt.Sprint(m.ingressPort)))
		}
	}
	if value.CurrentTailnet != nil {
		out.MagicDNSSuffix = value.CurrentTailnet.MagicDNSSuffix
	}
	out.Health = append([]string(nil), value.Health...)
	return out, nil
}

func (m *Manager) Close() error {
	m.mu.Lock()
	if m.server == nil {
		m.mu.Unlock()
		m.notifyChange()
		return nil
	}
	err := m.server.Close()
	m.server = nil
	m.tailDial = nil
	m.enabled = false
	m.lastError = ""
	m.mu.Unlock()
	m.notifyChange()
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

func isLocalAddress(address string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = address
	}
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if zone := strings.LastIndexByte(host, '%'); zone >= 0 {
		host = host[:zone]
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
}

func dialWithFallback(ctx context.Context, network, address string, first, fallback dialFunc) (net.Conn, error) {
	firstCtx, cancel := context.WithTimeout(ctx, initialDialBudget(ctx))
	conn, firstErr := first(firstCtx, network, address)
	cancel()
	if firstErr == nil {
		return conn, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	conn, fallbackErr := runFinalDial(ctx, fallback, network, address)
	if fallbackErr == nil {
		return conn, nil
	}
	return nil, errors.Join(firstErr, fallbackErr)
}

func initialDialBudget(ctx context.Context) time.Duration {
	deadline, ok := ctx.Deadline()
	if !ok {
		return maxInitialDialBudget
	}
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return time.Nanosecond
	}
	budget := remaining / 2
	if budget > maxInitialDialBudget {
		budget = maxInitialDialBudget
	}
	return budget
}

func runFinalDial(ctx context.Context, dial dialFunc, network, address string) (net.Conn, error) {
	if _, ok := ctx.Deadline(); ok {
		return dial(ctx, network, address)
	}
	phaseCtx, cancel := context.WithTimeout(ctx, maxInitialDialBudget)
	defer cancel()
	return dial(phaseCtx, network, address)
}
