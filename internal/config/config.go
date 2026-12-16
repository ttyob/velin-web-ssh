package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	Addr              string
	DataDir           string
	DatabasePath      string
	MasterKeyPath     string
	WebDist           string
	WebFS             fs.FS // Optional embedded frontend; nil serves WebDist from disk.
	CookieSecure      bool
	EmbedOrigins      []string
	TrustedProxyCIDRs []*net.IPNet
	HostPortAddr      string
	SessionTTL        time.Duration
	DeploymentID      string
	AdminUser         string
	AdminPassword     string
	AIBaseURL         string
	AIAPIKey          string
	AIModel           string
	GuacdAddr         string
	DesktopProxyAddr  string
	RDPDriveDir       string
	RDPResizeMethod   string
	RDPDisableGFX     bool
	SelfUpdate        bool
}

func Load() (Config, error) {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, fmt.Errorf("load .env: %w", err)
	}
	dataDir := envCompat("JEEX_DATA_DIR", "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return Config{}, fmt.Errorf("create data directory: %w", err)
	}
	deploymentID, err := persistedID(filepath.Join(dataDir, "deployment_id"))
	if err != nil {
		return Config{}, err
	}
	hostPortAddr := envCompat("JEEX_HOST_PORT_ADDR", "127.0.0.1")
	if parsed := net.ParseIP(hostPortAddr); parsed == nil || parsed.To4() == nil {
		return Config{}, fmt.Errorf("JEEX_HOST_PORT_ADDR must be an IPv4 address")
	}
	desktopProxyAddr := envCompat("JEEX_DESKTOP_PROXY_ADDR", "127.0.0.1")
	if parsed := net.ParseIP(desktopProxyAddr); parsed == nil || parsed.To4() == nil || parsed.IsUnspecified() {
		return Config{}, fmt.Errorf("JEEX_DESKTOP_PROXY_ADDR must be a specific IPv4 address")
	}
	rdpResizeMethod := strings.ToLower(envCompat("JEEX_RDP_RESIZE_METHOD", "display-update"))
	if rdpResizeMethod != "display-update" && rdpResizeMethod != "reconnect" && rdpResizeMethod != "none" {
		return Config{}, fmt.Errorf("JEEX_RDP_RESIZE_METHOD must be display-update, reconnect, or none")
	}
	embedOrigins, err := parseOrigins(envCompat("JEEX_EMBED_ORIGINS", ""))
	if err != nil {
		return Config{}, err
	}
	trustedProxyCIDRs, err := parseCIDRs(envCompat("JEEX_TRUSTED_PROXY_CIDRS", ""))
	if err != nil {
		return Config{}, err
	}
	databasePath := filepath.Join(dataDir, "jeex.db")
	legacyDatabasePath := filepath.Join(dataDir, "velin.db")
	if _, err := os.Stat(databasePath); errors.Is(err, os.ErrNotExist) {
		if _, legacyErr := os.Stat(legacyDatabasePath); legacyErr == nil {
			databasePath = legacyDatabasePath
		}
	}
	return Config{
		Addr:              envCompat("JEEX_ADDR", "0.0.0.0:8377"),
		DataDir:           dataDir,
		DatabasePath:      databasePath,
		MasterKeyPath:     filepath.Join(dataDir, "master.key"),
		WebDist:           envCompat("JEEX_WEB_DIST", "web/dist"),
		CookieSecure:      strings.EqualFold(envCompat("JEEX_COOKIE_SECURE", "true"), "true"),
		EmbedOrigins:      embedOrigins,
		TrustedProxyCIDRs: trustedProxyCIDRs,
		HostPortAddr:      hostPortAddr,
		SessionTTL:        7 * 24 * time.Hour,
		DeploymentID:      deploymentID,
		AdminUser:         envCompat("JEEX_ADMIN_USER", "admin"),
		AdminPassword:     envCompat("JEEX_ADMIN_PASSWORD", ""),
		AIBaseURL:         strings.TrimRight(envCompat("JEEX_AI_BASE_URL", ""), "/"),
		AIAPIKey:          envCompat("JEEX_AI_API_KEY", ""),
		AIModel:           envCompat("JEEX_AI_MODEL", ""),
		GuacdAddr:         envCompat("JEEX_GUACD_ADDR", "127.0.0.1:4822"),
		DesktopProxyAddr:  desktopProxyAddr,
		RDPDriveDir:       envCompat("JEEX_RDP_DRIVE_DIR", "/tmp/jeex-rdp-drives"),
		RDPResizeMethod:   rdpResizeMethod,
		RDPDisableGFX:     strings.EqualFold(envCompat("JEEX_RDP_DISABLE_GFX", "false"), "true"),
		SelfUpdate:        strings.EqualFold(envCompat("JEEX_SELF_UPDATE", "false"), "true"),
	}, nil
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

// envCompat prefers the current Jeex Terminal variable and falls back to the
// pre-rename name so existing installations can upgrade without rewriting
// their service configuration first.
func envCompat(key, fallback string) string {
	if value := env(key, ""); value != "" {
		return value
	}
	if legacy := strings.Replace(key, "JEEX_", "VELIN_", 1); legacy != key {
		if value := env(legacy, ""); value != "" {
			return value
		}
	}
	return fallback
}

func parseOrigins(raw string) ([]string, error) {
	var origins []string
	for _, value := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
		if value == "*" {
			origins = append(origins, value)
			continue
		}
		parsed, err := url.Parse(value)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
			return nil, fmt.Errorf("JEEX_EMBED_ORIGINS contains invalid origin %q", value)
		}
		origins = append(origins, parsed.Scheme+"://"+parsed.Host)
	}
	return origins, nil
}

func parseCIDRs(raw string) ([]*net.IPNet, error) {
	var networks []*net.IPNet
	for _, value := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
		if ip := net.ParseIP(value); ip != nil {
			bits := 128
			if ip.To4() != nil {
				bits = 32
				ip = ip.To4()
			}
			networks = append(networks, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		_, network, err := net.ParseCIDR(value)
		if err != nil {
			return nil, fmt.Errorf("JEEX_TRUSTED_PROXY_CIDRS contains invalid network %q", value)
		}
		networks = append(networks, network)
	}
	return networks, nil
}

func persistedID(path string) (string, error) {
	if value, err := os.ReadFile(path); err == nil {
		id := strings.TrimSpace(string(value))
		if id != "" {
			return id, nil
		}
	}
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate deployment id: %w", err)
	}
	id := hex.EncodeToString(buf)
	if err := os.WriteFile(path, []byte(id+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("persist deployment id: %w", err)
	}
	return id, nil
}
