import io, re

path = 'web/src/components/CodeWorkspace.vue'
src = io.open(path, encoding='utf-8').read()


def sub(old, new, count=1):
    global src
    got = src.count(old)
    if got != count:
        raise SystemExit('match=%d for %r' % (got, old[:90]))
    src = src.replace(old, new, count)


def cut(start_marker, end_marker, new, keep_end=False):
    global src
    if src.count(start_marker) != 1:
        raise SystemExit('marker count %d: %r' % (src.count(start_marker), start_marker[:70]))
    start = src.index(start_marker)
    end = src.index(end_marker, start)
    if keep_end:
        src = src[:start] + new + src[end:]
    else:
        end += len(end_marker)
        src = src[:start] + new + src[end:]


# 1. Drop the duplicate type alias and let the earlier declaration stand.
sub('type CommitAction = "commit" | "push" | "sync";\nasync function commit(', 'async function commit(')

# 2. Default-action preference: remember the choice, otherwise follow the branch state.
sub('''type CommitAction = "commit" | "push" | "sync";
const commitActionKey = "velin-commit-action:" + (useAuthStore().user?.id || "local") + ":" + props.host.id;
function loadCommitAction(): CommitAction {
  try { const value = localStorage.getItem(commitActionKey); return value === "push" || value === "sync" ? value : "commit"; }
  catch { return "commit"; }
}
const commitPrimaryAction = ref<CommitAction>(loadCommitAction());
function setCommitPrimaryAction(action: CommitAction) {
  commitPrimaryAction.value = action;
  try { localStorage.setItem(commitActionKey, action); } catch { /* Optional preference. */ }
}''', '''type CommitAction = "commit" | "push" | "sync";
const commitActionKey = "velin-commit-action:" + (useAuthStore().user?.id || "local") + ":" + props.host.id;
function loadCommitAction(): CommitAction | "" {
  try { const value = localStorage.getItem(commitActionKey); return value === "commit" || value === "push" || value === "sync" ? value : ""; }
  catch { return ""; }
}
const commitActionOverride = ref<CommitAction | "">(loadCommitAction());
// Branches without an upstream default to "commit and publish" so the first push
// never fails with Git's "no upstream branch" hint.
const commitPrimaryAction = computed<CommitAction>(() => commitActionOverride.value || (gitStatus.value && !gitStatus.value.tracking && gitStatus.value.branch && gitStatus.value.branch !== "HEAD" ? "push" : "commit"));
function setCommitPrimaryAction(action: CommitAction) {
  commitActionOverride.value = action;
  try { localStorage.setItem(commitActionKey, action); } catch { /* Optional preference. */ }
}''')

# 3. Push helper + primary/menu handlers.
sub('''function commitPrimary() {
  commitDropdown.value?.handleClose();
  if (gitStatus.value?.behind) void sync("pull");
  else void commit();
}
function commitMenuAction(action: CommitAction) { commitDropdown.value?.handleClose(); void commit(action); }''', '''const commitActionLabel = computed(() => commitPrimaryAction.value === "push" ? "提交并推送" : commitPrimaryAction.value === "sync" ? "提交并同步" : commitScope.value === 'staged' ? "提交暂存内容" : "提交全部");
const commitPrimaryLabel = computed(() => gitBusy.value.startsWith("commit") ? "正在提交…" : commitActionLabel.value);
const commitPrimaryHint = computed(() => {
  if (gitStatus.value?.behind) return "本地分支落后 " + gitStatus.value.behind + " 个提交，提交前会先提示拉取最新代码";
  const scope = commitScope.value === 'staged' ? "提交 " + stagedChanges.value.length + " 个已暂存文件" : "暂存全部 " + changes.value.length + " 个更改并提交";
  if (!gitStatus.value?.tracking) return scope + (commitPrimaryAction.value === "commit" ? "；当前分支没有上游，可在下拉中选择“提交并推送”发布分支" : "，并自动发布到远程分支");
  return scope + (commitPrimaryAction.value === "push" ? "，完成后推送到上游" : commitPrimaryAction.value === "sync" ? "，完成后先拉取再推送" : "，仅创建提交");
});
const commitActionsDisabled = computed(() => !commitCandidates.value.length || !commitMessage.value.trim() || !!conflicts.value.length || !!gitBusy.value || !!fullGitBusy.value || !!fileMutationBusy.value || gitLoading.value || (gitStatus.value?.behind || 0) > 0);
function syncRemoteName() {
  const names = workspaceRemotes.value.map(remote => remote.name);
  return names.includes("origin") ? "origin" : names[0] || "origin";
}
function pushTaskInput(): Record<string, unknown> {
  const status = gitStatus.value;
  if (!status?.branch || status.branch === "HEAD" || status.tracking) return {};
  return { remote: syncRemoteName(), branch: status.branch };
}
function commitPrimary() {
  commitDropdown.value?.handleClose();
  void commit(commitPrimaryAction.value);
}
function commitMenuAction(action: CommitAction) {
  commitDropdown.value?.handleClose();
  if (action !== "commit" && action !== "push" && action !== "sync") return;
  setCommitPrimaryAction(action);
  void commit(action);
}''')

