export type DetectedTuiScroll = {
  positionRatio: number;
  visibleRatio: number;
  source: "scrollbar" | "status";
};

const THUMB_CHARS = new Set(["█", "▓", "┃", "▐", "▌", "▮", "■", "▆", "▇"]);
const TRACK_CHARS = new Set(["│", "░", "▒", "┆", "┊", "╵", "╷", "▏", "▕", "║"]);

function detectRightEdgeScrollbar(lines: string[], cols: number): DetectedTuiScroll | null {
  if (lines.length < 6 || cols < 10) return null;
  // Check the rightmost two columns because some TUIs leave a 1-cell right margin.
  for (const colOffset of [1, 2]) {
    const colIndex = cols - colOffset;
    if (colIndex < 0) continue;
    let bestStart = -1;
    let bestEnd = -1;
    let runStart = -1;
    for (let row = 0; row <= lines.length; row++) {
      const ch = row < lines.length ? lines[row]?.[colIndex] || "" : "";
      const isBar = THUMB_CHARS.has(ch) || TRACK_CHARS.has(ch);
      if (isBar) {
        if (runStart === -1) runStart = row;
      } else if (runStart !== -1) {
        if (row - runStart > bestEnd - bestStart) {
          bestStart = runStart;
          bestEnd = row;
        }
        runStart = -1;
      }
    }
    const trackLen = bestEnd - bestStart;
    if (trackLen < 4) continue;
    let thumbStart = -1;
    let thumbEnd = -1;
    for (let row = bestStart; row < bestEnd; row++) {
      const ch = lines[row]?.[colIndex] || "";
      if (THUMB_CHARS.has(ch)) {
        if (thumbStart === -1) thumbStart = row;
        thumbEnd = row + 1;
      }
    }
    if (thumbStart === -1) continue;
    const thumbLen = thumbEnd - thumbStart;
    // Require both thumb and track characters so a solid box border isn't misread as a scrollbar.
    if (thumbLen <= 0 || thumbLen >= trackLen) continue;
    const scrollable = Math.max(1, trackLen - thumbLen);
    return {
      positionRatio: Math.max(0, Math.min(1, (thumbStart - bestStart) / scrollable)),
      visibleRatio: Math.max(0.06, Math.min(0.95, thumbLen / trackLen)),
      source: "scrollbar",
    };
  }
  return null;
}

function detectStatusLineScroll(lines: string[]): DetectedTuiScroll | null {
  if (!lines.length) return null;
  const tail = lines.slice(-2);
  for (let i = tail.length - 1; i >= 0; i--) {
    const line = (tail[i] || "").trim();
    if (!line) continue;
    // e.g. less -M: "lines 120-160/840"
    const rangeMatch = /\blines?\s+(\d+)-(\d+)\/(\d+)\b/i.exec(line);
    if (rangeMatch) {
      const start = Number(rangeMatch[1]);
      const end = Number(rangeMatch[2]);
      const total = Number(rangeMatch[3]);
      if (total > 0 && end >= start) {
        const visible = Math.max(1, end - start + 1);
        const scrollable = Math.max(1, total - visible);
        return {
          positionRatio: Math.max(0, Math.min(1, (start - 1) / scrollable)),
          visibleRatio: Math.max(0.06, Math.min(0.95, visible / total)),
          source: "status",
        };
      }
    }
    // e.g. vim/neovim ruler at right end: "42%" or "Top" / "Bot"
    const pctMatch = /(?:^|\s)(\d{1,3})%\s*$/.exec(line);
    if (pctMatch) {
      const pct = Number(pctMatch[1]);
      if (pct >= 0 && pct <= 100) {
        return {
          positionRatio: pct / 100,
          visibleRatio: 0.16,
          source: "status",
        };
      }
    }
    if (/(?:^|\s)Top\s*$/.test(line)) {
      return { positionRatio: 0, visibleRatio: 0.16, source: "status" };
    }
    if (/(?:^|\s)Bot\s*$/.test(line)) {
      return { positionRatio: 1, visibleRatio: 0.16, source: "status" };
    }
  }
  return null;
}

export function detectTuiScrollMetrics(lines: string[], cols: number): DetectedTuiScroll | null {
  return detectRightEdgeScrollbar(lines, cols) || detectStatusLineScroll(lines);
}
