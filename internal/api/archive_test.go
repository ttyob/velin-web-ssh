package api

import (
	"strings"
	"testing"
)

func TestArchiveFormatFromName(t *testing.T) {
	cases := map[string]string{
		"backup.tar.gz":  "tar.gz",
		"backup.TGZ":     "tar.gz",
		"backup.tar":     "tar",
		"backup.tar.bz2": "tar.bz2",
		"backup.tar.xz":  "tar.xz",
		"backup.zip":     "zip",
	}
	for name, want := range cases {
		got, ok := archiveFormatFromName(name)
		if !ok || got != want {
			t.Fatalf("archiveFormatFromName(%q) = %q, %v; want %q", name, got, ok, want)
		}
	}
	if _, ok := archiveFormatFromName("plain.txt"); ok {
		t.Fatal("plain.txt must not be treated as an archive")
	}
}

func TestRelativeToRemoteDir(t *testing.T) {
	if rel, ok := relativeToRemoteDir("/home/app", "/home/app/web"); !ok || rel != "web" {
		t.Fatalf("expected web, got %q, %v", rel, ok)
	}
	if _, ok := relativeToRemoteDir("/home/app", "/home/other"); ok {
		t.Fatal("parent escapes must be rejected")
	}
	if _, ok := relativeToRemoteDir("/home/app", "/home/application"); ok {
		t.Fatal("sibling prefixes must be rejected")
	}
}

func TestArchiveEntryEscapes(t *testing.T) {
	for _, entry := range []string{"../etc/passwd", "/abs/path", "a/../../b", ".."} {
		if !archiveEntryEscapes(entry) {
			t.Fatalf("%q should be rejected", entry)
		}
	}
	for _, entry := range []string{"app/main.go", "./nested/file.txt", "a..b"} {
		if archiveEntryEscapes(entry) {
			t.Fatalf("%q should be accepted", entry)
		}
	}
}

func TestArchiveCompressCommandQuotesNames(t *testing.T) {
	command, err := archiveCompressCommand("/srv/data", "pack.tar.gz", []string{"a b", "-dash"}, "tar.gz")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, want := range []string{"cd '/srv/data'", "tar -czvf 'pack.tar.gz'", "'a b'", "'./-dash'"} {
		if !strings.Contains(command, want) {
			t.Fatalf("command %q is missing %q", command, want)
		}
	}
	if _, err := archiveCompressCommand("/srv/data", "pack.tar.gz", make([]string, 2000), "tar.gz"); err == nil {
		t.Fatal("oversized selections must be rejected")
	}
}

func TestBuildArchiveTaskNormalizesName(t *testing.T) {
	task, err := buildArchiveTask(archiveRequest{Action: "compress", Directory: "/srv/data", Paths: []string{"/srv/data/logs"}, Name: "logs.zip"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if task.Format != "zip" || task.Name != "logs.zip" || task.Output != "/srv/data/logs.zip" {
		t.Fatalf("unexpected task: %+v", task)
	}
	if _, err := buildArchiveTask(archiveRequest{Action: "extract", Directory: "/srv/data", Paths: []string{"/srv/data/a.txt"}}); err == nil {
		t.Fatal("non archive extraction must be rejected")
	}
	if _, err := buildArchiveTask(archiveRequest{Action: "compress", Directory: "/", Paths: []string{"/srv/data"}, Name: "a.tar.gz"}); err == nil {
		t.Fatal("root target must be rejected")
	}
}
