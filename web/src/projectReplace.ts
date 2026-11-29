export type ProjectReplaceOptions = { caseSensitive: boolean; regex: boolean };
export type ProjectReplaceResult = { content: string; count: number };

function escapeRegExp(value: string) { return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'); }

function expandReplacement(template: string, match: RegExpExecArray) {
  return template.replace(/\$(\$|&|`|'|\d{1,2}|\{([^}]+)\})/g, (token, body: string, name?: string) => {
    if (body === '$') return '$';
    if (body === '&') return match[0];
    if (body === '`') return match.input.slice(0, match.index);
    if (body === "'") return match.input.slice(match.index + match[0].length);
    if (name) {
      if (match.groups && Object.prototype.hasOwnProperty.call(match.groups, name)) return match.groups[name] ?? '';
      const capture = Number(name);
      return Number.isInteger(capture) && capture > 0 ? match[capture] ?? '' : '';
    }
    const capture = Number(body);
    return Number.isInteger(capture) && capture > 0 ? match[capture] ?? '' : token;
  });
}

export function buildProjectReplacement(content: string, query: string, replacement: string, options: ProjectReplaceOptions, selected: ReadonlySet<string>): ProjectReplaceResult {
  if (!query) return { content, count: 0 };
  const expression = options.regex ? query : escapeRegExp(query);
  let pattern: RegExp;
  pattern = new RegExp(expression, options.caseSensitive ? 'g' : 'gi');
  let count = 0;
  const lines = content.match(/[^\r\n]*(?:\r\n|\n|\r|$)/g) || [];
  const output = lines.map((raw, lineIndex) => {
    if (!raw) return raw;
    const ending = /(\r\n|\n|\r)$/.exec(raw)?.[1] || '';
    const line = ending ? raw.slice(0, -ending.length) : raw;
    pattern.lastIndex = 0;
    let next = '', cursor = 0;
    for (let match = pattern.exec(line); match; match = pattern.exec(line)) {
      if (!match[0]) { pattern.lastIndex++; continue; }
      const key = `${lineIndex + 1}:${match.index + 1}`;
      if (!selected.has(key)) continue;
      next += line.slice(cursor, match.index) + expandReplacement(replacement, match);
      cursor = match.index + match[0].length;
      count++;
    }
    return next + line.slice(cursor) + ending;
  }).join('');
  return { content: output, count };
}
