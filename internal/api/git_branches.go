package api

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

type gitBranchOverview struct {
	DefaultBranch string                    `json:"defaultBranch"`
	Current       gitBranchOverviewBranch   `json:"current"`
	Local         []gitBranchOverviewBranch `json:"local"`
	Remote        []gitBranchOverviewBranch `json:"remote"`
	Preview       *gitBranchMergePreview    `json:"preview,omitempty"`
}

type gitBranchMergePreview struct {
	Source  string                    `json:"source"`
	Target  string                    `json:"target"`
	Ahead   int                       `json:"ahead"`
	Behind  int                       `json:"behind"`
	Commits []gitBranchOverviewCommit `json:"commits"`
}

type gitBranchOverviewBranch struct {
	Name       string                    `json:"name"`
	Remote     string                    `json:"remote,omitempty"`
	RemoteName string                    `json:"remoteName,omitempty"`
	Default    bool                      `json:"default,omitempty"`
	Current    bool                      `json:"current,omitempty"`
	Upstream   string                    `json:"upstream,omitempty"`
	Ahead      int                       `json:"ahead"`
	Behind     int                       `json:"behind"`
	Commits    []gitBranchOverviewCommit `json:"commits,omitempty"`
}

type gitBranchOverviewCommit struct {
	Hash    string `json:"hash"`
	Subject string `json:"subject"`
}

func parseBranchCounts(value string) (ahead, behind int) {
	for _, item := range strings.Split(strings.Trim(value, "[]"), ",") {
		fields := strings.Fields(strings.TrimSpace(item))
		if len(fields) != 2 {
			continue
		}
		var count int
		for _, ch := range fields[1] {
			if ch < '0' || ch > '9' {
				count = 0
				break
			}
			count = count*10 + int(ch-'0')
		}
		if fields[0] == "ahead" {
			ahead = count
		} else if fields[0] == "behind" {
			behind = count
		}
	}
	return ahead, behind
}

func parseBranchMergeCounts(value string) (ahead, behind int) {
	fields := strings.Fields(value)
	if len(fields) != 2 {
		return 0, 0
	}
	targetAhead, targetErr := strconv.Atoi(fields[0])
	sourceAhead, sourceErr := strconv.Atoi(fields[1])
	if targetErr != nil || sourceErr != nil {
		return 0, 0
	}
	// rev-list --left-right prints target commits first. The dialog describes
	// the source branch, so return source-ahead and source-behind respectively.
	return sourceAhead, targetAhead
}

func parseGitBranchOverview(output string) gitBranchOverview {
	result := gitBranchOverview{}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Split(line, "\x00")
		if len(fields) < 7 {
			continue
		}
		ref := strings.TrimSpace(fields[1])
		if strings.HasPrefix(ref, "refs/heads/") {
			item := gitBranchOverviewBranch{Name: strings.TrimPrefix(ref, "refs/heads/"), Upstream: fields[3]}
			item.Ahead, item.Behind = parseBranchCounts(fields[4])
			result.Local = append(result.Local, item)
		} else if strings.HasPrefix(ref, "refs/remotes/") {
			name := strings.TrimPrefix(ref, "refs/remotes/")
			if strings.HasSuffix(name, "/HEAD") {
				continue
			}
			item := gitBranchOverviewBranch{Name: name, RemoteName: name, Remote: name}
			result.Remote = append(result.Remote, item)
		}
	}
	return result
}

