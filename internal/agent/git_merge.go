package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"unicode/utf8"
)

// GitMergeStage identifies one side stored in Git's conflict index.
type GitMergeStage struct {
	Mode string `json:"mode"`
	OID  string `json:"oid"`
}

type GitMergeStages struct {
	Base   *GitMergeStage `json:"base,omitempty"`
	Ours   *GitMergeStage `json:"ours,omitempty"`
	Theirs *GitMergeStage `json:"theirs,omitempty"`
}

type GitMergeFile struct {
	Path         string         `json:"path"`
	Status       string         `json:"status"`
	ConflictType string         `json:"conflictType"`
	Stages       GitMergeStages `json:"stages"`
	Binary       bool           `json:"binary"`
}

type GitMergeSession struct {
	Operation string         `json:"operation"`
	Branch    string         `json:"branch"`
	Incoming  string         `json:"incoming"`
	Files     []GitMergeFile `json:"files"`
	Total     int            `json:"total"`
	Remaining int            `json:"remaining"`
}

type GitMergeResolve struct {
	Repository          string         `json:"repository"`
	Path                string         `json:"path"`
	Resolution          string         `json:"resolution"`
	Content             string         `json:"content,omitempty"`
	ExpectedVersion     string         `json:"expectedVersion,omitempty"`
	ExpectedStages      GitMergeStages `json:"expectedStages"`
	ExpectedFingerprint string         `json:"expectedFingerprint,omitempty"`
}

func validGitPath(value string) bool {
	return value != "" && !path.IsAbs(value) && value != "." && value != ".." &&
		path.Clean(value) == value && !strings.HasPrefix(value, "../") &&
		!strings.ContainsAny(value, "\x00\n\r") && !strings.Contains("/"+value+"/", "/.git/")
}

// ErrInvalidGitMergeRequest lets the HTTP layer distinguish malformed input
// from a stale/conflicting Git index without leaking internal SSH failures as
// client errors.
var ErrInvalidGitMergeRequest = errors.New("invalid Git merge request")

func mergeConflictType(status string) string {
	switch status {
	case "UU":
		return "both_modified"
	case "AA":
		return "both_added"
	case "DD":
		return "both_deleted"
	case "AU", "UA":
		return "add_delete"
	case "DU", "UD":
		return "modify_delete"
	default:
		return "unknown"
	}
}

func indexFingerprint(raw []byte) string {
	sum := sha256.Sum256(raw)
	return fmt.Sprintf("%x", sum[:])
}

func sameStage(left, right *GitMergeStage) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return left.Mode == right.Mode && left.OID == right.OID
}

func parseMergeStageRecords(records []string) map[string]GitMergeStages {
	result := make(map[string]GitMergeStages)
	for _, record := range records {
		header, file, ok := strings.Cut(record, "\t")
		fields := strings.Fields(header)
		if !ok || len(fields) != 3 || file == "" {
			continue
		}
		stage := &GitMergeStage{Mode: fields[0], OID: fields[1]}
		value := result[file]
		switch fields[2] {
		case "1":
			value.Base = stage
		case "2":
			value.Ours = stage
		case "3":
			value.Theirs = stage
		}
		result[file] = value
	}
	return result
}

func mergeScript(repository string) string {
	return `set -eu
export LC_ALL=C GIT_OPTIONAL_LOCKS=0 CDPATH=
cd -- ` + shellQuote(repository) + `
branch=$(git symbolic-ref --short -q HEAD || printf HEAD)
operation=''
incoming=''
gitdir=$(git rev-parse --absolute-git-dir)
if [ -e "$gitdir/MERGE_HEAD" ]; then operation=merge; incoming=$(git rev-parse --short -q MERGE_HEAD 2>/dev/null || true)
elif [ -e "$gitdir/CHERRY_PICK_HEAD" ]; then operation=cherry-pick; incoming=$(git rev-parse --short -q CHERRY_PICK_HEAD 2>/dev/null || true)
elif [ -e "$gitdir/REVERT_HEAD" ]; then operation=revert; incoming=$(git rev-parse --short -q REVERT_HEAD 2>/dev/null || true)
elif [ -d "$gitdir/rebase-merge" ] || [ -d "$gitdir/rebase-apply" ]; then operation=rebase; incoming=$(git rev-parse --short -q REBASE_HEAD 2>/dev/null || true)
fi
printf '%s\0' branch "$branch" operation "$operation" incoming "$incoming"
git diff --name-only --no-renames --diff-filter=U -z
printf '__STAGES__\0'
git ls-files --stage -z
`
}

