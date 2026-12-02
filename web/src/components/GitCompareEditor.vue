<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { basicSetup } from "codemirror";
import { isolateHistory } from "@codemirror/commands";
import { EditorState, RangeSet, StateEffect, StateField, Text, type Range } from "@codemirror/state";
import { Decoration, EditorView, GutterMarker, WidgetType, gutter, type DecorationSet } from "@codemirror/view";
import { Chunk } from "@codemirror/merge";
import { ElMessage } from "element-plus";
import { ArrowLeft, ArrowRight, ChevronDown, ChevronUp, FilePenLine, GitMerge, History, RotateCcw } from "@lucide/vue";
import { editorTheme } from "../editorTheme";
import { joinConflictSides, normalizeGitText, overlaps, parseMergeConflicts, type TextRange } from "../gitMerge";
import { baseSegments, conflictLayout, lineCount, locateBlock, locateBlocks, mapBaseRange, type DiffChunk } from "../gitMergeDiff";
import { conflictContentLabel, mapMergeConflictBackups, takeMergeConflictBackup, type MergeConflictBackup } from "../gitMergeState";

const props = defineProps<{ left: string; right: string; base?: string; result?: string; merge?: boolean }>();
const emit = defineEmits<{ change: [content: string]; conflicts: [count: number] }>();
const leftElement = ref<HTMLElement>();
const baseElement = ref<HTMLElement>();
const resultElement = ref<HTMLElement>();
const rightElement = ref<HTMLElement>();
const vertical = ref<HTMLElement>();
const horizontal = ref<HTMLElement>();
const scrollHeight = ref(1);
const scrollWidth = ref(1);
const yRatio = ref(0), xRatio = ref(0);
const verticalThumb = computed(() => Math.min(100, Math.max(4, (vertical.value?.clientHeight || 1) / scrollHeight.value * 100)));
const horizontalThumb = computed(() => Math.min(100, Math.max(4, (horizontal.value?.clientWidth || 1) / scrollWidth.value * 100)));
const conflictCount = ref(0);
const changeCount = ref(0);
const activeIndex = ref(0);
const baseOpen = ref(false);
const manualEditing = ref(false);
let leftView: EditorView | undefined, baseView: EditorView | undefined, centerView: EditorView | undefined, rightView: EditorView | undefined;
let observer: ResizeObserver | undefined;
let timer: ReturnType<typeof setTimeout> | undefined;
let frame = 0;
let syncing = false;
let disposed = false;
const LINE_HEIGHT = 21;

type NavItem = { center?: TextRange; base?: TextRange; left?: TextRange; right?: TextRange };
let navigation: NavItem[] = [];
const views = () => [leftView, baseView, centerView, rightView].filter((v): v is EditorView => Boolean(v));
const updateHighlights = StateEffect.define<DecorationSet>();
const highlights = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(value, transaction) {
    value = value.map(transaction.changes);
    for (const effect of transaction.effects) if (effect.is(updateHighlights)) value = effect.value;
    return value;
  },
  provide: field => EditorView.decorations.from(field),
});
class Spacer extends WidgetType {
  constructor(readonly height: number) { super(); }
  eq(other: Spacer) { return other.height === this.height; }
  toDOM() { const el = document.createElement("div"); el.className = "git-alignment-space"; el.style.height = this.height + "px"; return el; }
  get estimatedHeight() { return this.height; }
}
const updateSpacers = StateEffect.define<DecorationSet>();
const spacers = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(value, tr) {
    value = value.map(tr.changes);
    for (const e of tr.effects) if (e.is(updateSpacers)) value = e.value;
    return value;
  },
  provide: field => EditorView.decorations.from(field),
});

// A folded marker cannot be mapped through the edit that removes it: a replace
// decoration that collapses to zero width is invalid, so folds are rebuilt by
// the next paint instead of being carried across a document change.
const updateFolds = StateEffect.define<DecorationSet>();
const folds = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(value, transaction) {
    for (const effect of transaction.effects) if (effect.is(updateFolds)) return effect.value;
    return transaction.docChanged ? Decoration.none : value;
  },
  provide: field => EditorView.decorations.from(field),
});

class ApplyMarker extends GutterMarker {
  constructor(readonly side: "left" | "right", readonly conflict: boolean, readonly apply: () => void) { super(); }
  toDOM() {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "git-apply-arrow" + (this.conflict ? " is-conflict" : "");
    button.title = "使用" + (this.side === "left" ? "左侧" : "右侧") + (this.conflict ? "冲突" : "变更");
    button.setAttribute("aria-label", button.title);
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 24 24"); svg.setAttribute("width", "17"); svg.setAttribute("height", "17");
    const path = document.createElementNS(svg.namespaceURI, "path");
    path.setAttribute("d", this.side === "left" ? "M4 12h16m-6-6 6 6-6 6" : "M20 12H4m6-6-6 6 6 6");
    path.setAttribute("fill", "none"); path.setAttribute("stroke", "currentColor"); path.setAttribute("stroke-width", "2");
    svg.append(path); button.append(svg);
    button.addEventListener("mousedown", e => e.preventDefault());
    button.addEventListener("click", this.apply);
    return button;
  }
}
const updateArrows = StateEffect.define<Range<GutterMarker>[]>();
const arrows = StateField.define<RangeSet<GutterMarker>>({
  create: () => RangeSet.empty,
  update(value, tr) {
    value = value.map(tr.changes);
    for (const e of tr.effects) if (e.is(updateArrows)) value = RangeSet.of(e.value, true);
    return value;
  },
});