// agentGitBranchOverview provides a read-only snapshot used by the branch
// picker and merge confirmation. Remote names may contain slashes, so the
// configured remote list is used for attribution instead of splitting on the
// first slash in a ref name.
func (a *API) agentGitBranchOverview(w http.ResponseWriter, r *http.Request) {
	repository := strings.TrimSpace(r.URL.Query().Get("repository"))
	sourceName := strings.TrimSpace(r.URL.Query().Get("source"))
	if repository == "" || len(repository) > 4096 || strings.ContainsRune(repository, 0) {
		writeError(w, http.StatusBadRequest, "invalid_repository", "Git 仓库路径无效")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	userID, hostID := currentUser(r).ID, chi.URLParam(r, "id")
	prefix := "git --no-optional-locks -C " + shellQuote(repository) + " "
	output, err := a.agents.Command(ctx, userID, hostID, prefix+"for-each-ref --format='%(HEAD)%00%(refname)%00%(objectname:short)%00%(upstream:short)%00%(upstream:track)%00%(objectname)%00%(subject)' refs/heads refs/remotes")
	if err != nil {
		writeAgentError(w, err)
		return
	}
	overview := parseGitBranchOverview(output)
	remoteOutput, _ := a.agents.Command(ctx, userID, hostID, prefix+"remote -v")
	remotes := parseRemoteNames(remoteOutput)
	for i := range overview.Remote {
		item := &overview.Remote[i]
		for _, remoteName := range remotes {
			if strings.HasPrefix(item.Name, remoteName+"/") {
				item.Remote = remoteName
				item.RemoteName = strings.TrimPrefix(item.Name, remoteName+"/")
				break
			}
		}
	}
	defaultBranch, _ := a.agents.Command(ctx, userID, hostID, prefix+"symbolic-ref --short refs/remotes/origin/HEAD 2>/dev/null || git --no-optional-locks -C "+shellQuote(repository)+" config --get init.defaultBranch 2>/dev/null || printf 'main'")
	defaultBranch = strings.TrimSpace(defaultBranch)
	if strings.HasPrefix(defaultBranch, "origin/") {
		defaultBranch = strings.TrimPrefix(defaultBranch, "origin/")
	}
	overview.DefaultBranch = defaultBranch
	currentOutput, _ := a.agents.Command(ctx, userID, hostID, prefix+"branch --show-current")
	currentName := strings.TrimSpace(currentOutput)
	for i := range overview.Local {
		if overview.Local[i].Name == currentName {
			overview.Local[i].Current = true
			overview.Current = overview.Local[i]
		}
		if overview.Local[i].Name == defaultBranch {
			overview.Local[i].Default = true
		}
		if overview.Local[i].Ahead > 0 && overview.Local[i].Upstream != "" {
			commits, _ := a.agents.Command(ctx, userID, hostID, prefix+"log --max-count=20 --format='%h\t%s' "+shellQuote(overview.Local[i].Upstream+"..refs/heads/"+overview.Local[i].Name))
			overview.Local[i].Commits = parseBranchOverviewCommits(commits)
		}
	}
	for i := range overview.Remote {
		if overview.Remote[i].RemoteName == defaultBranch {
			overview.Remote[i].Default = true
		}
		for _, local := range overview.Local {
			if overview.Remote[i].Name != local.Upstream {
				continue
			}
			// The remote branch is ahead of its local counterpart by the same
			// count that the local branch is behind its upstream, and vice versa.
			overview.Remote[i].Ahead = local.Behind
			overview.Remote[i].Behind = local.Ahead
			if overview.Remote[i].Ahead > 0 {
				commits, _ := a.agents.Command(ctx, userID, hostID, prefix+"log --max-count=20 --format='%h\t%s' "+shellQuote("refs/heads/"+local.Name+"..refs/remotes/"+overview.Remote[i].Name))
				overview.Remote[i].Commits = parseBranchOverviewCommits(commits)
			}
		}
	}
	if sourceName != "" {
		if currentName == "" {
			writeError(w, http.StatusConflict, "detached_head", "当前处于 detached HEAD，无法生成合并预览")
			return
		}
		sourceRef := ""
		for _, local := range overview.Local {
			if local.Name == sourceName {
				sourceRef = "refs/heads/" + local.Name
				break
			}
		}
		if sourceRef == "" {
			for _, remote := range overview.Remote {
				if remote.Name == sourceName {
					sourceRef = "refs/remotes/" + remote.Name
					break
				}
			}
		}
		if sourceRef == "" {
			writeError(w, http.StatusNotFound, "branch_not_found", "没有找到要合并的来源分支，请刷新后重试")
			return
		}
		targetRef := "refs/heads/" + currentName
		countOutput, err := a.agents.Command(ctx, userID, hostID, prefix+"rev-list --left-right --count "+shellQuote(targetRef+"..."+sourceRef))
		if err != nil {
			writeAgentError(w, err)
			return
		}
		ahead, behind := parseBranchMergeCounts(countOutput)
		commitOutput, err := a.agents.Command(ctx, userID, hostID, prefix+"log --max-count=20 --format='%h\t%s' "+shellQuote(targetRef+".."+sourceRef))
		if err != nil {
			writeAgentError(w, err)
			return
		}
		commits := parseBranchOverviewCommits(commitOutput)
		if commits == nil {
			commits = []gitBranchOverviewCommit{}
		}
		overview.Preview = &gitBranchMergePreview{Source: sourceName, Target: currentName, Ahead: ahead, Behind: behind, Commits: commits}
	}
	sort.SliceStable(overview.Local, func(i, j int) bool {
		if overview.Local[i].Current != overview.Local[j].Current {
			return overview.Local[i].Current
		}
		if overview.Local[i].Default != overview.Local[j].Default {
			return overview.Local[i].Default
		}
		return overview.Local[i].Name < overview.Local[j].Name
	})
	writeJSON(w, http.StatusOK, overview)
}

func parseRemoteNames(output string) []string {
	seen := map[string]bool{}
	var result []string
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && !seen[fields[0]] {
			seen[fields[0]] = true
			result = append(result, fields[0])
		}
	}
	sort.Slice(result, func(i, j int) bool { return len(result[i]) > len(result[j]) })
	return result
}

func parseBranchOverviewCommits(output string) []gitBranchOverviewCommit {
	var result []gitBranchOverviewCommit
	for _, line := range strings.Split(output, "\n") {
		fields := strings.SplitN(strings.TrimSpace(line), "\t", 2)
		if len(fields) == 2 && fields[0] != "" {
			result = append(result, gitBranchOverviewCommit{Hash: fields[0], Subject: fields[1]})
		}
	}
	return result
}
