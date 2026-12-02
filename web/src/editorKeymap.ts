export type EditorKeymap = 'phpstorm' | 'vscode';
export type EditorShortcutAction =
  | 'save' | 'save-all' | 'format' | 'command-palette' | 'quick-open' | 'recent-files'
  | 'definition' | 'references' | 'project-search' | 'files-panel' | 'problems-panel'
  | 'git-panel' | 'build-panel' | 'outline' | 'terminal' | 'next-tab' | 'previous-tab' | 'close-tab'
  | 'reopen-tab' | 'markdown-preview' | 'next-problem' | 'previous-problem';

type KeyboardInput = Pick<KeyboardEvent, 'code' | 'key' | 'ctrlKey' | 'metaKey' | 'shiftKey' | 'altKey'>;

function isMac() {
  if (typeof navigator === 'undefined') return false;
  return /Mac|iPhone|iPad|iPod/.test(navigator.platform || navigator.userAgent);
}

const shortcuts: Record<EditorKeymap, Partial<Record<EditorShortcutAction, string>>> = {
  phpstorm: {
    save: 'Mod+S', 'save-all': 'Mod+Shift+S', format: 'Mod+Alt+L', 'command-palette': 'Mod+Shift+A',

    'quick-open': 'Mod+Shift+N', 'recent-files': 'Mod+E', definition: 'Mod+B', references: 'Shift+F12',
    'project-search': 'Mod+Shift+F', 'files-panel': 'Alt+1', 'problems-panel': 'Alt+6', 'git-panel': 'Alt+9', 'build-panel': 'Mod+Shift+B',
    outline: 'Mod+F12', terminal: 'Mod+`', 'next-tab': 'Mod+Tab', 'previous-tab': 'Mod+Shift+Tab',
    'close-tab': 'Mod+W', 'reopen-tab': 'Mod+Shift+T', 'markdown-preview': 'Mod+Shift+V',
    'next-problem': 'F8', 'previous-problem': 'Shift+F8',
  },
  vscode: {
    save: 'Mod+S', 'save-all': 'Mod+K S', format: 'Shift+Alt+F', 'command-palette': 'Mod+Shift+P',
    'quick-open': 'Mod+P', 'recent-files': 'Mod+R', definition: 'F12', references: 'Shift+F12',
    'project-search': 'Mod+Shift+F', 'files-panel': 'Mod+Shift+E', 'problems-panel': 'Mod+Shift+M',
    'git-panel': 'Mod+Shift+G', 'build-panel': 'Mod+Shift+B', outline: 'Mod+Shift+O', terminal: 'Mod+`', 'next-tab': 'Mod+Tab',
    'previous-tab': 'Mod+Shift+Tab', 'close-tab': 'Mod+W', 'reopen-tab': 'Mod+Shift+T',
    'markdown-preview': 'Mod+Shift+V', 'next-problem': 'F8', 'previous-problem': 'Shift+F8',
  },
};

export function shortcutFor(action: EditorShortcutAction, keymap: EditorKeymap) {
  const value = shortcuts[keymap][action] || '';
  return isMac() ? value.replaceAll('Mod+', 'Cmd+') : value.replaceAll('Mod+', 'Ctrl+');
}

function normalizedParts(input: KeyboardInput) {
  const parts: string[] = [];
  if (input.ctrlKey) parts.push('Ctrl');
  if (input.metaKey) parts.push('Meta');
  if (input.shiftKey) parts.push('Shift');
  if (input.altKey) parts.push('Alt');
  parts.push(input.code === 'Backquote' ? '`' : input.code.startsWith('Key') ? input.code.slice(3) : input.code.startsWith('Digit') ? input.code.slice(5) : input.code);
  return parts;
}

function shortcutParts(shortcut: string) {
  return shortcut.split('+').map(part => part === 'Mod' ? (isMac() ? 'Meta' : 'Ctrl') : part);
}

function matches(input: KeyboardInput, shortcut: string) {
  const expected = shortcut.split(' ');
  if (expected.length !== 1) return false;
  const actual = normalizedParts(input);
  const wanted = shortcutParts(expected[0]);
  return wanted.length === actual.length && wanted.every(part => actual.includes(part));
}

export function editorShortcutPrefix(input: KeyboardInput, keymap: EditorKeymap) {
  for (const shortcut of Object.values(shortcuts[keymap])) {
    if (!shortcut?.includes(' ')) continue;
    const prefix = shortcut.split(' ')[0];
    if (prefix && matches(input, prefix)) return prefix;
  }
  return undefined;
}

export function editorShortcutChordAction(input: KeyboardInput, keymap: EditorKeymap, prefix: string): EditorShortcutAction | undefined {
  const suffix = input.code === 'Backquote' ? '`' : input.code.startsWith('Key') ? input.code.slice(3) : input.code.startsWith('Digit') ? input.code.slice(5) : input.code;
  if (input.ctrlKey || input.metaKey || input.shiftKey || input.altKey) return undefined;
  return (Object.entries(shortcuts[keymap]) as Array<[EditorShortcutAction, string]>).find(([, shortcut]) => shortcut.split(' ')[1] === suffix && shortcut.split(' ')[0] === prefix)?.[0];
}

export function editorShortcutAction(input: KeyboardInput, keymap: EditorKeymap): EditorShortcutAction | undefined {
  // Keep the widely used Ctrl+Shift+P binding available in both presets.
  // PhpStorm's native search-everywhere shortcut remains displayed as
  // Ctrl+Shift+A, but users switching from VS Code can keep the old habit.
  if (matches(input, 'Mod+Shift+P')) return 'command-palette';
  for (const [action, shortcut] of Object.entries(shortcuts[keymap]) as Array<[EditorShortcutAction, string]>) {
    if (matches(input, shortcut)) return action;
  }
  return undefined;
}

export function editorShortcutHelp(keymap: EditorKeymap) {
  return [
    ['保存', 'save'], ['保存全部', 'save-all'], ['格式化', 'format'], ['快速打开文件', 'quick-open'],
    ['最近打开', 'recent-files'], ['查找操作', 'command-palette'], ['转到定义', 'definition'],
    ['查找引用', 'references'], ['项目搜索', 'project-search'], ['资源管理器', 'files-panel'],
    ['问题面板', 'problems-panel'], ['Git 面板', 'git-panel'], ['构建与发布', 'build-panel'], ['文件大纲', 'outline'],
    ['终端', 'terminal'], ['下一/上一问题', 'next-problem'],
  ].map(([label, action]) => ({ label, keys: shortcutFor(action as EditorShortcutAction, keymap) }));
}
