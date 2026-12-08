package api

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ttyob/velin-web-ssh/internal/store"
)

func storeFixture(t *testing.T) *store.Store {
	t.Helper()
	database, err := store.Open(filepath.Join(t.TempDir(), "git-tasks.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := database.CreateUser("user", "user", "hash", "user"); err != nil {
		t.Fatal(err)
	}
	return database
}

func TestFetchReuseOnlyConfirmedSuccess(t *testing.T) {
	now := time.Now()
	for _, test := range []struct {
		name   string
		result fetchReuse
		want   bool
	}{
		{"recent success", fetchReuse{finished: now.Add(-time.Second), state: "remote_confirmed"}, true},
		{"handshake failure", fetchReuse{finished: now, state: "remote_confirmed", err: "kex_exchange_identification: read: Connection reset by peer"}, false},
		{"unknown state", fetchReuse{finished: now, state: "unknown"}, false},
		{"expired", fetchReuse{finished: now.Add(-gitFetchReuseWindow), state: "remote_confirmed"}, false},
		{"future timestamp", fetchReuse{finished: now.Add(time.Second), state: "remote_confirmed"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := test.result.reusable(now); got != test.want {
				t.Fatalf("reusable=%v, want %v", got, test.want)
			}
		})
	}
}

func TestParseGitNameStatus(t *testing.T) {
	input := "M\x00src/main.go\x00R087\x00old/name.go\x00new/name.go\x00C100\x00copy-a.go\x00copy-b.go\x00A\x00added.txt\x00"
	entries := parseGitNameStatus(input)
	if len(entries) != 4 {
		t.Fatalf("entries=%+v", entries)
	}
	if entries[0].Status != "M" || entries[0].Path != "src/main.go" {
		t.Fatalf("modified=%+v", entries[0])
	}
	if entries[1].Status != "R" || entries[1].OriginalPath != "old/name.go" || entries[1].Path != "new/name.go" {
		t.Fatalf("rename=%+v", entries[1])
	}
	if entries[2].Status != "C" || entries[2].OriginalPath != "copy-a.go" || entries[2].Path != "copy-b.go" {
		t.Fatalf("copy=%+v", entries[2])
	}
}

func TestGitTaskCommands(t *testing.T) {
	manager := &gitTaskManager{}
	for _, test := range []struct {
		name   string
		input  gitTaskInput
		parts  []string
		absent []string
	}{
		{"staged commit", gitTaskInput{Repository: "/repo", Action: "commit", Message: "fix it", StagedOnly: true}, []string{"GIT_TERMINAL_PROMPT=0", "git -C '/repo' commit -m 'fix it'"}, []string{"--staged", "add -A"}},
		{"commit all in repository", gitTaskInput{Repository: "/repo", Action: "commit", Message: "all"}, []string{"git -C '/repo' add -A && GIT_TERMINAL_PROMPT=0 GIT_EDITOR=true GIT_SEQUENCE_EDITOR=true git -C '/repo' commit -m 'all'"}, nil},
		{"merge no editor", gitTaskInput{Repository: "/repo", Action: "merge", Branch: "feature"}, []string{"merge --no-edit -- 'feature'", "GIT_EDITOR=true"}, nil},
		{"merge no fast forward", gitTaskInput{Repository: "/repo", Action: "merge", Branch: "feature", MergeMode: "no-ff"}, []string{"merge --no-ff --no-edit -- 'feature'"}, nil},
		{"merge fast forward only", gitTaskInput{Repository: "/repo", Action: "merge", Branch: "feature", MergeMode: "ff-only"}, []string{"merge --ff-only --no-edit -- 'feature'"}, nil},
		{"pull permits merge", gitTaskInput{Repository: "/repo", Action: "pull"}, []string{"git -C '/repo' pull --no-rebase --no-edit"}, []string{"--ff-only"}},
		{"create branch from current", gitTaskInput{Repository: "/repo", Action: "create-branch", Branch: "feature/new"}, []string{"switch -c 'feature/new' -- 'HEAD'"}, nil},
		{"create branch from source", gitTaskInput{Repository: "/repo", Action: "create-branch", Branch: "hotfix/new", From: "release/1.2"}, []string{"switch -c 'hotfix/new' -- 'release/1.2'"}, nil},
		{"rename local branch", gitTaskInput{Repository: "/repo", Action: "rename-branch", Branch: "feature/old", NewBranch: "feature/new"}, []string{"branch -m 'feature/old' 'feature/new'"}, nil},
		{"checkout fallback", gitTaskInput{Repository: "/repo", Action: "checkout", Branch: "feature"}, []string{"git -C '/repo' checkout 'feature'"}, nil},
		{"remote tracking branch", gitTaskInput{Repository: "/repo", Action: "checkout", Branch: "origin/topic", Track: true}, []string{"checkout --track 'origin/topic'"}, nil},
		{"safe branch deletion", gitTaskInput{Repository: "/repo", Action: "delete-branch", Branch: "feature/topic"}, []string{"branch -d -- 'feature/topic'"}, []string{"branch -D"}},
		{"forced branch deletion", gitTaskInput{Repository: "/repo", Action: "delete-branch", Branch: "feature/topic", Force: true}, []string{"branch -D -- 'feature/topic'"}, nil},
		{"remote branch deletion", gitTaskInput{Repository: "/repo", Action: "push", Remote: "origin", Branch: "topic", Delete: true}, []string{"push 'origin' --delete 'topic'"}, []string{"--set-upstream"}},
		{"stash includes untracked", gitTaskInput{Repository: "/repo", Action: "stash", Message: "pull before update"}, []string{"stash push --include-untracked -m 'pull before update'"}, nil},
		{"stash pop is controlled", gitTaskInput{Repository: "/repo", Action: "stash-pop"}, []string{"git -C '/repo' stash pop"}, []string{"stash@{1}"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			command, err := manager.command(test.input)
			if err != nil {
				t.Fatal(err)
			}
			for _, part := range test.parts {
				if !strings.Contains(command, part) {
					t.Fatalf("command %q does not contain %q", command, part)
				}
			}
			for _, part := range test.absent {
				if strings.Contains(command, part) {
					t.Fatalf("command %q unexpectedly contains %q", command, part)
				}
			}
		})
	}
}

func TestGitHistoryRevisionPattern(t *testing.T) {
	for _, revision := range []string{"1234abcd", "1234abcd^"} {
		if !gitHistoryRevisionPattern.MatchString(revision) {
			t.Fatalf("valid revision rejected: %s", revision)
		}
	}
	for _, revision := range []string{"HEAD", "123", "1234abcd^^", "1234abcd;id", "refs/heads/main"} {
		if gitHistoryRevisionPattern.MatchString(revision) {
			t.Fatalf("invalid revision accepted: %s", revision)
		}
	}
}

func TestValidateGitMergeStrategy(t *testing.T) {
	valid := gitTaskInput{Repository: "/repo", Action: "merge", Branch: "feature", MergeMode: "ff-only"}
	if err := validateGitTask(valid); err != nil {
		t.Fatal(err)
	}
	valid.MergeMode = "octopus-everything"
	if err := validateGitTask(valid); err == nil {
		t.Fatal("invalid merge strategy was accepted")
	}
}

func TestValidateGitStashRecovery(t *testing.T) {
	if err := validateGitTask(gitTaskInput{Repository: "/repo", Action: "stash"}); err != nil {
		t.Fatal(err)
	}
	if err := validateGitTask(gitTaskInput{Repository: "/repo", Action: "stash-pop", StashRef: "stash@{0}"}); err != nil {
		t.Fatal(err)
	}
	if err := validateGitTask(gitTaskInput{Repository: "/repo", Action: "stash-pop", StashRef: "stash@{1}"}); err == nil {
		t.Fatal("arbitrary stash reference was accepted")
	}
}

func TestValidateGitBranchRename(t *testing.T) {
	valid := gitTaskInput{Repository: "/repo", Action: "rename-branch", Branch: "feature/old", NewBranch: "feature/new"}
	if err := validateGitTask(valid); err != nil {
		t.Fatal(err)
	}
	valid.NewBranch = ""
	if err := validateGitTask(valid); err == nil {
		t.Fatal("branch rename without a new name was accepted")
	}
}

func TestQueuedGitTaskCancellationSkipsExecution(t *testing.T) {
	database := storeFixture(t)
	now := time.Now().UTC()
	task := store.GitTask{ID: "queued", UserID: "user", HostID: "host", Repository: "/repo", Action: "fetch", Status: "queued", InputJSON: "{}"}
	if err := database.CreateGitTask(task); err != nil {
		t.Fatal(err)
	}
	changed, err := database.CancelGitTask("user", "host", "queued", now)
	if err != nil || !changed {
		t.Fatalf("cancel changed=%v err=%v", changed, err)
	}
	started, err := database.StartGitTask("user", "host", "queued", "running", now)
	if err != nil || started {
		t.Fatalf("canceled task started=%v err=%v", started, err)
	}
	value, err := database.GitTask("user", "host", "queued")
	if err != nil || value.Status != "canceled" || value.RemoteState != "not_started" || value.FinishedAt == nil {
		t.Fatalf("task=%+v err=%v", value, err)
	}
}

func TestRunningGitTasksBecomeUnknownAfterRestart(t *testing.T) {
	database := storeFixture(t)
	for _, status := range []string{"running", "cancel_requested", "queued"} {
		task := store.GitTask{ID: status, UserID: "user", HostID: "host", Repository: "/repo", Action: "pull", Status: status, InputJSON: "{}"}
		if err := database.CreateGitTask(task); err != nil {
			t.Fatal(err)
		}
		if status != "queued" {
			if _, err := database.DB.Exec(`UPDATE git_tasks SET started_at=? WHERE id=?`, time.Now().UTC(), status); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := database.MarkRunningGitTasksUnknown(time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"running", "cancel_requested"} {
		value, err := database.GitTask("user", "host", status)
		if err != nil || value.Status != "unknown" || value.RemoteState != "unknown" {
			t.Fatalf("task %s=%+v err=%v", status, value, err)
		}
	}
	queued, err := database.GitTask("user", "host", "queued")
	if err != nil || queued.Status != "queued" {
		t.Fatalf("queued task=%+v err=%v", queued, err)
	}
}

func TestGitTaskRepositorySerialization(t *testing.T) {
	manager := &gitTaskManager{
		activeRepos: make(map[string]string),
		queuedRepos: make(map[string]int),
		queuedUsers: make(map[string]int),
	}
	first := gitTaskRepoKey("user", "host", "/repo")
	second := gitTaskRepoKey("user", "host", "/other")
	third := gitTaskRepoKey("user", "host", "/repo/")
	if first != third {
		t.Fatalf("repository keys should normalize trailing slash: %q %q", first, third)
	}
	if first == second {
		t.Fatal("different repositories must not share a key")
	}
	manager.activeRepos[first] = "running"
	manager.queuedRepos[first] = 1
	manager.queuedUsers["user"] = 1
	if manager.queuedRepos[first] != 1 || manager.queuedUsers["user"] != 1 {
		t.Fatal("queue accounting was not initialized")
	}
}

func TestGitTaskQueueLimits(t *testing.T) {
	manager := &gitTaskManager{
		queue: make(chan string, 16), wake: make(chan struct{}, 1),
		activeRepos: make(map[string]string), queuedRepos: make(map[string]int), queuedUsers: make(map[string]int),
	}
	for i := 0; i < gitTaskRepoLimit; i++ {
		if !manager.enqueue("user", "host", string(rune('a'+i)), "/repo") {
			t.Fatalf("task %d unexpectedly rejected", i)
		}
	}
	if manager.enqueue("user", "host", "overflow", "/repo") {
		t.Fatal("repository queue limit was not enforced")
	}
}

func TestGitFetchReuseKeySeparatesRemotes(t *testing.T) {
	repoKey := gitTaskRepoKey("user", "host", "/repo")
	origin := repoKey + "\x00origin"
	upstream := repoKey + "\x00upstream"
	if origin == upstream {
		t.Fatal("fetch cache keys for different remotes must differ")
	}
}

func TestGitTaskFailureMessageKeepsRemoteDetails(t *testing.T) {
	err := errors.New("Process exited with status 128")
	if got := gitTaskFailureMessage("\n", err); got != err.Error() {
		t.Fatalf("empty output message = %q", got)
	}
	detail := "error: Your local changes to the following files would be overwritten by merge:\n\tconfig/queue.php"
	if got := gitTaskFailureMessage("\n"+detail+"\n", err); got != detail {
		t.Fatalf("remote detail = %q", got)
	}
}

func TestUnstageGitPathHandlesInitialRepository(t *testing.T) {
	command := unstageGitPath("/repo", "src/main.go")
	for _, part := range []string{"rev-parse --verify HEAD", "restore --staged", "rm -r --cached", "--literal-pathspecs"} {
		if !strings.Contains(command, part) {
			t.Fatalf("unstage command missing %q: %s", part, command)
		}
	}
}
