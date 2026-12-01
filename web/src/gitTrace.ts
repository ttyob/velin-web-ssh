export type GitTraceLine = {
  line: number;
  sourceLine: number;
  hash: string;
  shortHash: string;
  author: string;
  authorMail: string;
  authorTime: number;
  authorTimeZone: string;
  summary: string;
  content: string;
};

export type GitBlameLineRange = { start: number; count: number };

export function sortGitCommitsNewestFirst<T extends { date: string }>(commits: T[]): T[] {
  return [...commits].sort((left, right) => {
    const rightTime = Date.parse(right.date), leftTime = Date.parse(left.date);
    return (Number.isFinite(rightTime) ? rightTime : 0) - (Number.isFinite(leftTime) ? leftTime : 0);
  });
}

const headerPattern = /^([0-9a-f]{4,64}) (\d+) (\d+) (\d+)$/;

export function gitBlameLineRange(first: number, last: number): GitBlameLineRange | undefined {
  if (!Number.isSafeInteger(first) || !Number.isSafeInteger(last) || first < 1 || last < first) return undefined;
  return { start: first, count: last - first + 1 };
}

// Parse --line-porcelain without depending on Git changing localized words.
// Every entry begins with a commit header, while the only content lines that
// start with a tab are the blamed source lines themselves.
export function parseGitBlameLines(output: string): GitTraceLine[] {
  const lines: GitTraceLine[] = [];
  let current: GitTraceLine | undefined;
  for (const raw of output.split(/\r?\n/)) {
    const header = raw.match(headerPattern);
    if (header) {
      // The three numeric fields are original line, resulting line and group
      // size; keep both lines so moved code can still identify its current row.
      const originalLine = Number(header[2]), line = Number(header[3]);
      if (!Number.isSafeInteger(line) || line < 1) { current = undefined; continue; }
      current = { line, sourceLine: Number.isSafeInteger(originalLine) && originalLine > 0 ? originalLine : line, hash: header[1].toLowerCase(), shortHash: header[1].slice(0, 8), author: '', authorMail: '', authorTime: 0, authorTimeZone: '', summary: '', content: '' };
      lines.push(current);
      continue;
    }
    if (!current) continue;
    if (raw.startsWith('\t')) {
      current.content = raw.slice(1);
      continue;
    }
    const separator = raw.indexOf(' ');
    if (separator < 1) continue;
    const key = raw.slice(0, separator), value = raw.slice(separator + 1);
    if (key === 'author') current.author = value;
    else if (key === 'author-mail') current.authorMail = value.replace(/^<|>$/g, '');
    else if (key === 'author-time') current.authorTime = Number(value) || 0;
    else if (key === 'author-tz') current.authorTimeZone = value;
    else if (key === 'summary') current.summary = value;
  }
  return lines;
}

export function gitBlameCommand(path: string, range: GitBlameLineRange): string {
  const escaped = `'${path.replace(/'/g, `'\\''`)}'`;
  return `blame --line-porcelain -L ${range.start},+${range.count} -- ${escaped}`;
}

export function lineRangeLabel(range: GitBlameLineRange): string {
  return range.count === 1 ? `第 ${range.start} 行` : `第 ${range.start}–${range.start + range.count - 1} 行`;
}
