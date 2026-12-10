import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import ts from 'typescript';
const source = await readFile(new URL('../src/terminalSelection.ts', import.meta.url), 'utf8');
const compiled = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ES2022, target: ts.ScriptTarget.ES2022 } }).outputText;
const { ScrollingSelection } = await import(`data:text/javascript;base64,${Buffer.from(compiled).toString('base64')}`);
const line = (text, wrapped = false) => ({ cells: [...text.padEnd(30)], wrapped });
const screen = top => Array.from({ length: 8 }, (_, row) => line(`line-${String(top + row).padStart(3, '0')} text`));
const forward = new ScrollingSelection(screen(10), { row: 2, column: 5 });
for (let top = 11; top <= 40; top++) assert(forward.scroll(screen(top), 1));
forward.move({ row: 6, column: 8 });
assert.equal(forward.text(), ['line-012 text'.slice(5), ...Array.from({ length: 33 }, (_, i) => `line-${String(13 + i).padStart(3, '0')} text`), 'line-046 text'.slice(0, 8)].join('\n'));
const reverse = new ScrollingSelection(screen(40), { row: 5, column: 8 });
for (let top = 39; top >= 10; top--) assert(reverse.scroll(screen(top), -1));
reverse.move({ row: 1, column: 5 });
assert.equal(reverse.text(), ['line-011 text'.slice(5), ...Array.from({ length: 33 }, (_, i) => `line-${String(12 + i).padStart(3, '0')} text`), 'line-045 text'.slice(0, 8)].join('\n'));
// Moving back must shrink the range instead of appending rows a second time.
for (let top = 11; top <= 30; top++) assert(reverse.scroll(screen(top), 1));
reverse.move({ row: 3, column: 0 });
assert.equal(reverse.text(), [...Array.from({ length: 12 }, (_, i) => `line-${String(33 + i).padStart(3, '0')} text`), 'line-045 text'.slice(0, 8)].join('\n'));
const pinned = top => [line('CLI HEADER'), ...screen(top).slice(0, 5), line('composer >'), line('status footer')];
const tui = new ScrollingSelection(pinned(20), { row: 2, column: 0 });
for (let top = 21; top <= 40; top++) assert(tui.scroll(pinned(top), 1));
tui.move({ row: 7, column: 30 });
assert.equal(tui.text(), Array.from({ length: 24 }, (_, i) => `line-${String(21 + i).padStart(3, '0')} text`).join('\n'));
assert(!tui.scroll(pinned(40), 1), 'A scroll at the boundary must not duplicate rows');
// An incremental redraw can temporarily leave several top rows unchanged.
// They must not become a permanently growing, unselectable header.
const changingHeader = new ScrollingSelection([
  line('fixed'), line('same-a'), line('same-b'), line('body-10'),
  line('body-11'), line('body-12'), line('body-13'), line('body-14'),
], { row: 1, column: 0 });
assert(changingHeader.scroll([
  line('fixed'), line('same-a'), line('same-b'), line('body-11'),
  line('body-12'), line('body-13'), line('body-14'), line('body-15'),
], 1));
assert.equal(changingHeader.header, 3);
assert(changingHeader.scroll([
  line('fixed'), line('changed'), line('body-13'), line('body-14'),
  line('body-15'), line('body-16'), line('body-17'), line('body-18'),
], 1));
assert.equal(changingHeader.header, 1);
assert(changingHeader.scroll([
  line('fixed'), line('changed'), line('body-13'), line('body-14'),
  line('body-15'), line('body-17'), line('body-18'), line('body-19'),
], 1));
assert.equal(changingHeader.header, 1, 'a transient partial redraw must not grow the fixed header again');
changingHeader.move({ row: 1, column: 8 });
assert.ok(changingHeader.text(), 'shrinking a temporary fixed header must not leave holes in the copied range');
const unicode = new ScrollingSelection([
  { cells: ['中', '', '文', '', '🙂', '', 'e\u0301', ' '], wrapped: false },
  { cells: ['w','r','a','p','p','e','d',' '], wrapped: true },
], { row: 0, column: 1 });
unicode.move({ row: 1, column: 7 });
assert.equal(unicode.text(), '中文🙂e\u0301wrapped');
const applicationWrap = new ScrollingSelection([
  line('paragraph begins'),
  { ...line('  visual continuation', true), trimWrappedIndent: true },
], { row: 0, column: 0 });
applicationWrap.move({ row: 1, column: 21 });
assert.equal(applicationWrap.text(), 'paragraph beginsvisual continuation');
// Stream refreshes must not keep rewriting an intact highlight. A real range
// clear still needs one restoration, including ranges ending at the right edge.
const highlight = new ScrollingSelection(screen(10), { row: 0, column: 0 });
highlight.move({ row: 0, column: 30 });
let position;
let paints = 0;
const terminal = {
  buffer: { active: { viewportY: 0 } },
  getSelectionPosition: () => position,
  select(column, row, length) {
    paints++;
    position = { start: { x: column, y: row }, end: { x: column + length, y: row } };
  },
  clearSelection() { assert.fail('repainting must not clear the range first'); },
};
highlight.paint(terminal);
for (let frame = 0; frame < 20; frame++) highlight.paint(terminal, true);
assert.equal(paints, 1, 'output refreshes must leave an intact highlight alone');
position = undefined;
highlight.paint(terminal, true);
assert.equal(paints, 2, 'a cleared highlight must be restored once');
// Wide CJK glyphs occupy two cells; painting must snap to character boundaries
// so the highlight box never cuts a Chinese character in half.
const cjkSel = new ScrollingSelection([
  { cells: ['已', '', '清', '', '理', '', ' ', 'G', 'o', ' '], wrapped: false },
], { row: 0, column: 3 }); // column 3 is the trailing half of '清'
cjkSel.move({ row: 0, column: 5 }); // column 5 is the trailing half of '理'
let cjkPaint;
cjkSel.paint({
  buffer: { active: { viewportY: 0 } },
  getSelectionPosition: () => undefined,
  select(column, row, length) { cjkPaint = { column, row, length }; },
  clearSelection() {},
});
assert.deepEqual(cjkPaint, { column: 2, row: 0, length: 4 });
assert.equal(cjkSel.text(), '清理');
console.log('Scrolling selection unit checks passed: both directions, range shrink, fixed CLI areas, boundaries, Unicode, wrapped lines and stable highlights.');
