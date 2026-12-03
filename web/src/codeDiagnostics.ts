import type { SyntaxNodeRef, Tree } from '@lezer/common';
import type { CodeLanguageId } from './codeLanguageDetection';

export interface EditorDiagnostic {
  from: number;
  to: number;
  severity: 'error' | 'warning' | 'info';
  message: string;
  source: string;
}
export interface DiagnosticCoverage {
  supported: boolean;
  label: string;
  detail: string;
}

const labels: Partial<Record<CodeLanguageId, string>> = {
  json: 'JSON', markdown: 'Markdown', php: 'PHP', javascript: 'JavaScript', typescript: 'TypeScript',
  python: 'Python', go: 'Go', css: 'CSS', sass: 'Sass / SCSS', xml: 'HTML / XML', c: 'C',
  cpp: 'C / C++', java: 'Java', rust: 'Rust', yaml: 'YAML',
};

export function diagnosticCoverage(language: CodeLanguageId, path: string): DiagnosticCoverage {
  if (/\.(?:jsonc|json5)$/i.test(path)) return { supported: false, label: 'JSONC / JSON5', detail: '带注释或扩展语法的 JSON 不使用严格 JSON 检查，避免误报。' };
  if (/\.(?:vue|svelte)$/i.test(path)) return { supported: false, label: labels[language] || language.toUpperCase(), detail: '组件模板的脚本方言暂不参与实时语法检查，避免把合法框架语法判成错误。' };
  const label = labels[language];
  if (!label) return { supported: false, label: language === 'plaintext' ? '纯文本' : language.toUpperCase(), detail: '当前文件类型只提供编辑和着色，不输出推测性的语法错误。' };
  return { supported: true, label, detail: `已使用 ${label} 语法解析器检查完整文档；不替代编译器类型检查或项目 lint。` };
}

function errorMessage(language: CodeLanguageId, content: string, from: number, to: number) {
  const lineStart = content.lastIndexOf('\n', Math.max(0, from - 1)) + 1;
  const nextBreak = content.indexOf('\n', to);
  const line = content.slice(lineStart, nextBreak < 0 ? content.length : nextBreak);
  if (!line.trim()) return '此处语法不完整或缺少闭合符。';
  const fragment = content.slice(from, Math.min(to, from + 40)).trim();
  return fragment ? `无法按 ${labels[language] || language} 语法解析“${fragment}”。` : `此处 ${labels[language] || language} 语法不完整。`;
}

/**
 * The Lezer PHP grammar used by CodeMirror does not recognize a by-reference
 * foreach target, so it marks the & in foreach ($list as &$item) as an error.
 * PHP supports both that form and foreach ($list as $key => &$item).
 * Remove this workaround once the parser supports by-reference foreach targets.
 */
function isPhpForeachReferenceFalsePositive(node: SyntaxNodeRef, content: string) {
  if (content.slice(node.from, node.to) !== '&') return false;
  let spec = node.node.parent;
  while (spec && spec.name !== 'ForSpec') spec = spec.parent;
  if (!spec || spec.parent?.name !== 'ForeachStatement') return false;
  return /\bas\s+(?:[\s\S]*?=>\s*)?&/.test(content.slice(spec.from, spec.to));
}

/** Converts errors from the active language parser into editor diagnostics. */
export function syntaxTreeDiagnostics(tree: Tree, content: string, language: CodeLanguageId, path: string): EditorDiagnostic[] {
  // Partial trees create temporary errors while a large document is still parsed.
  if (!diagnosticCoverage(language, path).supported || tree.length !== content.length) return [];
  const found = new Map<string, EditorDiagnostic>();
  tree.iterate({
    enter(node) {
      if (!node.type.isError) return;
      if (language === 'php' && isPhpForeachReferenceFalsePositive(node, content)) return;
      const from = Math.max(0, Math.min(content.length, node.from));
      const to = Math.max(from, Math.min(content.length, node.to));
      const key = `${from}:${to}`;
      if (!found.has(key)) found.set(key, { from, to, severity: 'error', source: '语法', message: errorMessage(language, content, from, to) });
    },
  });
  return [...found.values()].sort((left, right) => left.from - right.from || left.to - right.to).slice(0, 100);
}

export function jsonDiagnostics(content: string, path: string): EditorDiagnostic[] {
  if (!/\.json$/i.test(path)) return [];
  try { JSON.parse(content); return []; }
  catch (cause) {
    const detail = cause instanceof Error ? cause.message : 'JSON 格式无效';
    const match = /position\s+(\d+)/i.exec(detail);
    const from = match ? Math.max(0, Math.min(content.length, Number(match[1]))) : 0;
    return [{ from, to: Math.min(content.length, from + 1), severity: 'error', source: 'JSON', message: detail }];
  }
}
