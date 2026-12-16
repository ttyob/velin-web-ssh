package config

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadReadsDotEnvAndPreservesEnvironment(t *testing.T) {
	workDir := t.TempDir()
	changeWorkingDirectory(t, workDir)
	preserveAndUnsetEnv(t, "JEEX_DATA_DIR")
	preserveAndUnsetEnv(t, "JEEX_ADMIN_USER")
	preserveAndUnsetEnv(t, "JEEX_ADDR")
	t.Setenv("JEEX_ADMIN_USER", "environment-admin")

	content := "JEEX_DATA_DIR=state\nJEEX_ADMIN_USER=file-admin\n"
	if err := os.WriteFile(filepath.Join(workDir, ".env"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DataDir != "state" {
		t.Fatalf("data directory=%q", cfg.DataDir)
	}
	if cfg.AdminUser != "environment-admin" {
		t.Fatalf("admin user=%q", cfg.AdminUser)
	}
	if cfg.Addr != "0.0.0.0:8377" {
		t.Fatalf("listen address=%q", cfg.Addr)
	}
}

func TestLoadRejectsInvalidDotEnv(t *testing.T) {
	workDir := t.TempDir()
	changeWorkingDirectory(t, workDir)
	if err := os.WriteFile(filepath.Join(workDir, ".env"), []byte("invalid line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "load .env") {
		t.Fatalf("error=%v", err)
	}
}

func TestLoadRDPResizeMethod(t *testing.T) {
	workDir := t.TempDir()
	changeWorkingDirectory(t, workDir)
	t.Setenv("JEEX_DATA_DIR", filepath.Join(workDir, "data"))
	t.Setenv("JEEX_RDP_RESIZE_METHOD", "reconnect")
	t.Setenv("JEEX_RDP_DISABLE_GFX", "true")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RDPResizeMethod != "reconnect" {
		t.Fatalf("RDP resize method=%q", cfg.RDPResizeMethod)
	}
	if !cfg.RDPDisableGFX {
		t.Fatal("RDP GFX disable flag was ignored")
	}

	t.Setenv("JEEX_RDP_RESIZE_METHOD", "invalid")
	if _, err = Load(); err == nil || !strings.Contains(err.Error(), "JEEX_RDP_RESIZE_METHOD") {
		t.Fatalf("invalid resize method error=%v", err)
	}
}

func TestLoadMigratesLegacyEnvironmentAndDatabaseName(t *testing.T) {
	workDir := t.TempDir()
	changeWorkingDirectory(t, workDir)
	for _, key := range []string{
		"JEEX_DATA_DIR", "JEEX_ADMIN_USER", "JEEX_ADDR", "JEEX_COOKIE_SECURE",
		"VELIN_DATA_DIR", "VELIN_ADMIN_USER", "VELIN_ADDR", "VELIN_COOKIE_SECURE",
	} {
		preserveAndUnsetEnv(t, key)
	}
	legacyDir := filepath.Join(workDir, "legacy-data")
	if err := os.MkdirAll(legacyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "velin.db"), []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VELIN_DATA_DIR", legacyDir)
	t.Setenv("VELIN_ADMIN_USER", "legacy-admin")
	t.Setenv("VELIN_ADDR", "127.0.0.1:9000")
	t.Setenv("VELIN_COOKIE_SECURE", "false")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DataDir != legacyDir || cfg.AdminUser != "legacy-admin" || cfg.Addr != "127.0.0.1:9000" || cfg.CookieSecure {
		t.Fatalf("legacy config was not loaded: %+v", cfg)
	}
	if cfg.DatabasePath != filepath.Join(legacyDir, "velin.db") {
		t.Fatalf("legacy database path=%q", cfg.DatabasePath)
	}
}

func TestLoadPrefersJeexEnvironmentOverLegacy(t *testing.T) {
	workDir := t.TempDir()
	changeWorkingDirectory(t, workDir)
	preserveAndUnsetEnv(t, "JEEX_ADMIN_USER")
	t.Setenv("JEEX_ADMIN_USER", "new-admin")
	t.Setenv("VELIN_ADMIN_USER", "legacy-admin")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AdminUser != "new-admin" {
		t.Fatalf("admin user=%q", cfg.AdminUser)
	}
}

func TestParseOriginsRejectsWildcardsAndPaths(t *testing.T) {
	origins, err := parseOrigins("https://nas.example.com, http://127.0.0.1:8080, *")
	if err != nil || len(origins) != 3 || origins[2] != "*" {
		t.Fatalf("origins=%v err=%v", origins, err)
	}
	for _, invalid := range []string{"https://nas.example.com/*", "https://nas.example.com/path", "javascript:alert(1)"} {
		if _, err = parseOrigins(invalid); err == nil {
			t.Fatalf("invalid origin %q was accepted", invalid)
		}
	}
}

func TestParseCIDRs(t *testing.T) {
	networks, err := parseCIDRs("127.0.0.1, 10.0.0.0/8")
	if err != nil || len(networks) != 2 || !networks[0].Contains(net.ParseIP("127.0.0.1")) || !networks[1].Contains(net.ParseIP("10.1.2.3")) {
		t.Fatalf("networks=%v err=%v", networks, err)
	}
	if _, err = parseCIDRs("not-a-network"); err == nil {
		t.Fatal("invalid proxy network was accepted")
	}
}

func changeWorkingDirectory(t *testing.T, path string) {
	t.Helper()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
}

func preserveAndUnsetEnv(t *testing.T, key string) {
	t.Helper()
	value, exists := os.LookupEnv(key)
	t.Cleanup(func() {
		if exists {
			_ = os.Setenv(key, value)
		} else {
			_ = os.Unsetenv(key)
		}
	})
	_ = os.Unsetenv(key)
}