func parseMergeSessionOutput(output string) (GitMergeSession, error) {
	tokens := strings.Split(output, "\x00")
	if len(tokens) < 7 || tokens[0] != "branch" || tokens[2] != "operation" || tokens[4] != "incoming" {
		return GitMergeSession{}, errors.New("invalid Git merge session response")
	}
	stageMarker := -1
	for i := 6; i < len(tokens); i++ {
		if tokens[i] == "__STAGES__" {
			stageMarker = i
			break
		}
	}
	if stageMarker < 0 {
		return GitMergeSession{}, errors.New("Git merge stages are missing")
	}
	stages := parseMergeStageRecords(tokens[stageMarker+1:])
	files := make([]GitMergeFile, 0)
	for _, record := range tokens[6:stageMarker] {
		if record == "" {
			continue
		}
		file := record
		status := conflictStatusForStages(stages[file])
		if len(record) >= 4 && record[2] == ' ' && (record[0] == 'U' || record[1] == 'U' || record[0] == 'A' || record[0] == 'D') {
			status = record[:2]
			file = record[3:]
		}
		if !validGitPath(file) {
			continue
		}
		value := GitMergeFile{Path: file, Status: status, ConflictType: mergeConflictType(status), Stages: stages[file]}
		value.Binary = mergeStagesBinary(value.Stages)
		files = append(files, value)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return GitMergeSession{Operation: tokens[3], Branch: tokens[1], Incoming: tokens[5], Files: files, Total: len(files), Remaining: len(files)}, nil
}

func conflictStatusForStages(stages GitMergeStages) string {
	switch {
	case stages.Base == nil && stages.Ours != nil && stages.Theirs != nil:
		return "AA"
	case stages.Base != nil && stages.Ours == nil && stages.Theirs == nil:
		return "DD"
	case stages.Base != nil && stages.Ours == nil && stages.Theirs != nil:
		return "DU"
	case stages.Base != nil && stages.Ours != nil && stages.Theirs == nil:
		return "UD"
	case stages.Base == nil && stages.Ours == nil && stages.Theirs != nil:
		return "UA"
	case stages.Base == nil && stages.Ours != nil && stages.Theirs == nil:
		return "AU"
	default:
		return "UU"
	}
}

func mergeStagesBinary(stages GitMergeStages) bool {
	return stages.Base != nil && stages.Base.Mode == "160000" || stages.Ours != nil && stages.Ours.Mode == "160000" || stages.Theirs != nil && stages.Theirs.Mode == "160000"
}

func (m *Manager) GitMergeSession(ctx context.Context, userID, hostID, repository string) (GitMergeSession, error) {
	if repository == "" || len(repository) > 4096 || strings.ContainsRune(repository, 0) {
		return GitMergeSession{}, errors.New("invalid Git repository path")
	}
	conn, err := m.connection(userID, hostID)
	if err != nil {
		return GitMergeSession{}, err
	}
	output, err := conn.run(ctx, mergeScript(repository))
	if err != nil {
		return GitMergeSession{}, fmt.Errorf("read Git merge session: %w", err)
	}
	value, err := parseMergeSessionOutput(output)
	if err != nil {
		return GitMergeSession{}, err
	}
	m.markSeen(userID, hostID)
	return value, nil
}

func (m *Manager) readMergeStages(ctx context.Context, conn *connection, repository, file string) (GitMergeStages, []byte, error) {
	prefix := "git -C " + shellQuote(repository) + " --literal-pathspecs "
	raw, err := conn.run(ctx, prefix+"ls-files --stage -z -- "+shellQuote(file))
	if err != nil {
		return GitMergeStages{}, nil, err
	}
	stages := parseMergeStageRecords(strings.Split(raw, "\x00"))[file]
	if stages.Base == nil && stages.Ours == nil && stages.Theirs == nil {
		return stages, nil, errors.New("文件已不再是未合并状态，请刷新 Git 状态")
	}
	return stages, []byte(raw), nil
}

func (m *Manager) ReadMergeStages(ctx context.Context, userID, hostID, repository, file string) (GitMergeStages, string, string, error) {
	if !validGitPath(file) {
		return GitMergeStages{}, "", "", errors.New("invalid Git merge path")
	}
	conn, err := m.connection(userID, hostID)
	if err != nil {
		return GitMergeStages{}, "", "", err
	}
	stages, raw, err := m.readMergeStages(ctx, conn, repository, file)
	if err != nil {
		return stages, "", "", err
	}
	target := repository + "/" + file
	prefix := "git -C " + shellQuote(repository) + " --literal-pathspecs "
	worktreeVersion, err := conn.run(ctx, `target=`+shellQuote(target)+`
if [ -f "$target" ] || [ -L "$target" ]; then `+prefix+`hash-object --path=`+shellQuote(file)+` -- "$target"; fi`)
	if err != nil {
		return stages, "", "", err
	}
	return stages, indexFingerprint(raw), strings.TrimSpace(worktreeVersion), nil

}

func runMergeResolveScript(ctx context.Context, conn *connection, script, content string) error {
	session, err := conn.client.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()
	session.Stdin = strings.NewReader(content)
	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr
	done := make(chan error, 1)
	go func() { done <- session.Run(script) }()
	select {
	case err = <-done:
		if err != nil {
			message := strings.TrimSpace(strings.Join([]string{stdout.String(), stderr.String()}, "\n"))
			if message == "" {
				message = err.Error()
			}
			return errors.New(message)
		}
		return nil
	case <-ctx.Done():
		_ = session.Close()
		return ctx.Err()
	}
}

func runMergeResolveCommand(ctx context.Context, conn *connection, command string) (string, error) {
	session, err := conn.client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr
	done := make(chan error, 1)
	go func() { done <- session.Run(command) }()
	select {
	case err = <-done:
		if err != nil {
			message := strings.TrimSpace(strings.Join([]string{stdout.String(), stderr.String()}, "\n"))
			if message == "" {
				message = err.Error()
			}
			return message, err
		}
		return strings.TrimSpace(stdout.String()), nil
	case <-ctx.Done():
		_ = session.Close()
		return "", ctx.Err()
	}
}

func mergeResolveScript(in GitMergeResolve, stages GitMergeStages, mode string) string {
	repository := shellQuote(in.Repository)
	prefix := "git -C " + repository + " --literal-pathspecs "
	selected := stages.Ours
	if mode == "theirs" {
		selected = stages.Theirs
	}
	fileMode := "100644"
	if selected != nil && (selected.Mode == "100644" || selected.Mode == "100755") {
		fileMode = selected.Mode
	}
	var action string
	noResult := "no_result=0\n"
	if mode == "delete" {
		noResult = "no_result=1\n"
		action = "rm -f -- \"$target\"\n" + prefix + "update-index --force-remove -- \"$path\" || { echo '写入 Git 删除结果失败' >&2; exit 1; }\n"
	} else {
		if mode == "ours" || mode == "theirs" {
			action = "git -C " + repository + " cat-file blob " + shellQuote(selected.OID) + " > \"$tmp\"\n"
		} else {
			action = "cat > \"$tmp\"\n"
		}
		action += "oid=$(" + prefix + "hash-object -w --path=\"$path\" -- \"$tmp\") || { echo '写入合并文件对象失败' >&2; exit 1; }\n" +
			"mkdir -p -- \"$(dirname -- \"$target\")\"\n" +
			"mv -- \"$tmp\" \"$target\"\n" +
			prefix + "update-index --add --cacheinfo \"" + fileMode + ",$oid,$path\" || { echo '更新 Git 合并索引失败' >&2; exit 1; }\n"
	}
	return `set -eu
export LC_ALL=C GIT_OPTIONAL_LOCKS=0 CDPATH=
repo=` + repository + `
path=` + shellQuote(in.Path) + `
target="$repo/$path"
tmp=$(mktemp "$repo/.velin-merge-XXXXXXXX")
trap 'rm -f "$tmp"' EXIT HUP INT TERM
actual=''
if [ -f "$target" ] || [ -L "$target" ]; then actual=$(` + prefix + `hash-object --path="$path" -- "$target"); fi
` + noResult + `if [ "$actual" != ` + shellQuote(in.ExpectedVersion) + ` ] && [ "$no_result" != 1 ]; then printf '工作区内容已变化，请重新打开冲突文件后再保存\n' >&2; exit 1; fi
` + action + `if [ -n "$(` + prefix + `ls-files --unmerged -- ` + shellQuote(in.Path) + `)" ]; then printf '冲突仍未清理，请刷新后重试\n' >&2; exit 1; fi
`
}

func (m *Manager) ResolveGitMerge(ctx context.Context, userID, hostID string, in GitMergeResolve) error {
	if in.Repository == "" || len(in.Repository) > 4096 || strings.ContainsRune(in.Repository, 0) || !validGitPath(in.Path) {
		return fmt.Errorf("%w: 仓库路径或文件路径无效", ErrInvalidGitMergeRequest)
	}
	if in.Resolution == "" {
		in.Resolution = "content"
	}
	if in.Resolution != "content" && in.Resolution != "ours" && in.Resolution != "theirs" && in.Resolution != "delete" {
		return fmt.Errorf("%w: 不支持的合并解决方式", ErrInvalidGitMergeRequest)
	}
	if in.Resolution == "content" && (len(in.Content) > 2<<20 || !utf8.ValidString(in.Content) || strings.ContainsRune(in.Content, 0)) {
		return fmt.Errorf("%w: 只能提交 2 MiB 以内的 UTF-8 合并结果", ErrInvalidGitMergeRequest)
	}
	if in.ExpectedVersion == "" && in.Resolution != "delete" {
		return fmt.Errorf("%w: 缺少合并工作区版本，请重新打开冲突文件", ErrInvalidGitMergeRequest)
	}
	conn, err := m.connection(userID, hostID)
	if err != nil {
		return err
	}
	stages, raw, err := m.readMergeStages(ctx, conn, in.Repository, in.Path)
	if err != nil {
		return err
	}
	if !sameStage(stages.Base, in.ExpectedStages.Base) || !sameStage(stages.Ours, in.ExpectedStages.Ours) || !sameStage(stages.Theirs, in.ExpectedStages.Theirs) {
		return errors.New("Git 冲突版本已变化，请刷新后重试")
	}
	if expected := strings.TrimSpace(in.ExpectedFingerprint); expected != "" && expected != indexFingerprint(raw) {
		return errors.New("Git 索引已变化，请刷新后重试")
	}
	if in.Resolution == "ours" && stages.Ours == nil || in.Resolution == "theirs" && stages.Theirs == nil {
		in.Resolution = "delete"
	}
	// Build the result before replacing the worktree. The text path's hash
	// object check above already protects concurrent edits; this second check
	// makes the write itself atomic and keeps the user's file intact on failure.
	if err := runMergeResolveScript(ctx, conn, mergeResolveScript(in, stages, in.Resolution), in.Content); err != nil {
		// The shell script embeds an explanatory message when it can; SSH exit
		// wrappers sometimes replace that message with only status 1, so verify the
		// current worktree and report a concrete conflict when possible.
		if in.Resolution != "delete" {
			actual, inspectErr := runMergeResolveCommand(ctx, conn, `target=`+shellQuote(in.Repository+"/"+in.Path)+`
if [ -f "$target" ] || [ -L "$target" ]; then git -C `+shellQuote(in.Repository)+` --literal-pathspecs hash-object --path=`+shellQuote(in.Path)+` -- "$target"; fi`)
			if inspectErr == nil && actual != in.ExpectedVersion {
				return errors.New("保存合并结果失败: 工作区内容已变化，请重新打开冲突文件后再保存")
			}
		}
		return fmt.Errorf("保存合并结果失败: %w", err)
	}
	m.markSeen(userID, hostID)
	return nil
}