type ConflictChoice = "left" | "right" | "both";
class ConflictBar extends WidgetType {
  constructor(
    readonly variant: "ours" | "theirs",
    readonly title: string,
    readonly meta: string,
    readonly conflict: number,
    readonly choose: (index: number, choice: ConflictChoice) => void,
  ) { super(); }
  eq(other: ConflictBar) {
    return other.variant === this.variant && other.title === this.title && other.meta === this.meta && other.conflict === this.conflict;
  }
  toDOM() {
    const bar = document.createElement("div");
    bar.className = "git-conflict-bar is-" + this.variant;
    bar.contentEditable = "false";
    const label = document.createElement("span");
    label.className = "git-conflict-bar-label";
    label.textContent = this.title;
    bar.append(label);
    if (this.meta) {
      const meta = document.createElement("span");
      meta.className = "git-conflict-bar-meta";
      meta.textContent = this.meta;
      bar.append(meta);
    }
    if (this.variant === "ours") {
      const actions = document.createElement("span");
      actions.className = "git-conflict-bar-actions";
      const choices: [string, ConflictChoice][] = [["当前", "left"], ["两侧", "both"], ["传入", "right"]];
      for (const [text, choice] of choices) {
        const button = document.createElement("button");
        button.type = "button";
        button.className = "git-conflict-choose";
        button.textContent = text;
        button.addEventListener("mousedown", event => event.preventDefault());
        button.addEventListener("click", () => this.choose(this.conflict, choice));
        actions.append(button);
      }
      bar.append(actions);
    }
    return bar;
  }
  get estimatedHeight() { return 24; }
}
class ConflictGap extends WidgetType {
  eq() { return true; }
  toDOM() { const el = document.createElement("div"); el.className = "git-conflict-gap"; return el; }
  get estimatedHeight() { return 6; }
}

function createEditor(parent: HTMLElement, text: string, editable: boolean, side?: "left" | "right") {
  return new EditorView({ parent, state: EditorState.create({
    doc: normalizeGitText(text),
    extensions: [basicSetup, editorTheme, highlights, spacers, folds, arrows,
      EditorState.readOnly.of(!editable), EditorView.editable.of(editable),
      EditorView.contentAttributes.of({ "aria-label": editable ? "最终文件，可编辑完整内容" : side === "left" ? "左侧完整文件" : "右侧完整文件" }),
      ...(side && props.merge ? [gutter({ class: "git-arrow-gutter", side: side === "left" ? "after" : "before", markers: v => v.state.field(arrows) })] : []),
      EditorView.theme({
        "&": { height: "100%", fontSize: "12px" },
        ".cm-scroller": { overflow: "scroll", fontFamily: "var(--font-mono, monospace)", lineHeight: "21px", scrollbarGutter: "stable" },
        ".cm-content": { padding: "6px 0 40px" },
        ".cm-line": { padding: "0 8px" },
        ".cm-gutters": { backgroundColor: "var(--surface-2)", color: "var(--muted)", borderRight: "1px solid var(--line-strong)" },
        ".cm-activeLine": { backgroundColor: "#5588aa15" },
        ".git-line-change": { backgroundColor: "#70b8f529" },
        ".git-line-conflict": { backgroundColor: "#ef5e6750" },
        ".git-word-change": { backgroundColor: "#80c8ff38" },
        ".git-arrow-gutter .cm-gutterElement": { width: "26px", textAlign: "center" },
      }),
      EditorView.updateListener.of(update => {
        if (editable && update.docChanged) {
          conflictBackups = mapMergeConflictBackups(conflictBackups, update.changes);
          emit("change", update.state.doc.toString());
          schedulePaint();
        }
        if (update.geometryChanged) scheduleMeasure();
      }),
    ],
  }) });
}

function schedulePaint() {
  clearTimeout(timer);
  timer = setTimeout(paint, 100);
}
function scheduleMeasure() {
  cancelAnimationFrame(frame);
  frame = requestAnimationFrame(measure);
}
function measure() {
  if (disposed) return;
  scrollHeight.value = Math.max(1, ...views().map(v => v.scrollDOM.scrollHeight - v.scrollDOM.clientHeight)) + (vertical.value?.clientHeight || 1);
  scrollWidth.value = Math.max(1, ...views().map(v => v.scrollDOM.scrollWidth - v.scrollDOM.clientWidth)) + (horizontal.value?.clientWidth || 1);
}
function collectLines(view: EditorView, ranges: TextRange[], className: string, into: Map<number, string>, override = false) {
  for (const range of ranges) {
    const from = Math.min(range.from, view.state.doc.length);
    const to = Math.min(Math.max(range.to, from), view.state.doc.length);
    let number = view.state.doc.lineAt(from).number;
    const last = view.state.doc.lineAt(Math.max(from, to - 1)).number;
    while (number <= last) {
      const start = view.state.doc.line(number++).from;
      if (override || !into.has(start)) into.set(start, className);
    }
  }
}
function lineDecorations(view: EditorView, changed: TextRange[], conflicts: TextRange[]) {
  const classes = new Map<number, string>();
  collectLines(view, changed, "git-line-change", classes);
  collectLines(view, conflicts, "git-line-conflict", classes, true);
  return [...classes].map(([position, className]) => Decoration.line({ class: className }).range(position));
}
function wordDecorations(ranges: TextRange[], limit: number) {
  const decorations: Range<Decoration>[] = [];
  for (const range of ranges) {
    const from = Math.max(0, Math.min(range.from, limit));
    const to = Math.max(from, Math.min(range.to, limit));
    if (to > from) decorations.push(Decoration.mark({ class: "git-word-change" }).range(from, to));
  }
  return decorations;
}
function render(view: EditorView, decorations: Range<Decoration>[], markers: Range<GutterMarker>[] = [], folded: Range<Decoration>[] = []) {
  view.dispatch({ effects: [updateHighlights.of(Decoration.set(decorations, true)), updateArrows.of(markers), updateFolds.of(Decoration.set(folded, true))] });
  // CodeMirror hides decorative gutters by default; these gutters contain
  // interactive merge buttons and must remain reachable to assistive tools.
  view.dom.querySelectorAll(".cm-gutters").forEach(el => el.removeAttribute("aria-hidden"));
}

