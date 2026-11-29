package api

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/pkg/sftp"
	"github.com/ttyob/velin-web-ssh/internal/filepreview"
)

func TestReadRemoteTextPreviewKeepsUTF8Boundary(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	server, err := sftp.NewServer(serverConn)
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve()
	defer server.Close()
	client, err := sftp.NewClientPipe(clientConn, clientConn)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	remotePath := filepath.Join(t.TempDir(), "large.txt")
	// Put a four-byte rune across the 2 MiB preview boundary.
	content := strings.Repeat("a", maxEditableTextSize-2) + "😀" + "tail"
	if err = os.WriteFile(remotePath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	preview, _, truncated, err := readRemoteTextFile(client, remotePath, true)
	if err != nil {
		t.Fatal(err)
	}
	if !truncated || len(preview) >= len(content) {
		t.Fatalf("preview was not marked as truncated: bytes=%d total=%d", len(preview), len(content))
	}
	if !utf8.Valid(preview) || utf8.RuneCount(preview) != maxEditableTextSize-2 {
		t.Fatalf("preview cut through a UTF-8 rune: bytes=%d", len(preview))
	}
	if _, _, _, err = readRemoteTextFile(client, remotePath, false); err == nil {
		t.Fatal("normal editor read accepted an oversized file")
	}
}

func TestReadRemoteTextMissingFileHasStableError(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	server, err := sftp.NewServer(serverConn)
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve()
	defer server.Close()
	client, err := sftp.NewClientPipe(clientConn, clientConn)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	missing := filepath.Join(t.TempDir(), "deleted.txt")
	_, _, _, err = readRemoteTextFile(client, missing, false)
	if !errors.Is(err, errRemoteFileNotFound) {
		t.Fatalf("missing file error = %v", err)
	}
}

func TestInspectorRecognizesGitLFS(t *testing.T) {
	pointer := []byte("version https://git-lfs.github.com/spec/v1\noid sha256:" + strings.Repeat("a", 64) + "\nsize 42\n")
	info := filepreview.Inspect("asset.bin", int64(len(pointer)), pointer)
	if info.Kind != "lfs" || !info.Exists {
		t.Fatalf("LFS pointer metadata: %+v", info)
	}
}
