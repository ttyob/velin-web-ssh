package sshkey

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestGeneratePersistsOnePrivateKeyAndReturnsItsPublicKey(t *testing.T) {
	dir := t.TempDir()
	manager := New(dir)
	if publicKey, exists, err := manager.Status(); err != nil || exists || publicKey != "" {
		t.Fatalf("initial status = (%q, %v, %v), want empty key", publicKey, exists, err)
	}

	first, err := manager.Generate()
	if err != nil {
		t.Fatal(err)
	}
	second, err := manager.Generate()
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("Generate replaced the existing installation key")
	}

	stored, err := os.ReadFile(filepath.Join(dir, "ssh", privateKeyName))
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.ParsePrivateKey(stored)
	if err != nil {
		t.Fatalf("stored key is not a valid OpenSSH private key: %v", err)
	}
	if got := string(ssh.MarshalAuthorizedKey(signer.PublicKey())); got != first+"\n" {
		t.Fatalf("stored public key = %q, returned %q", got, first)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, "ssh", privateKeyName))
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Fatalf("private key mode = %04o, want 0600", got)
		}
	}
}
