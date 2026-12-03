<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { basicSetup } from "codemirror";
import { isolateHistory } from "@codemirror/commands";
import { EditorState, RangeSet, StateEffect, StateField, Text, type Range } from "@codemirror/state";
import { Decoration, EditorView, GutterMarker, WidgetType, gutter, type DecorationSet } from "@codemirror/view";
import { Chunk } from "@codemirror/merge";
import { ElMessage } from "element-plus";
import { ArrowLeft, ArrowRight, ChevronDown, ChevronUp, FilePenLine, GitMerge, RotateCcw } from "@lucide/vue";
import { editorTheme } from "../editorTheme";
import { joinConflictSides, normalizeGitText, overlaps, parseMergeConflicts, type TextRange } from "../gitMerge";
import { baseSegments, conflictLayout, lineCount, locateBlock, locateBlocks, mapBaseRange, type DiffChunk } from "../gitMergeDiff";
import { conflictContentLabel, mapMergeConflictBackups, takeMergeConflictBackup, type MergeConflictBackup } from "../gitMergeState";
import FileTypeIcon from "./FileTypeIcon.vue";

const props = defineProps<{ left: string; right: string; base?: string; result?: string; merge?: boolean; path?: string }>();
const emit = defineEmits<{ change: [content: string]; conflicts: [count: number] }>();
const leftElement = ref<HTMLElement>();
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
const manualEditing = ref(false);
const navEntries = ref<NavEntry[]>([]);
const navFilter = ref<"all" | "conflict" | "change">("all");
const activeEntry = ref("");
const sidebarOpen = ref(true);
const resolvedConflictCount = ref(0);
const fileName = computed(() => (props.path || "").split("/").filter(Boolean).pop() || "");
const dirPath = computed(() => {
  const parts = (props.path || "").split("/");
  parts.pop();
  const value = parts.join("/");
  return value ? value + "/" : "";
});
const navGroups = computed(() => {
  const groups: { key: string; label: string; count: number; entries: NavEntry[] }[] = [];
  if (navFilter.value !== "change") {
    groups.push({ key: "conflict", label: "待处理冲突", count: conflictCount.value, entries: navEntries.value.filter(entry => entry.kind === "conflict") });
  }
  if (navFilter.value !== "conflict") {
    groups.push({ key: "change", label: "自动合并变更", count: changeCount.value, entries: navEntries.value.filter(entry => entry.kind === "change") });
  }
  if (navFilter.value === "all" && resolvedConflictCount.value) {
    groups.push({ key: "resolved", label: "已解决", count: resolvedConflictCount.value, entries: navEntries.value.filter(entry => entry.kind === "resolved") });
  }
  return groups.filter(group => group.entries.length);
});
let leftView: EditorView | undefined, centerView: EditorView | undefined, rightView: EditorView | undefined;
let observer: ResizeObserver | undefined;
let timer: ReturnType<typeof setTimeout> | undefined;
let frame = 0;
let syncing = false;
let disposed = false;
const LINE_HEIGHT = 21;

