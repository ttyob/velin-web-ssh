package agent

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestGitCommitContext(t *testing.T) {
	manager, sessions := gitSSHFixture(t)
	for _, unborn := range []bool{false, true} {
		t.Run(fmt.Sprintf("unborn=%t", unborn), func(t *testing.T) {
			repository := filepath.Join(t.TempDir(), "repository ' 中文")
			if err := os.Mkdir(repository, 0700); err != nil {
				t.Fatal(err)
			}
			git := func(args ...string) string {
				t.Helper()
				out, err := exec.Command("git", append([]string{"-C", repository}, args...)...).CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v %s", args, err, out)
				}
				return string(out)
			}
			write := func(name, text string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(repository, name), []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			git("init", "-b", "main")
			git("config", "user.email", "fixture@example.invalid")
			git("config", "user.name", "Fixture")
			weird := "quote ' 中文 [*]\nfile.txt"
			write(weird, "base version\n")
			write("deleted.txt", "delete this content\n")
			write("renamed.txt", "rename this content\n")
			write("recreated.txt", "original recreated content\n")
			write("large-tracked.txt", "original large file\n")
			write("giant-tracked.txt", "original giant file\n")
			git("add", ".")
			if !unborn {
				git("commit", "-m", "base")
			}
			write(weird, "INTERMEDIATE_STAGED_VERSION\n")
			git("add", "--", weird)
			write(weird, "FINAL_WORKTREE_VERSION 中文\n")
			write("large-tracked.txt", strings.Repeat("TRACKED_PATCH_PREVIEW 中文\n", 30000)+"TRACKED_TAIL_NOT_NEEDED\n")
			write("giant-tracked.txt", strings.Repeat("GIANT_FILE_BODY_NOT_NEEDED\n", 80000))
			git("rm", "-f", "--", "deleted.txt", "recreated.txt")
			write("recreated.txt", "RECREATED_FINAL_CONTENT\n")
			git("mv", "renamed.txt", "moved.txt")
			write("new file.txt", "NEW_UNTRACKED_CONTENT\n")
			write("image.bin", "\x00\x01BINARY_SECRET\n")
			write("oversize.txt", strings.Repeat("OVERSIZE_BODY", 10000))
			write("package-lock.json", "LOCKFILE_BODY_NOT_NEEDED\n")
			outside := filepath.Join(t.TempDir(), "outside-secret.txt")
			if err := os.WriteFile(outside, []byte("SYMLINK_CONTENT_MUST_NOT_BE_READ"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, filepath.Join(repository, "link")); err != nil {
				t.Fatal(err)
			}
			index, err := os.ReadFile(filepath.Join(repository, ".git/index"))
			if err != nil {
				t.Fatal(err)
			}
			before := sessions.Load()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			content, transferred, err := manager.GitCommitContext(ctx, "user", "host", repository)
			if err != nil {
				t.Fatal(err)
			}
			if sessions.Load()-before != 1 {
				t.Fatal("collection used more than one SSH channel")
			}
			if transferred > GitCommitContextMaxBytes || transferred != len(content) || !utf8.ValidString(content) {
				t.Fatalf("invalid budget/encoding: bytes=%d len=%d", transferred, len(content))
			}
			for _, want := range []string{weird, "+FINAL_WORKTREE_VERSION 中文", "+NEW_UNTRACKED_CONTENT", "RECREATED_FINAL_CONTENT", "moved.txt", "Binary files", "64 KiB preview limit", "1 MiB preview limit", "dependency lockfile", "SYMLINK target"} {
				if !strings.Contains(content, want) {
					t.Errorf("missing %q in:\n%s", want, content)
				}
			}
			if !unborn && !strings.Contains(content, "-delete this content") {
				t.Fatal("staged deletion was not included in the final diff")
			}
			if !unborn && (!strings.Contains(content, "+TRACKED_PATCH_PREVIEW") || !strings.Contains(content, "per-file 4 KiB limit")) {
				t.Fatal("large tracked diff lost its bounded preview after Git hit a closed pipe")
			}
			for _, unwanted := range []string{"INTERMEDIATE_STAGED_VERSION", "OVERSIZE_BODY", "LOCKFILE_BODY_NOT_NEEDED", "SYMLINK_CONTENT_MUST_NOT_BE_READ", "BINARY_SECRET", "TRACKED_TAIL_NOT_NEEDED", "GIANT_FILE_BODY_NOT_NEEDED"} {
				if strings.Contains(content, unwanted) {
					t.Errorf("unexpected context %q", unwanted)
				}
			}
			after, _ := os.ReadFile(filepath.Join(repository, ".git/index"))
			if !bytes.Equal(index, after) {
				t.Fatal("generation changed the real index")
			}
			worktree, _ := os.ReadFile(filepath.Join(repository, weird))
			if string(worktree) != "FINAL_WORKTREE_VERSION 中文\n" {
				t.Fatal("generation changed the worktree")
			}
			if _, _, err := manager.GitCommitContext(ctx, "other-user", "host", repository); err == nil {
				t.Fatal("another user's SSH connection was accepted")
			}
		})
	}
}

func TestGitCommitContextReportsExpectedFailures(t *testing.T) {
	manager, _ := gitSSHFixture(t)
	repository := t.TempDir()
	if output, err := exec.Command("git", "-C", repository, "init", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	_, _, err := manager.GitCommitContext(context.Background(), "user", "host", repository)
	if err == nil || err.Error() != "没有可分析的 Git 变更" {
		t.Fatalf("empty repository error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(repository, "draft.txt"), []byte("draft\n"), 0600); err != nil {
		t.Fatal(err)
	}
	content, _, err := manager.GitCommitContext(context.Background(), "user", "host", repository)
	if err != nil || !strings.Contains(content, "+draft") {
		t.Fatalf("non-empty unborn repository: content=%q error=%v", content, err)
	}
}

func TestGitCommitContextNormalizesWindowsLineEndings(t *testing.T) {
	original := gitCommitContextScript
	t.Cleanup(func() { gitCommitContextScript = original })
	manager, _ := gitSSHFixture(t)
	repository := t.TempDir()
	if output, err := exec.Command("git", "-C", repository, "init", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	if err := os.WriteFile(filepath.Join(repository, "draft.txt"), []byte("draft\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		ending string
	}{
		{name: "LF", ending: "\n"},
		{name: "CRLF", ending: "\r\n"},
		{name: "CR", ending: "\r"},
		{name: "mixed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var script strings.Builder
			for i, line := range strings.Split(strings.ReplaceAll(original, "\r\n", "\n"), "\n") {
				if i > 0 {
					if test.name == "mixed" {
						script.WriteString([]string{"\n", "\r\n", "\r"}[(i-1)%3])
					} else {
						script.WriteString(test.ending)
					}
				}
				script.WriteString(line)
			}
			gitCommitContextScript = script.String()
			if normalized := normalizeShellScript(gitCommitContextScript); strings.ContainsRune(normalized, '\r') {
				t.Fatalf("normalization left CR in script: %q", normalized)
			}
			content, _, err := manager.GitCommitContext(context.Background(), "user", "host", repository)
			if err != nil || !strings.Contains(content, "+draft") {
				t.Fatalf("%s script content=%q error=%v", test.name, content, err)
			}
		})
	}
}

func TestGitCommitContextReportsRepositoryAndConflictDetails(t *testing.T) {
	manager, _ := gitSSHFixture(t)
	repository := t.TempDir()
	if output, err := exec.Command("git", "-C", repository, "init", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", repository}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git("config", "user.email", "fixture@example.invalid")
	git("config", "user.name", "Fixture")
	if err := os.WriteFile(filepath.Join(repository, "conflict.txt"), []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-m", "base")
	git("branch", "incoming")
	if err := os.WriteFile(filepath.Join(repository, "conflict.txt"), []byte("ours\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("commit", "-am", "ours")
	git("switch", "incoming")
	if err := os.WriteFile(filepath.Join(repository, "conflict.txt"), []byte("theirs\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("commit", "-am", "theirs")
	git("switch", "main")
	if output, err := exec.Command("git", "-C", repository, "merge", "--no-edit", "incoming").CombinedOutput(); err == nil {
		t.Fatalf("expected merge conflict, output: %s", output)
	}
	_, _, err := manager.GitCommitContext(context.Background(), "user", "host", repository)
	if err == nil || err.Error() != "请先处理合并冲突，再生成提交说明" {
		t.Fatalf("conflict error = %v", err)
	}

	_, _, err = manager.GitCommitContext(context.Background(), "user", "host", filepath.Join(repository, "missing"))
	if err == nil || !strings.Contains(err.Error(), "路径不可访问") || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing repository error = %v", err)
	}
}

func TestGitCommitContextRemoteBudgets(t *testing.T) {
	manager, sessions := gitSSHFixture(t)
	repository := t.TempDir()
	if output, err := exec.Command("git", "-C", repository, "init").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	for i := 0; i < 80; i++ {
		// Each file is below the new-file preview guard, but collectively they
		// are much larger than both the SSH and per-file context budgets.
		name := filepath.Join(repository, fmt.Sprintf("file-%03d.txt", i))
		if err := os.WriteFile(name, []byte(strings.Repeat("中文修改\n", 2000)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	before := sessions.Load()
	content, transferred, err := manager.GitCommitContext(context.Background(), "user", "host", repository)
	if err != nil {
		t.Fatal(err)
	}
	if transferred > 32*1024 || len(content) > 32*1024 || !utf8.ValidString(content) {
		t.Fatalf("remote budget not enforced: %d", transferred)
	}
	t.Logf("80 files (%d bytes of new text) -> %d bytes of SSH context", 80*len(strings.Repeat("中文修改\n", 2000)), transferred)
	if sessions.Load()-before != 1 {
		t.Fatal("budgeted collection used multiple SSH channels")
	}
	for _, want := range []string{"file-079.txt", "per-file 4 KiB limit", "total budget reached"} {
		if !strings.Contains(content, want) {
			t.Fatalf("missing %q in %d bytes", want, transferred)
		}
	}
	if _, err := os.Stat(filepath.Join(repository, ".git/index")); !os.IsNotExist(err) {
		t.Fatal("collection created an index in an unborn repository")
	}
}
