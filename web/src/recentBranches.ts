export const recentBranchLimit = 8;

type RecentBranchStorage = Pick<Storage, "getItem" | "setItem">;

function validBranchName(name: unknown): name is string {
  return typeof name === "string" && Boolean(name.trim()) && name.trim() !== "HEAD" && !name.trim().startsWith("(");
}

function cleanRepository(repository: string) {
  return repository.trim().replace(/\\/g, "/").replace(/\/+$/, "") || repository.trim();
}

export function recentBranchesStorageKey(userID: string, hostID: string, repository: string) {
  return `velin-recent-branches:v2:${userID}:${hostID}:${encodeURIComponent(cleanRepository(repository))}`;
}

function legacyRecentBranchesStorageKey(userID: string, hostID: string) {
  return `velin-recent-branches:${userID}:${hostID}`;
}

export function normalizeRecentBranches(value: unknown, limit = recentBranchLimit): string[] {
  if (!Array.isArray(value)) return [];
  const result: string[] = [];
  for (const item of value) {
    if (!validBranchName(item)) continue;
    const name = item.trim();
    if (!result.includes(name)) result.push(name);
    if (result.length >= limit) break;
  }
  return result;
}

function parseRecentBranches(value: string | null) {
  try { return normalizeRecentBranches(JSON.parse(value || "[]")); } catch { return []; }
}

export function readRecentBranches(storage: RecentBranchStorage, userID: string, hostID: string, repository: string) {
  if (!cleanRepository(repository)) return [];
  const current = parseRecentBranches(storage.getItem(recentBranchesStorageKey(userID, hostID, repository)));
  if (current.length) return current;
  return parseRecentBranches(storage.getItem(legacyRecentBranchesStorageKey(userID, hostID)));
}

export function rememberRecentBranch(names: unknown, name: string, limit = recentBranchLimit) {
  const current = normalizeRecentBranches(names, limit);
  if (!validBranchName(name)) return current;
  const next = name.trim();
  return [next, ...current.filter(item => item !== next)].slice(0, limit);
}

export function writeRecentBranches(storage: RecentBranchStorage, userID: string, hostID: string, repository: string, names: unknown) {
  const next = normalizeRecentBranches(names);
  if (!cleanRepository(repository)) return next;
  try { storage.setItem(recentBranchesStorageKey(userID, hostID, repository), JSON.stringify(next)); } catch { /* Optional preference. */ }
  return next;
}
