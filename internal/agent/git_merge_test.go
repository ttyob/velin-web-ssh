package agent

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGitMergeResolveMarksInvalidInput(t *testing.T) {
	for _, input := range []GitMergeResolve{
		{},
		{Repository: "/repo", Path: "../secret", Resolution: "content", Content: "ok"},
		{Repository: "/repo", Path: "file.txt", Resolution: "unsupported", Content: "ok"},
		{Repository: "/repo", Path: "file.txt", Resolution: "content", Content: "\x00"},
	} {
		if err := (&Manager{}).ResolveGitMerge(context.Background(), "user", "host", input); !errors.Is(err, ErrInvalidGitMergeRequest) {
			t.Fatalf("input %+v: error %v does not mark invalid request", input, err)
		}
	}
}

func TestParseMergeSessionOutput(t *testing.T) {
	output := strings.Join([]string{
		"branch", "feature", "operation", "merge", "incoming", "abc1234", "",
		"app.txt", "added.txt", "deleted-by-us.txt", "__STAGES__",
		"100644 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa 1\tapp.txt",
		"100644 bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb 2\tapp.txt",
		"100644 cccccccccccccccccccccccccccccccccccccccc 3\tapp.txt",
		"100644 dddddddddddddddddddddddddddddddddddddddd 2\tadded.txt",
		"100644 eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee 3\tadded.txt",
		"100644 ffffffffffffffffffffffffffffffffffffffff 1\tdeleted-by-us.txt",
		"100644 1111111111111111111111111111111111111111 2\tdeleted-by-us.txt",
		"",
	}, "\x00")
	session, err := parseMergeSessionOutput(output)
	if err != nil {
		t.Fatal(err)
	}
	if session.Operation != "merge" || session.Branch != "feature" || session.Total != 3 {
		t.Fatalf("unexpected session: %+v", session)
	}
	if session.Files[0].ConflictType != "both_added" || session.Files[0].Stages.Base != nil || session.Files[0].Stages.Ours == nil {
		t.Fatalf("unexpected added/added conflict: %+v", session.Files[0])
	}
	if session.Files[1].ConflictType != "both_modified" || session.Files[1].Stages.Base == nil || session.Files[1].Stages.Theirs == nil {
		t.Fatalf("unexpected modified conflict: %+v", session.Files[1])
	}
	if session.Files[2].ConflictType != "modify_delete" || session.Files[2].Stages.Theirs != nil {
		t.Fatalf("unexpected modify/delete conflict: %+v", session.Files[2])
	}
}

func TestGitMergeSessionAndResolve(t *testing.T) {
	manager, _ := gitSSHFixture(t)
	repository := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", repository}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repository, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-b", "main")
	git("config", "user.email", "test@example.invalid")
	git("config", "user.name", "Merge fixture")
	write("both.txt", "base\n")
	write("deleted.txt", "base\n")
	git("add", ".")
	git("commit", "-m", "base")
	git("branch", "incoming")
	write("both.txt", "ours\n")
	write("deleted.txt", "ours\n")
	git("commit", "-am", "ours")
	git("switch", "incoming")
	write("both.txt", "theirs\n")
	git("rm", "deleted.txt")
	git("commit", "-am", "theirs")
	git("switch", "main")
	if _, err := exec.Command("git", "-C", repository, "merge", "--no-edit", "incoming").CombinedOutput(); err == nil {
		t.Fatal("expected merge conflicts")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	session, err := manager.GitMergeSession(ctx, "user", "host", repository)
	if err != nil {
		t.Fatal(err)
	}
	if session.Operation != "merge" || session.Total != 2 || session.Remaining != 2 {
		t.Fatalf("unexpected session: %+v", session)
	}
	byPath := map[string]GitMergeFile{}
	for _, file := range session.Files {
		byPath[file.Path] = file
	}
	both := byPath["both.txt"]
	if both.ConflictType != "both_modified" || both.Stages.Base == nil || both.Stages.Ours == nil || both.Stages.Theirs == nil {
		t.Fatalf("both.txt stages: %+v", both)
	}
	deleted := byPath["deleted.txt"]
	if deleted.ConflictType != "modify_delete" || deleted.Stages.Theirs != nil {
		t.Fatalf("deleted.txt stages: %+v", deleted)
	}
	ours, exists, err := manager.GitText(ctx, "user", "host", repository, "both.txt", "2")
	if err != nil || !exists || ours != "ours\n" {
		t.Fatalf("ours stage: %q %v %v", ours, exists, err)
	}
	theirs, exists, err := manager.GitText(ctx, "user", "host", repository, "both.txt", "3")
	if err != nil || !exists || theirs != "theirs\n" {
		t.Fatalf("theirs stage: %q %v %v", theirs, exists, err)
	}
	stages, fingerprint, worktreeVersion, err := manager.ReadMergeStages(ctx, "user", "host", repository, "both.txt")
	if err != nil || fingerprint == "" || worktreeVersion == "" {
		t.Fatalf("merge stage snapshot: %+v %q %q %v", stages, fingerprint, worktreeVersion, err)
	}
	if err := manager.ResolveGitMerge(ctx, "user", "host", GitMergeResolve{
		Repository: repository, Path: "both.txt", Resolution: "content", Content: "resolved\n",
		ExpectedVersion: worktreeVersion, ExpectedStages: both.Stages, ExpectedFingerprint: fingerprint,
	}); err != nil {
		t.Fatal(err)
	}
	if err := manager.ResolveGitMerge(ctx, "user", "host", GitMergeResolve{
		Repository: repository, Path: "deleted.txt", Resolution: "delete", ExpectedStages: deleted.Stages,
	}); err != nil {
		t.Fatal(err)
	}
	if remaining := strings.TrimSpace(git("ls-files", "--unmerged")); remaining != "" {
		t.Fatalf("unmerged files remain: %s", remaining)
	}
	if got, _ := os.ReadFile(filepath.Join(repository, "both.txt")); string(got) != "resolved\n" {
		t.Fatalf("worktree not updated: %q", got)
	}
	if _, err := os.Stat(filepath.Join(repository, "deleted.txt")); !os.IsNotExist(err) {
		t.Fatalf("deleted conflict file still exists: %v", err)
	}
}

