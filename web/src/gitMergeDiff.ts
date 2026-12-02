export type TextRange = { from: number; to: number };

// Structural subset of CodeMirror's Chunk. Keeping this helper module free of
// runtime imports lets the unit tests load it without a bundler.
export interface DiffChunk {
  readonly fromA: number;
  readonly toA: number;
  readonly fromB: number;
  readonly toB: number;
  readonly changes: readonly { readonly fromA: number; readonly toA: number; readonly fromB: number; readonly toB: number }[];
}

export interface ConflictLayout {
  /** "<<<<<<<" marker line. */
  start: TextRange;
  /** Content of the current branch inside the marker block. */
  ours: TextRange;
  /** "=======" marker line. */
  separator: TextRange;
  /** Content of the incoming branch inside the marker block. */
  theirs: TextRange;
  /** ">>>>>>>" marker line. */
  end: TextRange;
}

export function endOfLine(text: string, position: number) {
  const index = text.indexOf("\n", Math.max(0, position));
  return index < 0 ? text.length : index + 1;
}

function lineStartAtOrAfter(text: string, position: number) {
  if (position <= 0) return 0;
  if (text[position - 1] === "\n") return position;
  return endOfLine(text, position);
}

function lastLineStart(text: string, end: number) {
  const stop = end > 0 && text[end - 1] === "\n" ? end - 1 : end;
  return text.lastIndexOf("\n", stop - 1) + 1;
}

function findLine(text: string, from: number, to: number, pattern: RegExp) {
  let position = Math.max(0, from);
  while (position < to) {
    const next = endOfLine(text, position);
    if (pattern.test(text.slice(position, next).trimEnd())) return position;
    if (next <= position) break;
    position = next;
  }
  return -1;
}

/**
 * Split a conflict block into its five parts. Git writes the marker lines as
 * complete lines, so folding them only ever hides marker text and never the
 * content the user is resolving.
 */
export function conflictLayout(text: string, conflict: TextRange & { left: string; right: string }): ConflictLayout | undefined {
  const from = Math.max(0, Math.min(conflict.from, text.length));
  const to = Math.max(from, Math.min(conflict.to, text.length));
  const startEnd = endOfLine(text, from);
  if (startEnd > to) return undefined;
  const oursEnd = lineStartAtOrAfter(text, Math.min(startEnd + conflict.left.length, to));
  const separator = findLine(text, oursEnd, to, /^={7,}\s*$/);
  if (separator < 0) return undefined;
  const separatorEnd = endOfLine(text, separator);
  const endStart = lastLineStart(text, to);
  if (endStart < separatorEnd) return undefined;
  const theirsEnd = Math.min(separatorEnd + conflict.right.length, endStart);
  return {
    start: { from, to: startEnd },
    ours: { from: startEnd, to: oursEnd },
    separator: { from: separator, to: separatorEnd },
    theirs: { from: separatorEnd, to: theirsEnd },
    end: { from: endStart, to },
  };
}

function indexOfBlock(text: string, block: string, from: number) {
  let index = text.indexOf(block, from);
  while (index >= 0) {
    if (index === 0 || text[index - 1] === "\n") return index;
    index = text.indexOf(block, index + 1);
  }
  return -1;
}

/**
 * Locate a block that git copied verbatim from a stage into the marker file.
 * The search starts at the caller's cursor so repeated lines stay ordered, and
 * it only matches at line starts so a block never lands inside another line.
 */
export function locateBlock(text: string, block: string, cursor = 0): TextRange | undefined {
  if (!block) return undefined;
  let index = indexOfBlock(text, block, Math.max(0, cursor));
  if (index < 0) index = indexOfBlock(text, block, 0);
  if (index < 0) return undefined;
  return { from: index, to: Math.min(index + block.length, text.length) };
}

export function locateBlocks(text: string, blocks: readonly string[]): (TextRange | undefined)[] {
  const result: (TextRange | undefined)[] = [];
  let cursor = 0;
  for (const block of blocks) {
    const range = locateBlock(text, block, cursor);
    result.push(range);
    if (range) cursor = range.to;
  }
  return result;
}

export function lineCount(text: string) {
  if (!text) return 0;
  let count = 1;
  for (let index = 0; index < text.length; index++) if (text.charCodeAt(index) === 10) count++;
  return text.endsWith("\n") ? count - 1 : count;
}

function mapBoundary(chunks: readonly DiffChunk[], position: number, edge: "start" | "end") {
  let ends: DiffChunk | undefined;
  let starts: DiffChunk | undefined;
  for (const chunk of chunks) {
    if (chunk.toA === position) ends = chunk;
    if (chunk.fromA === position) starts = chunk;
  }
  if (edge === "start") {
    if (ends) return ends.toB;
    if (starts) return starts.fromB;
  } else {
    if (starts) return starts.fromB;
    if (ends) return ends.toB;
  }
  let last: DiffChunk | undefined;
  for (const chunk of chunks) {
    if (chunk.fromA > position) break;
    if (chunk.toA > position) return chunk.fromB;
    last = chunk;
  }
  return last ? last.toB + (position - last.toA) : position;
}

/** Map a range expressed in the base document onto one side of the diff. */
export function mapBaseRange(chunks: readonly DiffChunk[], range: TextRange): TextRange {
  const from = mapBoundary(chunks, range.from, "start");
  const to = mapBoundary(chunks, range.to, "end");
  return { from: Math.min(from, to), to: Math.max(from, to) };
}

/**
 * Split the base document into the regions that either side rewrote. Aligning
 * on these anchors keeps both sides (and the base pane) on the same rows even
 * when a conflict block has a different number of lines per side.
 */
export function baseSegments(...sides: readonly (readonly DiffChunk[])[]): TextRange[] {
  const ranges: TextRange[] = [];
  const insertions: TextRange[] = [];
  for (const chunks of sides) {
    for (const chunk of chunks) {
      if (chunk.fromA === chunk.toA) insertions.push({ from: chunk.fromA, to: chunk.fromA });
      else ranges.push({ from: chunk.fromA, to: chunk.toA });
    }
  }
  ranges.sort((a, b) => a.from - b.from || a.to - b.to);
  const merged: TextRange[] = [];
  for (const range of ranges) {
    const last = merged.at(-1);
    if (last && range.from <= last.to) last.to = Math.max(last.to, range.to);
    else merged.push({ ...range });
  }
  return [...merged, ...insertions].sort((a, b) => a.from - b.from || a.to - b.to);
}
