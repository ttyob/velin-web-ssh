// The native editor uses an ephemeral loopback port. Persist recovery data in
// the app rather than tying it to that port's browser origin.
let values: Record<string, string> | undefined;
let pending: Promise<void> = Promise.resolve();
let failure: unknown;

export async function initializeNativeEditorStorage() {
  const response = await fetch('/native/editor-storage');
  if (!response.ok) throw new Error('无法读取移动编辑器恢复数据');
  values = await response.json();
}
export function nativeEditorValue(key: string): string | undefined { return values?.[key]; }
export function hasNativeEditorStorage() { return values !== undefined; }
export function writeNativeEditorValue(key: string, value: string): Promise<void> {
  if (!values) return Promise.resolve();
  values[key] = value;
  const write = pending.then(async () => {
    const response = await fetch('/native/editor-storage', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ key, value }) });
    if (!response.ok) throw new Error('移动编辑器草稿备份失败，请先保存远程文件');
  });
  pending = write.catch(error => { failure = error; });
  return write;
}
export async function flushNativeEditorStorage() {
  await pending;
  if (failure) { const error = failure; failure = undefined; throw error; }
}
