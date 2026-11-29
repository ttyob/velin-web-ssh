export type ProblemSeverity = 'error' | 'warning' | 'info';
export type ProblemSource = '语法' | 'JSON' | '保存' | '读取' | '格式化' | 'Git' | 'AI 分析' | '远程文件';

export interface CodeProblem {
  id: string;
  path: string;
  line: number;
  column: number;
  severity: ProblemSeverity;
  message: string;
  source: ProblemSource;
  from?: number;
  to?: number;
}

export type ProblemFilter = 'all' | 'current';

export function problemFromOffset(content: string, path: string, from: number, severity: ProblemSeverity, message: string, source: ProblemSource, id: string, to = from): CodeProblem {
  const safe = Math.max(0, Math.min(content.length, from));
  const before = content.slice(0, safe);
  const lines = before.split('\n');
  return { id, path, line: lines.length, column: (lines.at(-1)?.length || 0) + 1, severity, message, source, from: safe, to: Math.max(safe + 1, Math.min(content.length, to)) };
}

export function sortProblems(items: CodeProblem[]) {
  const severity = { error: 0, warning: 1, info: 2 };
  return [...items].sort((left, right) => left.path.localeCompare(right.path) || left.line - right.line || left.column - right.column || severity[left.severity] - severity[right.severity]);
}

export function countProblems(items: CodeProblem[]) {
  return items.reduce((result, item) => { result[item.severity]++; return result; }, { error: 0, warning: 0, info: 0 });
}
