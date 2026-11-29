import type { CodeLanguageId } from './codeLanguageDetection';

export type FormatState = { configured: boolean; engine: 'JSON' | 'Prettier' | 'Markdown' | 'Built-in'; displayName: string; parser?: string; plugins?: string[]; tabWidth?: number; reason?: string };

export function formatterState(language: CodeLanguageId, indent: string | undefined): FormatState {
  const tabWidth = indent === 'tab' ? 4 : Number(indent || 4) || 4;
  if (language === 'json') return { configured: true, engine: 'JSON', displayName: '内置 JSON 格式器', tabWidth };
  if (['javascript', 'typescript', 'css', 'sass', 'xml', 'markdown', 'yaml'].includes(language)) return { configured: true, engine: 'Prettier', displayName: 'Prettier（浏览器版）', tabWidth, plugins: ['babel', 'estree', 'markdown', 'postcss', 'html', 'yaml'] };
  return { configured: false, engine: 'Built-in', displayName: '无可用格式器', tabWidth, reason: `暂不支持自动格式化 ${language === 'plaintext' ? '纯文本' : language.toUpperCase()} 文件` };
}

function lineIndent(line: string) { return (/^[\t ]*/.exec(line)?.[0] || '').replaceAll('\t', '    ').length; }

export function formatJsonFallback(content: string, tabWidth: number) {
  const parsed = JSON.parse(content);
  return JSON.stringify(parsed, null, tabWidth === 4 ? 2 : 4);
}

export function formatYamlFallback(content: string, tabWidth: number) {
  const unit = ' '.repeat(tabWidth);
  const stack: number[] = [];
  return content.replace(/\r\n?/g, '\n').split('\n').map(raw => {
    if (!raw.trim()) return '';
    const indent = Math.min(lineIndent(raw), 80);
    const level = Math.max(0, Math.round(indent / 2));
    stack[level] = level;
    return unit.repeat(level) + raw.trimStart();
  }).join('\n');
}

export async function formatCode(content: string, path: string, language: CodeLanguageId, indent: string | undefined) {
  const state = formatterState(language, indent);
  if (!state.configured) throw new Error(state.reason || '当前文件类型没有可用的格式化器');
  if (language === 'json') return formatJsonFallback(content, state.tabWidth || 4) + (content.endsWith('\n') ? '\n' : '');
  const [{ format }, babel, estree, markdown, postcss, html, yaml] = await Promise.all([
    import('prettier/standalone'), import('prettier/plugins/babel'), import('prettier/plugins/estree'),
    import('prettier/plugins/markdown'), import('prettier/plugins/postcss'), import('prettier/plugins/html'), import('prettier/plugins/yaml'),
  ]);
  const parser = language === 'typescript' ? 'typescript' : language === 'javascript' ? 'babel-ts' : language === 'markdown' ? 'markdown' : language === 'xml' ? 'html' : language === 'yaml' ? 'yaml' : language === 'sass' ? path.toLowerCase().endsWith('.sass') ? 'sass' : 'scss' : language === 'css' ? 'css' : undefined;
  if (!parser) throw new Error('当前文件类型没有可用的格式化器');
  return format(content, { parser, plugins: [babel, estree, markdown, postcss, html, yaml], filepath: path, tabWidth: state.tabWidth || 4, useTabs: indent === 'tab', printWidth: 100, endOfLine: content.includes('\r\n') ? 'crlf' : 'lf' });
}

export function formatterAvailable(language: CodeLanguageId) { return formatterState(language, '4').configured; }