sub('await runGitTask("push", {}, "提交已创建，正在推送…");', 'await runGitTask("push", pushTaskInput(), "提交已创建，正在推送…");')

# 4. Routine confirmations out of pull/push.
src2, hits = re.subn(r'  try \{\n    const hasLocalChanges = Boolean\(gitStatus\.value\?\.changes\.length\);\n    await ElMessageBox\.confirm\(.*?\);\n  \} catch \{ return; \}\n', '', src, count=1, flags=re.S)
if hits != 1:
    raise SystemExit('confirm block hits=%d' % hits)
src = src2

sub('await runGitTask(direction, {}, direction === "pull" ? "正在拉取更新…" : "正在推送提交…");',
    'await runGitTask(direction, direction === "push" ? pushTaskInput() : {}, direction === "pull" ? "正在拉取更新…" : "正在推送提交…");')

# 5. One toolbar button that decides between pull, push and fetch.
sub('''function toggleGitChangeView() {''', '''async function syncAll() {
  const status = gitStatus.value;
  if (!status) return;
  if (status.behind) { await sync("pull"); return; }
  if (status.ahead || (!status.tracking && status.branch && status.branch !== "HEAD")) { await sync("push"); return; }
  if (!status.tracking) return ElMessage.warning("当前分支没有上游分支，请先发布分支或在 Git 管理中设置远程仓库");
  await gitOperation("fetch", () => runGitTask("fetch", {}, "正在获取远程更新…"), "已获取远程更新");
}
function toggleGitChangeView() {''')

sub('''<button aria-label="拉取更新" :title="gitStatus?.tracking ? `从 ${gitStatus.tracking} 拉取更新` : '当前分支没有上游分支'" :disabled="!gitStatus?.tracking || gitLoading || !!gitBusy || fullGitBusy || fileMutationBusy" @click="sync('pull')"><CloudDownload :size="15" /></button>''',
    '''<button aria-label="同步远程" :title="gitStatus?.behind ? '拉取 ' + gitStatus.behind + ' 个提交' : gitStatus?.ahead ? '推送 ' + gitStatus.ahead + ' 个提交' : !gitStatus?.tracking ? '发布当前分支到远程' : '抓取远程更新'" :disabled="!repository || gitLoading || !!gitBusy || fullGitBusy || fileMutationBusy" @click="syncAll"><RefreshCw :size="15" /></button>''')