// Split a chunk list into the line ranges of one side plus the word-level
// ranges inside those chunks. Word offsets are relative to the chunk start.
function sideDiff(chunks: readonly DiffChunk[], side: "a" | "b", limit: number) {
  const changes: TextRange[] = [];
  const words: TextRange[] = [];
  for (const chunk of chunks) {
    const from = side === "a" ? chunk.fromA : chunk.fromB;
    const to = Math.min(side === "a" ? chunk.toA : chunk.toB, limit);
    if (to > from) changes.push({ from, to });
    for (const change of chunk.changes) {
      const start = from + (side === "a" ? change.fromA : change.fromB);
      const end = Math.min(from + (side === "a" ? change.toA : change.toB), limit);
      if (end > start) words.push({ from: start, to: end });
    }
  }
  return { changes, words };
}

function paint() {
  if (disposed) return;
  if (props.merge) paintMerge(); else paintDiff();
}

function paintDiff() {
  const left = leftView, right = rightView;
  if (!left || !right) return;
  const chunks = Chunk.build(left.state.doc, right.state.doc, { timeout: 1000 });
  const leftText = left.state.doc.toString();
  const rightText = right.state.doc.toString();
  const leftDiff = sideDiff(chunks, "a", leftText.length);
  const rightDiff = sideDiff(chunks, "b", rightText.length);
  navigation = [];
  for (const chunk of chunks) {
    const a = { from: chunk.fromA, to: Math.min(chunk.toA, leftText.length) };
    const b = { from: chunk.fromB, to: Math.min(chunk.toB, rightText.length) };
    navigation.push({ left: a, center: b, right: b });
  }
  render(left, [...lineDecorations(left, leftDiff.changes, []), ...wordDecorations(leftDiff.words, leftText.length)]);
  render(right, [...lineDecorations(right, rightDiff.changes, []), ...wordDecorations(rightDiff.words, rightText.length)]);
  changeCount.value = chunks.length;
  activeIndex.value = Math.min(activeIndex.value, Math.max(0, navigation.length - 1));
  alignPanes([
    { view: left, ranges: baseSegments(chunks) },
    { view: right, ranges: baseSegments(chunks).map(segment => mapBaseRange(chunks, segment)) },
  ]);
  scheduleMeasure();
}

function paintMerge() {
  const left = leftView, right = rightView, center = centerView;
  if (!left || !right || !center) return;
  const result = center.state.doc.toString();
  const conflicts = parseMergeConflicts(result);
  conflictCount.value = conflicts.length;
  emit("conflicts", conflicts.length);

  const leftText = left.state.doc.toString();
  const rightText = right.state.doc.toString();
  const baseText = normalizeGitText(props.base || "");
  const hasBase = Boolean(baseText);
  const baseDoc = Text.of(baseText.split("\n"));
  const oursChunks = hasBase ? Chunk.build(baseDoc, left.state.doc, { timeout: 1000 }) : [];
  const theirsChunks = hasBase ? Chunk.build(baseDoc, right.state.doc, { timeout: 1000 }) : [];
  const cross = hasBase ? [] : Chunk.build(left.state.doc, right.state.doc, { timeout: 1000 });
  const oursSpans = locateBlocks(leftText, conflicts.map(conflict => conflict.left));
  const theirsSpans = locateBlocks(rightText, conflicts.map(conflict => conflict.right));
  const layouts = conflicts.map(conflict => conflictLayout(result, conflict));

  const leftDiff = hasBase ? sideDiff(oursChunks, "b", leftText.length) : sideDiff(cross, "a", leftText.length);
  const rightDiff = hasBase ? sideDiff(theirsChunks, "b", rightText.length) : sideDiff(cross, "b", rightText.length);
  const leftConflicts = oursSpans.filter((span): span is TextRange => Boolean(span));
  const rightConflicts = theirsSpans.filter((span): span is TextRange => Boolean(span));

  render(left, [...lineDecorations(left, leftDiff.changes, leftConflicts), ...wordDecorations(leftDiff.words, leftText.length)], conflictMarkers(left, oursSpans, "left"));
  render(right, [...lineDecorations(right, rightDiff.changes, rightConflicts), ...wordDecorations(rightDiff.words, rightText.length)], conflictMarkers(right, theirsSpans, "right"));

  // Auto-merged blocks already sit in the result; locate them by their text so
  // the editable pane keeps showing what each side brought in.
  const centerChanges: TextRange[] = [];
  if (hasBase) {
    locateCenterChanges(centerChanges, result, oursChunks, leftText, oursSpans);
    locateCenterChanges(centerChanges, result, theirsChunks, rightText, theirsSpans);
  }

  const folded: Range<Decoration>[] = [];
  const centerWords: TextRange[] = [];
  const conflictLines: TextRange[] = [];
  conflicts.forEach((conflict, index) => {
    const layout = layouts[index];
    if (!layout) return;
    if (layout.ours.to > layout.ours.from) conflictLines.push(layout.ours);
    if (layout.theirs.to > layout.theirs.from) conflictLines.push(layout.theirs);
    if (!manualEditing.value) {
      const label = "冲突 " + (index + 1) + "/" + conflicts.length + " · " + conflictContentLabel(conflict.left, conflict.right);
      const oursMeta = "当前分支 · " + lineCount(conflict.left) + " 行";
      const theirsMeta = "传入分支 · " + lineCount(conflict.right) + " 行";
      folded.push(Decoration.replace({ block: true, widget: new ConflictBar("ours", label, oursMeta, index, applyConflict) }).range(layout.start.from, layout.start.to));
      folded.push(Decoration.replace({ block: true, widget: new ConflictBar("theirs", theirsMeta, "", index, applyConflict) }).range(layout.separator.from, layout.separator.to));
      folded.push(Decoration.replace({ block: true, widget: new ConflictGap() }).range(layout.end.from, layout.end.to));
    }
    // Mark the tokens that actually disagree instead of painting both sides.
    const inner = Chunk.build(center.state.doc.slice(layout.ours.from, layout.ours.to), center.state.doc.slice(layout.theirs.from, layout.theirs.to), { timeout: 400 });
    for (const chunk of inner) {
      for (const change of chunk.changes) {
        const oursFrom = Math.min(layout.ours.from + change.fromA, layout.ours.to);
        const oursTo = Math.min(layout.ours.from + change.toA, layout.ours.to);
        if (oursTo > oursFrom) centerWords.push({ from: oursFrom, to: oursTo });
        const theirsFrom = Math.min(layout.theirs.from + change.fromB, layout.theirs.to);
        const theirsTo = Math.min(layout.theirs.from + change.toB, layout.theirs.to);
        if (theirsTo > theirsFrom) centerWords.push({ from: theirsFrom, to: theirsTo });
      }
    }
  });
  render(center, [...lineDecorations(center, centerChanges, conflictLines), ...wordDecorations(centerWords, result.length)], [], folded);

  navigation = conflicts.map((conflict, index) => ({ center: conflict, left: oursSpans[index], right: theirsSpans[index] }));
  const extras: NavItem[] = [];
  if (hasBase) {
    countChanges(extras, oursChunks, oursSpans, "left");
    countChanges(extras, theirsChunks, theirsSpans, "right");
  }
  navigation = [...navigation, ...extras].sort((a, b) => position(a) - position(b));
  changeCount.value = extras.length;
  activeIndex.value = Math.min(activeIndex.value, Math.max(0, navigation.length - 1));
  if (hasBase && !manualEditing.value) {
    alignPanes([
      ...(baseView ? [{ view: baseView, ranges: baseSegments(oursChunks, theirsChunks) }] : []),
      { view: left, ranges: baseSegments(oursChunks, theirsChunks).map(segment => mapBaseRange(oursChunks, segment)) },
      { view: right, ranges: baseSegments(oursChunks, theirsChunks).map(segment => mapBaseRange(theirsChunks, segment)) },
    ]);
  }
  scheduleMeasure();
}

