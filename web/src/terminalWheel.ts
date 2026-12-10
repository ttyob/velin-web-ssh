export const terminalWheelPixelsPerLine = 64;
export const terminalWheelMaxLines = 3;
export const applicationWheelPixelsPerLine = 32;
export const applicationWheelMaxLines = 12;

export type TerminalWheelDelta = {
  lines: number;
  remainder: number;
};

export function normalizeTerminalWheelDelta(
  deltaY: number,
  deltaMode: number,
  remainder = 0,
): TerminalWheelDelta {
  if (!Number.isFinite(deltaY) || deltaY === 0)
    return { lines: 0, remainder: 0 };

  const direction = Math.sign(deltaY);
  const carried = Math.sign(remainder) === direction ? remainder : 0;
  let deltaLines: number;
  if (deltaMode === 1) deltaLines = deltaY;
  else if (deltaMode === 2) deltaLines = direction * terminalWheelMaxLines;
  else deltaLines = deltaY / terminalWheelPixelsPerLine;

  const accumulated = carried + deltaLines;
  const wholeLines = Math.trunc(accumulated) || 0;
  const lines = Math.max(
    -terminalWheelMaxLines,
    Math.min(terminalWheelMaxLines, wholeLines),
  );
  return {
    lines,
    remainder: Math.abs(wholeLines) > terminalWheelMaxLines
      ? 0
      : accumulated - wholeLines,
  };
}

export function normalizeApplicationWheelDelta(
  deltaY: number,
  deltaMode: number,
  remainder = 0,
  elapsedMs = 1000,
): TerminalWheelDelta {
  if (!Number.isFinite(deltaY) || deltaY === 0)
    return { lines: 0, remainder: 0 };

  const direction = Math.sign(deltaY);
  const carried = Math.sign(remainder) === direction ? remainder : 0;
  let deltaLines: number;
  if (deltaMode === 1) deltaLines = deltaY * 1.5;
  else if (deltaMode === 2) deltaLines = direction * applicationWheelMaxLines;
  else {
    deltaLines = deltaY / applicationWheelPixelsPerLine;
    if (elapsedMs > 0 && elapsedMs < 55 && Math.abs(deltaY) >= 80) {
      deltaLines *= Math.min(2.2, 1 + Math.abs(deltaY) / 240);
    }
  }

  const accumulated = carried + deltaLines;
  const wholeLines = Math.trunc(accumulated) || 0;
  const lines = Math.max(
    -applicationWheelMaxLines,
    Math.min(applicationWheelMaxLines, wholeLines),
  );
  return {
    lines,
    remainder: Math.abs(wholeLines) > applicationWheelMaxLines
      ? 0
      : accumulated - wholeLines,
  };
}
