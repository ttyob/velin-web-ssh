package sshkey

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
)

const privateKeyName = "jeex_ed25519"

type Manager struct {
	path string
	mu   sync.Mutex
}

func New(dataDir string) *Manager {
	root, err := filepath.Abs(dataDir)
	if err != nil {
		root = dataDir
	}
	return &Manager{path: filepath.Join(root, "ssh", privateKeyName)}
}

func (m *Manager) Location() string {
	return m.path
}

func (m *Manager) Status() (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.publicKeyLocked()
}

func (m *Manager) Generate() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if publicKey, exists, err := m.publicKeyLocked(); err != nil {
		return "", err
	} else if exists {
		return publicKey, nil
	}
	if err := os.MkdirAll(filepath.Dir(m.path), 0o700); err != nil {
		return "", fmt.Errorf("创建 SSH 密钥目录失败: %w", err)
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", fmt.Errorf("生成 SSH 密钥失败: %w", err)
	}
	privateKey, err := ssh.MarshalPrivateKey(private, "jeex-terminal")
	if err != nil {
		return "", fmt.Errorf("编码 SSH 私钥失败: %w", err)
	}
	privateKeyBytes := pem.EncodeToMemory(privateKey)
	if len(privateKeyBytes) == 0 {
		return "", errors.New("编码 SSH 私钥失败")
	}
	file, err := os.OpenFile(m.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		publicKey, exists, statusErr := m.publicKeyLocked()
		if statusErr != nil {
			return "", statusErr
		}
		if exists {
			return publicKey, nil
		}
	}
	if err != nil {
		return "", fmt.Errorf("保存 SSH 私钥失败: %w", err)
	}
	if _, err = file.Write(privateKeyBytes); err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(m.path)
		return "", fmt.Errorf("保存 SSH 私钥失败: %w", err)
	}
	if err = os.Chmod(m.path, 0o600); err != nil {
		_ = os.Remove(m.path)
		return "", fmt.Errorf("设置 SSH 私钥权限失败: %w", err)
	}
	publicKey, err := ssh.NewPublicKey(public)
	if err != nil {
		_ = os.Remove(m.path)
		return "", fmt.Errorf("编码 SSH 公钥失败: %w", err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(publicKey))), nil
}

func (m *Manager) Signer() (ssh.Signer, error) {
	privateKey, err := os.ReadFile(m.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("Jeex Terminal 专用 SSH 密钥尚未生成，请先在设置中生成")
		}
		return nil, fmt.Errorf("读取 Jeex Terminal SSH 私钥失败: %w", err)
	}
	signer, err := ssh.ParsePrivateKey(privateKey)
	if err != nil {
		return nil, fmt.Errorf("Jeex Terminal SSH 私钥无效: %w", err)
	}
	return signer, nil
}

func (m *Manager) publicKeyLocked() (string, bool, error) {
	privateKey, err := os.ReadFile(m.path)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("读取 Jeex Terminal SSH 私钥失败: %w", err)
	}
	signer, err := ssh.ParsePrivateKey(privateKey)
	if err != nil {
		return "", false, fmt.Errorf("Jeex Terminal SSH 私钥无效: %w", err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))), true, nil
}
