import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import ts from 'typescript'

const source = await readFile(new URL('../src/components/CodeWorkspace.vue', import.meta.url), 'utf8')
const body = source.slice(source.indexOf('async function commit('), source.indexOf('const commitActionLabel'))
const compiled = ts.transpileModule(body, { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText

async function run(action, { fail, behind = 0 } = {}) {
  const tasks = [], errors = []
  const env = {
    gitLoading: { value: false }, gitRefreshInFlight: undefined,
    props: { locked: false }, disposed: false,
    commitMessage: { value: 'fix connection handling' }, conflicts: { value: [] },
    commitCandidates: { value: ['file.txt'] }, commitScope: { value: 'staged' },
    dirtyDocuments: { value: [] }, gitStatus: { value: { tracking: 'origin/main' } },
    gitProgress: { value: '' }, repository: { value: '/repo' },
    lastRemoteFetchAttempt: 0,
    ElMessage: { warning() {}, success() {} },
    ElMessageBox: { async confirm() {} },
    git: { async status() { return { tracking: 'origin/main', behind } } },
    updateGitStatus() {}, pushTaskInput() { return {} }, message: String,
    async runGitTask(task) {
      tasks.push(task)
      if (task === fail) throw new Error('kex_exchange_identification: Connection reset by peer')
    },
    async gitOperation(key, callback) {
      try { await callback() } catch (error) { errors.push(error.message) }
    },
  }
  const commit = new Function(...Object.keys(env), `${compiled}; return commit`)(...Object.values(env))
  await commit(action)
  return { tasks, errors, text: env.commitMessage.value }
}

assert.deepEqual((await run('commit')).tasks, ['fetch', 'commit'])
assert.deepEqual((await run('push')).tasks, ['fetch', 'commit', 'push'])
assert.deepEqual((await run('commit', { fail: 'fetch', behind: 2 })).tasks, ['fetch'])
assert.deepEqual((await run('push', { fail: 'fetch' })).tasks, ['fetch'])
assert.deepEqual((await run('sync')).tasks, ['fetch', 'commit', 'pull', 'push'])
assert.deepEqual((await run('sync', { behind: 1 })).tasks, ['fetch', 'pull'])
const failedPush = await run('push', { fail: 'push' })
assert.deepEqual(failedPush.tasks, ['fetch', 'commit', 'push'])
assert.equal(failedPush.text, '')
assert.match(failedPush.errors[0], /提交已创建.*无需重复提交/)
console.log('Git commit, push and sync workflow regression tests passed')
