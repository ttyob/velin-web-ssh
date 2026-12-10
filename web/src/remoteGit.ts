import { api, json } from "./api";
import { parseGitBranches, parseGitCommits, parseGitRemotes, parseGitStatus } from "./git";
import type { GitCommitMetrics } from "./gitAI";
import type { AgentStatus } from "./types";
import type { DiffFileInfo } from "./codeDiff";

export function shellQuote(value: string) { return `'${value.replace(/'/g, `'\\''`)}'`; }

export type GitTaskStatus = "queued" | "running" | "cancel_requested" | "succeeded" | "failed" | "canceled" | "unknown";
export interface GitTask {
  id: string;
  hostID: string;
  repository: string;
  action: string;
  status: GitTaskStatus;
  progress?: string;
  output?: string;
  error?: string;
  remoteState?: string;
  recommendation?: string;
  createdAt: string;
  startedAt?: string;
  finishedAt?: string;
  canceledAt?: string;
}

export interface GitCapabilities {
  version: string;
  major: number;
  minor: number;
  capabilities: { switch: boolean; restore: boolean; pathFormat: boolean };
}

export interface GitTaskVerification {
  branch: string;
  localHead: string;
  upstreamHead: string;
  status: string;
  verification: string;
}

export interface GitMergeStage { mode: string; oid: string }
export interface GitMergeStages { base?: GitMergeStage; ours?: GitMergeStage; theirs?: GitMergeStage }
export type GitMergeConflictType = "both_modified" | "both_added" | "both_deleted" | "add_delete" | "modify_delete" | "unknown";
export interface GitMergeFile {
  path: string;
  status: string;
  conflictType: GitMergeConflictType;
  stages: GitMergeStages;
  binary: boolean;
}
export interface GitMergeSession {
  operation: "merge" | "rebase" | "cherry-pick" | "revert" | "";
  branch: string;
  incoming: string;
  files: GitMergeFile[];
  total: number;
  remaining: number;
}

export interface GitBranchOverviewCommit { hash: string; subject: string }
export interface GitBranchOverviewBranch { name: string; remote?: string; remoteName?: string; default?: boolean; current?: boolean; upstream?: string; ahead: number; behind: number; commits?: GitBranchOverviewCommit[] }
export interface GitBranchMergePreview { source: string; target: string; ahead: number; behind: number; commits: GitBranchOverviewCommit[] }
export interface GitBranchOverview { defaultBranch: string; current: GitBranchOverviewBranch; local: GitBranchOverviewBranch[]; remote: GitBranchOverviewBranch[]; preview?: GitBranchMergePreview }

export interface GitCommitDetail {
  hash: string;
  shortHash: string;
  parents: string[];
  author: string;
  authorEmail: string;
  authoredAt: string;
  committer: string;
  committerEmail: string;
  committedAt: string;
  message: string;
  files: Array<{ status: string; path: string; originalPath?: string }>;
}

export function createRemoteGit(hostID: string) {
  const base = `/api/hosts/${encodeURIComponent(hostID)}/agent`;
  async function execute(command: string, signal?: AbortSignal) {
    const result = await api<{ success: boolean; output?: string; error?: string }>(`${base}/command`, {
	  method: "POST", body: json({ command }), signal,
    });
    if (!result.success) throw new Error(result.error || result.output || "Git 命令执行失败");
    return result.output || "";
  }
  function command(repository: string, args: string, signal?: AbortSignal) {
    return execute(`git --no-optional-locks -C ${shellQuote(repository)} --literal-pathspecs ${args}`, signal);
  }
  async function commandPaths(repository: string, args: string, paths: string[]) {
    const prefix = `git --no-optional-locks -C ${shellQuote(repository)} --literal-pathspecs ${args} -- `;
    const encoder = new TextEncoder(), limit = 5800, batches: string[][] = [];
    let batch: string[] = [], bytes = encoder.encode(prefix).length;
    for (const path of new Set(paths)) {
      if (!path || path.includes('\0')) throw new Error('Git 文件路径无效');
      const quoted = shellQuote(path), size = encoder.encode(quoted).length + 1;
      if (encoder.encode(prefix).length + size > limit) throw new Error('Git 文件路径过长，无法批量处理');
      if (bytes + size > limit) { batches.push(batch); batch = []; bytes = encoder.encode(prefix).length; }
      batch.push(quoted); bytes += size;
    }
    if (batch.length) batches.push(batch);
    const output: string[] = [];
    for (const paths of batches) output.push(await command(repository, `${args} -- ${paths.join(' ')}`));
    return output.join('\n');
  }
  return {
    async connect() {
      const status = await api<AgentStatus>(base);
      return status.state === "connected" ? status : await api<AgentStatus>(`${base}/connect`, { method: "POST", body: json({}) });
    },
    async generateCommitMessage(root: string, signal?: AbortSignal) {
      return api<{ message: string; model: string; metrics: GitCommitMetrics }>(`${base}/git-commit-message`, {
        method: "POST", body: json({ repository: root }), signal,
      });
    },
    rootCommand: (repository: string, args: string, signal?: AbortSignal) => command(repository, args, signal),
    editIndex: (repository: string, path: string, expected: string, exists: boolean, content: string, remove: boolean) => api(`${base}/git-index`, { method: "POST", body: json({ repository, path, expected, exists, content, remove }) }),
    root: async (path: string) => (await command(path, "rev-parse --show-toplevel")).trim(),
    status: async (root: string) => parseGitStatus((await api<{ status: string }>(`${base}/git-status?${new URLSearchParams({ repository: root })}`)).status),
    branchOverview: (root: string, signal?: AbortSignal, source?: string) => {
      const query = new URLSearchParams({ repository: root });
      if (source) query.set("source", source);
      return api<GitBranchOverview>(`${base}/git-branch-overview?${query}`, { signal });
    },
    files: async (root: string, limit = 20000, signal?: AbortSignal) => api<{ root: string; files: string[]; limited: boolean }>(`${base}/workspace-files?${new URLSearchParams({ root, limit: String(limit) })}`, { signal }),
    blob: (repository: string, path: string, revision: "HEAD" | "0") => api<{ content: string; exists: boolean }>(`${base}/git-text?${new URLSearchParams({ repository, path, revision })}`),
    historyText: (repository: string, path: string, revision: string) => api<{ content: string; exists: boolean }>(`${base}/git-history-text?${new URLSearchParams({ repository, path, revision })}`),
    mergeSession: (repository: string) => api<GitMergeSession>(`${base}/git-merge?${new URLSearchParams({ repository })}`),
    mergeStages: (repository: string, path: string) => api<{ stages: GitMergeStages; fingerprint: string; worktreeVersion: string }>(`${base}/git-merge/stages?${new URLSearchParams({ repository, path })}`),
    resolveMerge: (repository: string, input: { path: string; resolution: "content" | "ours" | "theirs" | "delete"; content?: string; expectedVersion?: string; expectedStages: GitMergeStages; expectedFingerprint?: string }) => api<{ ok: boolean }>(`${base}/git-merge/resolve`, { method: "POST", body: json({ repository, ...input }) }),
    fileInfo: (repository: string, path: string, revision: "HEAD" | "0") => api<DiffFileInfo>(`${base}/git-text?${new URLSearchParams({ repository, path, revision, mode: "info" })}`),
    imageURL: (repository: string, path: string, revision: "HEAD" | "0") => `${base}/git-text?${new URLSearchParams({ repository, path, revision, mode: "image" })}`,
    stagePaths: (root: string, paths: string[]) => commandPaths(root, 'add', paths),
    async unstagePaths(root: string, paths: string[], restoreSupported = true) {
      if (!paths.length) return '';
      try { await command(root, 'rev-parse --verify HEAD'); }
      catch { return commandPaths(root, 'rm -r --cached', paths); }
      return commandPaths(root, restoreSupported ? 'restore --staged' : 'reset HEAD', paths);
    },
    restoreWorktreePaths: (root: string, paths: string[], restoreSupported = true) => commandPaths(root, restoreSupported ? 'restore --worktree' : 'checkout', paths),
    stage: (root: string, path?: string) => command(root, path ? `add -- ${shellQuote(path)}` : "add -A"),
    async unstage(root: string, path?: string) {
      const spec = path ? shellQuote(path) : ".";
      // An initial repository has an index but no HEAD to restore from.
      try { await command(root, "rev-parse --verify HEAD"); }
      catch { return command(root, `rm -r --cached -- ${spec}`); }
      return command(root, `restore --staged -- ${spec}`);
    },
    commit: (root: string, message: string, amend = false, stagedOnly = false) => command(root, `${stagedOnly ? "" : "add -A && "}git --no-optional-locks -C ${shellQuote(root)} --literal-pathspecs commit ${amend ? "--amend " : ""}-m ${shellQuote(message)}`),
    history: async (root: string, input: { limit?: number; skip?: number; author?: string; path?: string; message?: string; since?: string; until?: string } = {}, signal?: AbortSignal) => {
      const limit = Math.max(1, Math.min(200, input.limit || 50)), skip = Math.max(0, input.skip || 0);
      const args = ["log", `--max-count=${limit}`, `--skip=${skip}`, "--date=iso-strict", "--pretty=format:%H%x09%h%x09%an%x09%ad%x09%s"];
      if (input.author) args.push(`--author=${input.author}`);
      if (input.message) args.push(`--grep=${input.message}`);
      if (input.since) args.push(`--since=${input.since}`);
      if (input.until) args.push(`--until=${input.until}`);
      if (input.path) args.push("--", shellQuote(input.path));
      return parseGitCommits(await command(root, args.join(" "), signal));
    },
    commitFiles: async (root: string, hash: string, signal?: AbortSignal) => command(root, `diff-tree --no-commit-id --name-status -r -z ${shellQuote(hash)}`, signal).then(output => output.split("\0").filter(Boolean).reduce<Array<{ status: string; path: string }>>((items, value, index, values) => { if (/^[A-Z]\d*$/.test(value) && values[index + 1]) items.push({ status: value[0]!, path: values[index + 1]! }); return items; }, [])),
    branches: async (root: string) => parseGitBranches(await command(root, "for-each-ref --format='%(HEAD)%09%(refname)%09%(objectname:short)%09%(upstream:short)%09%(upstream:track)%09%(subject)' refs/heads refs/remotes")),
    remotes: async (root: string) => parseGitRemotes(await command(root, "remote -v")),
    async unstageFallback(root: string, path?: string, restoreSupported = true) {
      const spec = path ? shellQuote(path) : ".";
      try { await command(root, "rev-parse --verify HEAD"); }
      catch { return command(root, `rm -r --cached -- ${spec}`); }
      return command(root, restoreSupported ? `restore --staged -- ${spec}` : `reset HEAD -- ${spec}`);
    },
    switchBranch: (root: string, name: string) => command(root, `switch -- ${shellQuote(name)}`),
    switchRemoteBranch: (root: string, name: string) => command(root, `switch --track ${shellQuote(name)}`),
    fetch: (root: string, upstream?: string) => {
      const remote = upstream?.split("/", 1)[0];
      return command(root, `fetch --quiet${remote ? ` ${shellQuote(remote)}` : ""}`);
    },
    pull: (root: string) => command(root, "pull --no-rebase"),
    push: (root: string) => command(root, "push"),
    task: (root: string, action: string, input: Record<string, unknown> = {}) => api<GitTask>(`/api/hosts/${encodeURIComponent(hostID)}/agent/git-task`, {
      method: "POST", body: json({ repository: root, action, ...input }),
    }),
    taskStatus: (taskID: string) => api<GitTask>(`/api/hosts/${encodeURIComponent(hostID)}/agent/git-task/${encodeURIComponent(taskID)}`),
    discardPath: (root: string, path: string, originalPath?: string) => command(root,
      `restore --worktree --source=HEAD -- ${shellQuote(path)}${originalPath && originalPath !== path ? ` ${shellQuote(originalPath)}` : ''}`),
    taskHistory: (root: string, limit = 50, filters: { status?: string; action?: string } = {}) => {
      const query = new URLSearchParams({ repository: root, limit: String(limit) });
      if (filters.status) query.set("status", filters.status);
      if (filters.action) query.set("action", filters.action);
      return api<{ tasks: GitTask[] }>(`/api/hosts/${encodeURIComponent(hostID)}/agent/git-tasks?${query}`);
    },
    verifyTask: (root: string) => api<GitTaskVerification>(`/api/hosts/${encodeURIComponent(hostID)}/agent/git-task/verify?${new URLSearchParams({ repository: root })}`),
    cancelTask: (taskID: string) => api<{ cancelRequested: boolean; status?: GitTaskStatus; remoteState?: string }>(`/api/hosts/${encodeURIComponent(hostID)}/agent/git-task/${encodeURIComponent(taskID)}/cancel`, { method: "POST" }),
    capabilities: (root: string) => api<GitCapabilities>(`/api/hosts/${encodeURIComponent(hostID)}/agent/git-capabilities?${new URLSearchParams({ repository: root })}`),
    commitDetail: (root: string, hash: string) => api<GitCommitDetail>(`/api/hosts/${encodeURIComponent(hostID)}/agent/commit-detail?${new URLSearchParams({ repository: root, hash })}`),
  };
}