cut('<div class="code-scm-sync" role="group" aria-label="Git 同步">', '</div>',
    '''<div class="code-scm-sync" role="group" aria-label="Git 同步"><button v-if="gitStatus.behind" aria-label="拉取 Git 更新" title="拉取最新代码" :disabled="gitLoading || !!gitBusy || fullGitBusy || fileMutationBusy" @click.stop="sync('pull')"><CloudDownload :size="14" /><span>拉取 {{ gitStatus.behind }}</span></button><button v-if="gitStatus.ahead || (!gitStatus.tracking && gitStatus.branch && gitStatus.branch !== 'HEAD')" aria-label="推送 Git 提交" :title="gitStatus.tracking ? '推送提交' : '发布当前分支并自动设置上游'" :disabled="gitLoading || !!gitBusy || fullGitBusy || fileMutationBusy" @click.stop="sync('push')"><Upload :size="14" /><span>{{ gitStatus.ahead ? '推送 ' + gitStatus.ahead : '发布分支' }}</span></button><button v-if="gitStatus.tracking && !gitStatus.ahead && !gitStatus.behind" class="code-scm-synced" aria-label="抓取远程更新" title="分支已同步，点击抓取远程更新" :disabled="gitLoading || !!gitBusy || fullGitBusy || fileMutationBusy" @click.stop="syncAll"><Check :size="12" /><span>已同步</span></button></div>''')

# 6. Split commit button with a remembered default action.
cut('<div class="code-commit-actions">', '</el-dropdown></div>',
    '''<div class="code-commit-actions"><button class="code-commit-button" :aria-label="commitPrimaryLabel" :title="commitPrimaryHint" :disabled="commitActionsDisabled" @click="commitPrimary"><Check :size="14" />{{ commitPrimaryLabel }}</button><el-dropdown ref="commitDropdown" trigger="click" placement="bottom-end" :disabled="commitActionsDisabled" @command="commitMenuAction"><button class="code-commit-menu-button" aria-label="更多提交操作" title="更多提交操作" :disabled="commitActionsDisabled"><ChevronDown :size="14" /></button><template #dropdown><el-dropdown-menu class="code-commit-menu"><el-dropdown-item command="commit" :disabled="!commitCandidates.length">{{ commitPrimaryAction === 'commit' ? '✓ ' : '' }}提交{{ commitScope === 'staged' ? '暂存内容' : '全部' }}</el-dropdown-item><el-dropdown-item command="push" :disabled="!commitCandidates.length">{{ commitPrimaryAction === 'push' ? '✓ ' : '' }}提交并推送</el-dropdown-item><el-dropdown-item command="sync" :disabled="!commitCandidates.length">{{ commitPrimaryAction === 'sync' ? '✓ ' : '' }}提交并同步</el-dropdown-item><el-dropdown-item divided disabled>选择后会记住默认操作</el-dropdown-item></el-dropdown-menu></template></el-dropdown></div>''')

# 7. Merge remote-tracking branches directly.
sub('''    if (item.remote) {
      await ElMessage.warning("远程跟踪分支不能直接作为本地分支合并。请先切换或创建对应的本地分支后再合并。");
      return;
    }
''', '')