function position(item: NavItem) {
  return item.center?.from ?? item.left?.from ?? item.right?.from ?? 0;
}

function locateCenterChanges(into: TextRange[], result: string, chunks: readonly DiffChunk[], doc: string, spans: (TextRange | undefined)[]) {
  let cursor = 0;
  for (const chunk of chunks) {
    const range = { from: chunk.fromB, to: Math.min(chunk.toB, doc.length) };
    if (range.to <= range.from) continue;
    if (spans.some(span => span && overlaps(range, span))) continue;
    const found = locateBlock(result, doc.slice(range.from, range.to), cursor);
    if (!found) continue;
    cursor = found.to;
    into.push(found);
  }
}

function countChanges(into: NavItem[], chunks: readonly DiffChunk[], spans: (TextRange | undefined)[], side: "left" | "right") {
  for (const chunk of chunks) {
    const range = { from: chunk.fromB, to: chunk.toB };
    if (range.to <= range.from) continue;
    if (spans.some(span => span && overlaps(range, span))) continue;
    into.push(side === "left" ? { left: range } : { right: range });
  }
}

function conflictMarkers(view: EditorView, spans: (TextRange | undefined)[], side: "left" | "right") {
  const markers: Range<GutterMarker>[] = [];
  const used = new Set<number>();
  spans.forEach((span, index) => {
    if (!span) return;
    const position = view.state.doc.lineAt(Math.min(span.from, view.state.doc.length)).from;
    if (used.has(position)) return;
    used.add(position);
    markers.push(new ApplyMarker(side, true, () => applyConflict(index, side)).range(position));
  });
  return markers;
}

function applyConflict(index: number, choice: ConflictChoice) {
  if (!centerView) return;
  const conflicts = parseMergeConflicts(centerView.state.doc.toString());
  const conflict = conflicts[index];
  // Decorations may predate an edit; repaint instead of applying a stale block
  // to a document that no longer has a conflict at that index.
  if (!conflict) { schedulePaint(); return; }
  const insert = choice === "both" ? joinConflictSides(conflict.left, conflict.right) : conflict[choice];
  centerView.dispatch({ changes: { from: conflict.from, to: conflict.to, insert }, selection: { anchor: conflict.from }, annotations: isolateHistory.of("full"), effects: EditorView.scrollIntoView(conflict.from, { y: "center" }) });
  centerView.focus();
  paint();
}

function snapToLine(view: EditorView, position: number) {
  const doc = view.state.doc;
  const value = Math.max(0, Math.min(position, doc.length));
  return value >= doc.length ? doc.length : doc.lineAt(value).from;
}

