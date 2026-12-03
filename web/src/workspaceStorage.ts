import { hasNativeEditorStorage, nativeEditorValue, writeNativeEditorValue } from './nativeEditorStorage';
export type StoredWorkspaceDraft = { workspace: string; path: string; draft: string; saved: string; version: string; updatedAt: number };
export type WorkspaceSnapshot = { id: string; workspace: string; path: string; content: string; version: string; reason: string; createdAt: number };
export type WorkspaceStorageUsage = { usage: number; quota: number; drafts: number; snapshots: number };
export type StoredWorkspaceFileIndex = { workspace: string; root: string; entries: import('./remoteFiles').RemoteFileEntry[]; limited: boolean; stale: boolean; updatedAt: number };

const databaseName = 'velin-editor';
const version = 2;
let opening: Promise<IDBDatabase> | undefined;
let draftWrite: Promise<void> = Promise.resolve();

function requestResult<T>(request: IDBRequest<T>) { return new Promise<T>((resolve, reject) => { request.onsuccess = () => resolve(request.result); request.onerror = () => reject(request.error || new Error('浏览器存储操作失败')); }); }
function transactionDone(transaction: IDBTransaction) { return new Promise<void>((resolve, reject) => { transaction.oncomplete = () => resolve(); transaction.onerror = () => reject(transaction.error || new Error('浏览器存储操作失败')); transaction.onabort = () => reject(transaction.error || new Error('浏览器存储操作已取消')); }); }

function database() {
  if (typeof indexedDB === 'undefined') return Promise.reject(new Error('当前浏览器不支持 IndexedDB'));
  if (!opening) opening = new Promise((resolve, reject) => {
    const request = indexedDB.open(databaseName, version);
    request.onupgradeneeded = () => {
      const db = request.result;
      if (!db.objectStoreNames.contains('drafts')) db.createObjectStore('drafts', { keyPath: ['workspace', 'path'] });
      if (!db.objectStoreNames.contains('snapshots')) { const store = db.createObjectStore('snapshots', { keyPath: 'id' }); store.createIndex('workspacePath', ['workspace', 'path']); }
      if (!db.objectStoreNames.contains('fileIndexes')) db.createObjectStore('fileIndexes', { keyPath: 'workspace' });
    };
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => { opening = undefined; reject(request.error || new Error('无法打开浏览器编辑器存储')); };
  });
  return opening;
}

export async function loadWorkspaceFileIndex(workspace: string) {
  const db = await database(), transaction = db.transaction('fileIndexes', 'readonly');
  return requestResult(transaction.objectStore('fileIndexes').get(workspace)) as Promise<StoredWorkspaceFileIndex | undefined>;
}
export async function addWorkspaceFileIndex(workspace: string, root: string, entries: import('./remoteFiles').RemoteFileEntry[], limited: boolean) {
  const db = await database(), transaction = db.transaction('fileIndexes', 'readwrite');
  transaction.objectStore('fileIndexes').put({ workspace, root, entries, limited, stale: false, updatedAt: Date.now() } satisfies StoredWorkspaceFileIndex);
  await transactionDone(transaction);
}
export async function markWorkspaceFileIndexStale(workspace: string) {
  const db = await database(), transaction = db.transaction('fileIndexes', 'readwrite'), store = transaction.objectStore('fileIndexes');
  const value = await requestResult(store.get(workspace)) as StoredWorkspaceFileIndex | undefined;
  if (value) store.put({ ...value, stale: true });
  await transactionDone(transaction);
}

export async function listWorkspaceDrafts(workspace: string) {
  if (hasNativeEditorStorage()) return JSON.parse(nativeEditorValue(`drafts:${workspace}`) || '[]') as StoredWorkspaceDraft[];
  const db = await database(), transaction = db.transaction('drafts', 'readonly');
  const drafts = await requestResult(transaction.objectStore('drafts').getAll()) as StoredWorkspaceDraft[];
  return drafts.filter(draft => draft.workspace === workspace);
}

export async function saveWorkspaceDrafts(workspace: string, drafts: StoredWorkspaceDraft[]) {
  if (hasNativeEditorStorage()) return writeNativeEditorValue(`drafts:${workspace}`, JSON.stringify(drafts));
  const write = draftWrite.then(async () => {
    const db = await database(), transaction = db.transaction('drafts', 'readwrite'), store = transaction.objectStore('drafts');
    const all = await requestResult(store.getAll()) as StoredWorkspaceDraft[];
    const existing = all.filter(draft => draft.workspace === workspace);
    const retained = new Set(drafts.map(draft => draft.path));
    for (const draft of existing) if (!retained.has(draft.path)) store.delete([workspace, draft.path]);
    for (const draft of drafts) store.put(draft);
    await transactionDone(transaction);
  });
  // Keep saves ordered so an older transaction cannot overwrite a newer draft.
  draftWrite = write.catch(() => undefined);
  return write;
}

export async function addWorkspaceSnapshot(workspace: string, path: string, content: string, version: string, reason: string) {
  const db = await database(), transaction = db.transaction('snapshots', 'readwrite'), store = transaction.objectStore('snapshots');
  const snapshots = await requestResult(store.index('workspacePath').getAll([workspace, path])) as WorkspaceSnapshot[];
  snapshots.sort((left, right) => right.createdAt - left.createdAt);
  for (const old of snapshots.slice(29)) store.delete(old.id);
  const createdAt = Date.now();
  store.put({ id: `${workspace}:${path}:${createdAt}:${Math.random().toString(36).slice(2)}`, workspace, path, content, version, reason, createdAt } satisfies WorkspaceSnapshot);
  await transactionDone(transaction);
}

export async function listWorkspaceSnapshots(workspace: string, path: string) {
  const db = await database(), transaction = db.transaction('snapshots', 'readonly');
  const snapshots = await requestResult(transaction.objectStore('snapshots').index('workspacePath').getAll([workspace, path])) as WorkspaceSnapshot[];
  return snapshots.sort((left, right) => right.createdAt - left.createdAt);
}

export async function clearWorkspaceSnapshots(workspace: string, path?: string) {
  const db = await database(), transaction = db.transaction('snapshots', 'readwrite'), store = transaction.objectStore('snapshots');
  const records = (path ? await requestResult(store.index('workspacePath').getAll([workspace, path])) : await requestResult(store.getAll())) as WorkspaceSnapshot[];
  const scoped = records.filter(snapshot => snapshot.workspace === workspace);
  for (const snapshot of scoped) store.delete(snapshot.id);
  await transactionDone(transaction);
}

export async function workspaceStorageUsage(workspace: string): Promise<WorkspaceStorageUsage> {
  const db = await database(), draftsTransaction = db.transaction('drafts', 'readonly'), snapshotsTransaction = db.transaction('snapshots', 'readonly');
  const [allDrafts, allSnapshots, estimate] = await Promise.all([
    requestResult(draftsTransaction.objectStore('drafts').getAll()) as Promise<StoredWorkspaceDraft[]>,
    requestResult(snapshotsTransaction.objectStore('snapshots').getAll()) as Promise<WorkspaceSnapshot[]>,
    navigator.storage?.estimate?.() || Promise.resolve({ usage: 0, quota: 0 }),
  ]);
  const drafts = allDrafts.filter(draft => draft.workspace === workspace), snapshots = allSnapshots.filter(snapshot => snapshot.workspace === workspace);
  return { usage: estimate.usage || 0, quota: estimate.quota || 0, drafts: drafts.length, snapshots: snapshots.length };
}