# 8. Switch = switch + fetch + fast-forward, with an opt-in stash for local changes.
cut('async function switchWorkspaceBranch(item: GitBranchInfo) {', '\nfunction rememberWorkspaceBranch(name: string) {',
    '''async function switchWorkspaceBranch(item: GitBranchInfo, mode: "sync" | "plain" = "sync") {
  if (item.current || gitBusy.value || fullGitBusy.value || fileMutationBusy.value) return;
  if (dirtyDocuments.value.length) { ElMessage.warning("请先保存或关闭未保存的文件，再切换分支"); return; }
  const localName = item.remote ? item.name.slice(item.name.indexOf("/") + 1) : item.name;
  const existing = item.remote ? localBranches.value.find(branch => branch.name === localName || branch.upstream === item.name) : undefined;
  const targetName = existing?.name || localName;
  const changeCount = mode === "sync" ? (gitStatus.value?.changes.length || 0) : 0;
  if (changeCount) {
    try {
      await ElMessageBox.confirm(
        "工作区有 " + changeCount + " 个未提交修改。切换前会自动暂存，更新目标分支后再恢复；恢复冲突时暂存记录会保留。",
        "切换并同步 " + targetName,
        { confirmButtonText: "暂存并切换", cancelButtonText: "取消", closeOnClickModal: false },
      );
    } catch { return; }
  }
  branchPopoverOpen.value = false;
  let stashMessage = "";
  let switched = false;
  await gitOperation(
    "switch-branch",
    async () => {
      const root = repository.value;
      if (!root) return false;
      const capabilities = await git.capabilities(root).catch(() => undefined);
      const fallback = capabilities?.capabilities.switch === false;
      try {
        if (changeCount) {
          stashMessage = "Velin 编辑器：切换到 " + targetName + " 前自动暂存 " + new Date().toISOString();
          gitProgress.value = "正在暂存工作区修改…";
          await runGitTask("stash", { message: stashMessage }, "正在暂存工作区修改…");
        }
        await runGitTask(fallback ? "checkout" : "switch", item.remote && !existing ? { branch: item.name, track: true } : { branch: existing?.name || item.name }, "正在切换到 " + targetName + "…");
        switched = true;
        if (mode !== "sync") return;
        updateGitStatus(await git.status(root));
        if (!workspaceRemotes.value.length) return;
        gitProgress.value = "正在获取 " + targetName + " 的远程更新…";
        try { await runGitTask("fetch", {}, "正在获取 " + targetName + " 的远程更新…"); }
        catch { return; }
        const current = await git.status(root);
        updateGitStatus(current);
        if (current.tracking && current.behind > 0) await runGitTask("pull", {}, "正在更新 " + targetName + "…");
      } catch (error) {
        if (stashMessage) throw new Error("切换分支未完成，本地修改已保存在 Git Stash“" + stashMessage + "”中，可在终端使用 git stash list 查看。\n" + message(error));
        throw error;
      }
    },
    mode === "sync" ? "已切换到 " + targetName + " 并同步最新代码" : "已切换到 " + targetName,
  );
  if (switched && stashMessage) {
    if (conflicts.value.length) {
      ElMessage.warning("已切换分支，但工作区存在冲突。本地修改保留在 Git Stash“" + stashMessage + "”中。");
    } else {
      gitProgress.value = "正在恢复暂存的工作区修改…";
      try { await runGitTask("stash-pop", {}, "正在恢复暂存的工作区修改…"); }
      catch (popError) {
        updateGitStatus(await git.status(repository.value));
        pendingGitConflict = conflicts.value[0];
        ElMessage.error("已切换分支，但恢复本地修改时发生冲突。Git Stash“" + stashMessage + "”仍保留，修改没有丢失。\n" + message(popError));
      }
    }
  }
  await loadBranches();
}
''', keep_end=True)

sub("if (action === 'switch') { await switchWorkspaceBranch(item); return; }",
    "if (action === 'switch') { await switchWorkspaceBranch(item, 'plain'); return; }\n  if (action === 'switch-sync') { await switchWorkspaceBranch(item, 'sync'); return; }")

sub("async function runBranchMenu(action: 'switch' | 'create' | 'merge' | 'delete') {",
    "async function runBranchMenu(action: 'switch' | 'switch-sync' | 'create' | 'merge' | 'delete') {")

sub("async function branchMenuAction(action: 'switch' | 'create' | 'merge' | 'delete') {",
    "async function branchMenuAction(action: 'switch' | 'switch-sync' | 'create' | 'merge' | 'delete') {")

sub('''<button role="menuitem" :disabled="branchMenu.item.current || !!gitBusy || fullGitBusy || fileMutationBusy" @click="branchMenuAction('switch')"><GitBranch :size="14" /><span>切换到此分支</span></button>''',
    '''<button role="menuitem" :disabled="branchMenu.item.current || !!gitBusy || fullGitBusy || fileMutationBusy" @click="branchMenuAction('switch')"><GitBranch :size="14" /><span>仅切换到此分支</span></button>
                <button role="menuitem" :disabled="branchMenu.item.current || !!gitBusy || fullGitBusy || fileMutationBusy" @click="branchMenuAction('switch-sync')"><CloudDownload :size="14" /><span>切换并同步最新代码</span></button>''')

io.open(path, 'w', encoding='utf-8').write(src)
print('patched', len(src))
