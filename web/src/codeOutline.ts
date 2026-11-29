import type { CodeLanguageId } from './codeLanguageDetection';

export interface CodeSymbol {
  name: string;
  kind: 'function' | 'class' | 'type' | 'variable' | 'heading';
  line: number;
  column: number;
  level: number;
}

const patterns: Partial<Record<CodeLanguageId, Array<{ kind: CodeSymbol['kind']; expression: RegExp }>>> = {
  javascript: [
    { kind: 'class', expression: /^\s*(?:export\s+(?:default\s+)?)?class\s+([\w$]+)/ },
    { kind: 'function', expression: /^\s*(?:export\s+(?:default\s+)?)?(?:async\s+)?function\s*\*?\s*([\w$]+)/ },
    { kind: 'function', expression: /^\s*(?:export\s+)?(?:const|let|var)\s+([\w$]+)\s*=\s*(?:async\s*)?(?:function\b|\([^)]*\)\s*=>|[\w$]+\s*=>)/ },
    { kind: 'variable', expression: /^\s*(?:export\s+)?(?:const|let|var)\s+([\w$]+)/ },
  ],
  typescript: [
    { kind: 'class', expression: /^\s*(?:export\s+(?:default\s+)?)?(?:abstract\s+)?class\s+([\w$]+)/ },
    { kind: 'type', expression: /^\s*(?:export\s+)?(?:interface|type|enum|namespace)\s+([\w$]+)/ },
    { kind: 'function', expression: /^\s*(?:export\s+(?:default\s+)?)?(?:async\s+)?function\s*\*?\s*([\w$]+)/ },
    { kind: 'function', expression: /^\s*(?:export\s+)?(?:const|let|var)\s+([\w$]+)\s*=\s*(?:async\s*)?(?:function\b|\([^)]*\)\s*=>|[\w$]+\s*=>)/ },
    { kind: 'variable', expression: /^\s*(?:export\s+)?(?:const|let|var)\s+([\w$]+)/ },
  ],
  go: [
    { kind: 'type', expression: /^\s*type\s+([A-Za-z_]\w*)\s+(?:struct|interface)\b/ },
    { kind: 'function', expression: /^\s*func\s+(?:\([^)]*\)\s*)?([A-Za-z_]\w*)/ },
  ],
  python: [
    { kind: 'class', expression: /^\s*class\s+([A-Za-z_]\w*)/ },
    { kind: 'function', expression: /^\s*(?:async\s+)?def\s+([A-Za-z_]\w*)/ },
  ],
  php: [
    { kind: 'class', expression: /^\s*(?:(?:abstract|final)\s+)?(?:class|interface|trait|enum)\s+([A-Za-z_]\w*)/ },
    { kind: 'function', expression: /^\s*(?:(?:public|protected|private|static|final|abstract)\s+)*function\s+&?\s*([A-Za-z_]\w*)/ },
  ],
  ruby: [
    { kind: 'class', expression: /^\s*(?:class|module)\s+([A-Za-z_]\w*(?:::[A-Za-z_]\w*)*)/ },
    { kind: 'function', expression: /^\s*def\s+(?:self\.)?([A-Za-z_]\w*[!?=]?)/ },
  ],
  rust: [
    { kind: 'type', expression: /^\s*(?:pub(?:\([^)]*\))?\s+)?(?:struct|enum|trait|type|union)\s+([A-Za-z_]\w*)/ },
    { kind: 'function', expression: /^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?fn\s+([A-Za-z_]\w*)/ },
  ],
  java: [{ kind: 'class', expression: /^\s*(?:class|interface|enum|record)\s+([A-Za-z_$][\w$]*)/ }, { kind: 'function', expression: /^\s*(?:(?:public|protected|private|static|final|native|synchronized|abstract)\s+)*[A-Za-z_$][\w$<>,.?\[\]]*\s+([A-Za-z_$][\w$]*)\s*\(/ }],
  csharp: [{ kind: 'class', expression: /^\s*(?:class|interface|struct|enum|record)\s+([A-Za-z_$][\w$]*)/ }, { kind: 'function', expression: /^\s*(?:(?:public|protected|private|internal|static|async|virtual|override|sealed)\s+)*[A-Za-z_$][\w$<>,.?\[\]]*\s+([A-Za-z_]\w*)\s*\(/ }],
  c: [{ kind: 'function', expression: /^\s*[A-Za-z_]\w*(?:\s*[*&]+)?\s+([A-Za-z_]\w*)\s*\([^;]*\)\s*(?:const\s*)?\{?/ }],
  cpp: [{ kind: 'class', expression: /^\s*(?:class|struct|enum)\s+([A-Za-z_]\w*)/ }, { kind: 'function', expression: /^\s*(?:[A-Za-z_~]\w*::)*[A-Za-z_~]\w*(?:\s*[*&]+)?\s+([A-Za-z_~]\w*)\s*\([^;]*\)\s*(?:const\s*)?\{?/ }],
  shell: [{ kind: 'function', expression: /^\s*(?:function\s+)?([A-Za-z_][\w-]*)\s*\(\s*\)\s*\{?/ }],
  yaml: [], toml: [], properties: [], plaintext: [],
};

export function extractCodeSymbols(content: string, language: CodeLanguageId): CodeSymbol[] {
  if (language === 'markdown') return content.split(/\r?\n/).flatMap((line, index) => {
    const heading = /^(#{1,6})\s+(.+?)\s*#*\s*$/.exec(line);
    return heading ? [{ name: heading[2]!.trim(), kind: 'heading' as const, line: index + 1, column: 1, level: heading[1]!.length - 1 }] : [];
  }).slice(0, 500);
  const rules = patterns[language] || [];
  if (!rules.length) return [];
  const symbols: CodeSymbol[] = [];
  content.split(/\r?\n/).forEach((line, index) => {
    for (const rule of rules) {
      const match = rule.expression.exec(line);
      if (!match?.[1]) continue;
      const indent = (/^\s*/.exec(line)?.[0] || '').replaceAll('\t', '    ').length;
      symbols.push({ name: match[1], kind: rule.kind, line: index + 1, column: (match.index || 0) + 1, level: Math.min(5, Math.floor(indent / 2)) });
      break;
    }
    if (symbols.length >= 500) return;
  });
  return symbols;
}

export function currentSymbolAt(symbols: CodeSymbol[], line: number) {
  let current: CodeSymbol | undefined;
  for (const symbol of symbols) { if (symbol.line > line) break; current = symbol; }
  return current;
}
