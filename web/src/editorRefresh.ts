export type RefreshEnvironment = {
  online: boolean;
  visible: boolean;
  failures: number;
  idleMilliseconds: number;
};

export const activeRefreshDelay = 8_000;
export const idleRefreshDelay = 30_000;
export const hiddenRefreshDelay = 60_000;

export function nextRefreshDelay({ online, visible, failures, idleMilliseconds }: RefreshEnvironment) {
  if (!online) return Number.POSITIVE_INFINITY;
  if (!visible) return hiddenRefreshDelay;
  if (failures > 0) return Math.min(45_000, activeRefreshDelay + failures * 5_000);
  if (idleMilliseconds >= 60_000) return idleRefreshDelay;
  return activeRefreshDelay;
}

export function isNetworkFailure(error: unknown) {
  if (error instanceof TypeError) return true;
  const value = error instanceof Error ? error.message : String(error || '');
  return /failed to fetch|network|offline|connection (?:reset|refused|closed)|socket|timed? ?out|networkerror|连接|超时|断线/i.test(value);
}

export function refreshStatusLabel(online: boolean, failures: number, error = '') {
  if (!online) return '网络已断开，恢复连接后会自动刷新';
  if (failures > 0) return error ? `远程刷新失败：${error}` : '远程连接暂时不可用，正在自动重试';
  return '';
}
