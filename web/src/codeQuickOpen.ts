import { fileName, relativeRemotePath } from './remoteFiles';

type QuickOpenFile = { path: string };

function subsequenceScore(value: string, query: string) {
  let index = 0, score = 0, previous = -2;
  for (const character of query) {
    index = value.indexOf(character, index);
    if (index < 0) return -1;
    if (index === previous + 1) score += 4;
    previous = index;
    index++;
  }
  return score;
}

export function quickOpenScore(file: QuickOpenFile, query: string, root: string, recentIndex = -1) {
  const path = relativeRemotePath(root, file.path).toLowerCase();
  const base = fileName(file.path).toLowerCase();
  const normalized = query.trim().toLowerCase();
  let score = recentIndex >= 0 ? Math.max(0, 30 - recentIndex) : 0;
  if (!normalized) return score + (recentIndex >= 0 ? 30 : 0);
  if (base === normalized) score += 1000;
  else if (base.startsWith(normalized)) score += 700;
  else if (base.includes(normalized)) score += 520;
  else if (path.includes(normalized)) score += 360;
  else {
    const baseFuzzy = subsequenceScore(base, normalized);
    const pathFuzzy = subsequenceScore(path, normalized);
    if (baseFuzzy < 0 && pathFuzzy < 0) return -1;
    score += Math.max(baseFuzzy * 4, pathFuzzy + 80);
  }
  return score - Math.min(path.length, 160) / 100;
}

export function rankQuickOpen<T extends QuickOpenFile>(files: T[], query: string, root: string, recentPaths: string[] = [], limit = 80) {
  const recent = new Map(recentPaths.map((path, index) => [path, index]));
  return files.map(file => ({ file, score: quickOpenScore(file, query, root, recent.get(file.path) ?? -1) }))
    .filter(item => item.score >= 0)
    .sort((left, right) => right.score - left.score || relativeRemotePath(root, left.file.path).localeCompare(relativeRemotePath(root, right.file.path)))
    .slice(0, limit)
    .map(item => item.file);
}
