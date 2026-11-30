package terminal

import (
	"bytes"
	"strconv"
	"strings"
	"sync"
)

// AgentCommandProtocol describes the one-line source command issued in the
// shared shell and the user-facing replacement shown in the terminal.
type AgentCommandProtocol struct {
	Source      string
	Replacement string
	Begin       string
	End         string
	Done        string
}

func NewAgentCommandProtocol(source, replacement, begin, end, done string) AgentCommandProtocol {
	return AgentCommandProtocol{Source: source, Replacement: replacement, Begin: begin, End: end, Done: done}
}

// AgentOutputFilter is a detached protocol filter for API integration tests.
// Production sessions install the same filter before writing to the PTY.
type AgentOutputFilter struct{ redactor *terminalOutputRedactor }

func NewAgentOutputFilter(protocol AgentCommandProtocol) *AgentOutputFilter {
	redactor := newTerminalOutputRedactor(protocol)
	if redactor == nil {
		panic("invalid Agent output filter protocol")
	}
	return &AgentOutputFilter{redactor: redactor}
}

func (f *AgentOutputFilter) Filter(data []byte) []byte {
	if f == nil || f.redactor == nil {
		return bytes.Clone(data)
	}
	return f.redactor.Filter(data)
}

func (f *AgentOutputFilter) Done() bool {
	return f == nil || f.redactor == nil || f.redactor.Done()
}

// InstallAgentOutputRedactor orders the filter before the PTY read loop can
// publish command output. broadcastMu supplies that ordering atomically.
func (s *Session) InstallAgentOutputRedactor(protocol AgentCommandProtocol) bool {
	s.broadcastMu.Lock()
	defer s.broadcastMu.Unlock()
	redactor := newTerminalOutputRedactor(protocol)
	if redactor == nil {
		return false
	}
	s.mu.Lock()
	s.outputRedactor = redactor
	s.mu.Unlock()
	return true
}

func (s *Session) ClearAgentOutputRedactor() {
	s.broadcastMu.Lock()
	defer s.broadcastMu.Unlock()
	s.mu.Lock()
	s.outputRedactor = nil
	s.mu.Unlock()
}

type terminalOutputPhase uint8

const (
	terminalOutputSource terminalOutputPhase = iota
	terminalOutputCommand
	terminalOutputDone
)

type terminalOutputRedactor struct {
	mu      sync.Mutex
	phase   terminalOutputPhase
	source  []byte
	replace []byte
	begin   []byte
	end     []byte
	done    []byte
	endSeen bool
	pending []byte
}

func newTerminalOutputRedactor(protocol AgentCommandProtocol) *terminalOutputRedactor {
	if protocol.Source == "" || protocol.Replacement == "" ||
		len(protocol.Begin) < 16 || len(protocol.End) < 16 || len(protocol.Done) < 16 {
		return nil
	}
	return &terminalOutputRedactor{
		phase: terminalOutputSource, source: []byte(protocol.Source),
		replace: []byte(protocol.Replacement), begin: []byte(protocol.Begin), end: []byte(protocol.End), done: []byte(protocol.Done),
	}
}

func (r *terminalOutputRedactor) Filter(data []byte) []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.phase == terminalOutputDone || len(data) == 0 {
		return bytes.Clone(data)
	}
	r.pending = append(r.pending, data...)
	return r.filterLocked()
}

func (r *terminalOutputRedactor) Done() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.phase == terminalOutputDone
}

func (r *terminalOutputRedactor) filterLocked() []byte {
	var output []byte
	for {
		switch r.phase {
		case terminalOutputSource:
			if at := bytes.Index(r.pending, r.source); at >= 0 {
				output = append(output, r.replace...)
				output = append(output, '\r', '\n')
				r.pending = r.pending[at+len(r.source):]
				r.phase = terminalOutputCommand
				continue
			}
			keep := len(r.source) - 1
			if len(r.pending) > keep {
				r.pending = append(r.pending[:0], r.pending[len(r.pending)-keep:]...)
			}
			return output
		case terminalOutputCommand:
			filtered, done, consumed := r.filterCommandOutput()
			output = append(output, filtered...)
			if !done {
				r.pending = r.pending[consumed:]
				return output
			}
			r.pending = r.pending[consumed:]
			r.phase = terminalOutputDone
		case terminalOutputDone:
			output = append(output, r.pending...)
			r.pending = nil
			return output
		}
	}
}

func (r *terminalOutputRedactor) filterCommandOutput() (output []byte, done bool, consumed int) {
	data := r.pending
	if r.begin != nil {
		at := bytes.Index(data, r.begin)
		if at < 0 {
			keep := len(r.begin) - 1
			if len(data) > keep {
				r.pending = append(r.pending[:0], data[len(data)-keep:]...)
			}
			return output, false, 0
		}
		data = data[at+len(r.begin):]
		for len(data) > 0 && (data[0] == '\r' || data[0] == '\n') {
			data = data[1:]
		}
		r.begin = nil
		r.pending = data
	}
	for consumed < len(data) {
		lineEnd := bytes.IndexByte(data[consumed:], '\n')
		if lineEnd < 0 {
			// Hold the final unterminated tail until its newline arrives, so a
			// marker split across arbitrary PTY reads cannot reach the terminal.
			return output, false, consumed
		}
		lineEnd += consumed + 1
		line := bytes.TrimSuffix(data[consumed:lineEnd], []byte{'\n'})
		line = bytes.TrimSuffix(line, []byte{'\r'})
		if _, ok := parseTerminalAgentEndMarker(line, r.end); ok {
			r.endSeen = true
			consumed = lineEnd
			continue
		}
		if bytes.Equal(line, r.done) {
			if r.endSeen {
				return output, true, lineEnd
			}
			// Ignore duplicate DONE lines from a partially redrawn terminal,
			// but never release bytes before the status marker was observed.
			consumed = lineEnd
			continue
		}
		if !r.endSeen {
			output = append(output, data[consumed:lineEnd]...)
		}
		consumed = lineEnd
	}
	return output, false, consumed
}

func parseTerminalAgentEndMarker(line, end []byte) (int, bool) {
	prefix := append(bytes.Clone(end), ':')
	if !bytes.HasPrefix(line, prefix) {
		return 0, false
	}
	code, err := strconv.Atoi(strings.TrimSpace(string(line[len(prefix):])))
	return code, err == nil
}
