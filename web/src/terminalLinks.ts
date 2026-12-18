import type { IBufferRange, ILink, ILinkHandler, ILinkProvider, Terminal } from "@xterm/xterm";

const imageExtension = /\.(?:avif|bmp|gif|jpe?g|png|webp)$/i;
const htmlExtension = /\.html?$/i;
const urlPrefix = /^https?:\/\//i;
const tokenPattern = /[^\s"'`<>]+/g;
// Codex and other TUIs sometimes place a prose prefix in the same terminal
// token as the path. Match a complete path suffix while keeping ordinary
// Markdown punctuation outside the clickable range.
const embeddedPathPattern = /(?:file:\/\/)?(?:~\/|\/|\.{1,2}\/|(?:[\p{L}\p{N}_.@%+,-]+\/)+)[^\s"'`<>]*\.[a-z\d]{1,12}(?:[?#][^\s"'`<>]*)?/iu;
const visualLinkSearchRows = 32;
const marginToken = /^[│┃║┆┊]+$/;

export type TerminalLinkKind = "url" | "image" | "file" | "file-name";
type LinkKind = TerminalLinkKind;
type TerminalLinkHandler = (event: MouseEvent, value: string, kind: LinkKind) => void;

// OSC 8 carries its destination separately from the visible label. Only route
// web URLs and files on the connected host; never navigate arbitrary schemes.
function directTerminalHyperlinkTarget(value: string): { value: string; kind: LinkKind } | undefined {
  if (urlPrefix.test(value)) {
    try {
      const url = new URL(value);
      return { value: url.href, kind: imageExtension.test(url.pathname) ? "image" : "url" };
    } catch { return; }
  }
  let path = value;
  if (/^(?:file|sandbox):/i.test(value)) {
    try {
      const url = new URL(value);
      if (url.host && url.host !== "localhost") return;
      path = decodeURIComponent(url.pathname);
      if (!path.startsWith("/")) return;
    } catch { return; }
  } else if (/^[a-z][a-z\d+.-]*:/i.test(value)) return;
  else if (!/^(?:\/|~\/|\.{1,2}\/)/.test(value) && !/^[^/\\:]+\.[a-z\d]{1,12}$/i.test(value)) return;
  if (/[\x00-\x1f\x7f]/.test(path)) return;
  return { value: path, kind: imageExtension.test(path) ? "image" : "file" };
}

export function terminalHyperlinkTarget(raw: string): { value: string; kind: LinkKind } | undefined {
  const value = raw.trim();
  if (!value || value.length > 8192 || /[\x00-\x1f\x7f]/.test(value)) return;
  const direct = directTerminalHyperlinkTarget(value);
  if (direct) return direct;
  // Never turn another application's URI into a host path. Only plain prose or
  // the two explicitly supported file schemes may use the suffix fallback.
  if (/^[a-z][a-z\d+.-]*:/i.test(value) && !/^(?:file|sandbox):/i.test(value)) return;

  // Some TUIs put the visible row text in OSC 8 instead of a hidden URI. Only
  // accept the path suffix and continue routing it as a file on this host.
  const embedded = value.match(embeddedPathPattern)?.[0];
  if (!embedded) return;
  return directTerminalHyperlinkTarget(embedded) ?? {
    value: embedded,
    kind: imageExtension.test(embedded.split(/[?#]/, 1)[0] || "") ? "image" : "file",
  };
}

export function createTerminalHyperlinkHandler(
  getTerminal: () => Terminal | undefined,
  handler: TerminalLinkHandler,
  unsupported: () => void,
) {
  let hovered: { value: string; range: IBufferRange } | undefined;
  const linkHandler: ILinkHandler = {
    allowNonHttpProtocols: true,
    activate(event, value) {
      const terminal = getTerminal();
      if (!terminal || event.button !== 0 || terminal.hasSelection()) return;
      event.preventDefault();
      const target = terminalHyperlinkTarget(value);
      if (target) handler(event, target.value, target.kind);
      else unsupported();
    },
    hover(_event, value, range) { hovered = { value, range }; },
    leave() { hovered = undefined; },
  };
  return {
    linkHandler,
    // Mouse-aware TUIs intercept simple clicks before xterm's mouseup handler.
    // Reuse the native hover range/URI instead of guessing from label text.
    // xterm clears/re-evaluates this hover when its buffer is repainted.
    activateAt(column: number, viewportRow: number, event: MouseEvent): boolean {
      const terminal = getTerminal();
      if (!terminal || !hovered || event.button !== 0 || terminal.hasSelection()) return false;
      const row = terminal.buffer.active.viewportY + viewportRow + 1;
      const point = (row - 1) * terminal.cols + column;
      const start = (hovered.range.start.y - 1) * terminal.cols + hovered.range.start.x - 1;
      const end = (hovered.range.end.y - 1) * terminal.cols + hovered.range.end.x - 1;
      if (point < start || point > end) return false;
      linkHandler.activate(event, hovered.value, hovered.range);
      return true;
    },
  };
}

type RowText = {
  text: string;
  columns: number[];
  row: number;
};

function rowText(terminal: Terminal, row: number): RowText | undefined {
  const line = terminal.buffer.active.getLine(row);
  if (!line) return;
  let text = "";
  const columns: number[] = [];
  for (let column = 0; column < terminal.cols; column++) {
    const cell = line.getCell(column);
    if (!cell || cell.getWidth() === 0) continue;
    const chars = cell.getChars() || " ";
    for (let index = 0; index < chars.length; index++) {
      columns.push(column);
      text += chars[index];
    }
  }
  return { text, columns, row };
}
function logicalRows(terminal: Terminal, row: number) {
  let first = row;
  while (first > 0 && terminal.buffer.active.getLine(first)?.isWrapped) first--;
  const rows: RowText[] = [];
  for (let current = first; current < terminal.buffer.active.length; current++) {
    const value = rowText(terminal, current);
    if (!value) break;
    rows.push(value);
    if (!terminal.buffer.active.getLine(current + 1)?.isWrapped) break;
  }
  return { first, rows };
}

function trimToken(raw: string, offset: number) {
  let value = raw;
  let start = offset;
  while (/^[([<{!]/.test(value)) {
    value = value.slice(1);
    start++;
  }
  const openingFor: Record<string, string> = { ")": "(", "]": "[", "}": "{" };
  while (value) {
    const last = value.at(-1)!;
    const opening = openingFor[last];
    // Keep balanced URL delimiters (including IPv6 brackets), but discard
    // an unmatched closing delimiter supplied by surrounding prose/Markdown.
    if (/[.,!?;:>]/.test(last) || (opening &&
      value.split(last).length > value.split(opening).length)) value = value.slice(0, -1);
    else break;
  }
  return pathToken(value, start);
}

function pathToken(value: string, start: number) {
  if (!urlPrefix.test(value)) {
    const embedded = value.match(embeddedPathPattern);
    if (embedded?.index !== undefined) {
      value = embedded[0];
      start += embedded.index;
    }
  }
  return { value, start, end: start + value.length };
}

function leadingToken(row: RowText) {
  tokenPattern.lastIndex = 0;
  for (const match of row.text.matchAll(tokenPattern)) {
    if (marginToken.test(match[0])) continue;
    const start = match.index || 0;
    return { raw: match[0], start, end: start + match[0].length };
  }
}

function hasOpenContainer(value: string) {
  const pairs: Array<[string, string]> = [["(", ")"], ["[", "]"], ["{", "}"]];
  return pairs.some(([open, close]) => {
    let depth = 0;
    for (const character of value) {
      if (character === open) depth++;
      else if (character === close && depth > 0) depth--;
    }
    return depth > 0;
  });
}

function canContinueVisualURL(raw: string, row: RowText, tokenEnd: number, columns: number) {
  if (hasOpenContainer(raw) || /[=&?\/#%]$/.test(raw)) return true;
  const endColumn = row.columns[Math.max(0, tokenEnd - 1)] ?? 0;
  return raw.length >= 24 && endColumn >= columns - 2;
}

function canContinueVisualFile(raw: string, row: RowText, tokenEnd: number, columns: number) {
  const value = trimToken(raw, 0).value;
  const withoutQuery = value.split(/[?#]/, 1)[0] || "";
  if (imageExtension.test(withoutQuery) || htmlExtension.test(withoutQuery)) return false;
  if (!value.includes("/")) return false;
  const endColumn = row.columns[Math.max(0, tokenEnd - 1)] ?? 0;
  const lastSegment = value.slice(value.lastIndexOf("/") + 1);
  // TUIs may wrap in the middle of an extension (`...nav.p` + `ng)`).
  const partialExtension = /\.(?:[a-z\d]{0,11})$/i.test(lastSegment);
  return partialExtension || /[\/_.-]$/.test(value) || endColumn >= columns - 2;
}

function visualLinkKind(value: string, row: RowText, tokenEnd: number, columns: number): LinkKind | undefined {
  if (urlPrefix.test(value)) return "url";
  const target = terminalHyperlinkTarget(value);
  if (target && target.kind !== "file-name") return target.kind;
  const endColumn = row.columns[Math.max(0, tokenEnd - 1)] ?? 0;
  if (endColumn >= columns - 2 && value.includes("/") && /\.[a-z\d]{0,11}$/i.test(value)) return "file";
  return;
}

function visualLinks(terminal: Terminal, requestedRow: number, handler: TerminalLinkHandler) {
  const links: ILink[] = [];
  const firstRow = Math.max(0, requestedRow - visualLinkSearchRows);
  for (let startRow = firstRow; startRow <= requestedRow; startRow++) {
    const row = rowText(terminal, startRow);
    if (!row) continue;
    for (const match of row.text.matchAll(tokenPattern)) {
      const initial = trimToken(match[0], match.index || 0);
      const initialEnd = (match.index || 0) + match[0].length;
      if (!visualLinkKind(initial.value, row, initialEnd, terminal.cols)) continue;

      const pieces: RowText[] = [{
        text: match[0],
        columns: row.columns.slice(match.index || 0, (match.index || 0) + match[0].length),
        row: startRow,
      }];
      let raw = match[0];
      let currentRow = row;
      let tokenEnd = (match.index || 0) + match[0].length;
      for (let nextRow = startRow + 1;
        nextRow < terminal.buffer.active.length && nextRow <= startRow + visualLinkSearchRows;
        nextRow++) {
        if (!(
          canContinueVisualURL(raw, currentRow, tokenEnd, terminal.cols) ||
          canContinueVisualFile(raw, currentRow, tokenEnd, terminal.cols)
        )) break;
        // Native xterm wrapping is already handled by logicalRows(). This path
        // covers applications such as Codex that repaint a continuation line.
        if (terminal.buffer.active.getLine(nextRow)?.isWrapped) break;
        const next = rowText(terminal, nextRow);
        if (!next) break;
        const continuation = leadingToken(next);
        if (!continuation) break;
        const candidate = trimToken(continuation.raw, 0).value;
        if (!candidate || urlPrefix.test(candidate)) break;
        pieces.push({
          text: continuation.raw,
          columns: next.columns.slice(continuation.start, continuation.end),
          row: nextRow,
        });
        raw += continuation.raw;
        currentRow = next;
        tokenEnd = continuation.end;
      }
      if (pieces.length < 2 || pieces.at(-1)!.row < requestedRow) continue;

      const token = trimToken(raw, 0);
      const target = terminalHyperlinkTarget(token.value);
      if (!target) continue;
      const start = pointAt(pieces, token.start);
      const end = pointAt(pieces, Math.max(token.start, token.end - 1));
      links.push({
        text: target.value,
        range: {
          start: { x: start.x + 1, y: start.y + 1 },
          end: { x: end.x + 1, y: end.y + 1 },
        },
        activate: (event, value) => {
          if (event.button !== 0 || terminal.hasSelection()) return;
          handler(event, value, target.kind);
        },
      });
    }
  }
  return links;
}

function pointAt(rows: RowText[], offset: number) {
  let remaining = offset;
  for (const row of rows) {
    if (remaining < row.text.length) {
      return { x: row.columns[remaining] ?? 0, y: row.row };
    }
    remaining -= row.text.length;
  }
  const last = rows[rows.length - 1];
  return { x: last?.columns.at(-1) ?? 0, y: last?.row ?? 0 };
}

function linksFor(terminal: Terminal, lineNumber: number, handler: TerminalLinkHandler): ILink[] {
  const requestedRow = lineNumber - 1;
  const { rows } = logicalRows(terminal, requestedRow);
  if (!rows.length) return [];
  const text = rows.map((row) => row.text).join("");
  const links: ILink[] = [];
  for (const match of text.matchAll(tokenPattern)) {
    const token = trimToken(match[0], match.index || 0);
    let kind: LinkKind | undefined;
    if (urlPrefix.test(token.value)) kind = "url";
    else if (imageExtension.test(token.value.split(/[?#]/, 1)[0] || "")) kind = "image";
    else if (htmlExtension.test(token.value)) {
      // Codex's internal file buttons can emit only styled text, not OSC 8.
      // A basename alone carries no trustworthy directory information.
      if (/^file:\/\//i.test(token.value)) {
        if (terminalHyperlinkTarget(token.value)?.kind !== "file") continue;
        kind = "file";
      } else kind = /^(?:\/|~\/|\.{1,2}\/)/.test(token.value) ? "file" : "file-name";
    }
    if (!kind || !token.value) continue;
    const start = pointAt(rows, token.start);
    const end = pointAt(rows, Math.max(token.start, token.end - 1));
    links.push({
      text: token.value,
      range: {
        start: { x: start.x + 1, y: start.y + 1 },
        end: { x: end.x + 1, y: end.y + 1 },
      },
      activate: (event, value) => {
        if (event.button !== 0 || terminal.hasSelection()) return;
        handler(event, value, kind);
      },
    });
  }
  let matching = links.filter((link) =>
    link.range.start.y <= lineNumber && link.range.end.y >= lineNumber,
  );
  for (const link of visualLinks(terminal, requestedRow, handler)) {
    const linkStart = link.range.start.y * terminal.cols + link.range.start.x;
    const linkEnd = link.range.end.y * terminal.cols + link.range.end.x;
    matching = matching.filter((existing) => {
      const existingStart = existing.range.start.y * terminal.cols + existing.range.start.x;
      const existingEnd = existing.range.end.y * terminal.cols + existing.range.end.x;
      // A URL reconstructed across repainted rows owns its entire range. Drop
      // lower-priority image/path fragments that xterm would otherwise retain.
      return existingEnd < linkStart || linkEnd < existingStart;
    });
    matching.push(link);
  }
  return matching;
}

export function activateTerminalLinkAt(
  terminal: Terminal,
  column: number,
  viewportRow: number,
  event: MouseEvent,
  handler: TerminalLinkHandler,
): boolean {
  const lineNumber = terminal.buffer.active.viewportY + viewportRow + 1;
  const x = column + 1;
  const target = lineNumber * terminal.cols + x;
  const links = linksFor(terminal, lineNumber, handler);
  for (const link of links) {
    const start = link.range.start.y * terminal.cols + link.range.start.x;
    const end = link.range.end.y * terminal.cols + link.range.end.x;
    if (target >= start && target <= end) {
      link.activate(event, link.text);
      return true;
    }
  }
  return false;
}

export function createTerminalLinkProvider(
  terminal: Terminal,
  handler: TerminalLinkHandler,
): ILinkProvider {
  return {
    provideLinks(lineNumber, callback) {
      callback(linksFor(terminal, lineNumber, handler));
    },
  };
}
