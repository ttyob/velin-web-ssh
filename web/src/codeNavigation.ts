import type { CodeLanguageId } from './codeLanguageDetection';

export interface NavigationLocation { path: string; line: number; column: number; }
export interface ImportTarget { path: string; line: number; column: number; specifier: string; }

function parentPath(path: string) { return path.replace(/\/+$/, '').split('/').slice(0, -1).join('/') || '/'; }
function pathWithin(root: string, name: string) { return root === name || name.startsWith(`${root.replace(/\/$/, '')}/`); }

function normalize(path: string) {
  const absolute = path.startsWith('/');
  const parts: string[] = [];
  for (const part of path.replaceAll('\\', '/').split('/')) {
    if (!part || part === '.') continue;
    if (part === '..') parts.pop(); else parts.push(part);
  }
  return `${absolute ? '/' : ''}${parts.join('/')}`;
}
const sourceExtensions = ['', '.ts', '.tsx', '.js', '.jsx', '.mjs', '.cjs', '.vue', '.py', '.go', '.php', '.json'];
const indexFiles = ['index.ts', 'index.tsx', 'index.js', 'index.jsx', 'index.vue', '__init__.py'];

export function resolveImportCandidates(root: string, fromPath: string, specifier: string, files: Array<{ path: string }>): string[] {
  if (/^(?:[a-z]+:|#)/i.test(specifier)) return [];
  let base = '';
  if (specifier === '.' || specifier === '..' || specifier.startsWith('./') || specifier.startsWith('../')) base = normalize(`${parentPath(fromPath)}/${specifier}`);
  else if (specifier.startsWith('@/')) base = normalize(`${root}/${specifier.slice(2)}`);
  else if (specifier.startsWith('~/')) base = normalize(`${root}/${specifier.slice(2)}`);
  else if (specifier.startsWith('/')) base = normalize(specifier);
  else return [];
  const known = new Map(files.map(file => [normalize(file.path), file.path]));
  const candidates = [...sourceExtensions.map(extension => `${base}${extension}`), ...indexFiles.map(name => `${base}/${name}`)];
  return [...new Set(candidates.map(path => known.get(normalize(path))).filter((path): path is string => Boolean(path)))];
}


export function importsInFile(content: string, language: CodeLanguageId, path: string): Array<{ specifier: string; line: number; column: number }> {
  const lines = content.split(/\r?\n/);
  const result: Array<{ specifier: string; line: number; column: number }> = [];
  const patterns: RegExp[] = [];
  if (['javascript', 'typescript', 'sass'].includes(language)) patterns.push(/(?:import\s+(?:[^'"]+\s+from\s+)?|export\s+[^'"]+\s+from\s+|require\s*\(\s*)['"]([^'"]+)['"]/);
  if (language === 'python') patterns.push(/^\s*(?:from\s+([.\w]+)\s+import\b|import\s+([.\w]+))/);
  if (language === 'go') patterns.push(/^\s*(?:import\s+)?(?:\w+\s+)?['"]([^'"]+)['"]/);
  if (language === 'php') patterns.push(/(?:require|include)(?:_once)?\s*\(?\s*['"]([^'"]+)['"]/i);
  lines.forEach((line, index) => {
    for (const pattern of patterns) {
      const match = pattern.exec(line);
      const specifier = match?.[1] || match?.[2];
      if (!specifier) continue;
      result.push({ specifier, line: index + 1, column: Math.max(1, (match?.index || 0) + 1) });
      break;
    }
  });
  return result.slice(0, 200);
}

export interface ImportAtOffset extends ImportTarget { start: number; end: number; }

export function importAtOffset(content: string, language: CodeLanguageId, path: string, offset: number): ImportAtOffset | undefined {
  const safeOffset = Math.max(0, Math.min(content.length, offset));
  const lineOffsets = [0];
  for (let index = 0; index < content.length; index++) if (content[index] === '\n') lineOffsets.push(index + 1);
  for (const item of importsInFile(content, language, path)) {
    const lineStart = lineOffsets[item.line - 1];
    if (lineStart === undefined) continue;
    const lineEnd = content.indexOf('\n', lineStart);
    const before = content.slice(lineStart, lineEnd < 0 ? content.length : lineEnd);
    const local = before.indexOf(item.specifier);
    if (local < 0) continue;
    const specifierStart = lineStart + local, specifierEnd = specifierStart + item.specifier.length;
    const target = { path, line: item.line, column: specifierStart - lineStart + 1, specifier: item.specifier, start: specifierStart, end: specifierEnd };
    if (safeOffset >= specifierStart && safeOffset <= specifierEnd) return target;
  }
  return undefined;
}

const wordPattern = /^[A-Za-z_$][\w$]*$/;
export function validSymbolWord(word: string) { return wordPattern.test(word); }

export function exactSymbolPattern(word: string) { return new RegExp(`(?<![A-Za-z0-9_$])${word.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}(?![A-Za-z0-9_$])`); }

export function bestDefinition(word: string, activePath: string, fileSymbols: Array<{ name: string; line: number; column: number }>, projectSymbols: Array<{ name: string; line: number; column: number; path: string }>): NavigationLocation | undefined {
  const local = fileSymbols.find(symbol => symbol.name === word);
  if (local) return { path: activePath, line: local.line, column: local.column };
  const candidates = projectSymbols.filter(symbol => symbol.name === word);
  const score = (candidate: { path: string }) => {
    const activeDirectory = parentPath(activePath);
    if (candidate.path === activePath) return 0;
    if (parentPath(candidate.path) === activeDirectory) return 1;
    if (pathWithin(activeDirectory, candidate.path)) return 2;
    return 3;
  };
  const best = candidates.sort((left, right) => score(left) - score(right) || left.path.localeCompare(right.path))[0];
  return best ? { path: best.path, line: best.line, column: best.column } : undefined;
}