// Add display space, never document text. Both sides and the base pane are
// split on the regions the sides rewrote, so a conflict whose sides have a
// different number of lines still ends on the same row in every pane.
function alignPanes(panes: { view: EditorView; ranges: TextRange[] }[]) {
  if (!panes.length || !panes[0].ranges.length) {
    for (const pane of panes) pane.view.dispatch({ effects: updateSpacers.of(Decoration.none) });
    return;
  }
  const counts = panes.map(({ view, ranges }) => ranges.map(range => {
    const from = Math.max(0, Math.min(range.from, view.state.doc.length));
    const to = Math.max(from, Math.min(range.to, view.state.doc.length));
    return lineCount(view.state.doc.sliceString(from, to));
  }));
  const decorations = panes.map(() => [] as Range<Decoration>[]);
  for (let index = 0; index < panes[0].ranges.length; index++) {
    const max = Math.max(...counts.map(list => list[index]));
    panes.forEach((pane, paneIndex) => {
      const extra = max - counts[paneIndex][index];
      if (extra <= 0) return;
      decorations[paneIndex].push(Decoration.widget({ widget: new Spacer(extra * LINE_HEIGHT), block: true, side: -1 }).range(snapToLine(pane.view, pane.ranges[index].to)));
    });
  }
  panes.forEach((pane, index) => pane.view.dispatch({ effects: updateSpacers.of(Decoration.set(decorations[index], true)) }));
}

function jump(direction: number) {
  if (!navigation.length) return;
  activeIndex.value = (activeIndex.value + direction + navigation.length) % navigation.length;
  const item = navigation[activeIndex.value];
  const targets: [EditorView | undefined, TextRange | undefined][] = [[baseView, item.base], [leftView, item.left], [centerView, item.center], [rightView, item.right]];
  for (const [view, range] of targets) {
    if (!view || !range) continue;
    view.dispatch({ effects: EditorView.scrollIntoView(Math.min(range.from, view.state.doc.length), { y: "center" }) });
  }
  if (centerView && item.center) centerView.dispatch({ selection: { anchor: Math.min(item.center.from, centerView.state.doc.length) } });
}

async function toggleManualEditing() {
  manualEditing.value = !manualEditing.value;
  await nextTick();
  scheduleMeasure();
  paint();
  centerView?.focus();
}

const selectedConflict = computed(() => conflictCount.value > 0);
const originalResult = ref(normalizeGitText(props.result || ""));
let conflictBackups: MergeConflictBackup[] = [];
function resetConflictBackups() {
  const original = normalizeGitText(props.result || "");
  originalResult.value = original;
  conflictBackups = parseMergeConflicts(original).map(original => ({
    original,
    current: { from: original.from, to: original.to },
    text: originalResult.value.slice(original.from, original.to),
  }));
}
watch(() => props.result, resetConflictBackups, { immediate: true });
function choose(choice: ConflictChoice) {
  if (!centerView) return;
  const text = centerView.state.doc.toString();
  const conflicts = parseMergeConflicts(text);
  const cursor = centerView.state.selection.main.head;
  const conflict = conflicts.find(c => cursor >= c.from && cursor <= c.to) || conflicts.find(c => c.from >= cursor) || conflicts[0];
  if (!conflict) return;
  const insert = choice === "both" ? joinConflictSides(conflict.left, conflict.right) : conflict[choice];
  centerView.dispatch({ changes: { from: conflict.from, to: conflict.to, insert }, selection: { anchor: conflict.from }, annotations: isolateHistory.of("full"), effects: EditorView.scrollIntoView(conflict.from, { y: "center" }) });
  centerView.focus(); paint();
}

// Applying a side is only safe where the other side did not touch the same
// base lines. Locate the untouched base text in the result and swap in the
// changed side, which is exactly the set a merge could have taken silently.
function applyNonConflicting() {
  const center = centerView;
  if (!center) return;
  const baseText = normalizeGitText(props.base || "");
  if (!baseText || !leftView || !rightView) { applyNonConflictingByDiff(); return; }
  const leftText = leftView.state.doc.toString();
  const rightText = rightView.state.doc.toString();
  const conflicts = parseMergeConflicts(center.state.doc.toString());
  const oursSpans = locateBlocks(leftText, conflicts.map(conflict => conflict.left));
  const theirsSpans = locateBlocks(rightText, conflicts.map(conflict => conflict.right));
  const baseDoc = Text.of(baseText.split("\n"));
  const oursChunks = Chunk.build(baseDoc, leftView.state.doc, { timeout: 1000 });
  const theirsChunks = Chunk.build(baseDoc, rightView.state.doc, { timeout: 1000 });
  const edits: { from: number; to: number; insert: string }[] = [];
  const sides = [
    { chunks: oursChunks, spans: oursSpans, other: theirsChunks, doc: leftText },
    { chunks: theirsChunks, spans: theirsSpans, other: oursChunks, doc: rightText },
  ];
  for (const side of sides) {
    for (const chunk of side.chunks) {
      const range = { from: chunk.fromB, to: chunk.toB };
      if (side.spans.some(span => span && overlaps(range, span))) continue;
      const baseRange = { from: chunk.fromA, to: chunk.toA };
      const probe = baseRange.from === baseRange.to ? { from: baseRange.from, to: baseRange.from + 1 } : baseRange;
      if (side.other.some(other => overlaps(probe, { from: other.fromA, to: other.toA }))) continue;
      const needle = baseText.slice(baseRange.from, baseRange.to);
      if (!needle) continue;
      edits.push({ from: baseRange.from, to: baseRange.to, insert: side.doc.slice(range.from, range.to) });
    }
  }
  const text = center.state.doc.toString();
  const targets: { from: number; to: number; insert: string }[] = [];
  let cursor = 0;
  for (const edit of edits.sort((a, b) => a.from - b.from)) {
    const found = locateBlock(text, baseText.slice(edit.from, edit.to), cursor);
    if (!found) continue;
    cursor = found.to;
    targets.push({ from: found.from, to: found.to, insert: edit.insert });
  }
  for (const target of targets.reverse()) {
    center.dispatch({ changes: { from: target.from, to: target.to, insert: target.insert }, annotations: isolateHistory.of("full") });
  }
  paint();
  if (!targets.length) ElMessage.info("没有可自动应用的差异，请直接处理冲突块");
  else if (conflictCount.value) ElMessage.info("已应用非冲突修改，仍有 " + conflictCount.value + " 处冲突需要处理");
  else ElMessage.success("已应用全部非冲突修改");
}

