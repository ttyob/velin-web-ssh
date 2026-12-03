import { nativeEditorValue, writeNativeEditorValue } from './nativeEditorStorage';
export type EditorIndent = 'tab' | '2' | '4' | '8';
export type EditorColorTheme = 'phpstorm' | 'inherit' | 'midnight' | 'graphite' | 'paper' | 'high-contrast';
export type EditorKeymap = 'phpstorm' | 'vscode';
export type EditorSettings = {
  fontSize: number;
  treeFontSize: number;
  colorTheme: EditorColorTheme;
  treeTextColor: string;
  treeActiveColor: string;
  wrap: boolean;
  whitespace: boolean;
  autoSave: boolean;
  foldGutter: boolean;
  activeLine: boolean;
  scrollPastEnd: boolean;
  keymap: EditorKeymap;
  completion: boolean;
  retainedEditors: number;
};
const settingsKey = 'velin-editor-preferences:v1';
export const defaultEditorSettings: EditorSettings = { fontSize: 14, treeFontSize: 13, colorTheme: 'phpstorm', treeTextColor: '', treeActiveColor: '', wrap: false, whitespace: false, autoSave: false, foldGutter: true, activeLine: true, scrollPastEnd: true, keymap: 'phpstorm', completion: true, retainedEditors: 12 };
export const editorColorThemeOptions: Array<{ id: EditorColorTheme; name: string; detail: string }> = [
  { id: 'phpstorm', name: 'PhpStorm', detail: 'Darcula 深灰与低疲劳配色' },
  { id: 'inherit', name: '跟随界面', detail: '沿用当前界面主题' },
  { id: 'midnight', name: '深海蓝', detail: '冷色背景与柔和语法色' },
  { id: 'graphite', name: '石墨', detail: '中性深灰与低刺激配色' },
  { id: 'paper', name: '纸白', detail: '明亮背景与深色代码' },
  { id: 'high-contrast', name: '高对比', detail: '深黑背景与明亮语法色' },
];
const validColor = (value: unknown) => typeof value === 'string' && (/^#[0-9a-f]{6}$/i.test(value) || value === '') ? value : '';
export function detectIndent(content: string): EditorIndent {
  const lines = content.split(/\r?\n/).filter(line => /^\s+\S/.test(line)).slice(0, 200);
  if (lines.filter(line => line.startsWith('\t')).length > lines.length / 2) return 'tab';
  const widths = lines.map(line => /^ +(?=\S)/.exec(line)?.[0].length || 0).filter(width => width > 0);
  return widths.some(width => width % 4 !== 0) ? '2' : widths.length && Math.min(...widths) >= 8 ? '8' : '4';
}
export function withLineEnding(content: string, ending: 'LF' | 'CRLF') { return content.replace(/\r\n|\r|\n/g, ending === 'CRLF' ? '\r\n' : '\n'); }

export function loadEditorSettings(): EditorSettings {
  try {
    const value = JSON.parse(nativeEditorValue(settingsKey) ?? localStorage.getItem(settingsKey) ?? '{}') as Partial<EditorSettings>;
    return {
      fontSize: typeof value.fontSize === 'number' && value.fontSize >= 10 && value.fontSize <= 24 ? value.fontSize : defaultEditorSettings.fontSize,
      treeFontSize: typeof value.treeFontSize === 'number' && value.treeFontSize >= 10 && value.treeFontSize <= 20 ? value.treeFontSize : defaultEditorSettings.treeFontSize,
      colorTheme: editorColorThemeOptions.some(option => option.id === value.colorTheme) ? value.colorTheme! : defaultEditorSettings.colorTheme,
      treeTextColor: validColor(value.treeTextColor),
      treeActiveColor: validColor(value.treeActiveColor),
      wrap: typeof value.wrap === 'boolean' ? value.wrap : defaultEditorSettings.wrap,
      whitespace: typeof value.whitespace === 'boolean' ? value.whitespace : defaultEditorSettings.whitespace,
      autoSave: typeof value.autoSave === 'boolean' ? value.autoSave : defaultEditorSettings.autoSave,
      foldGutter: typeof value.foldGutter === 'boolean' ? value.foldGutter : defaultEditorSettings.foldGutter,
      activeLine: typeof value.activeLine === 'boolean' ? value.activeLine : defaultEditorSettings.activeLine,
      scrollPastEnd: typeof value.scrollPastEnd === 'boolean' ? value.scrollPastEnd : defaultEditorSettings.scrollPastEnd,
      keymap: value.keymap === 'vscode' || value.keymap === 'phpstorm' ? value.keymap : defaultEditorSettings.keymap,
      completion: typeof value.completion === 'boolean' ? value.completion : defaultEditorSettings.completion,
      retainedEditors: typeof value.retainedEditors === 'number' && value.retainedEditors >= 4 && value.retainedEditors <= 24 ? Math.round(value.retainedEditors) : defaultEditorSettings.retainedEditors,
    };
  } catch { return { ...defaultEditorSettings }; }
}

export function saveEditorSettings(value: EditorSettings) {
  localStorage.setItem(settingsKey, JSON.stringify(value));
  void writeNativeEditorValue(settingsKey, JSON.stringify(value)).catch(() => undefined);
}
