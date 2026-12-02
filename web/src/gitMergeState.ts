import type { TextRange } from "./gitMerge";

export type MergeConflict = TextRange & { left: string; right: string };
export type MergeConflictBackup = { original: MergeConflict; current: TextRange; text: string };

export interface TextChangeMap {
  mapPos(position: number, assoc?: number): number;
}

// Keep each original conflict block mapped through every editor transaction.
// Offsets in the pristine conflict buffer cannot be reused after the user
// replaces a conflict or edits another part of the file.
export function mapMergeConflictBackups(backups: MergeConflictBackup[], changes: TextChangeMap) {
  return backups.map(backup => ({
    ...backup,
    current: { from: changes.mapPos(backup.current.from, -1), to: changes.mapPos(backup.current.to, 1) },
  }));
}

export function takeMergeConflictBackup(backups: MergeConflictBackup[], position: number) {
  let index = backups.findIndex(backup => position >= backup.current.from && position <= backup.current.to);
  if (index < 0) index = 0;
  return index >= 0 ? { backup: backups[index], index } : undefined;
}

export type MergeConflictKind = "both_modified" | "both_added" | "both_deleted" | "add_delete" | "modify_delete" | "unknown";

export const mergeConflictLabel: Record<MergeConflictKind, string> = {
  both_modified: "双方修改",
  both_added: "双方新增",
  both_deleted: "双方删除",
  add_delete: "新增/删除",
  modify_delete: "修改/删除",
  unknown: "其他冲突",
};

export function mergeSideState(stages: { base?: unknown; ours?: unknown; theirs?: unknown }, side: "ours" | "theirs") {
  const stage = stages[side];
  if (stage) return "available";
  return stages.base ? "deleted" : "missing";
}

export function mergeSideLabel(status: string) {
  return ({ available: "可合并", deleted: "已删除", missing: "无此版本" } as Record<string, string>)[status] || status;
}

export function mergeFileAction(kind: MergeConflictKind) {
  return kind === "both_deleted" ? "delete" : "edit";
}

// The marker file does not record why git stopped, so derive the shape of the
// conflict from the two sides. An empty side always means "added here" and a
// side that kept text next to an empty one is the deletion case.
export function conflictContentLabel(left: string, right: string) {
  if (!left && !right) return "双方删除";
  if (!left) return "传入新增";
  if (!right) return "当前新增";
  return "双方修改";
}