function applyNonConflictingByDiff() {
  const center = centerView;
  if (!center) return;
  let text = center.state.doc.toString();
  let conflicts = parseMergeConflicts(text);
  for (const side of [{ view: leftView }, { view: rightView }]) {
    if (!side.view) continue;
    const chunks = Chunk.build(side.view.state.doc, center.state.doc, { timeout: 1000 });
    for (const chunk of [...chunks].reverse()) {
      if (conflicts.some(conflict => overlaps({ from: chunk.fromB, to: chunk.toB }, conflict))) continue;
      if (chunk.fromA === chunk.toA && chunk.fromB === chunk.toB) continue;
      const source = side.view.state.doc.sliceString(chunk.fromA, chunk.toA);
      center.dispatch({ changes: { from: chunk.fromB, to: chunk.toB, insert: source }, annotations: isolateHistory.of("full") });
      text = center.state.doc.toString(); conflicts = parseMergeConflicts(text);
    }
  }
  paint();
  if (conflictCount.value) ElMessage.info("已应用非冲突修改，仍有 " + conflictCount.value + " 处冲突需要处理");
  else ElMessage.success("已应用全部非冲突修改");
}

function resetConflict() {
  if (!centerView) return;
  const text = centerView.state.doc.toString();
  const conflicts = parseMergeConflicts(text);
  const cursor = centerView.state.selection.main.head;
  const conflict = conflicts.find(c => cursor >= c.from && cursor <= c.to) || conflicts.find(c => c.from >= cursor) || conflicts[0];
  // Pick the backup whose mapped range contains the cursor. If a prior choice
  // removed the marker, mapPos still preserves enough of its endpoints to
  // restore the pristine marker at the correct place.
  const match = takeMergeConflictBackup(conflictBackups, cursor) || (conflict ? takeMergeConflictBackup(conflictBackups, conflict.from) : undefined);
  if (!match) return;
  const { backup, index } = match;
  const from = Math.min(backup.current.from, text.length), to = Math.min(backup.current.to, text.length);
  centerView.dispatch({ changes: { from, to, insert: backup.text }, annotations: isolateHistory.of("full"), selection: { anchor: from } });
  conflictBackups = conflictBackups.map((item, i) => i === index ? { ...item, current: { from, to: from + backup.text.length } } : item);
  centerView.focus(); paint();
}

const canResetConflict = computed(() => conflictCount.value > 0 || conflictBackups.length > 0);


function synchronize(source: HTMLElement, axis: "x" | "y") {
  if (syncing) return;
  syncing = true;
  const x = axis === "x";
  const extent = x ? source.scrollWidth - source.clientWidth : source.scrollHeight - source.clientHeight;
  const ratio = extent > 0 ? (x ? source.scrollLeft : source.scrollTop) / extent : 0;
  if (x) xRatio.value = ratio; else yRatio.value = ratio;
  for (const target of views().map(v => v.scrollDOM)) {
    if (!target || target === source) continue;
    const max = x ? target.scrollWidth - target.clientWidth : target.scrollHeight - target.clientHeight;
    if (x) target.scrollLeft = ratio * max;
    else target.scrollTop = ratio * max;
  }
  requestAnimationFrame(() => { syncing = false; });
}
function scrollGlobal(axis: "x" | "y", value: number) {
  const ratio = Math.max(0, Math.min(1, value));
  if (axis === "x") xRatio.value = ratio; else yRatio.value = ratio;
  syncing = true;
  for (const v of views()) {
    const el = v.scrollDOM;
    if (axis === "x") el.scrollLeft = ratio * (el.scrollWidth - el.clientWidth);
    else el.scrollTop = ratio * (el.scrollHeight - el.clientHeight);
  }
  requestAnimationFrame(() => { syncing = false; });
}
function dragScrollbar(event: PointerEvent, axis: "x" | "y") {
  event.preventDefault();
  const track = event.currentTarget as HTMLElement;
  track.focus();
  const rect = track.getBoundingClientRect();
  const length = axis === "x" ? rect.width : rect.height;
  const size = axis === "x" ? horizontalThumb.value : verticalThumb.value;
  const travel = length * (1 - size / 100);
  if (travel <= 0) return;
  const coordinate = (e: PointerEvent) => axis === "x" ? e.clientX - rect.left : e.clientY - rect.top;
  const origin = coordinate(event);
  const current = axis === "x" ? xRatio.value : yRatio.value;
  const onThumb = (event.target as HTMLElement).classList.contains("git-global-thumb");
  const offset = onThumb ? origin - current * travel : length * size / 200;
  const move = (e: PointerEvent) => scrollGlobal(axis, (coordinate(e) - offset) / travel);
  const end = () => { track.removeEventListener("pointermove", move); track.removeEventListener("pointerup", end); track.removeEventListener("pointercancel", end); };
  track.setPointerCapture(event.pointerId);
  track.addEventListener("pointermove", move);
  track.addEventListener("pointerup", end);
  track.addEventListener("pointercancel", end);
  move(event);
}
function scrollbarKey(event: KeyboardEvent, axis: "x" | "y") {
  const value = axis === "x" ? xRatio.value : yRatio.value;
  const step = event.key === "PageDown" || event.key === "PageUp" ? 0.15 : 0.025;
  if (["Home", "End", "ArrowDown", "ArrowUp", "ArrowLeft", "ArrowRight", "PageDown", "PageUp"].includes(event.key)) {
    event.preventDefault();
    scrollGlobal(axis, event.key === "Home" ? 0 : event.key === "End" ? 1 : value + (["ArrowDown", "ArrowRight", "PageDown"].includes(event.key) ? step : -step));
  }
}

