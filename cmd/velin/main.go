//go:build !windows

package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/ttyob/velin-web-ssh/internal/adminreset"
	"github.com/ttyob/velin-web-ssh/internal/agent"
	"github.com/ttyob/velin-web-ssh/internal/api"
	"github.com/ttyob/velin-web-ssh/internal/config"
	"github.com/ttyob/velin-web-ssh/internal/forward"
	"github.com/ttyob/velin-web-ssh/internal/security"
	"github.com/ttyob/velin-web-ssh/internal/store"
	"github.com/ttyob/velin-web-ssh/internal/tailnet"
	"github.com/ttyob/velin-web-ssh/internal/terminal"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	s, err := store.Open(cfg.DatabasePath)
	if err != nil {
		log.Fatal(err)
	}
	defer s.Close()
	if argumentPresent("--reset-admin-password") {
		result, err := adminreset.Reset(s, cfg.AdminUser, cfg.AdminPassword)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("管理员密码已重置，旧登录会话已撤销。\nusername=%s\npassword=%s\n", result.Username, result.Password)
		return
	}
	vault, err := security.LoadVault(cfg.MasterKeyPath)
	if err != nil {
		log.Fatal(err)
	}
	count, err := s.UserCount()
	if err != nil {
		log.Fatal(err)
	}
	if count == 0 {
		password := cfg.AdminPassword
		if password == "" {
			password, err = security.RandomToken(12)
			if err != nil {
				log.Fatal(err)
			}
		}
		hash, err := security.HashPassword(password)
		if err != nil {
			log.Fatal(err)
		}
		if err = s.CreateUser(uuid.NewString(), cfg.AdminUser, hash, "admin"); err != nil {
			log.Fatal(err)
		}
		user, _, lookupErr := s.UserByUsername(cfg.AdminUser)
		if lookupErr != nil {
			log.Fatal(lookupErr)
		}
		if err = s.SetForcePasswordChange(user.ID, true); err != nil {
			log.Fatal(err)
		}
		if cfg.AdminPassword == "" {
			credentialPath := filepath.Join(cfg.DataDir, "initial-admin-credentials.txt")
			content := fmt.Sprintf("username=%s\npassword=%s\n", cfg.AdminUser, password)
			if err = os.WriteFile(credentialPath, []byte(content), 0o600); err != nil {
				log.Fatal(err)
			}
			slog.Warn("initial administrator created; change the generated password after login", "username", cfg.AdminUser, "credentials_file", credentialPath)
		} else {
			slog.Warn("initial administrator created; change the configured password after login", "username", cfg.AdminUser)
		}
	}
	tailscaleSettings, err := tailnet.LoadSettings(s, vault)
	if err != nil {
		log.Fatal(err)
	}
	tailscaleManager, err := tailnet.New(cfg)
	if err != nil {
		log.Fatal(err)
	}
	if err = tailscaleManager.Apply(tailscaleSettings); err != nil {
		log.Fatal(err)
	}
	tailscaleAddress := tailnet.IngressAddress(cfg.Addr, 8377)
	tailscaleManager.SetIngressPort(tailnet.Port(tailscaleAddress))
	defer tailscaleManager.Close()
	manager := terminal.NewManager(s, vault, cfg.DeploymentID, tailscaleManager)
	defer manager.CloseAll()
	forwardManager := forward.NewManager(s, manager)
	agentManager := agent.NewManager(manager, agent.AIConfig{BaseURL: cfg.AIBaseURL, APIKey: cfg.AIAPIKey, Model: cfg.AIModel})
	defer agentManager.Close()
	apiService := api.NewWithTailnet(cfg, s, vault, manager, forwardManager, agentManager, tailscaleManager)
	defer apiService.Close()
	handler := apiService.Router()
	apiService.SetTailscaleListenerAddress(tailscaleAddress)
	tailscaleIngress := tailnet.NewIngress(tailscaleManager, handler, tailscaleAddress)
	tailscaleIngress.Start()
	defer tailscaleIngress.Close()
	server := &http.Server{Addr: cfg.Addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	listener, err := net.Listen("tcp4", cfg.Addr)
	if err != nil {
		log.Fatal(err)
	}
	slog.Info("Jeex Terminal listening", "addr", cfg.Addr, "pid", os.Getpid())
	apiService.StartIntegrations()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-stop
		slog.Info("Jeex Terminal shutting down")
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}()
	if err = server.Serve(listener); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func argumentPresent(name string) bool {
	for _, argument := range os.Args[1:] {
		if argument == name {
			return true
		}
	}
	return false
}
