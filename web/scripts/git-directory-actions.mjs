import assert from 'node:assert/strict';
import { mkdtemp, mkdir, readFile, writeFile, rm, access } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { join } from 'node:path';
import { execFileSync } from 'node:child_process';
import ts from 'typescript';

const temporaryRoot = fileURLToPath(new URL('../../.tmp/', import.meta.url));
await mkdir(temporaryRoot, { recursive: true });
const temporary = await mkdtemp(join(temporaryRoot, 'git-directory-actions-'));
const repo = join(temporary, "project's repo");
await mkdir(repo);
const git = (...args) => execFileSync('git', ['--literal-pathspecs', '-C', repo, ...args], { encoding: 'utf8', stdio: ['pipe', 'pipe', 'pipe'] });
const compile = source => ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ES2022, target: ts.ScriptTarget.ES2022 } }).outputText;
const dataURL = source => `data:text/javascript;base64,${Buffer.from(source).toString('base64')}`;
const gitModuleURL = dataURL(compile(await readFile(new URL('../src/git.ts', import.meta.url), 'utf8')));
const helpers = await import(gitModuleURL);
const apiModuleURL = dataURL("export const api=(...args)=>globalThis.gitDirectoryAPI(...args);export const json=JSON.stringify;");
let remoteSource = compile(await readFile(new URL('../src/remoteGit.ts', import.meta.url), 'utf8'));
remoteSource = remoteSource.replaceAll('"./api"', JSON.stringify(apiModuleURL)).replaceAll('"./git"', JSON.stringify(gitModuleURL));
const { createRemoteGit } = await import(dataURL(remoteSource));
const commands = [];
globalThis.gitDirectoryAPI = async (path, init) => {
  if (path.includes('/git-capabilities?')) return { capabilities: { restore: true } };
  assert.ok(path.endsWith('/command'));
  const { command } = JSON.parse(init.body); commands.push(command);
  try { return { success: true, output: execFileSync('/bin/sh', ['-c', command], { cwd: repo, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }) }; }
  catch (error) { return { success: false, error: error.stderr?.toString() || error.message }; }
};
try {
  git('init', '-b', 'main'); git('config', 'user.email', 'fixture@example.invalid'); git('config', 'user.name', 'Directory fixture');
  const directory = 'scope [x]';
  const modified = `${directory}/mixed.txt`, deleted = `${directory}/deleted.txt`, unchanged = `${directory}/unchanged.txt`;
  const sibling = `${directory}-other/outside.txt`, untracked = `${directory}/new ' ; touch INJECTED ; #.txt`;
  for (const folder of [directory, `${directory}-other`]) await mkdir(join(repo, folder));
  for (const name of [modified, deleted, unchanged, sibling]) await writeFile(join(repo, name), 'base\n');
  git('add', '.'); git('commit', '-m', 'base');
  const refresh = () => helpers.parseGitStatus(git('status', '--porcelain=v1', '-z', '--branch', '--untracked-files=all'));
  const notifications = [], confirmations = [], operations = [], removed = [];
  let cancel = false;
  const env = {
    repository: { value: repo }, gitBusy: { value: '' }, fullGitBusy: { value: false }, fileMutationBusy: { value: false },
    gitStatus: { value: refresh() }, dirtyDocuments: { value: [] }, informedGitignorePaths: { value: [] }, gitOperationError: { value: '' },
    git: createRemoteGit('fixture'), files: { async remove(path, recursive) { assert.equal(recursive, false); removed.push(path); await rm(path); } },
    gitChangePaths: helpers.gitChangePaths, isStaged: helpers.isStaged, hasUnstagedChanges: helpers.hasUnstagedChanges,
    isConflict: change => change.index === 'U' || change.worktree === 'U' || ['AA', 'DD'].includes(change.index + change.worktree),
    joinRemotePath: (root, path) => `${root}/${path}`,
    ElMessage: { info: text => notifications.push(text), warning: text => notifications.push(text), error: text => notifications.push(text) },
    ElMessageBox: { async confirm(message, title) { confirmations.push({ message, title }); if (cancel) throw new Error('cancel'); } },
    async gitOperation(key, operation) { operations.push(key); await operation(); env.gitStatus.value = refresh(); },
  };
  const source = await readFile(new URL('../src/components/CodeWorkspace.vue', import.meta.url), 'utf8');
  const actionsSource = source.slice(source.indexOf('function directoryScope('), source.indexOf('async function discardGitChange('));
  const actions = new Function(...Object.keys(env), `${compile(actionsSource)}; return {setDirectoryStaged,discardDirectoryChanges}`)(...Object.values(env));
  await writeFile(join(repo, modified), 'staged snapshot\n'); git('add', '--', modified);
  await writeFile(join(repo, modified), 'working extra\n'); await rm(join(repo, deleted));
  await writeFile(join(repo, untracked), 'untracked content\n'); await writeFile(join(repo, sibling), 'outside change\n');
  env.gitStatus.value = refresh();
  const selected = env.gitStatus.value.changes;
  cancel = true; const beforeCancel = commands.length;
  await actions.setDirectoryStaged(directory, selected, true);
  assert.equal(commands.length, beforeCancel, 'canceling confirmation must execute no command');
  cancel = false;
  await actions.setDirectoryStaged(directory, selected, true);
  assert.equal(git('show', `:${modified}`), 'working extra\n');
  assert.ok(git('diff', '--cached', '--name-only').includes(untracked));
  assert.equal(git('show', `:${sibling}`), 'base\n', 'similar directory prefix must stay out of scope');
  await assert.rejects(access(join(repo, 'INJECTED')), 'special names must remain literal shell arguments');
  await actions.setDirectoryStaged(directory, env.gitStatus.value.changes, false);
  assert.equal(git('diff', '--cached', '--name-only'), '');
  assert.equal(await readFile(join(repo, untracked), 'utf8'), 'untracked content\n', 'unstaging preserves untracked content');
  // Discard must restore the index version, not HEAD, when a file is partly staged.
  await writeFile(join(repo, modified), 'staged snapshot\n'); git('add', '--', modified);
  await writeFile(join(repo, modified), 'working extra\n'); env.gitStatus.value = refresh();
  env.dirtyDocuments.value = [{ path: join(repo, modified) }];
  const beforeDirty = operations.length;
  await actions.discardDirectoryChanges(directory, env.gitStatus.value.changes);
  assert.equal(operations.length, beforeDirty, 'unsaved editor content blocks bulk discard');
  env.dirtyDocuments.value = [];
  await actions.discardDirectoryChanges(directory, env.gitStatus.value.changes);
  assert.equal(await readFile(join(repo, modified), 'utf8'), 'staged snapshot\n', 'partly staged file restores index content');
  assert.equal(git('show', `:${modified}`), 'staged snapshot\n', 'index must remain unchanged');
  assert.equal(await readFile(join(repo, deleted), 'utf8'), 'base\n');
  await assert.rejects(access(join(repo, untracked)));
  assert.equal(await readFile(join(repo, unchanged), 'utf8'), 'base\n');
  assert.equal(await readFile(join(repo, sibling), 'utf8'), 'outside change\n');
  assert.deepEqual(removed, [join(repo, untracked)], 'only the selected untracked file is deleted');
  assert.ok(confirmations.some(item => item.title === '放弃目录更改' && item.message.includes('保留暂存区内容') && item.message.includes('未跟踪文件')));
  // Ignore a literal directory name, including brackets and spaces, rather than a glob.
  Object.assign(env.files, {
    async info(path) { try { await access(path); return { exists: true }; } catch { return { exists: false }; } },
    async read(path) { return { content: await readFile(path, 'utf8'), version: 'fixture' }; },
    async save(path, content) { await writeFile(path, content); },
    async upload(path, blob) { await writeFile(path, await blob.text()); },
  });
  const ignoreSource = source.slice(source.indexOf('async function addToGitignore('), source.indexOf('async function toggleChangeGroup('));
  const ignoreEnv = { ...env, message: String };
  const ignore = new Function(...Object.keys(ignoreEnv), `${compile(ignoreSource)}; return ignoreGitDirectory`)(...Object.values(ignoreEnv));
  await ignore(directory);
  const checkIgnore = path => execFileSync('git', ['-C', repo, 'check-ignore', '--no-index', '--', path], { encoding: 'utf8', stdio: ['ignore','pipe','pipe'] }).trim();
  assert.equal(checkIgnore(`${directory}/future.txt`), `${directory}/future.txt`);
  assert.throws(() => checkIgnore('scope x/future.txt'), 'directory brackets must be escaped');
  assert.throws(() => checkIgnore(`${directory}-other/future.txt`));
  await rm(join(repo, '.gitignore')); // Restore the fixture before testing index operations.
  // Copy origins are not staged implicitly; rename origins are.
  assert.deepEqual(helpers.gitChangePaths([{ index: 'R', worktree: ' ', path: 'new/name', originalPath: 'old/name' }, { index: 'C', worktree: ' ', path: 'copy/name', originalPath: 'source/name' }]), ['new/name', 'old/name', 'copy/name']);
  git('restore', '--staged', '--worktree', '--', modified);
  git('mv', '--', modified, `${directory}/renamed.txt`);
  await env.git.unstagePaths(repo, helpers.gitChangePaths(refresh().changes.filter(change => change.index === 'R')));
  assert.equal(git('diff', '--cached', '--name-only'), '', 'unstaging rename restores both index entries');
  // Commands are chunked by UTF-8 byte length before the server's 6000-byte limit.
  const bulk = Array.from({ length: 100 }, (_, i) => `${directory}/中文-${i}-${'x'.repeat(50)}.txt`);
  for (const path of bulk) await writeFile(join(repo, path), 'bulk\n');
  const commandStart = commands.length;
  await env.git.stagePaths(repo, bulk);
  const batches = commands.slice(commandStart);
  assert.ok(batches.length > 1 && batches.every(command => Buffer.byteLength(command, 'utf8') <= 5800));
  for (const path of bulk) assert.equal(git('show', `:${path}`), 'bulk\n');
  const beforeInvalid = commands.length;
  await assert.rejects(env.git.stagePaths(repo, [bulk[0], 'invalid\0path']));
  assert.equal(commands.length, beforeInvalid, 'validate the whole batch before executing');
  // Unborn repositories have no HEAD; unstage must keep their files on disk.
  const initial = join(temporary, 'initial'); await mkdir(initial);
  execFileSync('git', ['init', '-b', 'main', initial], { stdio: 'ignore' });
  await writeFile(join(initial, 'first.txt'), 'first\n');
  await env.git.stagePaths(initial, ['first.txt']); await env.git.unstagePaths(initial, ['first.txt']);
  assert.equal(execFileSync('git', ['-C', initial, 'ls-files'], { encoding: 'utf8' }), '');
  assert.equal(await readFile(join(initial, 'first.txt'), 'utf8'), 'first\n');
  console.log('PASS: real Git directory stage/unstage/discard; prefix isolation; mixed index preservation; cancel/dirty guards; literal special names; rename paths; UTF-8 command batching; initial repository; literal directory ignore patterns.');
} finally { delete globalThis.gitDirectoryAPI; await rm(temporary, { recursive: true, force: true }); }