async function mountEditors() {
  await nextTick();
  if (!leftElement.value || !rightElement.value) return;
  views().forEach(v => v.destroy());
  leftView = createEditor(leftElement.value, props.left, false, "left");
  baseView = props.merge && baseOpen.value && baseElement.value ? createEditor(baseElement.value, props.base || "", false) : undefined;
  rightView = createEditor(rightElement.value, props.right, false, "right");
  centerView = props.merge && resultElement.value ? createEditor(resultElement.value, props.result || "", true) : undefined;
  for (const view of views()) {
    let lastTop = 0, lastLeft = 0;
    view.scrollDOM.addEventListener("scroll", () => {
      if (view.scrollDOM.scrollTop !== lastTop) synchronize(view.scrollDOM, "y");
      if (view.scrollDOM.scrollLeft !== lastLeft) synchronize(view.scrollDOM, "x");
      lastTop = view.scrollDOM.scrollTop; lastLeft = view.scrollDOM.scrollLeft;
    });
  }
  observer?.disconnect();
  observer = new ResizeObserver(scheduleMeasure);
  for (const view of views()) observer.observe(view.dom);
  paint();
}
watch(() => [props.left, props.base, props.right, props.result, props.merge, baseOpen.value], mountEditors);
onMounted(mountEditors);
onBeforeUnmount(() => { disposed = true; clearTimeout(timer); cancelAnimationFrame(frame); observer?.disconnect(); views().forEach(v => v.destroy()); });
</script>

<template>
  <div class="git-compare-editor" :class="{ 'is-merge': merge, 'has-base': baseOpen && !manualEditing, 'is-manual': manualEditing }">
    <div class="git-compare-controls">
      <span class="git-compare-legend"><i class="change" />变更 <i class="conflict" />冲突</span>
      <span>{{ changeCount }} 处差异<span v-if="merge"> · {{ conflictCount }} 处待处理冲突</span></span>
      <el-button text size="small" :icon="ChevronUp" @click="jump(-1)">上一处</el-button>
      <el-button text size="small" :icon="ChevronDown" @click="jump(1)">下一处</el-button>
      <template v-if="merge">
        <el-button size="small" :icon="FilePenLine" :type="manualEditing ? 'primary' : ''" :aria-pressed="manualEditing" @click="toggleManualEditing">{{ manualEditing ? '返回并排对照' : '手动编辑最终文件' }}</el-button>
        <template v-if="!manualEditing">
          <el-button size="small" :icon="History" :type="baseOpen ? 'primary' : ''" :aria-pressed="baseOpen" @click="baseOpen = !baseOpen">共同祖先</el-button>
          <el-button size="small" :icon="GitMerge" :disabled="!conflictCount" @click="applyNonConflicting">应用非冲突</el-button>
          <el-button size="small" :icon="ArrowRight" :disabled="!selectedConflict" @click="choose('left')">使用左侧</el-button>
          <el-button size="small" :icon="GitMerge" :disabled="!selectedConflict" @click="choose('both')">合并两侧（左后右）</el-button>
          <el-button size="small" :icon="ArrowLeft" :disabled="!selectedConflict" @click="choose('right')">使用右侧</el-button>
        </template>
        <el-button size="small" :icon="RotateCcw" :disabled="!canResetConflict" @click="resetConflict">重置当前冲突</el-button>
      </template>
    </div>
    <div class="git-compare-headings">
      <template v-if="manualEditing">
        <strong>手动编辑 · 最终文件</strong>
        <span>{{ conflictCount }} 处冲突标记 · 直接编辑或粘贴合并后的内容</span>
      </template>
      <template v-else>
        <span v-if="merge && baseOpen">共同祖先 · stage 1 · 只读</span>
        <span>{{ merge ? '当前分支 · 只读' : '原始版本 · 只读' }}</span>
        <strong v-if="merge">最终文件 · 可编辑完整内容</strong>
        <span>{{ merge ? '传入分支 · 只读' : '当前版本 · 只读' }}</span>
      </template>
    </div>
    <div class="git-compare-body">
      <div v-if="merge && baseOpen && !manualEditing" ref="baseElement" class="git-code-pane base" />
      <div v-show="!manualEditing" ref="leftElement" class="git-code-pane left" />
      <div v-if="merge" ref="resultElement" class="git-code-pane result" />
      <div v-show="!manualEditing" ref="rightElement" class="git-code-pane right" />
      <div ref="vertical" class="git-global-vertical" role="scrollbar" tabindex="0" aria-label="全局纵向滚动条" aria-orientation="vertical" aria-valuemin="0" aria-valuemax="100" :aria-valuenow="Math.round(yRatio * 100)" @pointerdown="dragScrollbar($event, 'y')" @keydown="scrollbarKey($event, 'y')">
        <div class="git-global-thumb" :style="{ height: `${verticalThumb}%`, top: `${yRatio * (100 - verticalThumb)}%` }" />
      </div>
    </div>
    <div ref="horizontal" class="git-global-horizontal" role="scrollbar" tabindex="0" aria-label="全局横向滚动条" aria-orientation="horizontal" aria-valuemin="0" aria-valuemax="100" :aria-valuenow="Math.round(xRatio * 100)" @pointerdown="dragScrollbar($event, 'x')" @keydown="scrollbarKey($event, 'x')">
      <div class="git-global-thumb" :style="{ width: `${horizontalThumb}%`, left: `${xRatio * (100 - horizontalThumb)}%` }" />
    </div>
  </div>
