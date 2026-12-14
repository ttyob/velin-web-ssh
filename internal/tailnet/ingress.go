package tailnet

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

func IngressAddress(configured string, fallbackPort int) string {
	if _, port, err := net.SplitHostPort(configured); err == nil {
		if value, parseErr := strconv.Atoi(port); parseErr == nil && value > 0 && value <= 65535 {
			return ":" + port
		}
	}
	if fallbackPort <= 0 || fallbackPort > 65535 {
		fallbackPort = 8377
	}
	return ":" + strconv.Itoa(fallbackPort)
}

func Port(address string) int {
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		return 0
	}
	value, _ := strconv.Atoi(port)
	return value
}

// Ingress exposes the normal Jeex HTTP handler on the embedded Tailnet node.
// It intentionally has no public-network listener and never enables Funnel.
type Ingress struct {
	manager *Manager
	handler http.Handler
	address string

	mu      sync.Mutex
	server  *http.Server
	lastErr error
}

type contextKey string

const plainHTTPKey contextKey = "tailnet-plain-http"

func WithPlainHTTP(ctx context.Context) context.Context {
	return context.WithValue(ctx, plainHTTPKey, true)
}

func IsPlainHTTP(ctx context.Context) bool {
	value, _ := ctx.Value(plainHTTPKey).(bool)
	return value
}

func NewIngress(manager *Manager, handler http.Handler, address string) *Ingress {
	return &Ingress{manager: manager, handler: handler, address: address}
}

func (i *Ingress) Start() {
	i.manager.SetOnChange(i.Reconcile)
	i.Reconcile()
}

// Reconcile closes the listener attached to the previous tsnet.Server and
// opens one on the current server. tsnet.Apply closes its network stack on
// settings changes, so listeners cannot be preserved across that boundary.
func (i *Ingress) Reconcile() {
	i.mu.Lock()
	defer i.mu.Unlock()
	old := i.server
	i.server = nil
	i.lastErr = nil
	if old != nil {
		_ = old.Close()
	}
	if i.manager == nil || i.handler == nil || !i.manager.Enabled() {
		return
	}
	listener, err := i.manager.Listen("tcp", i.address)
	if err != nil {
		i.lastErr = fmt.Errorf("open Tailnet listener %s: %w", i.address, err)
		slog.Warn("Tailnet ingress unavailable", "addr", i.address, "error", err)
		return
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i.handler.ServeHTTP(w, r.WithContext(WithPlainHTTP(r.Context())))
	})
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
		BaseContext: func(net.Listener) context.Context {
			return context.Background()
		},
	}
	i.server = server
	slog.Info("Jeex Terminal Tailnet ingress listening", "addr", i.address)
	go func() {
		err := server.Serve(listener)
		if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			slog.Warn("Tailnet ingress stopped", "addr", i.address, "error", err)
		}
	}()
}

func (i *Ingress) Address() string {
	if i == nil {
		return ""
	}
	return i.address
}

func (i *Ingress) LastError() error {
	if i == nil {
		return nil
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.lastErr
}

func (i *Ingress) Close() error {
	if i == nil {
		return nil
	}
	i.mu.Lock()
	server := i.server
	i.server = nil
	i.mu.Unlock()
	if server == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return server.Shutdown(ctx)
}
