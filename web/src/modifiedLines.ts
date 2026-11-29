export type LineChange = 'added' | 'modified';

type MatchedLine = { index: number; previous: number };

function lines(content: string) {
  return content.split(/\r\n|\r|\n/);
}

// Pair exact unchanged lines with an LCS match. This prevents one insertion
// from marking every following line and avoids showing deletions on the new
// buffer, where there is no line to mark.
function matchLines(before: string[], after: string[]) {
  const prefix: MatchedLine[] = [];
  let start = 0;
  while (start < before.length && start < after.length && before[start] === after[start]) {
    prefix.push({ index: start, previous: start });
    start++;
  }

  const suffix: MatchedLine[] = [];
  let beforeEnd = before.length - 1, afterEnd = after.length - 1;
  while (beforeEnd >= start && afterEnd >= start && before[beforeEnd] === after[afterEnd]) {
    suffix.unshift({ index: afterEnd, previous: beforeEnd });
    beforeEnd--; afterEnd--;
  }

  const oldMiddle = before.slice(start, beforeEnd + 1);
  const newMiddle = after.slice(start, afterEnd + 1);
  if (!oldMiddle.length || !newMiddle.length) return [...prefix, ...suffix];
  const rows = oldMiddle.length + 1, columns = newMiddle.length + 1;
  if (rows * columns <= 1_500_000) {
    const matrix = Array.from({ length: rows }, () => new Uint32Array(columns));
    for (let oldIndex = oldMiddle.length - 1; oldIndex >= 0; oldIndex--) {
      for (let newIndex = newMiddle.length - 1; newIndex >= 0; newIndex--) {
        matrix[oldIndex]![newIndex] = oldMiddle[oldIndex] === newMiddle[newIndex]
          ? matrix[oldIndex + 1]![newIndex + 1]! + 1
          : Math.max(matrix[oldIndex + 1]![newIndex]!, matrix[oldIndex]![newIndex + 1]!);
      }
    }
    const middle: MatchedLine[] = [];
    let oldIndex = 0, newIndex = 0;
    while (oldIndex < oldMiddle.length && newIndex < newMiddle.length) {
      if (oldMiddle[oldIndex] === newMiddle[newIndex]) {
        middle.push({ index: start + newIndex, previous: start + oldIndex });
        oldIndex++; newIndex++;
      } else if (matrix[oldIndex + 1]![newIndex]! >= matrix[oldIndex]![newIndex + 1]!) oldIndex++;
      else newIndex++;
    }
    return [...prefix, ...middle, ...suffix];
  }

  // Very large middles degrade to an index of exact lines so typing remains
  // responsive. The common prefix and suffix above still stay exact.
  const unused = new Map<string, number[]>();
  oldMiddle.forEach((text, index) => {
    const positions = unused.get(text);
    if (positions) positions.push(index); else unused.set(text, [index]);
  });
  const middle: MatchedLine[] = [];
  newMiddle.forEach((text, offset) => {
    const previous = unused.get(text)?.shift();
    if (previous !== undefined) middle.push({ index: start + offset, previous: start + previous });
  });
  return [...prefix, ...middle, ...suffix];
}

export function modifiedLines(saved: string, current: string) {
  if (saved === current) return new Map<number, LineChange>();
  const before = lines(saved), after = lines(current);
  const matches = matchLines(before, after);
  const changes = new Map<number, LineChange>();
  const exact = new Set(matches.map(match => match.index));
  after.forEach((_text, index) => { if (!exact.has(index)) changes.set(index + 1, 'added'); });

  // A replaced block with the same line count uses the familiar modified-line
  // marker. Uneven blocks remain insertions so deletion-only edits do not
  // incorrectly mark unrelated following lines.
  let previousMatch = -1, currentMatch = -1;
  for (const match of [...matches, { index: after.length, previous: before.length }]) {
    const oldCount = match.previous - previousMatch - 1;
    const newCount = match.index - currentMatch - 1;
    if (oldCount > 0 && oldCount === newCount) {
      for (let offset = 0; offset < newCount; offset++) changes.set(currentMatch + offset + 2, 'modified');
    }
    previousMatch = match.previous; currentMatch = match.index;
  }
  return changes;
}