</template>

<style scoped>
.git-compare-editor { --columns: 2; border: 1px solid var(--line-strong); background: var(--field-bg); }
.git-compare-editor.is-merge { --columns: 3; }
.git-compare-editor.is-merge.has-base { --columns: 4; }
.git-compare-editor.is-manual { --columns: 2; }
.git-compare-controls { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; min-height: 42px; padding: 7px 10px; border-bottom: 1px solid var(--line-strong); font-size: 12px; color: var(--text-soft); }
.git-compare-controls :deep(.el-button + .el-button) { margin-left: 0; }
.git-compare-legend { display: inline-flex; align-items: center; gap: 7px; margin-right: auto; }
.git-compare-legend i { width: 10px; height: 10px; border-radius: 2px; }
.git-compare-legend .change { background: #70b8f580; }
.git-compare-legend .conflict { background: #ef5e67b0; }
.git-compare-headings { display: grid; grid-template-columns: repeat(var(--columns), minmax(0, 1fr)); padding-right: 16px; border-bottom: 1px solid var(--line-strong); background: var(--surface-2); color: var(--text-soft); font-size: 12px; }
.git-compare-editor.is-manual .git-compare-headings { grid-template-columns: minmax(0, 1fr) auto; }
.git-compare-headings > * { padding: 10px 12px; border-right: 1px solid var(--line-strong); }
.git-compare-headings strong { color: var(--accent-strong); }
.git-compare-body { display: grid; grid-template-columns: repeat(var(--columns), minmax(0, 1fr)) 16px; height: min(65vh, 760px); min-height: 280px; overflow: hidden; }
.git-compare-editor.is-manual .git-compare-body { grid-template-columns: minmax(0, 1fr) 16px; }
.git-code-pane { min-width: 0; min-height: 0; overflow: hidden; border-right: 1px solid var(--line-strong); }
.git-code-pane.result { box-shadow: inset 0 0 0 1px #79b8ec88; }
.git-code-pane.base { background: #151b2170; }
.git-code-pane :deep(.cm-editor) { height: 100%; }
.git-code-pane :deep(.cm-scroller) { scrollbar-width: thin; scrollbar-color: #66798e #151b21; }
.git-code-pane :deep(.cm-scroller::-webkit-scrollbar) { width: 0; height: 12px; }
.git-code-pane :deep(.cm-scroller::-webkit-scrollbar-thumb) { background: #66798e; border: 2px solid #151b21; border-radius: 6px; }
.git-code-pane :deep(.git-apply-arrow) { display: inline-grid; place-items: center; width: 24px; height: 20px; padding: 0; border: 1px solid #76b8ed70; border-radius: 3px; background: #284863; color: #b7ddff; cursor: pointer; }
.git-code-pane :deep(.git-apply-arrow.is-conflict) { background: #77343d; border-color: #f1858c99; color: #ffd1d4; }
.git-code-pane :deep(.git-apply-arrow:hover) { filter: brightness(1.4); }
.git-code-pane :deep(.git-conflict-bar) { display: flex; align-items: center; gap: 8px; box-sizing: border-box; min-height: 22px; padding: 2px 8px; border-top: 1px solid #ef5e6740; border-bottom: 1px solid #ef5e6740; background: #2f2b2c; color: #e2cdd0; font-size: 11px; line-height: 16px; user-select: none; }
.git-code-pane :deep(.git-conflict-bar.is-ours) { border-left: 3px solid #6ba6df; padding-left: 6px; }
.git-code-pane :deep(.git-conflict-bar.is-theirs) { border-left: 3px solid #d8a05c; padding-left: 6px; }
.git-code-pane :deep(.git-conflict-bar-label) { overflow: hidden; color: #e8c9cc; font-weight: 600; text-overflow: ellipsis; white-space: nowrap; }
.git-code-pane :deep(.git-conflict-bar-meta) { color: var(--muted); white-space: nowrap; }
.git-code-pane :deep(.git-conflict-bar-actions) { display: flex; gap: 4px; margin-left: auto; }
.git-code-pane :deep(.git-conflict-choose) { padding: 1px 6px; border: 1px solid #8d6a6f; border-radius: 3px; background: #3a3234; color: #e6d6d8; font: inherit; cursor: pointer; }
.git-code-pane :deep(.git-conflict-choose:hover) { border-color: #b98a90; background: #4a3c3f; }
.git-code-pane :deep(.git-conflict-gap) { height: 6px; border-bottom: 1px solid #ef5e6740; background: #2f2b2c; }
.git-global-vertical, .git-global-horizontal { position: relative; overflow: hidden; background: #18202b; touch-action: none; cursor: pointer; }
.git-global-horizontal { height: 16px; }
.git-global-thumb { position: absolute; box-sizing: border-box; border: 3px solid #18202b; border-radius: 8px; background: #7a8c9f; }
.git-global-vertical .git-global-thumb { width: 16px; }
.git-global-horizontal .git-global-thumb { height: 16px; }
.git-global-vertical:hover .git-global-thumb, .git-global-horizontal:hover .git-global-thumb { background: #a9c3dd; }
.git-global-vertical:focus-visible, .git-global-horizontal:focus-visible { outline: 1px solid #a9c3dd; outline-offset: -1px; }
</style>
