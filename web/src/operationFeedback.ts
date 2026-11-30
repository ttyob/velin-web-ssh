export function operationLabel(key: string): string {
  if (key.startsWith('commit')) return '正在创建提交…';
  if (key.startsWith('merge:')) return '正在合并分支…';
  if (key.startsWith('switch')) return '正在切换分支…';
  return ({ fetch: '正在获取远程状态…', pull: '正在拉取最新代码…', push: '正在推送提交…', stage: '正在准备提交…', 'ai-commit': '正在生成提交说明…', 'merge-abort': '正在中止合并…', 'merge-continue': '正在完成合并…' } as Record<string, string>)[key] || '正在处理…';
}
export function operationHint(error: string): string {
  if (/conflict|冲突|unmerged|resolve.*index/i.test(error)) return '请处理冲突后继续；当前文件和提交说明已保留。';
  if (/would be overwritten|overwritten by (?:merge|checkout|pull)|local changes to the following files/i.test(error)) return '远端更新会影响本地修改；请先提交或暂存相关文件，再重新拉取。';
  if (/no tracking information|no upstream|not currently on a branch/i.test(error)) return '当前分支没有可拉取的上游；请先选择远程分支并建立跟踪关系。';
  if (/not possible to fast-forward|cannot fast-forward|non-fast-forward/i.test(error)) return '本地与远端已经分叉，无法直接快进；请执行合并或变基，再处理可能出现的冲突。';
  if (/non-fast-forward|fetch first|diverg|落后/i.test(error)) return '远程分支已有更新，请先获取远程状态并检查变更。';
  if (/authentication|permission denied|publickey|permission to .* denied|权限|认证|credential|could not read username/i.test(error)) return '请检查主机凭据、Git 远程认证、仓库地址和访问权限，然后重试。';
  if (/timed? ?out|network|connect|连接|超时|502|503|504|resolve host/i.test(error)) return '请检查主机与网络连接；可以重新连接并读取当前状态。';
  return '请查看错误详情，刷新状态后再操作；当前内容已保留。';
}
export function gitTaskFailureDetail(error?: string, output?: string) {
  const reason = (error || '').trim();
  const details = (output || '').trim();
  if (!reason) return details;
  if (!details || details.includes(reason)) return reason;
  if (/^process exited with status \d+$/i.test(reason)) return details;
  if (reason.includes(details)) return reason;
  return `${reason}\n${details}`;
}

export function gitTaskMayChangeWorktree(action: string) {
  return ['pull', 'merge', 'rebase', 'cherry-pick', 'revert', 'switch', 'checkout'].includes(action);
}

export function gitTaskHasConflict(output?: string) {
  return /(?:^|\n)\s*(?:CONFLICT|\w+ conflicts?)\b|automatic merge failed|fix conflicts|merge conflict|conflict \(content\):/i.test(output || '');
}