func TestGitMergeResolveRejectsConcurrentWorktreeAndIndexChanges(t *testing.T) {
	manager, _ := gitSSHFixture(t)
	repository := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", repository}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repository, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-b", "main")
	git("config", "user.email", "test@example.invalid")
	git("config", "user.name", "Merge fixture")
	write("conflict.txt", "base\n")
	git("add", ".")
	git("commit", "-m", "base")
	git("branch", "incoming")
	write("conflict.txt", "ours\n")
	git("commit", "-am", "ours")
	git("switch", "incoming")
	write("conflict.txt", "theirs\n")
	git("commit", "-am", "theirs")
	git("switch", "main")
	if output, err := exec.Command("git", "-C", repository, "merge", "--no-edit", "incoming").CombinedOutput(); err == nil {
		t.Fatalf("expected merge conflict: %s", output)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	session, err := manager.GitMergeSession(ctx, "user", "host", repository)
	if err != nil || session.Total != 1 {
		t.Fatalf("session=%+v err=%v", session, err)
	}
	file := session.Files[0]
	stages, fingerprint, worktreeVersion, err := manager.ReadMergeStages(ctx, "user", "host", repository, file.Path)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a concurrent writer between loading stages and saving. The
	// guard may observe the change either before starting Git or while the
	// shell is validating it; both paths must explain what happened.
	if err := os.WriteFile(filepath.Join(repository, file.Path), []byte("external edit\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := manager.ResolveGitMerge(ctx, "user", "host", GitMergeResolve{
		Repository: repository, Path: file.Path, Resolution: "content", Content: "resolved\n",
		ExpectedVersion: worktreeVersion, ExpectedStages: stages, ExpectedFingerprint: fingerprint,
	}); err == nil || !strings.Contains(err.Error(), "工作区内容已变化") {
		t.Fatalf("concurrent worktree change error = %v", err)
	}
	write(file.Path, "<<<<<<< HEAD\nours\n=======\ntheirs\n>>>>>>> incoming\n")
	stages, fingerprint, worktreeVersion, err = manager.ReadMergeStages(ctx, "user", "host", repository, file.Path)
	if err != nil {
		t.Fatal(err)
	}
	// The unmerged entries for this path must still be exactly the stages that
	// were displayed. Staging the expected content clears them and is rejected.
	write("other.txt", "external\n")
	git("add", "other.txt")
	git("add", file.Path)
	if err := manager.ResolveGitMerge(ctx, "user", "host", GitMergeResolve{
		Repository: repository, Path: file.Path, Resolution: "content", Content: "resolved\n",
		ExpectedVersion: worktreeVersion, ExpectedStages: stages, ExpectedFingerprint: fingerprint,
	}); err == nil || !strings.Contains(err.Error(), "文件已不再是未合并状态") {
		t.Fatalf("concurrent index change error = %v", err)
	}
}