type NavItem = { center?: TextRange; base?: TextRange; left?: TextRange; right?: TextRange };
type NavEntryKind = "conflict" | "resolved" | "change";
type NavEntry = {
  key: string;
  kind: NavEntryKind;
  side: "left" | "right" | "center";
  index: number;
  title: string;
  line: number;
  endLine: number;
  lines: number;
  preview: string;
  top: number;
  height: number;
  from: number;
};
let navigation: NavItem[] = [];
const views = () => [leftView, centerView, rightView].filter((v): v is EditorView => Boolean(v));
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
  constructor(
    readonly side: "left" | "right",
    readonly index: number,
    readonly total: number,
    readonly apply: () => void,
  ) { super(); }
  eq(other: GutterMarker) {
    return other instanceof ApplyMarker && other.side === this.side && other.index === this.index && other.total === this.total;
  }
  toDOM() {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "git-apply-arrow is-" + this.side;
    button.title = (this.side === "left" ? "采用当前分支这一块" : "采用传入分支这一块") + " · 冲突 " + (this.index + 1) + "/" + this.total;
    button.setAttribute("aria-label", button.title);
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 24 24"); svg.setAttribute("width", "15"); svg.setAttribute("height", "15");
    const paths = this.side === "left" ? ["M4 6l6 6-6 6", "M13 6l6 6-6 6"] : ["M20 6l-6 6 6 6", "M11 6l-6 6 6 6"];
    for (const d of paths) {
      const path = document.createElementNS(svg.namespaceURI, "path");
      path.setAttribute("d", d);
      path.setAttribute("fill", "none"); path.setAttribute("stroke", "currentColor");
      path.setAttribute("stroke-width", "2"); path.setAttribute("stroke-linecap", "round"); path.setAttribute("stroke-linejoin", "round");
      svg.append(path);
    }
    button.append(svg);
    button.addEventListener("mousedown", e => e.preventDefault());
    button.addEventListener("click", this.apply);
    return button;
  }
}
const updateArrowsLeft = StateEffect.define<Range<GutterMarker>[]>();
const arrowsLeft = StateField.define<RangeSet<GutterMarker>>({
  create: () => RangeSet.empty,
  update(value, tr) {
    value = value.map(tr.changes);
    for (const e of tr.effects) if (e.is(updateArrowsLeft)) value = RangeSet.of(e.value, true);
    return value;
  },
});
const updateArrowsRight = StateEffect.define<Range<GutterMarker>[]>();
const arrowsRight = StateField.define<RangeSet<GutterMarker>>({
  create: () => RangeSet.empty,
  update(value, tr) {
    value = value.map(tr.changes);
    for (const e of tr.effects) if (e.is(updateArrowsRight)) value = RangeSet.of(e.value, true);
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
    extensions: [basicSetup, editorTheme, highlights, spacers, folds, side === "left" ? arrowsLeft : arrowsRight,
      EditorState.readOnly.of(!editable), EditorView.editable.of(editable),
      EditorView.contentAttributes.of({ "aria-label": editable ? "最终文件，可编辑完整内容" : side === "left" ? "左侧完整文件" : "右侧完整文件" }),
      ...(side && props.merge ? [gutter({
        class: "git-arrow-gutter is-" + side,
        side: side === "left" ? "after" : "before",
        markers: v => v.state.field(side === "left" ? arrowsLeft : arrowsRight),
      })] : []),
      EditorView.theme({
        "&": { height: "100%", fontSize: "12px" },
        ".cm-scroller": { overflow: "scroll", fontFamily: "var(--font-mono, monospace)", lineHeight: "21px", scrollbarGutter: "stable" },
        ".cm-content": { padding: "6px 0 40px" },
        ".cm-line": { padding: "0 8px" },
        ".cm-gutters": { backgroundColor: "var(--surface-2)", color: "var(--muted)", borderRight: "1px solid var(--line-strong)" },
        ".cm-activeLine": { backgroundColor: "#5588aa15" },
        ".git-arrow-gutter .cm-gutterElement": { width: "30px", padding: "0", textAlign: "center" },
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
  for (const view of views()) {
    const gutterWidth = view.dom.querySelector<HTMLElement>(".cm-gutters")?.offsetWidth ?? 0;
    view.dom.style.setProperty("--git-gutter-width", gutterWidth + "px");
    view.dom.style.setProperty("--git-viewport-width", Math.max(0, view.scrollDOM.clientWidth - gutterWidth) + "px");
  }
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
function lineDecorations(view: EditorView, changed: TextRange[], conflicts: TextRange[], side?: "left" | "right" | "center") {
  const classes = new Map<number, string>();
  const suffix = side ? " side-" + side : "";
  collectLines(view, changed, "git-line-change" + suffix, classes);
  collectLines(view, conflicts, "git-line-conflict" + suffix, classes, true);
  return [...classes].map(([position, className]) => Decoration.line({ class: className }).range(position));
}
function wordDecorations(ranges: TextRange[], limit: number, side?: "left" | "right" | "center") {
  const decorations: Range<Decoration>[] = [];
  const className = side ? "git-word-change side-" + side : "git-word-change";
  for (const range of ranges) {
    const from = Math.max(0, Math.min(range.from, limit));
    const to = Math.max(from, Math.min(range.to, limit));
    if (to > from) decorations.push(Decoration.mark({ class: className }).range(from, to));
  }
  return decorations;
}
function render(view: EditorView, decorations: Range<Decoration>[], markers: Range<GutterMarker>[] = [], folded: Range<Decoration>[] = []) {
  view.dispatch({ effects: [updateHighlights.of(Decoration.set(decorations, true)), updateFolds.of(Decoration.set(folded, true))] });
  if (view.state.field(arrowsLeft, false) !== undefined) view.dispatch({ effects: updateArrowsLeft.of(markers) });
  else if (view.state.field(arrowsRight, false) !== undefined) view.dispatch({ effects: updateArrowsRight.of(markers) });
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
  render(left, [...lineDecorations(left, leftDiff.changes, [], "left"), ...wordDecorations(leftDiff.words, leftText.length, "left")]);
  render(right, [...lineDecorations(right, rightDiff.changes, [], "right"), ...wordDecorations(rightDiff.words, rightText.length, "right")]);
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

  render(left, [...lineDecorations(left, leftDiff.changes, leftConflicts, "left"), ...wordDecorations(leftDiff.words, leftText.length, "left")], conflictMarkers(left, oursSpans, "left"));
  render(right, [...lineDecorations(right, rightDiff.changes, rightConflicts, "right"), ...wordDecorations(rightDiff.words, rightText.length, "right")], conflictMarkers(right, theirsSpans, "right"));

  // Auto-merged blocks already sit in the result; locate them by their text so
  // the editable pane keeps showing what each side brought in.
  const centerChanges: TextRange[] = [];
  if (hasBase) {
    locateCenterChanges(centerChanges, result, oursChunks, leftText, oursSpans);
    locateCenterChanges(centerChanges, result, theirsChunks, rightText, theirsSpans);
  }

  const folded: Range<Decoration>[] = [];
  const centerWords: TextRange[] = [];
  const centerOurs: TextRange[] = [];
  const centerTheirs: TextRange[] = [];
  conflicts.forEach((conflict, index) => {
    const layout = layouts[index];
    if (!layout) return;
    if (layout.ours.to > layout.ours.from) centerOurs.push(layout.ours);
    if (layout.theirs.to > layout.theirs.from) centerTheirs.push(layout.theirs);
    if (!manualEditing.value) {
      const label = "冲突 " + (index + 1) + "/" + conflicts.length;
      const oursMeta = "当前分支 · " + lineCount(conflict.left) + " 行 · " + conflictContentLabel(conflict.left, conflict.right);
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
  const centerClasses = new Map<number, string>();
  collectLines(center, centerChanges, "git-line-change side-center", centerClasses);
  collectLines(center, centerOurs, "git-line-conflict side-center conf-ours", centerClasses, true);
  collectLines(center, centerTheirs, "git-line-conflict side-center conf-theirs", centerClasses, true);
  const centerDecorations: Range<Decoration>[] = [...centerClasses].map(([position, className]) => Decoration.line({ class: className }).range(position));
  centerDecorations.push(...wordDecorations(centerWords, result.length, "center"));
  render(center, centerDecorations, [], folded);

  const navMeta = new Map<NavItem, { kind: "conflict" | "change"; side: "left" | "right" | "center"; title: string; preview: string }>();
  const conflictItems: NavItem[] = conflicts.map((conflict, index) => {
    const item: NavItem = { center: conflict, left: oursSpans[index], right: theirsSpans[index] };
    navMeta.set(item, {
      kind: "conflict",
      side: "center",
      title: "冲突 " + (index + 1) + "/" + conflicts.length,
      preview: previewLine(conflict.left || conflict.right),
    });
    return item;
  });
  const extras: NavItem[] = [];
  if (hasBase) {
    countChanges(extras, oursChunks, oursSpans, "left", leftText, navMeta);
    countChanges(extras, theirsChunks, theirsSpans, "right", rightText, navMeta);
  }
  navigation = [...conflictItems, ...extras].sort((a, b) => position(a) - position(b));
  changeCount.value = extras.length;
  activeIndex.value = Math.min(activeIndex.value, Math.max(0, navigation.length - 1));

  const entries: NavEntry[] = [];
  navigation.forEach((item, index) => {
    const meta = navMeta.get(item);
    if (!meta) return;
    const view = meta.side === "left" ? left : meta.side === "right" ? right : center;
    const range = meta.side === "left" ? item.left : meta.side === "right" ? item.right : item.center;
    if (!range) return;
    entries.push(makeNavEntry("nav:" + index, meta.kind, meta.side, index, meta.title, view, range, meta.preview));
  });
  const resolvedItems: NavEntry[] = [];
  conflictBackups.forEach((backup, index) => {
    if (conflicts.some(conflict => backup.current.from < conflict.to && backup.current.to > conflict.from)) return;
    resolvedItems.push(makeNavEntry("resolved:" + index, "resolved", "center", -1, "冲突已解决", center, backup.current, previewLine(backup.original.left || backup.original.right)));
  });
  resolvedConflictCount.value = resolvedItems.length;
  navEntries.value = [
    ...entries.filter(entry => entry.kind === "conflict"),
    ...entries.filter(entry => entry.kind === "change"),
    ...resolvedItems,
  ];
  const current = navEntries.value.find(entry => entry.index === activeIndex.value);
  activeEntry.value = current?.key ?? navEntries.value.find(entry => entry.kind === "conflict")?.key ?? navEntries.value[0]?.key ?? "";
  if (hasBase && !manualEditing.value) {
    alignPanes([
      { view: left, ranges: baseSegments(oursChunks, theirsChunks).map(segment => mapBaseRange(oursChunks, segment)) },
      { view: right, ranges: baseSegments(oursChunks, theirsChunks).map(segment => mapBaseRange(theirsChunks, segment)) },
    ]);
  }
  scheduleMeasure();
}

function position(item: NavItem) {
  return item.center?.from ?? item.left?.from ?? item.right?.from ?? 0;
}

function previewLine(text: string) {
  const line = text.split("\n").find(value => value.trim().length) ?? "";
  return line.trim().slice(0, 88) || "（空行）";
}

function makeNavEntry(key: string, kind: NavEntryKind, side: "left" | "right" | "center", index: number, title: string, view: EditorView, range: TextRange, preview: string): NavEntry {
  const doc = view.state.doc;
  const from = Math.max(0, Math.min(range.from, doc.length));
  const to = Math.max(from, Math.min(range.to, doc.length));
  const line = doc.lineAt(from).number;
  const endLine = doc.lineAt(Math.max(from, to - 1)).number;
  const total = Math.max(1, doc.lines);
  const lines = Math.max(1, endLine - line + 1);
  return {
    key, kind, side, index, title, line, endLine, lines, preview,
    top: (line - 1) / total * 100,
    height: Math.max(1.2, lines / total * 100),
    from,
  };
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

function countChanges(
  into: NavItem[],
  chunks: readonly DiffChunk[],
  spans: (TextRange | undefined)[],
  side: "left" | "right",
  doc: string,
  meta: Map<NavItem, { kind: "conflict" | "change"; side: "left" | "right" | "center"; title: string; preview: string }>,
) {
  for (const chunk of chunks) {
    const range = { from: chunk.fromB, to: chunk.toB };
    if (range.to <= range.from) continue;
    if (spans.some(span => span && overlaps(range, span))) continue;
    const item: NavItem = side === "left" ? { left: range } : { right: range };
    meta.set(item, {
      kind: "change",
      side,
      title: side === "left" ? "当前分支变更" : "传入分支变更",
      preview: previewLine(doc.slice(range.from, range.to)),
    });
    into.push(item);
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
    markers.push(new ApplyMarker(side, index, spans.length, () => applyConflict(index, side)).range(position));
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
  if (direction) {
    // While conflicts remain these buttons step through the blocks that need a
    // decision, so the auto-merged changes in between never swallow a click.
    const conflicts = navEntries.value.filter(value => value.kind === "conflict").map(value => value.index);
    const pool = conflicts.length ? conflicts : navigation.map((_, index) => index);
    const at = pool.indexOf(activeIndex.value);
    activeIndex.value = at < 0
      ? pool[direction > 0 ? 0 : pool.length - 1]
      : pool[(at + direction + pool.length) % pool.length];
  }
  reveal(navigation[activeIndex.value]);
  const entry = navEntries.value.find(value => value.index === activeIndex.value);
  if (entry) activeEntry.value = entry.key;
}

// Scroll every pane that owns part of the block, and put the cursor in the
// editable result so apply/reset keep acting on the block the user is seeing.
function reveal(item: NavItem) {
  const targets: [EditorView | undefined, TextRange | undefined][] = [[leftView, item.left], [centerView, item.center], [rightView, item.right]];
  for (const [view, range] of targets) {
    if (!view || !range) continue;
    view.dispatch({ effects: EditorView.scrollIntoView(Math.min(range.from, view.state.doc.length), { y: "center" }) });
  }
  if (centerView && item.center) centerView.dispatch({ selection: { anchor: Math.min(item.center.from, centerView.state.doc.length) } });
}

function jumpToEntry(entry: NavEntry) {
  activeEntry.value = entry.key;
  if (entry.index >= 0) {
    activeIndex.value = entry.index;
    jump(0);
    return;
  }
  if (!centerView) return;
  centerView.dispatch({ effects: EditorView.scrollIntoView(Math.min(entry.from, centerView.state.doc.length), { y: "center" }) });
}

async function copyPath() {
  if (!props.path) return;
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(props.path);
    } else {
      const area = document.createElement("textarea");
      area.value = props.path;
      area.style.position = "fixed";
      area.style.opacity = "0";
      document.body.appendChild(area);
      area.select();
      document.execCommand("copy");
      area.remove();
    }
    ElMessage.success("已复制文件路径");
  } catch {
    ElMessage.warning("复制失败，请手动选择路径");
  }
}

async function toggleManualEditing() {
  manualEditing.value = !manualEditing.value;
  await nextTick();
  // The grid collapses to one column (or expands back to three) in this
  // render; measure before painting so the conflict bands never flash at the
  // previous width.
  measure();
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
  // Observe the scroll container itself: it is the element whose width the
  // conflict bands are sized against, and it also catches dialog/grid resizes.
  for (const view of views()) { observer.observe(view.dom); observer.observe(view.scrollDOM); }
  paint();
}
watch(() => [props.left, props.base, props.right, props.result, props.merge], mountEditors);
onMounted(mountEditors);
onBeforeUnmount(() => { disposed = true; clearTimeout(timer); cancelAnimationFrame(frame); observer?.disconnect(); views().forEach(v => v.destroy()); });
</script>

<template>
  <div class="git-compare-editor" :class="{ 'is-merge': merge, 'is-manual': manualEditing, 'has-sidebar': merge && sidebarOpen }">
    <div v-if="merge" class="git-merge-filebar">
      <FileTypeIcon :path="path || ''" :size="18" />
      <div class="git-merge-file-title">
        <strong>{{ fileName || '未命名文件' }}</strong>
        <span v-if="dirPath" class="git-merge-file-dir" :title="path">{{ dirPath }}</span>
      </div>
      <div v-if="conflictCount || changeCount || resolvedConflictCount" class="git-merge-file-stats">
        <span v-if="conflictCount" class="is-conflict" title="仍需手动处理的冲突块">{{ conflictCount }} 冲突</span>
        <span v-if="changeCount" class="is-change" title="两侧未重叠、可自动合入的变更">{{ changeCount }} 变更</span>
        <span v-if="resolvedConflictCount" class="is-resolved">{{ resolvedConflictCount }} 已解决</span>
      </div>
      <button type="button" class="git-merge-link" :disabled="!path" title="复制完整文件路径" @click="copyPath">复制路径</button>
      <button type="button" class="git-merge-link" :aria-pressed="sidebarOpen" @click="sidebarOpen = !sidebarOpen">{{ sidebarOpen ? '隐藏导航' : '合并导航' }}</button>
    </div>

    <div v-if="merge" class="git-merge-toolbar" role="toolbar" aria-label="合并工具">
      <div class="git-merge-tool-group">
        <button type="button" class="git-tool" :disabled="!navEntries.length" title="跳到上一处冲突或变更" @click="jump(-1)">
          <ChevronUp :size="14" /> 上一处
        </button>
        <button type="button" class="git-tool" :disabled="!navEntries.length" title="跳到下一处冲突或变更" @click="jump(1)">
          <ChevronDown :size="14" /> 下一处
        </button>
        <span class="git-tool-status" :class="{ 'is-clear': !conflictCount }">{{ conflictCount }} 冲突<template v-if="changeCount"> · {{ changeCount }} 变更</template></span>
      </div>
      <span class="git-tool-sep" aria-hidden="true" />
      <div class="git-merge-tool-group">
        <button type="button" class="git-tool is-ours" :disabled="!selectedConflict || manualEditing" title="用当前分支内容替换选中的冲突块" @click="choose('left')">
          <ArrowRight :size="14" /> 采用当前
        </button>
        <button type="button" class="git-tool" :disabled="!selectedConflict || manualEditing" title="先放当前分支、再放传入分支" @click="choose('both')">两侧内容</button>
        <button type="button" class="git-tool is-theirs" :disabled="!selectedConflict || manualEditing" title="用传入分支内容替换选中的冲突块" @click="choose('right')">
          采用传入 <ArrowLeft :size="14" />
        </button>
        <button type="button" class="git-tool" :disabled="!canResetConflict" title="恢复选中冲突的原始标记" @click="resetConflict">
          <RotateCcw :size="14" /> 重置
        </button>
      </div>
      <span class="git-tool-sep" aria-hidden="true" />
      <div class="git-merge-tool-group">
        <button type="button" class="git-tool" :disabled="!conflictCount || manualEditing" title="把两侧未冲突的改动合入结果" @click="applyNonConflicting">
          <GitMerge :size="14" /> 应用非冲突
        </button>
        <button type="button" class="git-tool" :class="{ 'is-active': manualEditing }" :aria-pressed="manualEditing" @click="toggleManualEditing">
          <FilePenLine :size="14" /> {{ manualEditing ? '返回对照' : '手动编辑' }}
        </button>
      </div>
      <span class="git-merge-legend">
        <i class="ours" />当前 <i class="theirs" />传入 <i class="result" />结果 <i class="conflict" />冲突
      </span>
    </div>

    <div class="git-compare-workspace">
      <div class="git-compare-main">
        <div v-if="merge" class="git-merge-headings" :class="{ 'is-manual': manualEditing }">
          <div v-if="manualEditing" class="git-merge-head is-result">
            <i class="result" />
            <div class="git-merge-head-text">
              <strong>最终文件</strong>
              <span>{{ conflictCount ? `${conflictCount} 处冲突标记待处理` : '编辑合并后的完整内容' }}</span>
            </div>
            <b class="git-merge-badge is-edit">可编辑</b>
          </div>
          <template v-else>
            <div class="git-merge-head is-ours" :title="path">
              <i class="ours" />
              <div class="git-merge-head-text">
                <strong>当前分支 <em>ours</em></strong>
                <span>{{ path || '当前版本' }}</span>
              </div>
              <b class="git-merge-badge">只读</b>
            </div>
            <div class="git-merge-head is-result">
              <i class="result" />
              <div class="git-merge-head-text">
                <strong>合并结果 <em>result</em></strong>
                <span>直接编辑，或用两侧箭头整块采用</span>
              </div>
              <b class="git-merge-badge is-edit">可编辑</b>
            </div>
            <div class="git-merge-head is-theirs" :title="path">
              <i class="theirs" />
              <div class="git-merge-head-text">
                <strong>传入分支 <em>theirs</em></strong>
                <span>{{ path || '传入版本' }}</span>
              </div>
              <b class="git-merge-badge">只读</b>
            </div>
          </template>
        </div>
        <div v-else class="git-compare-headings">
          <span>原始版本 · 只读</span>
          <span>当前版本 · 只读</span>
        </div>
        <div class="git-compare-body" :class="{ 'is-manual': manualEditing }">
          <div v-show="!manualEditing" ref="leftElement" class="git-code-pane left" />
          <div ref="resultElement" class="git-code-pane result" />
          <div v-show="!manualEditing" ref="rightElement" class="git-code-pane right" />
          <div v-if="merge" class="git-merge-rail" role="navigation" aria-label="合并变更概览">
            <button
              v-for="entry in navEntries"
              :key="entry.key"
              type="button"
              class="git-rail-tick"
              :class="[entry.kind, 'side-' + entry.side]"
              :style="{ top: entry.top + '%', height: entry.height + '%' }"
              :title="entry.title + ' · 第 ' + entry.line + ' 行' + (entry.preview ? '：' + entry.preview : '')"
              @click="jumpToEntry(entry)"
            />
          </div>
          <div ref="vertical" class="git-global-vertical" role="scrollbar" tabindex="0" aria-label="全局纵向滚动条" aria-orientation="vertical" aria-valuemin="0" aria-valuemax="100" :aria-valuenow="Math.round(yRatio * 100)" @pointerdown="dragScrollbar($event, 'y')" @keydown="scrollbarKey($event, 'y')">
            <div class="git-global-thumb" :style="{ height: `${verticalThumb}%`, top: `${yRatio * (100 - verticalThumb)}%` }" />
          </div>
        </div>
        <div ref="horizontal" class="git-global-horizontal" role="scrollbar" tabindex="0" aria-label="全局横向滚动条" aria-orientation="horizontal" aria-valuemin="0" aria-valuemax="100" :aria-valuenow="Math.round(xRatio * 100)" @pointerdown="dragScrollbar($event, 'x')" @keydown="scrollbarKey($event, 'x')">
          <div class="git-global-thumb" :style="{ width: `${horizontalThumb}%`, left: `${xRatio * (100 - horizontalThumb)}%` }" />
        </div>
      </div>
      <aside v-if="merge && sidebarOpen" class="git-merge-sidebar" aria-label="合并导航">
        <header>
          <div class="git-merge-sidebar-title"><strong>合并导航</strong><span>{{ conflictCount ? conflictCount + " 处待处理" : "冲突已处理完" }}</span></div>
          <div class="git-merge-filters" role="group" aria-label="筛选合并条目">
            <button type="button" :class="{ active: navFilter === 'all' }" @click="navFilter = 'all'">全部</button>
            <button type="button" :class="{ active: navFilter === 'conflict' }" @click="navFilter = 'conflict'">冲突</button>
            <button type="button" :class="{ active: navFilter === 'change' }" @click="navFilter = 'change'">变更</button>
          </div>
        </header>
        <div class="git-merge-nav">
          <section v-for="group in navGroups" :key="group.key" class="git-merge-nav-group">
            <h4><span>{{ group.label }}</span><b>{{ group.count }}</b></h4>
            <button
              v-for="entry in group.entries"
              :key="entry.key"
              type="button"
              class="git-merge-nav-row"
              :class="[entry.kind, { active: activeEntry === entry.key }]"
              @click="jumpToEntry(entry)"
            >
              <span class="git-merge-dot" :class="[entry.kind, 'side-' + entry.side]" />
              <span class="git-merge-nav-body">
                <span class="git-merge-nav-title">{{ entry.title }}</span>
                <span class="git-merge-nav-preview">{{ entry.preview }}</span>
              </span>
              <span class="git-merge-nav-line">L{{ entry.line }}<template v-if="entry.lines > 1">–{{ entry.endLine }}</template></span>
            </button>
          </section>
          <p v-if="!navGroups.length" class="git-merge-empty">{{ changeCount ? "没有冲突，检查自动合并结果后保存即可" : "没有需要处理的条目" }}</p>
        </div>
      </aside>
    </div>
  </div>
</template>

<style scoped>
/* Three-way merge surface modelled on a dedicated merge tool: current branch,
   editable result, incoming branch, with apply arrows in the inner gutters. */
.git-compare-editor {
  --merge-ours: #5aa9e6;
  --merge-theirs: #d9a05b;
  --merge-conflict: #e5675f;
  --merge-change: #7d9fc4;
  --merge-result: #4fb286;
  --merge-columns: minmax(0, 1fr) minmax(0, 1.16fr) minmax(0, 1fr);
  display: flex;
  flex-direction: column;
  min-height: 0;
  border: 1px solid var(--line-strong);
  background: var(--field-bg);
  color: var(--text);
}

/* File identity and at-a-glance status. */
.git-merge-filebar { display: flex; align-items: center; gap: 9px; min-height: 36px; padding: 4px 10px; border-bottom: 1px solid var(--line-strong); background: var(--surface-2); }
.git-merge-file-title { display: flex; align-items: baseline; gap: 8px; min-width: 0; flex: 1; }
.git-merge-file-title strong { color: var(--text); font-size: 12.5px; white-space: nowrap; }
.git-merge-file-dir { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; direction: rtl; text-align: left; color: var(--muted); font: 10.5px/1.5 var(--font-mono, monospace); }
.git-merge-file-stats { display: flex; gap: 5px; align-items: center; white-space: nowrap; }
.git-merge-file-stats span { padding: 2px 7px; border-radius: 999px; font-size: 10.5px; }
.git-merge-file-stats .is-conflict { background: #e5675f22; color: #f3a19b; }
.git-merge-file-stats .is-change { background: #7d9fc41f; color: #a9c6e4; }
.git-merge-file-stats .is-resolved { background: #4fb28622; color: #8ed7b6; }
.git-merge-link { flex-shrink: 0; padding: 3px 6px; border: 0; border-radius: 4px; background: transparent; color: var(--text-soft); font-size: 11px; cursor: pointer; }
.git-merge-link:hover:not(:disabled) { background: #ffffff0d; color: var(--text); }
.git-merge-link:disabled { opacity: .45; cursor: default; }

/* Compact toolbar: navigation, resolution, editing tools. */
.git-merge-toolbar { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; min-height: 36px; padding: 4px 8px; border-bottom: 1px solid var(--line-strong); background: #151d26; }
.git-merge-tool-group { display: flex; align-items: center; gap: 4px; }
.git-tool { display: inline-flex; align-items: center; gap: 4px; height: 25px; padding: 0 8px; border: 1px solid var(--line-strong); border-radius: 5px; background: #1c2530; color: var(--text-soft); font: 11px/1 var(--font-ui, system-ui, sans-serif); white-space: nowrap; cursor: pointer; }
.git-tool:hover:not(:disabled) { border-color: #54677d; background: #24303d; color: var(--text); }
.git-tool:disabled { opacity: .4; cursor: default; }
.git-tool.is-ours { color: #a9d5f7; border-color: #5aa9e64d; background: #5aa9e614; }
.git-tool.is-theirs { color: #f0c78e; border-color: #d9a05b4d; background: #d9a05b14; }
.git-tool.is-active { color: #b7e6cf; border-color: #4fb28666; background: #4fb2861a; }
.git-tool-status { margin: 0 4px; color: var(--muted); font-size: 10.5px; white-space: nowrap; }
.git-tool-status.is-clear { color: var(--merge-result); }
.git-tool-sep { width: 1px; height: 18px; background: var(--line-strong); }
.git-merge-legend { display: inline-flex; align-items: center; gap: 6px; margin-left: auto; color: var(--muted); font-size: 10px; white-space: nowrap; }
.git-merge-legend i { width: 9px; height: 9px; border-radius: 2px; }
.git-merge-legend .ours { background: var(--merge-ours); }
.git-merge-legend .theirs { background: var(--merge-theirs); }
.git-merge-legend .result { background: var(--merge-result); }
.git-merge-legend .conflict { background: var(--merge-conflict); }

.git-compare-workspace { display: flex; align-items: stretch; min-width: 0; min-height: 0; }
.git-compare-main { display: flex; flex-direction: column; flex: 1; min-width: 0; min-height: 0; }

/* Column headers carry the side name, the path and the edit mode. */
.git-merge-headings { display: grid; grid-template-columns: var(--merge-columns) 28px; border-bottom: 1px solid var(--line-strong); background: var(--surface-2); }
.git-merge-headings.is-manual { grid-template-columns: minmax(0, 1fr) 28px; }
.git-merge-head { display: flex; align-items: center; gap: 8px; min-width: 0; padding: 5px 10px 6px; border-right: 1px solid var(--line-strong); }
.git-merge-head.is-ours { box-shadow: inset 0 2px var(--merge-ours); }
.git-merge-head.is-result { box-shadow: inset 0 2px var(--merge-result); background: #4fb28608; }
.git-merge-head.is-theirs { box-shadow: inset 0 2px var(--merge-theirs); }
.git-merge-head > i { flex-shrink: 0; width: 8px; height: 8px; border-radius: 2px; }
.git-merge-head > i.ours { background: var(--merge-ours); }
.git-merge-head > i.theirs { background: var(--merge-theirs); }
.git-merge-head > i.result { background: var(--merge-result); }
.git-merge-head-text { min-width: 0; flex: 1; }
.git-merge-head-text strong { display: block; color: var(--text); font-size: 11px; font-weight: 600; }
.git-merge-head-text strong em { margin-left: 4px; color: var(--muted); font-size: 9.5px; font-style: normal; font-weight: 400; letter-spacing: .03em; }
.git-merge-head-text span { display: block; overflow: hidden; color: var(--muted); font: 10px/1.5 var(--font-mono, monospace); text-overflow: ellipsis; white-space: nowrap; }
.git-merge-badge { flex-shrink: 0; padding: 1px 6px; border: 1px solid var(--line); border-radius: 4px; color: var(--muted); font-size: 9px; font-weight: 500; }
.git-merge-badge.is-edit { border-color: #4fb2864d; color: #8ed7b6; background: #4fb28612; }

.git-compare-headings { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)) 16px; border-bottom: 1px solid var(--line-strong); background: var(--surface-2); color: var(--text-soft); font-size: 12px; }
.git-compare-headings > * { padding: 8px 12px; border-right: 1px solid var(--line-strong); }

.git-compare-body { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)) 16px; height: min(65vh, 760px); min-height: 280px; overflow: hidden; }
.git-compare-editor.is-merge .git-compare-body { grid-template-columns: var(--merge-columns) 12px 16px; }
.git-compare-editor.is-manual .git-compare-body { grid-template-columns: minmax(0, 1fr) 12px 16px; }
.git-code-pane { min-width: 0; min-height: 0; overflow: hidden; border-right: 1px solid var(--line-strong); background: var(--bg); }
.git-code-pane.left { background: #5aa9e608; }
.git-code-pane.right { background: #d9a05b08; }
.git-code-pane.result { background: var(--bg); box-shadow: inset 0 2px #4fb28633; }
.git-code-pane :deep(.cm-editor) { height: 100%; background: transparent; }
.git-code-pane :deep(.cm-scroller) { scrollbar-width: thin; scrollbar-color: #66798e #151b21; }
.git-code-pane :deep(.cm-scroller::-webkit-scrollbar) { width: 0; height: 12px; }
.git-code-pane :deep(.cm-scroller::-webkit-scrollbar-thumb) { background: #66798e; border: 2px solid #151b21; border-radius: 6px; }

/* Inner gutters between panes hold the block-level apply arrows. */
.git-code-pane :deep(.git-arrow-gutter) { background: #101720; }
.git-code-pane :deep(.git-arrow-gutter.is-left) { border-left: 1px solid var(--line-strong); }
.git-code-pane :deep(.git-arrow-gutter.is-right) { border-right: 1px solid var(--line-strong); }
.git-code-pane :deep(.git-arrow-gutter .cm-gutterElement) { display: flex; align-items: center; justify-content: center; padding: 0; }
.git-code-pane :deep(.git-apply-arrow) { display: inline-flex; align-items: center; justify-content: center; width: 22px; height: 18px; padding: 0; border: 1px solid transparent; border-radius: 4px; background: transparent; cursor: pointer; }
.git-code-pane :deep(.git-apply-arrow.is-left) { color: #a9d5f7; background: #5aa9e61f; border-color: #5aa9e64d; }
.git-code-pane :deep(.git-apply-arrow.is-right) { color: #f0c78e; background: #d9a05b1f; border-color: #d9a05b4d; }
.git-code-pane :deep(.git-apply-arrow:hover) { filter: brightness(1.35); }
.git-code-pane :deep(.git-apply-arrow:focus-visible) { outline: 1px solid #ffffffaa; outline-offset: 0; }

/* Whole-line bands: side hunks, conflicts, and the result of an auto merge. */
.git-code-pane :deep(.git-line-change) { background: #7d9fc421; box-shadow: inset 2px 0 #7d9fc4cc; }
.git-code-pane :deep(.git-line-change.side-left) { background: #5aa9e621; box-shadow: inset 2px 0 #5aa9e6cc; }
.git-code-pane :deep(.git-line-change.side-right) { background: #d9a05b21; box-shadow: inset 2px 0 #d9a05bcc; }
.git-code-pane :deep(.git-line-change.side-center) { background: #4fb2861a; box-shadow: inset 2px 0 #4fb286b3; }
.git-code-pane :deep(.git-line-conflict) { background: #e5675f2b; box-shadow: inset 3px 0 #e5675f; }
.git-code-pane :deep(.git-line-conflict.conf-ours) { background: #e5675f1f; box-shadow: inset 3px 0 #5aa9e6; }
.git-code-pane :deep(.git-line-conflict.conf-theirs) { background: #e5675f1f; box-shadow: inset 3px 0 #d9a05b; }
.git-code-pane :deep(.git-word-change) { background: #f0b25c4d; border-radius: 2px; }
.git-code-pane :deep(.git-word-change.side-left) { background: #5aa9e65c; }
.git-code-pane :deep(.git-word-change.side-right) { background: #d9a05b5c; }
.git-code-pane :deep(.git-word-change.side-center) { background: #4fb28659; }

/* Conflict separators inside the editable result. */
.git-code-pane :deep(.git-conflict-bar) { position: sticky; left: var(--git-gutter-width, 0px); display: flex; align-items: center; gap: 8px; box-sizing: border-box; width: var(--git-viewport-width, 100%); max-width: var(--git-viewport-width, 100%); min-height: 23px; padding: 2px 8px 2px 6px; border-top: 1px solid #e5675f66; border-bottom: 1px solid #e5675f33; background: #3a2226; color: #f6d9d7; font-size: 10.5px; line-height: 16px; user-select: none; }
.git-code-pane :deep(.git-conflict-bar.is-ours) { background: linear-gradient(90deg, #3a262b, #332325); box-shadow: inset 3px 0 var(--merge-ours); }
.git-code-pane :deep(.git-conflict-bar.is-theirs) { min-height: 19px; border-color: #d9a05b3d; background: #332a22; box-shadow: inset 3px 0 var(--merge-theirs); }
.git-code-pane :deep(.git-conflict-bar-label) { overflow: hidden; color: #ffd9d6; font-weight: 600; text-overflow: ellipsis; white-space: nowrap; }
.git-code-pane :deep(.git-conflict-bar.is-theirs .git-conflict-bar-label) { color: #f0d2ab; font-weight: 500; }
.git-code-pane :deep(.git-conflict-bar-meta) { overflow: hidden; color: #bda6a6; text-overflow: ellipsis; white-space: nowrap; }
.git-code-pane :deep(.git-conflict-bar-actions) { display: flex; gap: 4px; margin-left: auto; }
.git-code-pane :deep(.git-conflict-choose) { height: 18px; padding: 0 7px; border: 1px solid #ffffff2b; border-radius: 4px; background: #ffffff0f; color: #f2e2e0; font: inherit; cursor: pointer; }
.git-code-pane :deep(.git-conflict-choose:hover) { background: #ffffff1f; }
.git-code-pane :deep(.git-conflict-gap) { height: 5px; border-bottom: 1px solid #e5675f55; background: repeating-linear-gradient(135deg, #e5675f2e 0 6px, transparent 6px 12px); }

/* Overview rail on the far right of the panes. */
.git-merge-rail { position: relative; background: #121820; border-left: 1px solid var(--line-strong); }
.git-rail-tick { position: absolute; left: 2px; right: 2px; padding: 0; border: 0; border-radius: 2px; background: var(--merge-change); opacity: .55; cursor: pointer; }
.git-rail-tick.conflict { left: 0; right: 0; background: var(--merge-conflict); opacity: .92; }
.git-rail-tick.resolved { background: var(--merge-result); opacity: .8; }
.git-rail-tick.side-left { background: var(--merge-ours); }
.git-rail-tick.side-right { background: var(--merge-theirs); }
.git-rail-tick:hover, .git-rail-tick:focus-visible { opacity: 1; outline: 1px solid #ffffffaa; outline-offset: 0; }

/* Merge navigation sidebar. */
.git-merge-sidebar { display: flex; flex-direction: column; width: 228px; min-width: 190px; min-height: 0; border-left: 1px solid var(--line-strong); background: var(--surface-2); }
.git-merge-sidebar header { padding: 8px 10px 7px; border-bottom: 1px solid var(--line-strong); }
.git-merge-sidebar-title { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; }
.git-merge-sidebar-title strong { color: var(--text); font-size: 11.5px; }
.git-merge-sidebar-title span { color: var(--muted); font-size: 10.5px; }
.git-merge-filters { display: flex; gap: 4px; margin-top: 7px; }
.git-merge-filters button { padding: 2px 8px; border: 1px solid transparent; border-radius: 999px; background: transparent; color: var(--muted); font-size: 10.5px; cursor: pointer; }
.git-merge-filters button:hover { color: var(--text); background: #ffffff0a; }
.git-merge-filters button.active { color: var(--text); background: var(--surface); border-color: var(--line-strong); }
.git-merge-nav { flex: 1; min-height: 0; overflow: auto; padding: 5px; }
.git-merge-nav-group h4 { display: flex; justify-content: space-between; margin: 8px 4px 3px; color: var(--muted); font-size: 9.5px; font-weight: 600; letter-spacing: .04em; }
.git-merge-nav-row { display: grid; grid-template-columns: 8px minmax(0, 1fr) auto; align-items: start; gap: 7px; width: 100%; padding: 5px 6px; border: 1px solid transparent; border-radius: 5px; background: transparent; color: inherit; text-align: left; cursor: pointer; }
.git-merge-nav-row:hover { background: #ffffff08; }
.git-merge-nav-row.active { background: var(--surface); border-color: var(--line-strong); }
.git-merge-nav-row:focus-visible { outline: 1px solid var(--accent-strong); }
.git-merge-dot { width: 7px; height: 7px; margin-top: 4px; border-radius: 50%; }
.git-merge-dot.conflict { background: var(--merge-conflict); box-shadow: 0 0 0 3px #e5675f1f; }
.git-merge-dot.resolved { background: var(--merge-result); }
.git-merge-dot.change.side-left { background: var(--merge-ours); }
.git-merge-dot.change.side-right { background: var(--merge-theirs); }
.git-merge-nav-body { min-width: 0; }
.git-merge-nav-title { display: block; color: var(--text-soft); font-size: 10.5px; }
.git-merge-nav-preview { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--muted); font: 9.5px/1.4 var(--font-mono, monospace); }
.git-merge-nav-line { color: var(--muted); font: 9.5px/1.4 var(--font-mono, monospace); }
.git-merge-empty { margin: 20px 8px; color: var(--muted); font-size: 11px; text-align: center; }

.git-global-vertical, .git-global-horizontal { position: relative; overflow: hidden; background: #18202b; touch-action: none; cursor: pointer; }
.git-global-horizontal { height: 16px; }
.git-global-thumb { position: absolute; box-sizing: border-box; border: 3px solid #18202b; border-radius: 8px; background: #7a8c9f; }
.git-global-vertical .git-global-thumb { width: 16px; }
.git-global-horizontal .git-global-thumb { height: 16px; }
.git-global-vertical:hover .git-global-thumb, .git-global-horizontal:hover .git-global-thumb { background: #a9c3dd; }
.git-global-vertical:focus-visible, .git-global-horizontal:focus-visible { outline: 1px solid #a9c3dd; outline-offset: -1px; }

@media (max-width: 1180px) {
  .git-merge-sidebar { width: 200px; min-width: 175px; }
  .git-merge-legend { display: none; }
}
@media (max-width: 900px) {
  .git-merge-file-dir, .git-merge-head-text span { display: none; }
  .git-merge-filebar { gap: 6px; }
  .git-merge-link { padding: 3px 4px; }
}
</style>
