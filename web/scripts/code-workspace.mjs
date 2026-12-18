import assert from 'node:assert/strict'
import { mkdtemp, mkdir, readFile, readdir, lstat, writeFile, rm, symlink, rename, cp } from 'node:fs/promises'
import { existsSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { execFileSync } from 'node:child_process'
import { createHash, randomUUID } from 'node:crypto'
import { createServer } from 'vite'
import { chromium } from 'playwright-core'

const temporaryRoot = fileURLToPath(new URL('../../.tmp/', import.meta.url))
await mkdir(temporaryRoot, { recursive: true })
const temporary = await mkdtemp(join(temporaryRoot, 'code-workspace-'))
const repository = join(temporary, "project's demo")
await mkdir(join(repository, 'src'), { recursive: true })
await mkdir(join(repository, 'docs'))
  await mkdir(join(repository, 'src/nested/deep'), { recursive: true })
const git = (...args) => execFileSync('git', ['-C', repository, ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] })
const digest = text => createHash('sha256').update(text).digest('hex')
const base = '// Remote project\nexport const version = "base";\n\n' + Array.from({ length: 320 }, (_, i) => `export const setting${i} = ${i};`).join('\n') + '\n'
const indexed = base.replace('"base"', '"staged"')
const working = indexed.replace('setting8 = 8', 'setting8 = 108').replace('setting260 = 260', 'setting260 = 1260').replace('export const setting140 = 140;\n', '')
const application = join(repository, 'src/app.ts')
const readme = join(repository, 'docs/readme.md')
let server, browser
try {
  git('init', '-b', 'main'); git('config', 'user.email', 'fixture@example.invalid'); git('config', 'user.name', 'Fixture')
  const hunkFile = join(repository, 'src/hunks.txt')
  const hunkBase = Array.from({ length: 40 }, (_, index) => `line ${index}`).join('\n') + '\n'
  const hunkWork = hunkBase.replace('line 2\n', 'changed first\n').replace('line 32\n', 'changed last\n')
  await writeFile(hunkFile, hunkBase)
  await writeFile(application, base)
  await writeFile(join(repository, 'src/config.yaml'), 'name: project\nitems:\n    - one\n    - two')
  const rustFixture = join(repository, 'src/experience.rs')
  const validRust = `// Keep this independent of the UI/network code so the async contract\n// can be regression-tested without bypassing authorization in a test build.\npub(super) fn experience_features(config: bool, playback: bool) -> Vec<&'static str> {\n    let mut features = Vec::new();\n    if config {\n        features.push("config_sync");\n    }\n    if playback {\n        features.push("playback_progress");\n    }\n    features\n}\n`
  await writeFile(rustFixture, validRust)
  await writeFile(readme, '# Project\n\nRemote code workspace.\n')
  await writeFile(join(repository, 'src/nested/deep/sample.txt'), 'nested fixture\n')
  await writeFile(join(repository, 'src/windows.txt'), 'first\r\nsecond\r\n')
  await writeFile(join(repository, 'deleted.txt'), 'old file\n')
  git('add', '.'); git('commit', '-m', 'Initial project')
  await writeFile(application, indexed); git('add', '--', 'src/app.ts')
  git('rm', 'deleted.txt')
  await writeFile(application, working)
  await writeFile(hunkFile, hunkWork)
  await writeFile(join(repository, 'src/new file [x].py'), 'print("hello")\n')
  await writeFile(join(repository, 'binary.bin'), Buffer.from([0, 1, 2]))
  await symlink('src/app.ts', join(repository, 'shortcut'))

  const original = await readFile(new URL('./connection-onboarding.mjs', import.meta.url), 'utf8')
  const fixture = original.split('const entry = `')[1].split('\n`\nconst server')[0]
  const main = await readFile(new URL('../src/main.ts', import.meta.url), 'utf8')
  const styles = [...main.matchAll(/^import "([^"]+\.css)";/gm)].map(([, path]) => `import ${JSON.stringify(path.startsWith('./') ? '/src/' + path.slice(2) : path)}`).join('\n')
  const entry = `${styles}\nimport {EditorView} from '@codemirror/view'\nimport {ElMessage} from 'element-plus'\nwindow.codeTest={clearMessages:()=>ElMessage.closeAll(),fromDOM:el=>EditorView.findFromDOM(el),view(path){return [...document.querySelectorAll('.remote-code-editor .cm-editor')].map(el=>EditorView.findFromDOM(el)).find(view=>view.contentDOM.getAttribute('aria-label')==='编辑 '+path)},text(path){return this.view(path)?.state.sliceDoc() || ''}}\n${fixture}`
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)), server: { host: '127.0.0.1', port: 0, proxy: {} },
    cacheDir: 'node_modules/.vite-code-workspace', optimizeDeps: { esbuildOptions: { target: 'esnext' } },
    plugins: [{ name: 'code-workspace-test', resolveId: id => id === '/__code.js' ? id : undefined,
      load: id => id === '/__code.js' ? entry : undefined,
      configureServer(vite) { vite.middlewares.use('/__code.html', (_, response) => { response.setHeader('Content-Type', 'text/html'); response.end('<div id="app"></div><script type="module" src="/__code.js"></script>') }) },
    }],
  })
  await server.listen()
  browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || '/usr/bin/chromium', args: ['--no-sandbox'] })
  const page = await browser.newPage({ viewport: { width: 1500, height: 960 } })
  page.setDefaultTimeout(15000)
  const errors = [], writes = [], directories = [], commands = [], blobs = [], fileOperations = [], assists = [], indexEdits = [], searchRequests = [], previewReads = [], analyses = []
  page.on('pageerror', error => errors.push(error.message))
  const host = { id: 'code-host', name: '开发服务器', address: '192.0.2.10', port: 22, username: 'developer', protocol: 'ssh', sessionMode: 'tmux', credentialID: 'saved', groupName: '开发环境', tags: '' }
  const session = { id: 'code-session', hostID: host.id, name: '项目终端', sessionMode: 'tmux', status: 'attached' }
  let cwd = repository
  let directoryUnavailable = false
  let aiConfigured = false
  let delayedStatus = false, statusStarted, releaseStatus
  let delayedBranchOverview = false, branchOverviewStarted, releaseBranchOverview
  let delayedCommit = false, commitStarted, releaseCommit
  let delayedWrite = false, writeStarted, releaseWrite
  const gitTasks = new Map()
  const executeGitTask = input => {
    const command = (args) => execFileSync('git', ['-C', input.repository, ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] })
    if (input.action === 'fetch') command(['fetch', '--prune', ...(input.remote ? [input.remote] : [])])
    else if (input.action === 'pull') command(['pull', '--no-rebase'])
    else if (input.action === 'push') command(input.delete && input.remote && input.branch ? ['push', input.remote, '--delete', input.branch] : input.remote && input.branch ? ['push', '--set-upstream', input.remote, input.branch] : input.remote || input.branch ? (() => { throw new Error('remote and branch must be supplied together') })() : ['push'])
    else if (input.action === 'switch' || input.action === 'checkout') command([input.action, ...(input.track ? ['--track'] : []), input.branch])
    else if (input.action === 'merge') command(['merge', ...(input.mergeMode === 'no-ff' ? ['--no-ff'] : input.mergeMode === 'ff-only' ? ['--ff-only'] : []), '--no-edit', '--', input.branch])
    else if (input.action === 'create-branch') command(['switch', '-c', input.branch, '--', input.from || 'HEAD'])
    else if (input.action === 'rename-branch') command(['branch', '-m', input.branch, input.newBranch])
    else if (input.action === 'delete-branch') command(['branch', input.force ? '-D' : '-d', '--', input.branch])
    else if (input.action === 'commit') {
      if (!input.stagedOnly) command(['add', '-A'])
      command(['commit', ...(input.amend ? ['--amend'] : []), '-m', input.message])
    } else if (input.action === 'stash') command(['stash', 'push', '--include-untracked', '-m', input.message || 'Jeex Terminal 编辑器：拉取前自动暂存'])
    else if (input.action === 'stash-pop') command(['stash', 'pop'])
    else throw new Error('unsupported fixture Git task')
  }
  await page.route('**/api/**', async route => {
    const request = route.request(), url = new URL(request.url()), path = url.pathname
    let body = {}, status = 200
    try {
      if (path === '/api/csrf') body = { token: 'code-fixture' }
      else if (path === '/api/hosts') body = [host]
      else if (path === '/api/sessions') body = [session]
      else if (path === '/api/credentials' || path === '/api/web-services') body = []
      else if (path === '/api/workspace') body = { layout: { tabs: [session.id], active: session.id, trees: { [session.id]: { type: 'leaf', id: 'code-leaf', sessionID: session.id } }, focused: { [session.id]: 'code-leaf' } }, version: 1 }
      else if (path.endsWith('/directory')) { directories.push(cwd); if (directoryUnavailable) { status = 502; body = { message: '无法获取当前目录' } } else body = { path: cwd } }
      else if (path.endsWith('/docker/status')) body = { installed: true }
      else if (path.endsWith('/foreground')) body = { command: 'bash' }
      else if (path.endsWith('/resources')) body = { cpu: { total: 1000, idle: 600 }, memory: { usedPercent: 25 }, disk: { usedPercent: 40 }, collectedAt: new Date().toISOString() }
      else if (path.endsWith('/agent') || path.endsWith('/agent/connect')) body = { state: 'connected', aiConfigured }
	  else if (path.endsWith('/agent/git-status')) {
	    const repositoryRoot = url.searchParams.get('repository')
	    try { body = { status: execFileSync('git', ['-C', repositoryRoot, '--no-optional-locks', 'status', '--porcelain=v1', '-z', '--branch', '--untracked-files=all'], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }) } }
	    catch (error) { status = 500; body = { message: error.stderr?.toString() || error.message } }
	    if (delayedStatus) { delayedStatus = false; statusStarted?.(); await new Promise(resolve => { releaseStatus = resolve }) }
	  }
	  else if (path.endsWith('/agent/git-capabilities')) body = { version: 'git version 2.39.5', major: 2, minor: 39, capabilities: { switch: true, restore: true, pathFormat: true } }
	  else if (path.endsWith('/agent/git-merge')) {
	    const root = url.searchParams.get('repository')
	    const gitDir = execFileSync('git', ['-C', root, 'rev-parse', '--absolute-git-dir'], { encoding: 'utf8' }).trim()
	    const operation = existsSync(join(gitDir, 'MERGE_HEAD')) ? 'merge' : ''
	    const records = execFileSync('git', ['-C', root, 'ls-files', '--stage', '-z'], { encoding: 'utf8' }).split('\0').filter(Boolean)
	    const byPath = new Map()
	    for (const record of records) {
	      const [meta, file] = record.split('\t'), [mode, oid, stage] = meta.split(/\s+/)
	      if (!file || !oid || oid.startsWith('000000') || !['1', '2', '3'].includes(stage)) continue
	      const value = byPath.get(file) || { path: file, status: 'UU', conflictType: 'both_modified', stages: {}, binary: false }
	      value.stages[{ 1: 'base', 2: 'ours', 3: 'theirs' }[stage]] = { mode, oid }
	      byPath.set(file, value)
	    }
	    body = { operation, branch: execFileSync('git', ['-C', root, 'branch', '--show-current'], { encoding: 'utf8' }).trim(), incoming: '', files: [...byPath.values()], total: byPath.size, remaining: byPath.size }
	  }
	  else if (path.endsWith('/agent/git-merge/stages')) {
	    const root = url.searchParams.get('repository'), file = url.searchParams.get('path')
	    const output = execFileSync('git', ['-C', root, 'ls-files', '--stage', '-z', '--', file], { encoding: 'utf8' }).split('\0').filter(Boolean)
	    const stage = number => {
	      const record = output.find(value => value.endsWith(`\t${file}`) && value.trim().split(/\s+/)[2] === String(number))
	      if (!record) return undefined
	      const [mode, oid] = record.split(/\s+/)
	      return { mode, oid }
	    }
	    let worktreeVersion = ''
	    try { worktreeVersion = execFileSync('git', ['-C', root, 'hash-object', '--path', file, '--', join(root, file)], { encoding: 'utf8' }).trim() } catch {}
	    body = { stages: { base: stage(1), ours: stage(2), theirs: stage(3) }, fingerprint: digest(output.join('\0')), worktreeVersion }
	  }
	  else if (path.endsWith('/agent/git-merge/resolve')) {
	    const input = request.postDataJSON(), root = input.repository, target = join(root, input.path)
	    if (input.resolution === 'delete') { await rm(target, { force: true }); execFileSync('git', ['-C', root, 'update-index', '--force-remove', '--', input.path]) }
	    else {
	      const content = input.resolution === 'ours' ? execFileSync('git', ['-C', root, 'show', `:2:${input.path}`], { encoding: 'utf8' }) : input.resolution === 'theirs' ? execFileSync('git', ['-C', root, 'show', `:3:${input.path}`], { encoding: 'utf8' }) : input.content
	      await writeFile(target, content || '')
	      const oid = execFileSync('git', ['-C', root, 'hash-object', '-w', '--stdin'], { input: content || '', encoding: 'utf8' }).trim()
	      execFileSync('git', ['-C', root, 'update-index', '--add', '--cacheinfo', `100644,${oid},${input.path}`])
	    }
	    body = { ok: true }
	  }
	  else if (path.endsWith('/agent/git-branch-overview')) {
	    if (delayedBranchOverview) { delayedBranchOverview = false; branchOverviewStarted?.(); await new Promise(resolve => { releaseBranchOverview = resolve }) }
	    const root = url.searchParams.get('repository')
	    const refs = execFileSync('git', ['-C', root, 'for-each-ref', '--format=%(HEAD)%00%(refname)%00%(refname:short)%00%(upstream:short)%00%(upstream:track)%00%(subject)', 'refs/heads', 'refs/remotes'], { encoding: 'utf8' }).split('\n').filter(Boolean)
	    const local = [], remote = []
	    for (const line of refs) {
	      const [head, ref, name, upstream, tracking, subject] = line.split('\0')
	      const counts = { ahead: Number(tracking.match(/ahead (\d+)/)?.[1] || 0), behind: Number(tracking.match(/behind (\d+)/)?.[1] || 0) }
	      if (ref.startsWith('refs/heads/')) local.push({ name, current: head === '*', upstream, ...counts, commits: counts.ahead ? execFileSync('git', ['-C', root, 'log', '--max-count=20', '--format=%h\t%s', `HEAD..refs/heads/${name}`], { encoding: 'utf8' }).trim().split('\n').filter(Boolean).map(row => ({ hash: row.split('\t')[0], subject: row.split('\t').slice(1).join('\t') })) : [] })
	      else if (!name.endsWith('/HEAD')) remote.push({ name, remote: name.split('/')[0], remoteName: name.split('/').slice(1).join('/'), ...counts })
	    }
	    const source = url.searchParams.get('source')
	    const currentName = local.find(item => item.current)?.name || ''
	    let preview
	    if (source && currentName) {
	      const raw = execFileSync('git', ['-C', root, 'rev-list', '--left-right', '--count', `refs/heads/${currentName}...${source}`], { encoding: 'utf8' }).trim().split(/\s+/).map(Number)
	      const log = execFileSync('git', ['-C', root, 'log', '--max-count=20', '--format=%h\t%s', `refs/heads/${currentName}..${source}`], { encoding: 'utf8' }).trim()
	      const commits = log ? log.split('\n').map(row => ({ hash: row.split('\t')[0], subject: row.split('\t').slice(1).join('\t') })) : []
	      preview = { source, target: currentName, ahead: raw[1] || 0, behind: raw[0] || 0, commits }
	    }
	    body = { defaultBranch: 'main', current: local.find(item => item.current) || {}, local, remote, ...(preview ? { preview } : {}) }
	  }
	  else if (path.endsWith('/agent/commit-detail')) {
	    const hash = url.searchParams.get('hash'), root = url.searchParams.get('repository')
	    const fields = execFileSync('git', ['-C', root, 'show', '-s', '--format=%H%x00%h%x00%P%x00%an%x00%ae%x00%aI%x00%cn%x00%ce%x00%cI%x00%B', hash], { encoding: 'utf8' }).replace(/\n$/, '').split('\0')
	    const records = execFileSync('git', ['-C', root, 'diff-tree', '--root', '--no-commit-id', '--name-status', '-r', '-z', '--first-parent', hash], { encoding: 'utf8' }).split('\0').filter(Boolean)
	    const files = []
	    for (let index = 0; index < records.length;) { const status = records[index++]; const first = records[index++]; if (status.startsWith('R') || status.startsWith('C')) files.push({ status, originalPath: first, path: records[index++] }); else files.push({ status, path: first }) }
	    body = { hash: fields[0], shortHash: fields[1], parents: fields[2] ? fields[2].split(' ') : [], author: fields[3], authorEmail: fields[4], authoredAt: fields[5], committer: fields[6], committerEmail: fields[7], committedAt: fields[8], message: fields[9]?.trim(), files }
	  }
	  else if (path.endsWith('/agent/git-history-text')) {
	    const revision = url.searchParams.get('revision'), file = url.searchParams.get('path'), root = url.searchParams.get('repository')
	    try { body = { content: execFileSync('git', ['-C', root, 'show', `${revision}:${file}`], { encoding: 'utf8' }), exists: true } }
	    catch { body = { content: '', exists: false } }
	  }
	  else if (path.endsWith('/agent/git-task')) {
	    const input = request.postDataJSON(), id = randomUUID(), task = { id, hostID: host.id, repository: input.repository, action: input.action, status: 'running', progress: 'fixture task', createdAt: new Date().toISOString() }
	    gitTasks.set(id, task)
	    try { executeGitTask(input); Object.assign(task, { status: 'succeeded', progress: '已完成', finishedAt: new Date().toISOString() }) }
	    catch (error) { Object.assign(task, { status: 'failed', error: error.stderr?.toString() || error.message, finishedAt: new Date().toISOString() }) }
	    body = task; status = 202
	  }
	  else if (/\/agent\/git-task\/[^/]+\/cancel$/.test(path)) {
	    const id = path.split('/').at(-2), task = gitTasks.get(id)
	    if (!task) { status = 404; body = { message: 'Git 任务不存在' } }
	    else { if (task.status === 'queued') Object.assign(task, { status: 'canceled', remoteState: 'not_started' }); body = { cancelRequested: true, status: task.status, remoteState: task.remoteState } }
	  }
	  else if (/\/agent\/git-task\/[^/]+$/.test(path)) {
	    const id = path.split('/').at(-1); body = gitTasks.get(id); if (!body) { status = 404; body = { message: 'Git 任务不存在' } }
	  }
	  else if (path.endsWith('/agent/git-tasks')) body = { tasks: [...gitTasks.values()].filter(task => task.repository === url.searchParams.get('repository')).sort((a, b) => b.createdAt.localeCompare(a.createdAt)) }
      else if (path.endsWith('/agent/git-commit-message')) {
        const input = request.postDataJSON(); assists.push(input)
        assert.deepEqual(input, { repository }, 'commit AI request only transmits the repository path')
        if (delayedCommit) { delayedCommit = false; commitStarted?.(); await new Promise(resolve => { releaseCommit = resolve }) }
        body = { message: 'chore: update project files', model: 'fixture', metrics: { collectionMs: 125, modelMs: 340, contextBytes: 6144, limited: true } }
      }
      else if (path === '/api/agent/git-assist') { assists.push(request.postDataJSON()); body = { message: request.postDataJSON().kind === 'commit_message' ? 'chore: update project files' : '保留当前分支修改即可解决冲突。', model: 'fixture' } }
      else if (path === '/api/agent/file-analysis') { analyses.push(request.postDataJSON()); body = { summary: '检查了当前文件，发现一个潜在问题。', diagnostics: [{ line: 2, severity: 'warning', message: '示例诊断：请检查版本字段。', suggestion: '确认版本值与调用方保持一致。' }], model: 'fixture' } }
      else if (path.endsWith('/agent/command')) {
        const command = request.postDataJSON().command; commands.push(command)
        try { body = { success: true, output: execFileSync('sh', ['-c', command], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'], maxBuffer: 32 * 1024 * 1024 }) } }
        catch (error) { body = { success: false, output: error.stderr?.toString() || error.message } }
        if (delayedStatus && command.includes('status --porcelain')) { delayedStatus = false; statusStarted?.(); await new Promise(resolve => { releaseStatus = resolve }) }
      } else if (path.endsWith('/agent/git-index')) {
        const input = request.postDataJSON(); indexEdits.push(input)
        let current = '', exists = true
        try { current = git('show', ':' + input.path) } catch { exists = false }
        if (current !== input.expected || exists !== input.exists) { status = 409; body = { message: '暂存区版本已变化，请刷新对比后重试' } }
        else if (input.remove) git('update-index', '--force-remove', '--', input.path)
        else {
          const oid = execFileSync('git', ['-C', repository, 'hash-object', '-w', '--stdin'], { input: input.content, encoding: 'utf8' }).trim()
          git('update-index', '--add', '--cacheinfo', `100644,${oid},${input.path}`)
        }
      } else if (path.endsWith('/agent/workspace-files')) {
        const repositoryRoot = url.searchParams.get('root')
        try {
          const prefix = execFileSync('git', ['-C', repositoryRoot, 'rev-parse', '--show-prefix'], { encoding: 'utf8' }).trim()
          const files = execFileSync('git', ['-C', repositoryRoot, 'ls-files', '-z', '--cached', '--others', '--exclude-standard'], { encoding: 'utf8', maxBuffer: 32 * 1024 * 1024 }).split('\0').filter(Boolean).filter(file => !prefix || file.startsWith(prefix)).map(file => prefix ? file.slice(prefix.length) : file)
          body = { root: repositoryRoot, files, limited: false }
        } catch { status = 409; body = { code: 'not_git_repository', message: '该目录不是 Git 仓库' } }
      } else if (path.endsWith('/agent/git-text')) {
        const revision = url.searchParams.get('revision'), file = url.searchParams.get('path'); blobs.push({ revision, file })
        try { body = { content: git('show', revision === 'HEAD' ? `HEAD:${file}` : `:${revision}:${file}`), exists: true } }
        catch { body = { content: '', exists: false } }
	        if (url.searchParams.get('mode') === 'info') body = { exists: body.exists, size: Buffer.byteLength(body.content), kind: 'text', mode: '100644' }
      } else if (path.includes('/sftp/')) {
        assert.equal(url.searchParams.get('session'), session.id, 'SFTP must use the clicked terminal connection')
        const remotePath = url.searchParams.get('path')
	        if (path.endsWith('/versions')) {
	          body = { files: await Promise.all(request.postDataJSON().paths.map(async file => { try { const stat = await lstat(file); return { path: file, exists: true, version: `stat:${stat.size}:${stat.mtimeMs}:${stat.mode}` , size: stat.size } } catch { return { path: file, exists: false } } })) }
	        } else if (path.endsWith('/symbols')) {
	          const query = (url.searchParams.get('query') || '').toLowerCase(), files = execFileSync('git', ['-C', repository, 'ls-files'], { encoding: 'utf8' }).split('\n').filter(Boolean), symbols = []
	          for (const file of files.slice(0, 50)) { let content = ''; try { content = await readFile(join(repository, file), 'utf8') } catch { continue } for (const [index, line] of content.split('\n').entries()) { const match = line.match(/^\s*(?:export\s+)?(?:const|let|var|function|class|interface|type)\s+([A-Za-z_$][\w$]*)/); if (match && (!query || match[1].toLowerCase().includes(query))) symbols.push({ name: match[1], kind: 'variable', line: index + 1, column: 1, path: join(repository, file) }) } }
	          body = { root: repository, version: 'fixture', symbols, limited: false, total: symbols.length }
	        } else if (path.endsWith('/search') || path.endsWith('/search/stream')) {
          const input = request.postDataJSON(); searchRequests.push(input)
          const found = [], queue = [input.root]
          const re = new RegExp(input.regex ? input.query : input.query.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), input.caseSensitive ? 'g' : 'gi')
          while (queue.length) {
            const dir = queue.shift()
            for (const item of await readdir(dir, { withFileTypes: true })) {
              const full = join(dir, item.name)
              if (item.isSymbolicLink() || item.name === '.git' || item.name === 'node_modules') continue
              if (item.isDirectory()) { queue.push(full); continue }
              if (input.include && !input.include.split(',').some(pattern => item.name.endsWith(pattern.replace('*', '')))) continue
              const content = await readFile(full, 'utf8'); if (content.includes('\0')) continue
              content.split('\n').forEach((text, index) => { for (const match of text.matchAll(re)) found.push({ path: full, line: index + 1, column: Array.from(text.slice(0, match.index)).length + 1, text, start: match.index, end: match.index + match[0].length }) })
            }
          }
          body = { matches: found, files: 10, skipped: 0, limited: false }
          if (path.endsWith('/search/stream')) return route.fulfill({ status: 200, contentType: 'application/x-ndjson', body: [{ type: 'start' }, { type: 'engine', engine: 'rg' }, { type: 'matches', matches: found }, { type: 'done', files: 10, limited: false, elapsedMs: 20 }].map(event => JSON.stringify(event)).join('\n') + '\n' })
        } else if (['/mkdir', '/rename', '/delete', '/upload', '/copy'].some(operation => path.endsWith(operation))) {
          const input = path.endsWith('/upload') ? { path: remotePath } : request.postDataJSON()
          fileOperations.push({ operation: path.split('/').at(-1), ...input })
          if (path.endsWith('/mkdir')) await mkdir(input.path, { recursive: true })
          else if (path.endsWith('/copy')) await cp(input.source, input.destination, { recursive: true, errorOnExist: true, force: false })
          else if (path.endsWith('/delete')) await rm(input.path, { recursive: input.recursive })
          else if (path.endsWith('/upload')) await writeFile(remotePath, request.postData() || '', { flag: 'wx' })
          else {
            let exists = false
            try { await lstat(input.destination); exists = true } catch {}
            if (exists) { status = 409; body = { message: '目标路径已存在', code: 'destination_exists' } }
            else await rename(input.source, input.destination)
          }
        } else if (path.endsWith('/list')) {
          body = { path: remotePath, entries: await Promise.all((await readdir(remotePath)).map(async name => {
            const stat = await lstat(join(remotePath, name))
            return { name, path: join(remotePath, name), directory: stat.isDirectory(), symlink: stat.isSymbolicLink(), size: stat.size, mode: '', modifiedAt: stat.mtime.toISOString() }
          })) }
        } else if (path.endsWith('/text')) {
          let content
          try { content = await readFile(remotePath, 'utf8') }
          catch (error) {
            if (error.code !== 'ENOENT') throw error
            if (url.searchParams.get('mode') === 'info' && request.method() === 'GET') { body = { exists: false, size: 0, kind: 'text' }; return route.fulfill({ status, json: body }) }
            throw error
          }
          if (request.method() === 'PUT') {
            writes.push({ path: remotePath, headers: request.headers(), content: request.postData() })
            if (request.headers()['if-match'] !== `"${digest(content)}"`) { status = 409; body = { message: '远程文件已变化', code: 'file_version_conflict' } }
            else {
              if (delayedWrite) { delayedWrite = false; writeStarted?.(); await new Promise(resolve => { releaseWrite = resolve }) }
              const next = request.postData(); await writeFile(remotePath, next); body = { version: digest(next), bytes: Buffer.byteLength(next) }
            }
          } else if (url.searchParams.get('mode') === 'info') body = { exists: true, size: Buffer.byteLength(content), kind: content.includes('\0') ? 'binary' : 'text' }
          else if (content.includes('\0')) { status = 400; body = { message: '文件不是有效的 UTF-8 文本' } }
          else if (url.searchParams.get('preview') === '1') {
            previewReads.push(remotePath)
            const preview = Buffer.from(content).subarray(0, 2 * 1024 * 1024).toString('utf8')
            body = { content: preview, version: digest(preview), size: Buffer.byteLength(content), truncated: true, readOnly: true }
          } else body = { content, version: digest(content), size: Buffer.byteLength(content) }
        }
      }
    } catch (error) { status = 500; body = { message: error.message }; console.error(error) }
    await route.fulfill({ status, json: body })
  })
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/__code.html`)
  assert.equal(await page.getByRole('button', { name: '数据库连接', exact: true }).count(), 0)
  const terminal = page.locator('.xterm-screen:visible')
  const openCode = async () => {
    await terminal.click({ button: 'right', position: { x: 180, y: 90 } })
    await page.getByRole('menu', { name: '终端操作', exact: true }).getByRole('button', { name: '代码编辑器', exact: true }).click()
    await page.locator('.code-workspace:visible').waitFor()
  }
  await openCode()
  const workspace = page.locator('.code-workspace:visible')
  const shell = page.locator('.workspace-shell')
  assert.equal(await workspace.getByRole('button', { name: '数据库管理', exact: true }).count(), 0, 'database management entry stays hidden')
  const enterFocus = workspace.getByRole('button', { name: '进入专注模式', exact: true })
  await enterFocus.click()
  await page.locator('.workspace-shell.code-focus-mode').waitFor()
  assert.equal(await shell.locator(':scope > .app-rail').isVisible(), false, 'focus mode hides the app rail')
  assert.equal(await shell.locator(':scope > .sidebar').isVisible(), false, 'focus mode hides the host sidebar')
  assert.equal(await shell.locator(':scope > .workspace-main > .tabbar').isVisible(), false, 'focus mode hides workspace tabs')
  assert.equal(await workspace.locator('.code-activity-bar').isVisible(), true, 'focus mode keeps the editor activity bar')
  const exitFocus = workspace.getByRole('button', { name: '退出专注模式', exact: true })
  assert.equal(await exitFocus.getAttribute('aria-pressed'), 'true')
  await exitFocus.click()
  await page.locator('.workspace-shell.code-focus-mode').waitFor({ state: 'detached' })
  assert.equal(await shell.locator(':scope > .app-rail').isVisible(), true)
  assert.equal(await shell.locator(':scope > .workspace-main > .tabbar').isVisible(), true)
  const separator = workspace.getByRole('separator', { name: '调整侧栏宽度' })
  const initialWidth = await workspace.locator('.code-side-panel').evaluate(el => el.clientWidth)
  const handle = await separator.boundingBox()
  await page.mouse.move(handle.x + handle.width / 2, handle.y + 160)
  await page.mouse.down(); await page.mouse.move(handle.x + 104, handle.y + 160, { steps: 8 }); await page.mouse.up()
  assert(await workspace.locator('.code-side-panel').evaluate(el => el.clientWidth) > initialWidth + 90)
  await separator.focus(); await page.keyboard.press('ArrowLeft')
  assert.equal(await separator.getAttribute('aria-valuenow'), await page.evaluate(() => localStorage.getItem('code-sidebar-width')))
  await separator.dblclick()
  assert.equal(await separator.getAttribute('aria-valuenow'), '260')
  await workspace.getByRole('button', { name: 'SFTP 文件管理', exact: true }).click()
  const sftp = page.getByRole('dialog', { name: /文件管理 ·/ })
  await sftp.waitFor()
  await sftp.getByRole('button', { name: 'Close this dialog', exact: true }).click()
  await sftp.waitFor({ state: 'hidden' })
  await workspace.locator('.code-tree-entry > span').filter({ hasText: /^src$/ }).click()
  await workspace.locator('.code-tree-entry > span').filter({ hasText: /^app.ts$/ }).click()
  await page.waitForFunction(path => window.codeTest.view(path), application)
  assert.equal(await page.evaluate(path => window.codeTest.text(path), application), working)
  // Keep normal wheel scrolling independent from Ctrl+wheel font sizing.
  // The editor surface must give CodeMirror a bounded viewport; otherwise a
  // long document expands the outer pane and there is no scroll range left.
  const wheelScroller = workspace.locator('.code-document-surface:visible .cm-scroller')
  const wheelMetrics = await wheelScroller.evaluate(el => ({ scrollTop: el.scrollTop, scrollHeight: el.scrollHeight, clientHeight: el.clientHeight, overflowY: getComputedStyle(el).overflowY, surfaceHeight: el.closest('.code-document-surface')?.clientHeight, mountHeight: el.closest('.code-editor-mount')?.clientHeight, editorHeight: el.closest('.cm-editor')?.clientHeight }))
  assert(wheelMetrics.scrollHeight > wheelMetrics.clientHeight * 2, `long editor must have a real scroll range: ${JSON.stringify(wheelMetrics)}`)
  await wheelScroller.hover()
  await page.mouse.wheel(0, 800)
  await page.waitForFunction(() => [...document.querySelectorAll('.code-document-surface')].some(el => el.getClientRects().length && el.querySelector('.cm-scroller')?.scrollTop > 0))
  assert((await wheelScroller.evaluate(el => el.scrollTop)) > 0, `mouse wheel must scroll the active editor: ${JSON.stringify(wheelMetrics)}`)
  assert.equal(await terminal.count(), 0, 'the terminal is hidden while the editor is active')
  console.log('current directory and lazy file tree loaded; normal mouse wheel scrolls the active editor')

  const shots = fileURLToPath(new URL('../../.tmp/code-workspace-screenshots/', import.meta.url))
  await mkdir(shots, { recursive: true })
  // Status controls affect the current file without changing its remote content.
  await workspace.getByRole('button', { name: '选择代码语言', exact: true }).click()
  await page.locator('.editor-status-popper:visible').getByRole('button', { name: 'PHP', exact: true }).click()
  assert.equal(await workspace.getByRole('button', { name: '选择代码语言', exact: true }).innerText(), 'PHP')
  await workspace.getByRole('button', { name: '选择代码语言', exact: true }).click()
  await page.locator('.editor-status-popper:visible').getByRole('button', { name: /自动识别/ }).click()
  await workspace.getByRole('button', { name: '设置缩进', exact: true }).click()
  await page.locator('.editor-status-popper:visible').getByRole('button', { name: '2 个空格', exact: true }).click()
  assert.match(await workspace.getByRole('button', { name: '设置缩进', exact: true }).innerText(), /2/)
  await workspace.getByRole('button', { name: '跳转到行', exact: true }).click()
  await workspace.getByRole('textbox', { name: '行号与列号', exact: true }).fill('12:5')
  await workspace.getByRole('textbox', { name: '行号与列号', exact: true }).press('Enter')
  assert.equal(await page.evaluate(path => { const view = window.codeTest.view(path); return view.state.doc.lineAt(view.state.selection.main.head).number }, application), 12)
  assert.equal(await readFile(application, 'utf8'), working)
  console.log('clickable language and indentation controls and exact go-to-line verified')
  // Editor appearance is personal, persisted locally, and scoped to the code
  // workspace instead of mutating terminal or whole-application colors.
  await workspace.getByRole('button', { name: '编辑器偏好设置', exact: true }).click()
  const preferences = page.locator('.editor-preference-panel:visible')
  assert.equal(await preferences.getByRole('button', { name: '跟随界面', exact: false }).getAttribute('aria-pressed'), 'true', 'a fresh editor follows the interface theme by default')
  assert.equal(await workspace.getAttribute('data-editor-theme'), 'inherit')
  await preferences.getByRole('button', { name: '增大代码字号', exact: true }).click()
  await preferences.getByRole('button', { name: '增大目录字号', exact: true }).click()
  await preferences.getByRole('button', { name: '深海蓝', exact: false }).click()
  await preferences.getByLabel('目录文字颜色', { exact: true }).fill('#78c8b0')
  await preferences.getByLabel('目录当前项背景颜色', { exact: true }).fill('#263c38')
  assert.equal(await workspace.getByRole('button', { name: '编辑器偏好设置', exact: true }).isVisible(), true)
  assert.equal(await workspace.getAttribute('data-editor-theme'), 'midnight')
  assert.equal(await workspace.locator('.code-file-tree').evaluate(el => getComputedStyle(el).fontSize), '14px')
  assert.equal(await workspace.locator('.code-file-tree').evaluate(el => getComputedStyle(el).getPropertyValue('--el-tree-text-color').trim()), '#78c8b0')
  assert.equal(await workspace.locator('.code-tree-entry.is-file').filter({ hasText: 'app.ts' }).evaluate(el => getComputedStyle(el).color), 'rgb(120, 200, 176)')
  assert.equal(await workspace.locator('.code-file-tree .el-tree-node.is-current > .el-tree-node__content').evaluate(el => getComputedStyle(el).backgroundColor), 'rgb(38, 60, 56)')
  await workspace.screenshot({ path: join(shots, 'editor-appearance.png') })
  const savedAppearance = await page.evaluate(() => JSON.parse(localStorage.getItem('velin-editor-preferences:v1')))
  assert.deepEqual({ fontSize: savedAppearance.fontSize, treeFontSize: savedAppearance.treeFontSize, colorTheme: savedAppearance.colorTheme, treeTextColor: savedAppearance.treeTextColor, treeActiveColor: savedAppearance.treeActiveColor }, { fontSize: 15, treeFontSize: 14, colorTheme: 'midnight', treeTextColor: '#78c8b0', treeActiveColor: '#263c38' })
  await page.reload(); await terminal.waitFor()
  await page.waitForTimeout(150)
  await openCode()
  const restoredWorkspace = page.locator('.code-workspace:visible')
  assert.equal(await restoredWorkspace.getAttribute('data-editor-theme'), 'midnight')
  assert.equal(await restoredWorkspace.locator('.code-file-tree').evaluate(el => getComputedStyle(el).fontSize), '14px')
  await restoredWorkspace.getByRole('button', { name: '编辑器偏好设置', exact: true }).click()
  const restoredPreferences = page.locator('.editor-preference-panel:visible')
  await restoredPreferences.getByRole('button', { name: '目录栏外观恢复默认', exact: true }).click()
  await restoredPreferences.getByRole('button', { name: '编辑器配色恢复默认', exact: true }).click()
  await restoredPreferences.getByRole('button', { name: '代码字体恢复默认', exact: true }).click()
  assert.equal(await restoredWorkspace.getAttribute('data-editor-theme'), 'inherit')
  const resetAppearance = await page.evaluate(() => JSON.parse(localStorage.getItem('velin-editor-preferences:v1')))
  assert.deepEqual({ fontSize: resetAppearance.fontSize, treeFontSize: resetAppearance.treeFontSize, colorTheme: resetAppearance.colorTheme, treeTextColor: resetAppearance.treeTextColor, treeActiveColor: resetAppearance.treeActiveColor }, { fontSize: 14, treeFontSize: 13, colorTheme: 'inherit', treeTextColor: '', treeActiveColor: '' })
  await page.keyboard.press('Escape')
  const zoomEditor = restoredWorkspace.locator('.code-document-surface:visible .cm-content')
  const zoomTree = restoredWorkspace.locator('.code-file-panel-host')
  assert.equal(await zoomEditor.evaluate(el => { const event = new WheelEvent('wheel', { bubbles: true, cancelable: true, ctrlKey: true, deltaY: -1 }); el.dispatchEvent(event); return event.defaultPrevented }), true, 'workspace must cancel the browser Ctrl+wheel zoom default')
  await page.waitForTimeout(100)
  await zoomEditor.hover(); await page.keyboard.down('Control'); await page.mouse.wheel(0, 80); await page.keyboard.up('Control')
  await page.waitForTimeout(100)
  await zoomEditor.hover(); await page.keyboard.down('Control'); await page.mouse.wheel(0, -80); await page.keyboard.up('Control')
  await page.waitForTimeout(100)
  await zoomTree.hover({ position: { x: 80, y: 80 } }); await page.keyboard.down('Control'); await page.mouse.wheel(0, -80); await page.keyboard.up('Control')
  assert.match(await restoredWorkspace.locator('.editor-size-toast').innerText(), /目录字号 14px/)
  await page.waitForTimeout(250)
  const wheelAppearance = await page.evaluate(() => JSON.parse(localStorage.getItem('velin-editor-preferences:v1')))
  assert.equal(wheelAppearance.fontSize, 15)
  assert.equal(wheelAppearance.treeFontSize, 14)
  await restoredWorkspace.screenshot({ path: join(shots, 'editor-phpstorm.png') })
  await zoomEditor.click()
  await page.keyboard.press('Control+e')
  const recentDialog = page.getByRole('dialog', { name: '最近打开的文件', exact: true })
  await recentDialog.waitFor()
  await page.keyboard.press('Escape')
  await recentDialog.waitFor({ state: 'hidden' })
  await zoomEditor.focus(); await page.keyboard.press('Alt+6')
  assert.equal(await restoredWorkspace.locator('.code-panel-title strong').innerText(), '问题')
  await page.keyboard.press('Alt+1')
  assert.equal(await restoredWorkspace.locator('.code-panel-title strong').innerText(), '资源管理器')
  await page.keyboard.press('Control+Shift+a')
  const shortcutPalette = page.getByRole('dialog', { name: /命令面板/ })
  await shortcutPalette.waitFor()
  await page.keyboard.press('Escape')
  await shortcutPalette.waitFor({ state: 'hidden' })
  await zoomEditor.focus(); await page.keyboard.press('Control+Home'); await page.keyboard.press('Control+d')
  const duplicated = await page.evaluate(path => window.codeTest.text(path), application)
  assert.equal(duplicated.split('\n')[0], '// Remote project')
  assert.equal(duplicated.split('\n')[1], '// Remote project')
  await page.keyboard.press('Control+z')
  console.log('editor and directory appearance settings persist, reset to interface-following defaults, and Ctrl+wheel scales only the hovered workbench area')
  // Analysis uses the unsaved buffer, and its line links focus the original file.
  await workspace.locator('.code-document-surface:visible .cm-content').click()
  await page.keyboard.press('Control+End'); await page.keyboard.type('// analysis-only draft\n')
  const analysisSnapshot = await page.evaluate(path => window.codeTest.text(path), application)
  await workspace.getByRole('button', { name: 'AI 分析当前文件', exact: true }).click()
  const fileAnalysisDialog = page.getByRole('dialog', { name: 'AI 分析当前文件', exact: true })
  await fileAnalysisDialog.getByText('示例诊断：请检查版本字段。', { exact: true }).waitFor()
  assert.equal(analyses.at(-1).content, analysisSnapshot)
  assert.equal(analyses.at(-1).path, application)
  assert.equal(await readFile(application, 'utf8'), working, 'analysis never saves or changes the remote file')
  await page.evaluate(path => { const view = window.codeTest.view(path); view.dispatch({ changes: { from: 0, insert: '// changed during analysis\n' } }) }, application)
  await fileAnalysisDialog.getByText('文件内容已变化，以下结果来自先前版本，请重新分析后定位。', { exact: true }).waitFor()
  assert.equal(await fileAnalysisDialog.getByRole('button', { name: '跳转到第 2 行', exact: true }).isDisabled(), true)
  await fileAnalysisDialog.getByRole('button', { name: '重新分析', exact: true }).click()
  await fileAnalysisDialog.getByText('示例诊断：请检查版本字段。', { exact: true }).waitFor()
  assert(analyses.at(-1).content.startsWith('// changed during analysis\n'))
  await fileAnalysisDialog.locator('.el-dialog').evaluate(el => el.getAnimations().forEach(animation => animation.finish()))
  await page.screenshot({ path: join(shots, 'file-analysis.png') })
  await fileAnalysisDialog.getByRole('button', { name: '跳转到第 2 行', exact: true }).click()
  await fileAnalysisDialog.waitFor({ state: 'hidden' })
  assert.equal(await page.evaluate(path => { const view = window.codeTest.view(path); return view.state.doc.lineAt(view.state.selection.main.head).number }, application), 2)
  for (let attempt = 0; attempt < 4 && await page.evaluate(path => window.codeTest.text(path), application) !== working; attempt++) await page.keyboard.press('Control+z')
  assert.equal(await page.evaluate(path => window.codeTest.text(path), application), working)

  // Editor actions belong to a dedicated menu; file search has its own compact layout.
  const editorMenu = page.getByRole('menu', { name: '代码编辑菜单', exact: true })
  await workspace.locator('.code-document-surface:visible .cm-content').click({ button: 'right', position: { x: 100, y: 30 } })
  await editorMenu.waitFor()
  assert.equal(await page.getByRole('menu', { name: '终端操作', exact: true }).count(), 0)
  assert.equal(await editorMenu.getByRole('menuitem', { name: 'AI 分析当前文件', exact: true }).count(), 1)
  await page.screenshot({ path: join(shots, 'editor-context-menu.png') })
  await editorMenu.getByRole('menuitem', { name: /^查找/ }).click()
  const fileSearch = workspace.getByRole('search', { name: '当前文件查找与替换', exact: true })
  await fileSearch.getByRole('textbox', { name: '查找当前文件', exact: true }).fill('setting260 = 1260')
  await page.keyboard.press('Enter')
  assert.match(await fileSearch.locator('.code-find-count').textContent(), /1\/1/)
  await workspace.locator('.code-document-surface:visible .cm-searchMatch-selected').first().waitFor()
  await fileSearch.getByRole('button', { name: '展开替换', exact: true }).click()
  await fileSearch.getByRole('textbox', { name: '替换为', exact: true }).fill('setting260 = 9999')
  await page.screenshot({ path: join(shots, 'file-search.png') })
  await fileSearch.getByRole('button', { name: '替换', exact: true }).click()
  assert((await page.evaluate(path => window.codeTest.text(path), application)).includes('setting260 = 9999'))
  await fileSearch.getByRole('button', { name: '关闭文件查找', exact: true }).click()
  await page.keyboard.press('Control+z')
  assert.equal(await page.evaluate(path => window.codeTest.text(path), application), working, 'search replacement remains undoable')
  const visibleContent = workspace.locator('.code-document-surface:visible .cm-content').first()
  const selectionBox = await visibleContent.boundingBox()
  assert(selectionBox)
  await page.mouse.move(selectionBox.x + 30, selectionBox.y + 44)
  await page.mouse.down()
  await page.mouse.move(selectionBox.x + 190, selectionBox.y + 44, { steps: 8 })
  await page.mouse.up()
  const dragSelection = await page.evaluate(path => window.codeTest.view(path).state.selection.main, application)
  assert(dragSelection.from !== dragSelection.to, 'real mouse dragging creates a code selection')
  const dragPaint = await workspace.locator('.code-document-surface:visible .cm-selectionBackground').first().evaluate(element => getComputedStyle(element).backgroundColor)
  assert(dragPaint && dragPaint !== 'rgba(0, 0, 0, 0)', 'selection background is visibly painted')
  await workspace.screenshot({ path: join(shots, 'editor-selection-drag.png') })
  await visibleContent.dblclick({ position: { x: 75, y: 44 } })
  const doubleClickSelection = await page.evaluate(path => window.codeTest.view(path).state.selection.main, application)
  assert(doubleClickSelection.from !== doubleClickSelection.to, 'real double click selects a word or line')
  const doublePaint = await workspace.locator('.code-document-surface:visible .cm-selectionBackground').first().evaluate(element => getComputedStyle(element).backgroundColor)
  assert(doublePaint && doublePaint !== 'rgba(0, 0, 0, 0)', 'double-click selection background is visibly painted')
  await workspace.screenshot({ path: join(shots, 'editor-selection-double-click.png') })
  await page.keyboard.press('Escape')
  await page.keyboard.press('Control+f'); await fileSearch.waitFor()
  await page.keyboard.press('Escape'); await fileSearch.waitFor({ state: 'hidden' })
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.evaluate(path => { const view = window.codeTest.view(path); view.dispatch({ selection: { anchor: 0, head: 17 } }); view.focus() }, application)
  await page.keyboard.press('Shift+F10'); await editorMenu.waitFor()
  await editorMenu.getByRole('menuitem', { name: /^复制/ }).click()
  assert.equal(await page.evaluate(() => navigator.clipboard.readText()), working.slice(0, 17))
  await page.keyboard.press('Shift+F10'); await editorMenu.waitFor()
  await editorMenu.getByRole('menuitem', { name: /^剪切/ }).click()
  await page.waitForFunction(path => !window.codeTest.text(path).startsWith('// Remote project'), application)
  await page.keyboard.press('Shift+F10'); await editorMenu.waitFor()
  await editorMenu.getByRole('menuitem', { name: /^粘贴/ }).click()
  await page.waitForFunction(({ path, expected }) => window.codeTest.text(path) === expected, { path: application, expected: working })
  console.log('unsaved file AI analysis and exact line navigation; isolated editor context menu; custom file search/replace and undo verified')

  const fileMenu = page.getByRole('menu', { name: '文件操作', exact: true })
  const treeEntry = name => workspace.locator('.code-file-tree .code-tree-entry').filter({ has: page.locator('span', { hasText: new RegExp('^' + name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '$') }) })
  const treeNode = name => treeEntry(name).locator('../..')
  const toggleDirectory = async name => treeNode(name).locator(':scope > .el-tree-node__content > .el-tree-node__expand-icon').click()
  const waitDirectoryState = (path, state) => page.waitForFunction(({ path, state }) => [...document.querySelectorAll('.code-file-tree .code-tree-entry')].find(element => element.getAttribute('title') === path)?.closest('.el-tree-node')?.getAttribute('aria-expanded') === state, { path, state })
  const setDirectoryState = async (name, path, state) => { if (await treeNode(name).getAttribute('aria-expanded') !== state) await toggleDirectory(name); await waitDirectoryState(path, state) }
  const rootMenu = async () => { await workspace.locator('.code-root-label').click({ button: 'right' }); await fileMenu.waitFor() }
  const namedPrompt = async (title, value, action) => {
    const prompt = page.getByRole('dialog', { name: title, exact: true })
    await prompt.getByRole('textbox').fill(value)
    await prompt.getByRole('button', { name: action, exact: true }).click()
    await prompt.waitFor({ state: 'hidden' })
  }
  await setDirectoryState('src', join(repository, 'src'), 'true'); await treeEntry('nested').waitFor()
  await setDirectoryState('nested', join(repository, 'src/nested'), 'true'); await treeEntry('deep').waitFor()
  await setDirectoryState('deep', join(repository, 'src/nested/deep'), 'true'); await treeEntry('sample.txt').waitFor()
  assert.match(await treeEntry('src').getAttribute('class'), /is-directory/)
  assert.match(await treeEntry('sample.txt').getAttribute('class'), /is-file/)
  assert.equal(await treeEntry('src').locator('.code-folder-icon .file-type-icon[data-file-kind="folder"]').count(), 1)
  assert.equal(await treeEntry('sample.txt').locator('.file-type-icon').getAttribute('data-file-kind'), 'text')
  await setDirectoryState('src', join(repository, 'src'), 'false')
  await setDirectoryState('src', join(repository, 'src'), 'true'); await treeEntry('nested').waitFor()
  await waitDirectoryState(join(repository, 'src/nested'), 'false')
  await setDirectoryState('nested', join(repository, 'src/nested'), 'true'); await treeEntry('deep').waitFor()
  await workspace.getByRole('button', { name: '全部折叠目录', exact: true }).click()
  await waitDirectoryState(join(repository, 'src'), 'false')
  await treeEntry('nested').waitFor({ state: 'hidden' })
  await setDirectoryState('src', join(repository, 'src'), 'true'); await treeEntry('app.ts').waitFor()
  assert.equal(await treeEntry('app.ts').locator('.file-type-icon').getAttribute('data-file-kind'), 'typescript')
  assert.equal(await treeEntry('app.ts').locator('.file-type-icon').evaluate(element => getComputedStyle(element).width), '16px')
  assert.equal(await treeEntry('src').locator('.code-folder-icon').evaluate(element => getComputedStyle(element).width), '16px')
  await rootMenu(); await fileMenu.getByRole('menuitem', { name: '新建文件夹', exact: true }).click()
  await namedPrompt('新建文件夹', 'workspace-files', '创建')
  await treeEntry('workspace-files').waitFor()
  await treeEntry('workspace-files').click({ button: 'right' })
  await fileMenu.getByRole('menuitem', { name: '新建文件', exact: true }).click()
  await namedPrompt('新建文件', 'draft.ts', '创建')
  const draftPath = join(repository, 'workspace-files/draft.ts')
  await page.waitForFunction(path => window.codeTest.view(path), draftPath)
  await workspace.locator('.code-document-surface:visible .cm-content').click()
  await page.evaluate(path => window.codeTest.view(path).dispatch({ changes: { from: 0, insert: 'const draft = 42;\n' } }), draftPath)
  await page.evaluate(path => window.codeTest.originalView = window.codeTest.view(path), draftPath)
  await treeEntry('draft.ts').click({ button: 'right' })
  await fileMenu.getByRole('menuitem', { name: /重命名/ }).click()
  await workspace.getByRole('textbox', { name: '文件新名称', exact: true }).fill('renamed.py')
  await workspace.getByRole('textbox', { name: '文件新名称', exact: true }).press('Enter')
  const renamedPath = join(repository, 'workspace-files/renamed.py')
  await page.waitForFunction(path => window.codeTest.view(path) === window.codeTest.originalView, renamedPath)
  assert.equal(await page.evaluate(path => window.codeTest.text(path), renamedPath), 'const draft = 42;\n')
  await workspace.locator('.code-document-surface:visible .cm-content').click()
  await page.keyboard.press('Control+z')
  assert.equal(await page.evaluate(path => window.codeTest.text(path), renamedPath), '', 'rename preserves undo history')
  await page.keyboard.press('Control+y'); await page.keyboard.press('Control+s')
  await page.waitForFunction(() => !document.querySelector('.code-workspace-tab.active .code-tab-dirty'))
  assert.equal(await readFile(renamedPath, 'utf8'), 'const draft = 42;\n')
  await assert.rejects(readFile(draftPath))
  await treeEntry('workspace-files').click({ button: 'right' })
  await page.screenshot({ path: join(shots, 'file-context-menu.png') })
  await fileMenu.getByRole('menuitem', { name: '新建文件', exact: true }).click()
  await namedPrompt('新建文件', 'draft.ts', '创建')
  await page.waitForFunction(path => window.codeTest.view(path), draftPath)
  assert.equal(await workspace.locator('.code-document-tab').count(), 3)
  assert.equal(await page.evaluate(path => window.codeTest.text(path), draftPath), '')
  assert.equal(await page.evaluate(path => window.codeTest.text(path), renamedPath), 'const draft = 42;\n', 'reusing the old path creates an independent document')
  await workspace.getByRole('button', { name: '关闭 draft.ts', exact: true }).click()
  const renamedTab = workspace.locator('.code-document-tab').filter({ hasText: 'renamed.py' })
  await renamedTab.click()
  const tabMenu = page.getByRole('menu', { name: '文件标签页操作', exact: true })
  const openTabMenu = async () => { await renamedTab.click({ button: 'right' }); await tabMenu.waitFor(); await tabMenu.getByRole('menuitem').first().focus() }
  await openTabMenu()
  assert.deepEqual(await tabMenu.getByRole('menuitem').allTextContents(), [
    '关闭Ctrl W', '关闭其他未固定标签页', '关闭左侧标签页', '关闭右侧标签页', '关闭全部未固定标签页',
    '固定标签页', '复制路径', '复制相对路径', '重新打开刚关闭的文件Ctrl Shift T', '重新加载当前文件', '在资源管理器中定位',
  ])
  const tabMenuBounds = await tabMenu.boundingBox(), tabMenuViewport = await page.evaluate(() => ({ width: innerWidth, height: innerHeight }))
  assert(tabMenuBounds.x >= 0 && tabMenuBounds.y >= 0 && tabMenuBounds.x + tabMenuBounds.width <= tabMenuViewport.width && tabMenuBounds.y + tabMenuBounds.height <= tabMenuViewport.height, 'tab menu remains inside the viewport')
  assert.equal(await tabMenu.getByRole('menuitem', { name: /^关闭其他/ }).evaluate(element => getComputedStyle(element).display), 'grid')
  await tabMenu.getByRole('menuitem', { name: '关闭 Ctrl W', exact: true }).focus(); await page.keyboard.press('ArrowDown')
  assert.equal(await page.evaluate(() => document.activeElement?.textContent?.trim()), '关闭其他未固定标签页')
  await page.screenshot({ path: join(shots, 'tab-context-menu.png') })
  await tabMenu.getByRole('menuitem', { name: /^固定标签页/ }).click()
  assert.equal(await renamedTab.locator('.code-tab-pin').count(), 1)
  await openTabMenu(); await tabMenu.getByRole('menuitem', { name: /^取消固定/ }).click()
  assert.equal(await renamedTab.locator('.code-tab-pin').count(), 0)
  await openTabMenu(); await tabMenu.getByRole('menuitem', { name: /^关闭其他/ }).click()
  await page.waitForFunction(() => document.querySelectorAll('.code-document-tab').length === 1)
  await renamedTab.click({ button: 'right' }); await tabMenu.getByRole('menuitem', { name: /^重新打开刚关闭/ }).click()
  await page.waitForFunction(() => document.querySelectorAll('.code-document-tab').length >= 2)
  await workspace.locator('.code-document-tab').filter({ hasText: 'renamed.py' }).click()
  const moveCount = () => fileOperations.filter(operation => operation.operation === 'rename').length
  const dragTreeEntry = async (source, destination) => {
    const transfer = await page.evaluateHandle(() => new DataTransfer())
    await source.dispatchEvent('dragstart', { dataTransfer: transfer })
    await destination.dispatchEvent('dragover', { dataTransfer: transfer })
    await destination.dispatchEvent('drop', { dataTransfer: transfer })
    await source.dispatchEvent('dragend', { dataTransfer: transfer })
    await transfer.dispose()
  }
  const priorMoves = moveCount()
  await dragTreeEntry(treeEntry('workspace-files'), treeEntry('docs'))
  await page.getByRole('dialog', { name: '移动文件', exact: true }).getByRole('button', { name: '取消', exact: true }).click()
  await page.locator('.el-overlay.is-message-box:visible').waitFor({ state: 'hidden' })
  assert.equal(moveCount(), priorMoves, 'canceling drag performs no remote move')
  await dragTreeEntry(treeEntry('workspace-files'), treeEntry('docs'))
  await page.getByRole('dialog', { name: '移动文件', exact: true }).getByRole('button', { name: '移动', exact: true }).click()
  const movedPath = join(repository, 'docs/workspace-files/renamed.py')
  await page.waitForFunction(path => window.codeTest.view(path) === window.codeTest.originalView, movedPath)
  assert.equal(await readFile(movedPath, 'utf8'), 'const draft = 42;\n')
  await treeEntry('renamed.py').click({ button: 'right' }); await fileMenu.getByRole('menuitem', { name: '剪切', exact: true }).click()
  await rootMenu(); await fileMenu.getByRole('menuitem', { name: '粘贴（移动）', exact: true }).click()
  await page.getByRole('dialog', { name: '移动文件', exact: true }).getByRole('button', { name: '移动', exact: true }).click()
  const pastedPath = join(repository, 'renamed.py')
  await page.waitForFunction(path => window.codeTest.view(path) === window.codeTest.originalView, pastedPath)
  await treeEntry('renamed.py').click({ button: 'right' }); await fileMenu.getByRole('menuitem', { name: /重命名/ }).click()
  await workspace.getByRole('textbox', { name: '文件新名称', exact: true }).fill('binary.bin')
  await workspace.getByRole('textbox', { name: '文件新名称', exact: true }).press('Enter')
  await page.getByText('目标路径已存在', { exact: true }).waitFor()
  assert.equal(await readFile(pastedPath, 'utf8'), 'const draft = 42;\n', 'existing target is never replaced')
  await workspace.getByRole('textbox', { name: '文件新名称', exact: true }).press('Escape')
  await treeEntry('renamed.py').dragTo(treeEntry('workspace-files'))
  await page.getByRole('dialog', { name: '移动文件', exact: true }).getByRole('button', { name: '移动', exact: true }).click()
  await page.waitForFunction(path => window.codeTest.view(path), movedPath)
  await workspace.locator('.code-document-surface:visible .cm-content').click()
  await page.keyboard.press('Control+End'); await page.keyboard.type('// unsaved\n')
  await treeEntry('workspace-files').click({ button: 'right' }); await fileMenu.getByRole('menuitem', { name: /删除/ }).click()
  const deletePrompt = page.getByRole('dialog', { name: '删除远程文件', exact: true })
  await deletePrompt.getByText(/1 个打开的文件有未保存/).waitFor()
  await deletePrompt.getByRole('button', { name: '取消', exact: true }).click()
  assert((await page.evaluate(path => window.codeTest.text(path), movedPath)).includes('unsaved'))
  await treeEntry('workspace-files').click({ button: 'right' }); await fileMenu.getByRole('menuitem', { name: /删除/ }).click()
  await deletePrompt.getByRole('button', { name: '删除', exact: true }).click()
  await page.waitForFunction(path => !window.codeTest.view(path), movedPath)
  await assert.rejects(lstat(join(repository, 'docs/workspace-files')))
  assert.equal(await workspace.locator('.code-document-tab').count(), 1)
  await workspace.locator('.code-document-tab').filter({ hasText: 'app.ts' }).click()
  console.log('file tree context menu: create, rename with draft/undo, folder drag and cancellation, cut/paste, collision protection and dirty directory deletion verified')

  assert.equal(await workspace.locator('.code-file-actions').count(), 0)
  // Upload and multiselect remain available from the file context menu.
  await workspace.locator('input[aria-label="选择上传文件"]').setInputFiles([
    { name: 'upload-a.txt', mimeType: 'text/plain', buffer: Buffer.from('uploaded A\n') },
    { name: 'upload-b.txt', mimeType: 'text/plain', buffer: Buffer.from('uploaded B\n') },
  ])
  await page.getByRole('dialog', { name: '上传文件', exact: true }).getByRole('button', { name: '上传', exact: true }).click()
  await treeEntry('upload-a.txt').waitFor(); await treeEntry('upload-b.txt').waitFor()
  assert.equal(await readFile(join(repository, 'upload-a.txt'), 'utf8'), 'uploaded A\n')
  await treeEntry('upload-a.txt').click({ button: 'right' }); await fileMenu.getByRole('menuitem', { name: '多选文件', exact: true }).click()
  for (const name of ['upload-a.txt', 'upload-b.txt']) await treeEntry(name).locator('..').locator('.el-checkbox').click()
  await treeEntry('upload-a.txt').click({ button: 'right' })
  await fileMenu.getByRole('menuitem', { name: '复制到…', exact: true }).click()
  const directoryPicker = page.getByRole('dialog', { name: '选择复制目标目录', exact: true })
  await directoryPicker.locator('.code-tree-entry > span').filter({ hasText: /^docs$/ }).click()
  await directoryPicker.getByRole('button', { name: '选择此目录', exact: true }).click()
  await page.waitForFunction(() => document.querySelector('.el-message')?.textContent?.includes('复制完成') || !document.querySelector('.code-file-panel[aria-busy=true]'))
  await workspace.getByTitle(join(repository, 'upload-b.txt'), { exact: true }).waitFor()
  await page.waitForTimeout(300)
  assert.equal(await readFile(join(repository, 'docs/upload-a.txt'), 'utf8'), 'uploaded A\n')
  assert.equal(await readFile(join(repository, 'docs/upload-b.txt'), 'utf8'), 'uploaded B\n')
  await workspace.getByTitle(join(repository, 'upload-a.txt'), { exact: true }).click({ button: 'right' }); await fileMenu.getByRole('menuitem', { name: /删除/ }).click()
  await page.getByRole('dialog', { name: '批量删除远程文件', exact: true }).getByRole('button', { name: '删除', exact: true }).click()
  await workspace.getByTitle(join(repository, 'upload-a.txt'), { exact: true }).waitFor({ state: 'hidden' }); await workspace.getByTitle(join(repository, 'upload-b.txt'), { exact: true }).waitFor({ state: 'hidden' })
  await treeEntry('app.ts').click({ button: 'right' }); await fileMenu.getByRole('menuitem', { name: '结束多选', exact: true }).click()
  await rm(join(repository, 'docs/upload-a.txt')); await rm(join(repository, 'docs/upload-b.txt'))
  console.log('batch upload, multiple selection, directory picker, server copy and bulk deletion verified')

  const yamlFile = join(repository, 'src/config.yaml')
  await workspace.getByRole('button', { name: '快速打开文件', exact: true }).click()
  await workspace.getByRole('combobox', { name: '快速搜索文件' }).fill('config.yaml')
  await workspace.getByRole('option', { name: /config\.yaml/ }).click()
  await page.waitForFunction(path => window.codeTest.view(path), yamlFile)
  await workspace.getByRole('button', { name: '格式化当前文件或选区', exact: true }).click()
  const yamlFormatDialog = page.getByRole('dialog', { name: /格式化预览/ }).first()
  await yamlFormatDialog.waitFor()
  await yamlFormatDialog.getByRole('button', { name: '应用到未保存内容', exact: true }).click()
  assert.match(await page.evaluate(path => window.codeTest.text(path), yamlFile), /items:\n {4}- one\n/)
  await page.keyboard.press('Control+z')
  await page.waitForFunction(path => window.codeTest.text(path) === 'name: project\nitems:\n    - one\n    - two', yamlFile)
  await workspace.locator('.code-document-tab').filter({ has: page.locator('span', { hasText: /^app\.ts$/ }) }).click()
  await workspace.getByRole('button', { name: '文件大纲', exact: true }).last().click()
  await workspace.getByRole('textbox', { name: '筛选文件符号', exact: true }).fill('version')
  await workspace.locator('.code-outline-list button').filter({ hasText: 'version' }).click()
  assert.equal(await page.evaluate(path => { const view = window.codeTest.view(path); return view.state.doc.lineAt(view.state.selection.main.head).number }, application), 2)
  await workspace.locator('.code-document-surface:visible .cm-content').click(); await page.keyboard.press('Control+Shift+p')
  const editorPalette = page.getByRole('dialog', { name: /命令面板/ })
  await editorPalette.waitFor()
  await page.keyboard.press('Escape')
  await editorPalette.waitFor({ state: 'hidden' })
  await workspace.getByRole('button', { name: '关闭 config.yaml', exact: true }).click()
  await workspace.getByRole('button', { name: '关闭 config.yaml', exact: true }).waitFor({ state: 'hidden' })
  console.log('YAML format preview, outline navigation and editor command palette verified')

  // Full project content search sends filters and navigates to the exact line.
  await workspace.getByRole('button', { name: '项目全文搜索', exact: true }).click()
  await workspace.getByRole('button', { name: '搜索范围与筛选', exact: true }).click()
  await workspace.getByRole('textbox', { name: '搜索项目内容', exact: true }).fill('setting260 = 1260')
  await workspace.getByRole('textbox', { name: '搜索目录', exact: true }).fill('src')
  await workspace.getByRole('textbox', { name: '包含文件类型', exact: true }).fill('*.ts')
  await workspace.getByRole('textbox', { name: '搜索项目内容', exact: true }).press('Enter')
  await workspace.locator('.code-content-match-row button').first().click()
  await page.waitForFunction(path => window.codeTest.view(path)?.state.doc.lineAt(window.codeTest.view(path).state.selection.main.head).text.includes('setting260'), application)
  assert.equal(searchRequests.at(-1).root, join(repository, 'src'))
  assert.equal(searchRequests.at(-1).include, '*.ts')

  // Symbol navigation uses a literal query so the Go RE2 backend can run it,
  // then filters the returned spans to exact identifier matches.
  await workspace.locator('.code-document-surface:visible .cm-content').click()
  await page.evaluate(path => { const view = window.codeTest.view(path), position = view.state.doc.toString().indexOf('setting260'); view.dispatch({ selection: { anchor: position + 3 } }); view.focus() }, application)
  await page.keyboard.press('Shift+F12')
  await workspace.getByRole('list', { name: '符号引用', exact: true }).waitFor()
  await page.waitForFunction(() => document.querySelector('.code-reference-list'))
  assert.equal(searchRequests.at(-1).query, 'setting260')
  assert.equal(searchRequests.at(-1).regex, false)
  assert.equal(searchRequests.at(-1).caseSensitive, true)
  await workspace.locator('.code-reference-list mark').first().waitFor()
  assert.equal(await workspace.locator('.code-reference-list mark').evaluateAll(marks => marks.every(mark => mark.textContent === 'setting260')), true)
  await workspace.getByRole('button', { name: '关闭引用面板', exact: true }).click()
  await workspace.getByRole('button', { name: '项目全文搜索', exact: true }).click()

  // Project replacement previews selected matches, writes with an ETag, and
  // can restore the last replacement without touching other editor buffers.
  const replacementFile = join(repository, 'src/replacements.txt')
  await writeFile(replacementFile, 'alpha=alice\nalpha=bob\n')
  await workspace.getByRole('textbox', { name: '搜索项目内容', exact: true }).fill('alpha=(alice|bob)')
  await workspace.getByRole('textbox', { name: '搜索目录', exact: true }).fill('src')
  await workspace.getByRole('textbox', { name: '包含文件类型', exact: true }).fill('*.txt')
  await workspace.getByRole('button', { name: '使用正则表达式', exact: true }).click()
  await workspace.getByRole('textbox', { name: '搜索项目内容', exact: true }).press('Enter')
  await page.waitForFunction(() => document.querySelector('.search-results-toolbar')?.textContent?.includes('2 处'))
  await workspace.getByRole('button', { name: '展开替换', exact: true }).click()
  await workspace.getByRole('textbox', { name: '项目替换为', exact: true }).fill('user:$1')
  await workspace.getByRole('button', { name: '预览替换 2 处', exact: true }).click()
  const replacementPreview = page.getByRole('dialog', { name: '预览项目替换', exact: true })
  await replacementPreview.waitFor()
  await page.evaluate(() => window.codeTest.clearMessages())
  await replacementPreview.getByRole('button', { name: '执行 2 处替换', exact: true }).click()
  await page.locator('.el-message').filter({ hasText: '已替换 1 个文件中的 2 处内容' }).waitFor()
  assert.equal(await readFile(replacementFile, 'utf8'), 'user:alice\nuser:bob\n')
  await workspace.getByRole('button', { name: '撤销替换', exact: true }).click()
  await page.getByRole('dialog', { name: '撤销项目替换', exact: true }).getByRole('button', { name: '撤销替换', exact: true }).click()
  await page.locator('.el-message').filter({ hasText: '已撤销上次项目替换' }).waitFor()
  assert.equal(await readFile(replacementFile, 'utf8'), 'alpha=alice\nalpha=bob\n')
  await rm(replacementFile)
  console.log('project replacement preview, regex captures, remote writes and one-step undo verified')

  // Editor diagnostics feed the unified problem panel, and selecting a row
  // returns to the exact offset in the active buffer.
  const diagnosticFile = join(repository, 'src/invalid.json')
  await writeFile(diagnosticFile, '{"ok": true}\n')
  await workspace.getByRole('button', { name: '文件', exact: true }).click()
  await workspace.getByRole('button', { name: '刷新目录', exact: true }).click()
  await setDirectoryState('src', join(repository, 'src'), 'true')
  await treeEntry('invalid.json').waitFor()
  await treeEntry('invalid.json').click()
  await page.waitForFunction(path => window.codeTest.view(path), diagnosticFile)
  await workspace.locator('.code-document-surface:visible .cm-content').click(); await page.keyboard.press('Control+A'); await page.keyboard.type('{"ok": }')
  await workspace.getByRole('button', { name: '问题', exact: true }).last().click()
  const problemRow = workspace.locator('.code-problem-row[data-problem-source="JSON"]').first()
  await problemRow.waitFor()
  await problemRow.click()
  await page.waitForFunction(path => { const view = window.codeTest.view(path); return view && !view.state.selection.main.empty }, diagnosticFile)
  assert.equal(await page.evaluate(path => window.codeTest.view(path).state.selection.main.empty, diagnosticFile), false, '问题定位会选中诊断范围')
  assert.match(await problemRow.getAttribute('aria-label'), /第 1 行第 \d+ 列/)
  await workspace.getByRole('button', { name: '关闭 invalid.json', exact: true }).click()
  await page.getByRole('dialog', { name: '关闭文件', exact: true }).getByRole('button', { name: '放弃修改', exact: true }).click()
  await rm(diagnosticFile)
  console.log('unified problem diagnostics and exact editor navigation verified')

  // A valid Rust lifetime is not a dangling quote, and generic bracket scans
  // must never turn a legal closing brace into a false syntax error.
  await workspace.getByRole('button', { name: '文件', exact: true }).click()
  await workspace.getByRole('button', { name: '刷新目录', exact: true }).click()
  await setDirectoryState('src', join(repository, 'src'), 'true')
  await treeEntry('experience.rs').waitFor()
  await treeEntry('experience.rs').click()
  await page.waitForFunction(path => window.codeTest.view(path), rustFixture)
  await page.waitForTimeout(800)
  await workspace.getByRole('button', { name: '问题', exact: true }).last().click()
  await workspace.locator('.code-diagnostic-scope').waitFor()
  assert.match(await workspace.locator('.code-diagnostic-scope').textContent(), /语法检查已启用/)
  assert.equal(await workspace.locator('.code-problem-group[data-problem-path]').filter({ hasText: 'experience.rs' }).locator('.code-problem-row').count(), 0, 'valid Rust file has no syntax errors')
  await workspace.locator('.code-document-surface:visible .cm-content').click(); await page.keyboard.press('Control+A'); await page.keyboard.type('fn broken( { let value = [1, 2};')
  await workspace.locator('.code-problem-row[data-problem-source="语法"]').first().waitFor()
  assert((await workspace.locator('.code-problem-row[data-problem-source="语法"]').count()) > 0)
  await workspace.getByRole('button', { name: '关闭 experience.rs', exact: true }).click()
  await page.getByRole('dialog', { name: '关闭文件', exact: true }).getByRole('button', { name: '放弃修改', exact: true }).click()
  await rm(rustFixture)
  console.log('Rust lifetime syntax is parsed without false errors; real structural errors remain visible')

  // Oversized text is fetched through the preview endpoint and cannot be
  // edited, formatted, or saved through the ordinary editor controls.
  const largeFile = join(repository, 'src/large-preview.txt')
  await writeFile(largeFile, Array.from({ length: 30000 }, (_, index) => `line ${index} ${'x'.repeat(64)}`).join('\n') + '\n')
  await workspace.getByRole('button', { name: '文件', exact: true }).click()
  await workspace.getByRole('button', { name: '刷新目录', exact: true }).click()
  await setDirectoryState('src', join(repository, 'src'), 'true')
  await treeEntry('large-preview.txt').waitFor()
  await treeEntry('large-preview.txt').click()
  await page.waitForFunction(path => window.codeTest.view(path), largeFile)
  assert(previewReads.includes(largeFile))
  assert.equal(await workspace.locator('.code-document-surface:visible .cm-content').getAttribute('contenteditable'), 'false')
  await workspace.getByText('这是超大文件的只读预览，最多显示前 2 MiB。可在终端或 SFTP 中处理完整文件。', { exact: true }).waitFor()
  assert.equal(await workspace.locator('.code-breadcrumb').getByRole('button', { name: '保存文件', exact: true }).isDisabled(), true)
  assert.equal(await workspace.locator('.code-breadcrumb').getByRole('button', { name: '格式化当前文件或选区', exact: true }).isDisabled(), true)
  await workspace.getByRole('button', { name: '关闭 large-preview.txt', exact: true }).click()
  await rm(largeFile)
  console.log('oversized files use the preview endpoint and open in enforced read-only mode')

  // The dock moves the existing terminal DOM instead of creating another socket.
  const socketsBeforeDock = await page.evaluate(() => window.testSockets.length)
  await workspace.getByRole('button', { name: '切换悬浮终端', exact: true }).click()
  await workspace.locator('.code-terminal-mount .xterm-screen').waitFor()
  assert.equal(await page.evaluate(() => window.testSockets.length), socketsBeforeDock)
  const floating = workspace.locator('.code-floating-terminal')
  const editorBounds = await workspace.locator('.code-editor-area').boundingBox()
  const beforeFloat = await floating.boundingBox()
  assert(beforeFloat.x >= editorBounds.x && beforeFloat.y >= editorBounds.y)
  assert.equal(await floating.evaluate(el => getComputedStyle(el).position), 'absolute')
  const borderColors = await floating.evaluate(el => ({ frame: getComputedStyle(el).borderTopColor, editor: getComputedStyle(el.closest('.code-workspace')).getPropertyValue('--line').trim() }))
  assert(borderColors.frame && borderColors.frame !== 'rgba(0, 0, 0, 0)')
  const header = floating.getByLabel('移动悬浮终端', { exact: true })
  const grip = await header.boundingBox()
  await page.mouse.move(grip.x + 95, grip.y + 14); await page.mouse.down(); await page.mouse.move(grip.x + 35, grip.y - 45, { steps: 6 }); await page.mouse.up()
  const movedFloat = await floating.boundingBox()
  assert(movedFloat.x < beforeFloat.x - 30 && movedFloat.y < beforeFloat.y - 30, 'floating terminal can move without changing the editor layout')
  const resizeGrip = floating.getByRole('separator', { name: '调整悬浮终端大小', exact: true })
  const resizeBox = await resizeGrip.boundingBox()
  await page.waitForTimeout(300)
  const resizesBeforeFloat = await page.evaluate(() => window.testSockets.at(-1).messages.filter(m => m.type === 'resize').length)
  await page.mouse.move(resizeBox.x + 6, resizeBox.y + 6); await page.mouse.down()
  await page.mouse.move(resizeBox.x - 14, resizeBox.y - 14, { steps: 3 })
  await page.waitForTimeout(220)
  assert.equal(await page.evaluate(() => window.testSockets.at(-1).messages.filter(m => m.type === 'resize').length), resizesBeforeFloat, 'editor docking propagates resize suspension through the real pane tree')
  await page.mouse.move(resizeBox.x - 34, resizeBox.y - 24, { steps: 3 }); await page.mouse.up()
  await page.waitForFunction(before => window.testSockets.at(-1).messages.filter(m => m.type === 'resize').length === before + 1, resizesBeforeFloat)
  const resizedFloat = await floating.boundingBox()
  assert(resizedFloat.width > movedFloat.width + 20 && resizedFloat.height > movedFloat.height + 15, 'terminal can resize in both directions')
  await floating.screenshot({ path: join(shots, 'floating-terminal.png') })
  const documentsBeforeTerminalKeys = await workspace.locator('.code-document-tab').count()
  await workspace.locator('.code-terminal-mount .xterm-screen').click()
  await page.keyboard.press('Control+w')
  assert.equal(await workspace.locator('.code-document-tab').count(), documentsBeforeTerminalKeys, 'shell shortcuts must not close editor documents')
  await page.waitForFunction(() => window.testSockets.at(-1).messages.some(message => message.type === 'input' && atob(message.data) === '\u0017'))
  await workspace.getByRole('button', { name: '收起终端', exact: true }).click()
  await workspace.getByRole('button', { name: '切换悬浮终端', exact: true }).click()
  assert.equal(await page.evaluate(() => window.testSockets.length), socketsBeforeDock)
  await workspace.getByRole('button', { name: '收起终端', exact: true }).click()
  console.log('filtered project content search and exact line navigation; original terminal connection docking verified')

  const diffDialog = page.getByRole('dialog', { name: /^文件变更对比 ·/ })
  const closeDiff = async () => { await diffDialog.getByRole('button', { name: 'Close this dialog', exact: true }).click(); await diffDialog.waitFor({ state: 'hidden' }) }
  await workspace.getByRole('button', { name: '源代码管理', exact: true }).click()
  assert.equal(await workspace.locator('.code-change-action').count(), 0, 'file rows reserve no space for hover actions')
  const firstChange = workspace.locator('.code-change-file').first()
  await firstChange.focus(); await page.keyboard.press('Shift+F10')
  const gitFileMenu = page.getByRole('menu', { name: /Git 文件操作 ·/ })
  await gitFileMenu.waitFor()
  assert.equal(await gitFileMenu.getByRole('menuitem', { name: '查看差异', exact: true }).count(), 1)
  assert.equal(await gitFileMenu.getByRole('menuitem', { name: '打开文件', exact: true }).count(), 1)
  assert.equal(await gitFileMenu.getByRole('menuitem', { name: '复制相对路径', exact: true }).count(), 1)
  assert.equal(await gitFileMenu.getByRole('menuitem', { name: /暂存更改|取消暂存/ }).count(), 1)
  assert.equal(await gitFileMenu.getByRole('menuitem', { name: /放弃更改/ }).count(), 1)
  assert.equal(await gitFileMenu.getByRole('menuitem', { name: /添加到 \.gitignore/ }).count(), 1)
  await page.keyboard.press('Escape'); await gitFileMenu.waitFor({ state: 'hidden' })
  assert.equal(await firstChange.evaluate(el => document.activeElement === el), true, 'Escape restores focus to the changed file')
  // Exercise the destructive Git row actions against real files instead of
  // only checking that their menu items render.
  const stagedDiscardName = 'git-menu-staged.txt'
  const stagedDiscardPath = join(repository, stagedDiscardName)
  await writeFile(stagedDiscardPath, 'committed base\n')
  // Commit only the temporary fixture. A normal `git commit` would also
  // consume src/app.ts, which later assertions rely on remaining staged.
  git('add', '--', stagedDiscardName); git('commit', '--only', '-m', 'Git menu discard fixture', '--', stagedDiscardName)
  await writeFile(stagedDiscardPath, 'working content\n')
  git('add', '--', stagedDiscardName)
  await workspace.getByRole('button', { name: '刷新 Git', exact: true }).click()
  await workspace.getByRole('button', { name: `查看已暂存 ${stagedDiscardName}`, exact: true }).waitFor()
  const stagedDiscardRow = workspace.locator('.code-change-row').filter({ has: page.locator('.code-change-file', { hasText: stagedDiscardName }) })
  await stagedDiscardRow.getByRole('button', { name: `查看已暂存 ${stagedDiscardName}`, exact: true }).click({ button: 'right' })
  await gitFileMenu.getByRole('menuitem', { name: /放弃更改/ }).click()
  await page.getByRole('dialog', { name: '放弃 Git 更改', exact: true }).getByRole('button', { name: '放弃更改', exact: true }).click()
  await workspace.getByRole('button', { name: `查看未暂存 ${stagedDiscardName}`, exact: true }).waitFor()
  assert.equal(await readFile(stagedDiscardPath, 'utf8'), 'working content\n', 'discarding a staged-only row must preserve the working file')
  const unstagedDiscardRow = workspace.locator('.code-change-row').filter({ has: page.locator('.code-change-file', { hasText: stagedDiscardName }) })
  await unstagedDiscardRow.getByRole('button', { name: `查看未暂存 ${stagedDiscardName}`, exact: true }).click({ button: 'right' })
  await gitFileMenu.getByRole('menuitem', { name: '放弃更改', exact: true }).click()
  await page.getByRole('dialog', { name: '放弃 Git 更改', exact: true }).getByRole('button', { name: '放弃更改', exact: true }).click()
  await page.waitForFunction(path => !document.querySelector('.code-git-panel')?.textContent.includes(path), stagedDiscardName)
  assert.equal(await readFile(stagedDiscardPath, 'utf8'), 'committed base\n', 'discarding an unstaged row restores HEAD')
  await rm(stagedDiscardPath)
  const untrackedDiscardName = 'git-menu-delete.tmp'
  const untrackedDiscardPath = join(repository, untrackedDiscardName)
  await writeFile(untrackedDiscardPath, 'delete this untracked file\n')
  await workspace.getByRole('button', { name: '刷新 Git', exact: true }).click()
  await workspace.getByRole('button', { name: `查看未暂存 ${untrackedDiscardName}`, exact: true }).waitFor()
  await workspace.locator('.code-change-row').filter({ has: page.locator('.code-change-file', { hasText: untrackedDiscardName }) }).getByRole('button', { name: `查看未暂存 ${untrackedDiscardName}`, exact: true }).click({ button: 'right' })
  await gitFileMenu.getByRole('menuitem', { name: /放弃更改（删除文件）/ }).click()
  await page.getByRole('dialog', { name: '放弃 Git 更改', exact: true }).getByRole('button', { name: '放弃更改', exact: true }).click()
  await page.waitForFunction(path => !document.querySelector('.code-git-panel')?.textContent.includes(path), untrackedDiscardName)
  await assert.rejects(lstat(untrackedDiscardPath))
  assert(fileOperations.some(operation => operation.operation === 'delete' && operation.path === untrackedDiscardPath), 'untracked discard deletes through the authorized SFTP channel')
  const ignoredName = 'git-menu-ignored.tmp'
  await writeFile(join(repository, ignoredName), 'ignored fixture\n')
  await workspace.getByRole('button', { name: '刷新 Git', exact: true }).click()
  await workspace.getByRole('button', { name: `查看未暂存 ${ignoredName}`, exact: true }).waitFor()
  const ignoreRow = workspace.locator('.code-change-row').filter({ has: page.locator('.code-change-file', { hasText: ignoredName }) })
  await ignoreRow.getByRole('button', { name: `查看未暂存 ${ignoredName}`, exact: true }).click({ button: 'right' })
  await gitFileMenu.getByRole('menuitem', { name: /添加到 \.gitignore/ }).click()
  await page.getByRole('dialog', { name: '添加到 .gitignore', exact: true }).getByRole('button', { name: '添加', exact: true }).click()
  await page.waitForFunction(name => !document.querySelector('.code-git-panel')?.textContent.includes(name), ignoredName)
  assert.equal(await readFile(join(repository, '.gitignore'), 'utf8'), `${ignoredName}\n`)
  await rm(join(repository, ignoredName)); await rm(join(repository, '.gitignore'))
  // Returning to the initial fixture keeps the later diff and commit checks
  // independent of the row-action fixtures above.
  await writeFile(application, indexed)
  git('add', '--', 'src/app.ts')
  await workspace.getByRole('button', { name: '刷新 Git', exact: true }).click()
  await workspace.getByRole('button', { name: '查看已暂存 src/app.ts', exact: true }).waitFor()
  await writeFile(application, working)
  await workspace.getByRole('button', { name: '刷新 Git', exact: true }).click()
  await workspace.getByRole('button', { name: '查看未暂存 src/app.ts', exact: true }).waitFor()
  await workspace.getByRole('button', { name: '刷新 Git', exact: true }).waitFor()
  await workspace.getByRole('button', { name: '打开 Git 管理', exact: true }).waitFor()
  if (!await workspace.locator('.code-git-change-tree').count()) await workspace.getByRole('button', { name: '切换为按目录排列', exact: true }).first().click()
  assert(await workspace.locator('.code-git-change-tree').count() >= 1)
  assert.equal(await workspace.locator('.code-document-tab').count(), 1)
  await workspace.locator('.code-side-panel').screenshot({ path: join(shots, 'source-control-sidebar.png') })
  const sidebarAI = workspace.getByRole('button', { name: 'AI 生成提交说明', exact: true })
  await page.evaluate(() => window.codeTest.clearMessages())
  await sidebarAI.click()
  await page.locator('.el-message').filter({ hasText: '请先在设置中配置 AI 模型' }).waitFor()
  assert.equal(assists.length, 0, 'missing AI configuration explains the requirement without sending a generation request')
  aiConfigured = true
  await sidebarAI.click()
  await page.waitForFunction(() => document.querySelector('.code-git-panel textarea')?.value === 'chore: update project files')
  assert.equal(await workspace.locator('.code-git-panel').evaluate(element => getComputedStyle(element).overflowY), 'hidden')
  assert.equal(await workspace.locator('.code-change-list').count(), 2)
  assert.equal(await workspace.locator('.code-change-groups').evaluate(element => getComputedStyle(element).overflowY), 'auto', 'the shared change list owns scrolling so both groups remain in one continuous panel')
  const sidebarGitLayout = await workspace.locator('.code-scm-repository-body').evaluate(body => ({
    commitTop: body.querySelector('.code-scm-fixed')?.getBoundingClientRect().top,
    changesTop: body.querySelector('.code-change-groups')?.getBoundingClientRect().top,
    commitButtonFont: parseFloat(getComputedStyle(body.querySelector('.code-commit-button')).fontSize),
    fileFont: parseFloat(getComputedStyle(body.querySelector('.code-change-file > span')).fontSize),
  }))
  assert(sidebarGitLayout.commitTop < sidebarGitLayout.changesTop, 'sidebar commit editor stays above the change list')
  assert(sidebarGitLayout.commitButtonFont >= 14 && sidebarGitLayout.fileFont >= 13, 'sidebar Git actions and file names use readable sizes')
  assert.deepEqual(assists.at(-1), { repository })
  assert.equal(commands.some(command => command.includes('temporary_index')), false, 'AI no longer builds or downloads a temporary-index diff')
  await workspace.locator('.git-ai-status').filter({ hasText: '6.0 KiB' }).waitFor()
  await workspace.locator('.code-git-panel textarea').fill('manual draft survives cancellation')
  const generationStarted = new Promise(resolve => { commitStarted = resolve })
  delayedCommit = true
  await sidebarAI.click()
  await generationStarted
  await workspace.locator('.git-ai-status').getByRole('button', { name: '取消', exact: true }).click()
  await page.waitForFunction(() => !document.querySelector('[aria-label="AI 生成提交说明"]')?.disabled)
  releaseCommit()
  assert.equal(await workspace.locator('.code-git-panel textarea').inputValue(), 'manual draft survives cancellation')
  await workspace.locator('.code-git-panel textarea').fill('chore: update project files')

  assert.equal(git('show', ':src/app.ts'), indexed, 'AI analysis never mutates the real Git index')
  assert.equal(await workspace.getByRole('region', { name: '已暂存更改' }).count(), 1)
  assert(await workspace.getByRole('button', { name: /暂存/ }).count() > 0)
  await workspace.getByRole('region', { name: '已暂存更改' }).getByRole('button', { name: '查看已暂存 src/app.ts', exact: true }).click()
  await diffDialog.locator('.cm-mergeView').waitFor()
  const diffText = async side => {
    await diffDialog.locator(`.cm-merge-${side}`).waitFor()
    return page.evaluate(side => { const element = document.querySelector('.code-diff-dialog .cm-merge-' + side); return window.codeTest.fromDOM(element).state.doc.toString() }, side)
  }
  assert((await diffText('a')).includes('"base"'))
  assert((await diffText('b')).includes('"staged"'))
  assert.equal((await diffText('b')).includes('setting8 = 108'), false, 'staged comparison shows the index rather than worktree edits')
  assert((await diffText('b')).includes('setting260 = 260'))
  assert.equal(await workspace.locator('.code-document-tab').count(), 1, 'comparison opens in a dialog without adding document tabs')
  let visibleDiff = diffDialog.locator('.code-diff-view')
  await page.waitForFunction(() => document.querySelectorAll('.code-diff-dialog .code-diff-overview button').length === 1)
  assert.equal(await visibleDiff.locator('.code-diff-overview button').count(), 1, 'staged comparison contains only the staged version edit')
  await visibleDiff.getByRole('combobox', { name: '跳转到修改' }).selectOption('0')
  await closeDiff()

  await workspace.getByRole('region', { name: '未暂存更改' }).getByRole('button', { name: '查看未暂存 src/app.ts', exact: true }).click()
  await diffDialog.locator('.cm-mergeView').waitFor()
  visibleDiff = diffDialog.locator('.code-diff-view')
  assert(await visibleDiff.locator('.cm-collapsedLines').count() > 0)
  await visibleDiff.getByRole('button', { name: '折叠未修改代码', exact: true }).click()
  const scrollable = visibleDiff.locator('.cm-mergeView')
  assert(await scrollable.evaluate(el => el.scrollHeight > el.clientHeight * 3), 'long comparisons have a real scroll area')
  const beforeWheel = await scrollable.evaluate(el => el.scrollTop)
  for (let attempt = 0; attempt < 3 && await scrollable.evaluate((el, previous) => el.scrollTop <= previous + 100, beforeWheel); attempt++) {
    await scrollable.hover({ position: { x: 100, y: 100 } }); await page.mouse.wheel(0, 850)
  }
  await page.waitForFunction(previous => { const element = document.querySelector('.code-diff-dialog .cm-mergeView'); return element && element.scrollTop > previous + 100 }, beforeWheel)
  await page.waitForFunction(() => document.querySelectorAll('.code-diff-dialog .code-diff-overview button').length === 3)
  assert.equal(await visibleDiff.locator('.code-diff-overview button').count(), 3)
  await visibleDiff.getByRole('combobox', { name: '跳转到修改' }).selectOption('2')
  await page.waitForFunction(() => { const element = document.querySelector('.code-diff-dialog .cm-mergeView'); return element && element.scrollTop > 3500 })
  assert((await diffText('b')).includes('setting260 = 1260'))
  await visibleDiff.getByRole('button', { name: '上一处修改', exact: true }).click()
  await page.waitForFunction(() => [...document.querySelectorAll('.code-diff-dialog select')].some(select => select.getAttribute('aria-label') === '跳转到修改' && select.value === '1'))
  assert.equal(await visibleDiff.getByRole('combobox', { name: '跳转到修改' }).inputValue(), '1')
  await page.keyboard.press('F7')
  await page.waitForFunction(() => [...document.querySelectorAll('.code-diff-dialog select')].some(select => select.getAttribute('aria-label') === '跳转到修改' && select.value === '2'))
  assert.equal(await visibleDiff.getByRole('combobox', { name: '跳转到修改' }).inputValue(), '2')
  await visibleDiff.locator('.code-diff-overview button').first().click()
  assert.equal(await visibleDiff.getByRole('combobox', { name: '跳转到修改' }).inputValue(), '0')
  console.log('sidebar pointer/keyboard resizing; long diff wheel scrolling; overview, selector and F7 navigation verified')
  await page.screenshot({ path: join(shots, 'git-dark.png') })
  await diffDialog.getByRole('button', { name: '切换为行内对比', exact: true }).click()
  await diffDialog.locator('.cm-content[aria-label="行内变更对比"]').waitFor()
  assert.equal(await diffDialog.locator('.cm-mergeView').count(), 0)
  const unifiedScroll = visibleDiff.locator('.cm-scroller')
  await page.waitForFunction(() => { const el = document.querySelector('.code-diff-dialog .cm-scroller'); return el && el.scrollHeight > el.clientHeight * 3 })
  await visibleDiff.getByRole('combobox', { name: '跳转到修改' }).selectOption('2')
  await page.waitForFunction(() => document.querySelector('.code-diff-dialog .cm-scroller').scrollTop > 3500)
  await page.screenshot({ path: join(shots, 'git-inline.png') })
  await diffDialog.getByRole('button', { name: '切换为并排对比', exact: true }).click()
  await closeDiff()
  await workspace.getByRole('region', { name: '已暂存更改' }).getByRole('button', { name: '查看已暂存 deleted.txt', exact: true }).click()
  await page.waitForFunction(() => document.querySelector('.code-diff-dialog .cm-merge-a .cm-content')?.textContent.includes('old file'))
  assert.equal(await page.locator('.code-diff-dialog .cm-merge-b .cm-content').textContent(), '', 'deleted staged files have an empty right-hand version')
  await closeDiff()
  console.log('single-list HEAD/working-tree comparison and staged deletion verified')

  // Resize the comparison once and preserve the size on reopening.
  await workspace.getByRole('region', { name: '未暂存更改' }).getByRole('button', { name: '查看未暂存 src/hunks.txt', exact: true }).click()
  await diffDialog.locator('.cm-mergeView').waitFor()
  const originalDialogSize = await diffDialog.locator('.el-dialog').boundingBox()
  const dialogHandle = await diffDialog.getByRole('button', { name: '调整弹窗大小', exact: true }).boundingBox()
  await page.mouse.move(dialogHandle.x + dialogHandle.width / 2, dialogHandle.y + dialogHandle.height / 2)
  await page.mouse.down(); await page.mouse.move(dialogHandle.x + dialogHandle.width / 2 - 120, dialogHandle.y + dialogHandle.height / 2 - 80, { steps: 8 }); await page.mouse.up()
  const resizedDialog = await diffDialog.locator('.el-dialog').boundingBox()
  assert(resizedDialog.width < originalDialogSize.width - 80, 'comparison is resizable')
  await closeDiff()
  // Discard one selected block while preserving the other working-tree block.
  await workspace.getByRole('region', { name: '未暂存更改' }).getByRole('button', { name: '查看未暂存 src/hunks.txt', exact: true }).click()
  await diffDialog.locator('.code-diff-overview button').nth(1).waitFor()
  await page.waitForFunction(width => Math.abs(document.querySelector('.code-diff-dialog').getBoundingClientRect().width - width) < 3, resizedDialog.width)
  await diffDialog.getByRole('button', { name: '丢弃此块', exact: true }).click()
  await page.getByRole('dialog', { name: '丢弃修改块', exact: true }).getByRole('button', { name: '取消', exact: true }).click()
  assert.equal(await readFile(hunkFile, 'utf8'), hunkWork)
  await diffDialog.getByRole('button', { name: '丢弃此块', exact: true }).click()
  await page.getByRole('dialog', { name: '丢弃修改块', exact: true }).getByRole('button', { name: '丢弃此块', exact: true }).click()
  await page.waitForFunction(() => !document.querySelector('.code-git-panel[aria-busy=true]'))
  assert.equal(await readFile(hunkFile, 'utf8'), hunkBase.replace('line 32\n', 'changed last\n'))
  await closeDiff()
  git('restore', '--source=HEAD', '--staged', '--worktree', '--', 'src/hunks.txt')
  assert.equal(indexEdits.length, 0)
  console.log('single-list comparison and confirmed hunk discard preserve unrelated changes')

  const fileTab = () => workspace.locator('.code-document-tab').filter({ has: page.locator('span', { hasText: /^app.ts$/ }) })
  await fileTab().click()
  let content = workspace.locator('.code-document-surface:visible .cm-content[contenteditable=true]')
  await content.click(); await page.keyboard.press('Control+End'); await page.keyboard.type('// unsaved draft\n')
  await workspace.getByRole('button', { name: '快速打开文件', exact: true }).click()
  await workspace.getByRole('combobox', { name: '快速搜索文件' }).fill('docs/readme')
  await workspace.getByRole('option', { name: /readme.md/ }).waitFor()
  assert.equal(await workspace.getByRole('option', { name: /readme.md/ }).locator('.file-type-icon').getAttribute('data-file-kind'), 'document')
  await page.screenshot({ path: join(shots, 'quick-open-files.png') })
  await page.keyboard.press('ArrowDown'); await page.keyboard.press('Enter')
  await page.waitForFunction(path => window.codeTest.view(path), readme)
  const markdownSurface = workspace.locator('.code-document-surface:visible')
  const markdownPreviewButton = workspace.getByRole('button', { name: '打开 Markdown 预览', exact: true })
  await markdownPreviewButton.waitFor()
  await markdownPreviewButton.click()
  assert.equal(await workspace.getByRole('button', { name: '关闭 Markdown 预览', exact: true }).getAttribute('aria-pressed'), 'true')
  assert.equal(await markdownSurface.evaluate(element => getComputedStyle(element).display), 'flex')
  const markdownPreview = workspace.getByRole('region', { name: 'Markdown 预览', exact: true })
  await markdownPreview.getByRole('heading', { name: 'Project', exact: true }).waitFor()
  const markdownEditorContent = markdownSurface.locator('.cm-content[contenteditable=true]')
  await markdownEditorContent.click(); await page.keyboard.press('Control+End'); await page.keyboard.type('\n## Unsaved section\n')
  await markdownPreview.getByRole('heading', { name: 'Unsaved section', exact: true }).waitFor()
  const markdownEditorPane = markdownSurface.locator('.code-document-editor-pane')
  const markdownSeparator = markdownSurface.getByRole('separator', { name: '调整 Markdown 预览宽度' })
  const editorBox = await markdownEditorPane.boundingBox(), previewBox = await markdownPreview.boundingBox()
  assert(previewBox.x > editorBox.x && Math.abs(previewBox.y - editorBox.y) < 2, 'Markdown editor and preview must be side by side')
  await page.evaluate(path => { window.markdownViewBeforeResize = window.codeTest.view(path) }, readme)
  const separatorBox = await markdownSeparator.boundingBox()
  await page.mouse.move(separatorBox.x + separatorBox.width / 2, separatorBox.y + separatorBox.height / 2)
  await page.mouse.down()
  await page.mouse.move(separatorBox.x + 120, separatorBox.y + separatorBox.height / 2, { steps: 10 })
  await page.mouse.up()
  assert((await markdownEditorPane.boundingBox()).width > editorBox.width + 100, 'dragging right must widen the editor')
  assert((await markdownPreview.boundingBox()).width < previewBox.width - 100, 'dragging right must narrow the preview')
  assert.equal(await page.evaluate(path => window.codeTest.view(path) === window.markdownViewBeforeResize, readme), true, 'resizing must preserve the editor instance and undo history')
  await markdownPreview.getByRole('heading', { name: 'Unsaved section', exact: true }).waitFor()
  await markdownSeparator.dblclick()
  assert(Math.abs((await markdownEditorPane.boundingBox()).width - (await markdownPreview.boundingBox()).width) < 2, 'double-click restores equal columns')
  await markdownSeparator.focus()
  await page.keyboard.press('ArrowLeft')
  assert.equal(await markdownSeparator.getAttribute('aria-valuenow'), '48')
  await page.keyboard.press('End')
  assert.equal(await markdownSeparator.getAttribute('aria-valuenow'), '90')
  await markdownSeparator.dblclick()
  await page.setViewportSize({ width: 720, height: 960 })
  const narrowEditor = await markdownEditorPane.boundingBox(), narrowPreview = await markdownPreview.boundingBox()
  assert(narrowPreview.x > narrowEditor.x && Math.abs(narrowPreview.y - narrowEditor.y) < 2, 'narrow windows must retain left/right Markdown columns')
  await page.setViewportSize({ width: 1500, height: 960 })
  const addedMarker = markdownSurface.locator('.cm-user-change.added').first()
  await addedMarker.waitFor()
  assert((await markdownSurface.locator('.cm-user-change').count()) >= 1)
  assert.equal(await addedMarker.getAttribute('title'), '新增行')
  await page.screenshot({ path: join(shots, 'markdown-split-preview.png') })
  await markdownEditorContent.click(); await page.keyboard.press('Control+z'); await page.keyboard.press('Control+z')
  await markdownSurface.locator('.cm-user-change').waitFor({ state: 'detached' })
  await workspace.getByRole('button', { name: '关闭 Markdown 预览', exact: true }).click()
  assert.equal(await workspace.getByRole('button', { name: '打开 Markdown 预览', exact: true }).getAttribute('aria-pressed'), 'false')
  assert.equal(await workspace.getByRole('region', { name: 'Markdown 预览', exact: true }).count(), 0)
  await fileTab().click()
  assert((await page.evaluate(path => window.codeTest.text(path), application)).includes('unsaved draft'))
  for (let attempt = 0; attempt < 4 && await page.evaluate(path => window.codeTest.text(path), application) !== working; attempt++) await page.keyboard.press('Control+z')
  assert.equal(await page.evaluate(path => window.codeTest.text(path), application), working, 'undo history survives switching files')
  await content.click(); await page.keyboard.press('Control+End'); await page.keyboard.type('// saved from workbench\n')
  const visibleAddedMarker = workspace.locator('.code-document-surface:visible .cm-user-change.added:visible')
  await visibleAddedMarker.waitFor()
  const saveRequested = new Promise(resolve => { writeStarted = resolve })
  delayedWrite = true
  await page.keyboard.press('Control+s')
  await saveRequested
  await page.evaluate(path => { const view = window.codeTest.view(path); view.dispatch({ changes: { from: view.state.doc.length, insert: '// edited while save response was pending\n' } }) }, application)
  const saved = await page.evaluate(path => window.codeTest.text(path), application)
  releaseWrite()
  await page.waitForFunction(() => document.querySelector('.code-workspace-tab .code-tab-dirty') === null)
  await visibleAddedMarker.waitFor({ state: 'detached' })
  assert.equal(await readFile(application, 'utf8'), saved)
  assert(writes.length >= 2, 'a save requested during an in-flight save is written after it finishes')
  assert.match(writes.at(-1).headers['content-type'], /^text\/plain/)
  assert.equal(writes.at(-1).headers['if-match'], `"${digest(writes.at(-2).content)}"`)
  console.log('multi-file state, undo history, Ctrl+P, guarded Ctrl+S and queued edits during save verified')

  await workspace.getByRole('textbox', { name: '提交说明' }).fill('Save from code workspace')
  if (!await workspace.getByRole('button', { name: '刷新 Git', exact: true }).isVisible()) await workspace.getByRole('button', { name: '源代码管理', exact: true }).click()
  await workspace.getByRole('button', { name: '刷新 Git', exact: true }).waitFor()
  if (await workspace.getByRole('button', { name: '展开仓库', exact: true }).count())
    await workspace.getByRole('button', { name: '展开仓库', exact: true }).click()
  await workspace.getByRole('button', { name: '更多提交操作', exact: true }).click()
  await page.locator('.code-commit-menu').getByRole('menuitem').first().waitFor()
  const commitMenuItems = await page.locator('.code-commit-menu').getByRole('menuitem').allTextContents()
  const primaryCommitLabel = (await workspace.locator('.code-commit-button').innerText()).trim()
  assert(commitMenuItems.some(item => item.replace(/^✓ /, '') === primaryCommitLabel.replace(/^✓ /, '')))
  assert(commitMenuItems.some(item => item.endsWith('提交并推送')))
  assert(commitMenuItems.some(item => item.endsWith('提交并同步')))
  await page.screenshot({ path: join(shots, 'source-control-commit-menu.png') })
  await workspace.getByRole('button', { name: '更多提交操作', exact: true }).click()
  await page.locator('.code-commit-menu').waitFor({ state: 'hidden' })
  const allChangesButton = workspace.locator('.code-commit-scope').getByRole('button', { name: /^全部 \d+$/ })
  const totalChanges = Number((await allChangesButton.innerText()).match(/\d+/)?.[0])
  assert(totalChanges > 1)
  await allChangesButton.click()
  const mergedCommitButton = workspace.locator('.code-commit-button')
  assert.match(await mergedCommitButton.getAttribute('title'), new RegExp('^暂存全部 ' + totalChanges + ' 个更改并提交'))
  await mergedCommitButton.click()
  await page.waitForFunction(() => document.querySelector('.code-scm-repository > span')?.textContent?.trim() === '0')
  assert.equal(git('log', '-1', '--format=%s').trim(), 'Save from code workspace')
  assert.equal(git('show', 'HEAD:src/app.ts'), saved)
  const assistsBeforeEmptyIndex = assists.length
  await page.evaluate(() => window.codeTest.clearMessages())
  await sidebarAI.click()
  await page.locator('.el-message').filter({ hasText: '没有可分析的代码变更' }).waitFor()
  assert.equal(assists.length, assistsBeforeEmptyIndex, 'clean worktree never generates a misleading commit message')

  const originalBranch = git('branch', '--show-current').trim()
  git('branch', 'sidebar-switch')
  git('remote', 'add', 'origin', join(temporary, 'branch-picker-remote.git'))
  git('update-ref', 'refs/remotes/origin/remote-fixture', 'HEAD')
  await workspace.getByRole('button', { name: '切换 Git 分支', exact: true }).click()
  const branchPicker = page.getByRole('dialog', { name: '切换分支', exact: true })
  const localBranchGroup = branchPicker.locator('.code-branch-groups')
  const remoteBranchGroup = branchPicker.getByRole('group', { name: '远程分支', exact: true })
  await localBranchGroup.getByRole('button', { name: 'sidebar-switch', exact: true }).waitFor()
  await remoteBranchGroup.getByRole('button', { name: 'origin/remote-fixture', exact: true }).waitFor()
  await page.screenshot({ path: join(shots, 'source-control-branch-picker.png') })
  await localBranchGroup.getByRole('button', { name: 'sidebar-switch', exact: true }).click({ button: 'right' })
  const branchActionMenu = page.getByRole('menu', { name: /sidebar-switch/ })
  assert((await branchActionMenu.getByRole('menuitem').allTextContents()).length >= 3)
  await branchActionMenu.getByRole('menuitem', { name: /^切换/ }).click()
  await page.waitForFunction(() => document.querySelector('[aria-label="切换 Git 分支"]')?.textContent.includes('sidebar-switch'))
  assert.equal(git('branch', '--show-current').trim(), 'sidebar-switch')
  await workspace.getByRole('button', { name: '切换 Git 分支', exact: true }).click()
  await page.getByRole('dialog', { name: '切换分支', exact: true }).getByRole('button', { name: originalBranch, exact: true }).click()
  await page.waitForFunction(branch => document.querySelector('[aria-label="切换 Git 分支"]')?.textContent.includes(branch), originalBranch)
  assert.equal(git('branch', '--show-current').trim(), originalBranch)
  await workspace.getByRole('button', { name: '切换 Git 分支', exact: true }).click()
  const existingBranchPicker = page.getByRole('dialog', { name: '切换分支', exact: true })
  await existingBranchPicker.locator('.code-branch-groups').getByRole('button', { name: 'sidebar-switch', exact: true }).click({ button: 'right' })
  const existingBranchMenu = page.getByRole('menu', { name: /sidebar-switch/ })
  const headTree = git('rev-parse', 'HEAD^{tree}').trim()
  const headCommit = git('rev-parse', 'HEAD').trim()
  const featureCommit = git('commit-tree', headTree, '-p', headCommit, '-m', 'feat: 房间在线用户支持财富贵族等级图标').trim()
  const fixCommit = git('commit-tree', headTree, '-p', featureCommit, '-m', 'fix: 调整通知字号为 26').trim()
  git('update-ref', 'refs/heads/sidebar-switch', fixCommit)
  await existingBranchMenu.getByRole('menuitem', { name: '合并到当前分支…', exact: true }).click()
  const mergePreviewDialog = page.getByRole('dialog', { name: '合并分支预览', exact: true })
  await mergePreviewDialog.locator('.preview-groups').waitFor()
  assert.equal(await mergePreviewDialog.locator('.preview-route code').innerText(), 'sidebar-switch')
  assert.equal(await mergePreviewDialog.locator('.preview-route strong').innerText(), originalBranch)
  assert.equal(await mergePreviewDialog.locator('.preview-badge').innerText(), '可快进')
  assert.equal(await mergePreviewDialog.locator('.preview-summary').innerText(), '将合入 2 个提交 · 可直接快进')
  assert.deepEqual(await mergePreviewDialog.locator('.preview-group header strong').allTextContents(), ['功能', '修复'])
  assert.deepEqual(await mergePreviewDialog.locator('.preview-group li span').allTextContents(), ['房间在线用户支持财富贵族等级图标', '调整通知字号为 26'])
  assert.equal(await mergePreviewDialog.getByRole('button', { name: `合并到 ${originalBranch}`, exact: true }).isEnabled(), true)
  await page.screenshot({ path: join(shots, 'source-control-merge-preview.png') })
  await mergePreviewDialog.getByRole('button', { name: '取消', exact: true }).click()
  await mergePreviewDialog.waitFor({ state: 'hidden' })
  git('update-ref', 'refs/heads/sidebar-switch', headCommit)
  await workspace.getByRole('button', { name: '切换 Git 分支', exact: true }).click()
  const deletionBranchPicker = page.getByRole('dialog', { name: '切换分支', exact: true })
  await deletionBranchPicker.locator('.code-branch-groups').getByRole('button', { name: 'sidebar-switch', exact: true }).click({ button: 'right' })
  const deletionBranchMenu = page.getByRole('menu', { name: /sidebar-switch/ })
  await deletionBranchMenu.getByRole('menuitem', { name: '删除本地分支…', exact: true }).click()
  const deleteBranchPrompt = page.getByRole('dialog', { name: '删除本地分支', exact: true })
  await deleteBranchPrompt.getByRole('button', { name: '取消', exact: true }).click()
  assert.doesNotThrow(() => git('show-ref', '--verify', '--quiet', 'refs/heads/sidebar-switch'), 'canceling branch deletion must preserve the branch')
  if (!(await page.getByRole('dialog', { name: '切换分支', exact: true }).isVisible())) await workspace.getByRole('button', { name: '切换 Git 分支', exact: true }).click()
  const confirmedDeletionPicker = page.getByRole('dialog', { name: '切换分支', exact: true })
  await confirmedDeletionPicker.locator('.code-branch-groups').getByRole('button', { name: 'sidebar-switch', exact: true }).click({ button: 'right' })
  const confirmedDeletionMenu = page.getByRole('menu', { name: /sidebar-switch/ })
  await confirmedDeletionMenu.getByRole('menuitem', { name: '删除本地分支…', exact: true }).click()
  await page.getByRole('dialog', { name: '删除本地分支', exact: true }).getByRole('button', { name: '删除分支', exact: true }).click()
  await page.waitForFunction(() => ![...document.querySelectorAll('.code-branch-group[aria-label="本地分支"] button')].some(button => button.textContent?.includes('sidebar-switch')))
  assert.throws(() => git('show-ref', '--verify', '--quiet', 'refs/heads/sidebar-switch'))
  console.log('sidebar branch context menu switch, merge confirmation and safe deletion verified')
  // Removing a branch refreshes the picker in place; use the visible picker for
  // the remote tracking check rather than toggling a stale popover reference.
  const remotePicker = page.getByRole('dialog', { name: '切换分支', exact: true })
  if (!(await remotePicker.isVisible())) await workspace.getByRole('button', { name: '切换 Git 分支', exact: true }).click()
  await page.getByRole('dialog', { name: '切换分支', exact: true }).getByRole('group', { name: '远程分支', exact: true }).getByRole('button', { name: 'origin/remote-fixture', exact: true }).click()
  await page.waitForFunction(() => document.querySelector('[aria-label="切换 Git 分支"]')?.textContent.includes('remote-fixture'))
  assert.equal(git('branch', '--show-current').trim(), 'remote-fixture')
  assert.equal(git('config', 'branch.remote-fixture.remote').trim(), 'origin')
  await workspace.getByRole('button', { name: '切换 Git 分支', exact: true }).click()
  await page.getByRole('dialog', { name: '切换分支', exact: true }).locator('.code-branch-groups').getByRole('button', { name: originalBranch, exact: true }).click()
  await page.waitForFunction(branch => document.querySelector('[aria-label="切换 Git 分支"]')?.textContent.includes(branch), originalBranch)
  git('branch', '-D', 'remote-fixture')
  git('update-ref', '-d', 'refs/remotes/origin/remote-fixture')
  git('remote', 'remove', 'origin')
  await writeFile(readme, '# Project\n\nRemote code workspace.\n\nGit dialog fixture.\n')
  await workspace.getByRole('button', { name: '刷新 Git', exact: true }).click()
  const delayedFullGitStarted = new Promise(resolve => { branchOverviewStarted = resolve })
  delayedBranchOverview = true
  await workspace.getByRole('button', { name: '打开 Git 管理', exact: true }).click()
  const fullGit = page.getByRole('dialog', { name: /^Git 管理 ·/ })
  await fullGit.waitFor()
  // Optional branch metadata is loaded in the background. Slow or unavailable
  // branch tracking must not leave the initial Git dialog behind its loading UI.
  await fullGit.locator('.git-status-layout').waitFor()
  await Promise.race([delayedFullGitStarted, new Promise((_, reject) => setTimeout(() => reject(new Error('branch overview prefetch did not start')), 12000))])
  await fullGit.locator('.git-status-layout').waitFor()
  assert.equal(await fullGit.locator('.git-no-repository').count(), 0, 'branch prefetch does not block the repository status view')
  releaseBranchOverview?.()
  await page.waitForTimeout(100)
  await fullGit.locator('.el-radio-button__inner').filter({ hasText: '提交全部' }).click()
  await fullGit.getByRole('tab', { name: '提交历史', exact: true }).click()
  assert.equal(await workspace.locator('.code-document-tab').count(), 2, 'Git management does not add editor tabs')
  await fullGit.locator('.git-commit-row').first().click()
  const commitDetail = fullGit.locator('.git-history-detail')
  await commitDetail.locator('.git-history-message').filter({ hasText: 'Save from code workspace' }).waitFor()
  assert.equal(await commitDetail.locator('.git-commit-files .file-type-icon[data-file-kind="typescript"]').count(), 1, 'commit detail files keep their TypeScript icon')
  await commitDetail.getByRole('button', { name: /src\/app\.ts/ }).click()
  await diffDialog.waitFor()
  await closeDiff()
  await commitDetail.getByRole('button', { name: '放大查看提交详情', exact: true }).click()
  const fullCommitDetail = page.getByRole('dialog', { name: '提交详情', exact: true })
  await fullCommitDetail.locator('pre').filter({ hasText: 'Save from code workspace' }).waitFor()
  assert.equal(await fullCommitDetail.locator('.git-commit-files .file-type-icon[data-file-kind="typescript"]').count(), 1, 'expanded commit details keep file-type icons')
  await fullCommitDetail.getByRole('button', { name: '关闭', exact: true }).click()
  await fullCommitDetail.waitFor({ state: 'hidden' })
  assert.equal(await page.getByRole('dialog', { name: '提交详情', exact: true }).count(), 0, 'history selection stays in the two-column workspace until explicitly expanded')
  await fullGit.getByRole('tab', { name: '状态与提交', exact: true }).click()
  await fullGit.locator('.git-status-layout').waitFor()
  assert.equal(await fullGit.locator('.git-status-layout > section').count(), 2, 'Git status uses separate change and commit columns')
  assert((await fullGit.locator('.git-change-row .file-type-icon').count()) > 0, 'Git status changed-file rows keep file-type icons')
  const dialogGitLayout = await fullGit.locator('.git-status-layout').evaluate(layout => ({
    firstPanel: layout.children[0]?.classList.contains('git-status-changes'),
    summary: layout.querySelector('.git-commit-scope-summary')?.textContent,
    actionFont: parseFloat(getComputedStyle(layout.querySelector('.git-commit-actions .el-button')).fontSize),
    fileFont: parseFloat(getComputedStyle(layout.querySelector('.git-change-path')).fontSize),
  }))
  assert.equal(dialogGitLayout.firstPanel, true, 'Git dialog keeps changes on the left and commit editor on the right')
  assert(!dialogGitLayout.summary.includes('.kt') && !dialogGitLayout.summary.includes('.java'), 'commit scope stays a concise count without file paths')
  assert(dialogGitLayout.actionFont >= 14 && dialogGitLayout.fileFont >= 13, 'Git dialog actions and changed-file names use readable sizes')
  assert(await fullGit.getByRole('button', { name: '暂存全部', exact: true }).count() > 0, 'Git dialog exposes scoped staging')
  assert.equal(await fullGit.locator('.git-batch-toolbar').count(), 1, 'scoped batch staging stays visible above the change groups')
  await page.waitForFunction(() => ![...document.querySelectorAll('.git-dialog button')].find(button => button.textContent.trim() === 'AI 生成说明')?.disabled)
  await page.screenshot({ path: join(shots, 'git-workspace-status.png') })
  aiConfigured = false
  const assistsBeforeUnconfiguredModal = assists.length
  await page.evaluate(() => window.codeTest.clearMessages())
  await fullGit.getByRole('button', { name: 'AI 生成说明', exact: true }).click()
  await page.locator('.el-message').filter({ hasText: '请先在设置中配置 AI 模型' }).waitFor()
  assert.equal(assists.length, assistsBeforeUnconfiguredModal, 'Git dialog must check the current AI configuration')
  aiConfigured = true
  await fullGit.getByRole('button', { name: 'AI 生成说明', exact: true }).click()
  await page.waitForFunction(() => document.querySelector('.git-dialog textarea')?.value === 'chore: update project files')
  await fullGit.locator('.el-radio-button__inner').filter({ hasText: '提交全部' }).click()
  assert.equal(await fullGit.getByRole('button', { name: '提交全部变更', exact: true }).isEnabled(), true)
  assert.deepEqual(assists.at(-1), { repository }, 'Git dialog uses the same server-side collection')
  await fullGit.locator('.git-ai-status').filter({ hasText: '6.0 KiB' }).waitFor()
  await fullGit.getByRole('button', { name: '提交全部变更', exact: true }).click()
  await page.getByRole('dialog', { name: '确认提交范围', exact: true }).getByRole('button', { name: '提交全部变更', exact: true }).click()
  await page.waitForFunction(() => document.querySelector('.git-dialog .git-status-summary')?.textContent.includes('0 个变更'))
  assert.equal(git('log', '-1', '--format=%s').trim(), 'chore: update project files')
  assert((git('show', 'HEAD:docs/readme.md')).includes('Git dialog fixture'), 'Git dialog commit automatically stages the full working tree')
  console.log('two-column Git status, AI commit messages and automatic stage-on-commit behavior verified')
  await fullGit.getByRole('tab', { name: '分支与远程', exact: true }).click()
  await fullGit.getByRole('textbox', { name: '筛选分支', exact: true }).fill('workspace')
  assert(await fullGit.locator('[data-branch-group="recent"]').count() >= 1, 'recently used branches group is visible before other branches')
  await fullGit.getByRole('textbox', { name: '筛选分支', exact: true }).fill('')
  await fullGit.getByRole('textbox', { name: '新分支名称', exact: true }).fill('workspace-feature')
  await fullGit.getByRole('button', { name: '创建并切换', exact: true }).click()
  await page.waitForFunction(() => document.querySelector('.git-dialog .git-branch-pill')?.textContent.includes('workspace-feature'))
  assert.equal(git('branch', '--show-current').trim(), 'workspace-feature')
  const remote = join(temporary, 'remote.git')
  execFileSync('git', ['init', '--bare', remote], { stdio: 'ignore' })
  await fullGit.getByRole('textbox', { name: '名称，例如 origin', exact: true }).fill('origin')
  await fullGit.getByRole('textbox', { name: /地址，例如/ }).fill(remote)
  await fullGit.getByRole('button', { name: '添加远程', exact: true }).click()
  await fullGit.locator('.git-remote-row strong').filter({ hasText: /^origin$/ }).waitFor()
  await fullGit.getByRole('button', { name: '更多同步操作', exact: true }).click()
  await page.getByRole('menuitem', { name: '推送', exact: true }).click()
  await page.getByRole('dialog', { name: 'Git Push', exact: true }).getByRole('button', { name: '推送', exact: true }).click()
  await page.waitForFunction(() => document.querySelector('.git-dialog .git-repo-meta')?.textContent.includes('跟踪 origin/workspace-feature'))
  assert.equal(git('rev-parse', 'origin/workspace-feature'), git('rev-parse', 'HEAD'))
  const remoteClone = join(temporary, 'remote-update-clone')
  execFileSync('git', ['clone', '--branch', 'workspace-feature', remote, remoteClone], { stdio: 'ignore' })
  execFileSync('git', ['-C', remoteClone, 'config', 'user.name', 'Workspace Remote'])
  execFileSync('git', ['-C', remoteClone, 'config', 'user.email', 'workspace@example.test'])
  await writeFile(join(remoteClone, 'remote-update.txt'), 'remote update\n')
  execFileSync('git', ['-C', remoteClone, 'add', 'remote-update.txt'])
  execFileSync('git', ['-C', remoteClone, 'commit', '-m', 'Remote update fixture'], { stdio: 'ignore' })
  execFileSync('git', ['-C', remoteClone, 'push', 'origin', 'workspace-feature'], { stdio: 'ignore' })
  await fullGit.getByRole('button', { name: '更多同步操作', exact: true }).click()
  await page.getByRole('menuitem', { name: '抓取远程', exact: true }).click()
  await page.waitForFunction(() => document.querySelector('.git-dialog .git-repo-meta')?.textContent.includes('落后 1'))
  await fullGit.getByRole('tab', { name: '状态与提交', exact: true }).click()
  const dialogPullButton = fullGit.getByRole('button', { name: '拉取 1', exact: true })
  await dialogPullButton.waitFor()
  const localFeatureHead = git('rev-parse', 'HEAD')
  await dialogPullButton.click()
  await page.getByRole('dialog', { name: 'Git Pull', exact: true }).getByRole('button', { name: '拉取', exact: true }).click()
  await page.waitForFunction(() => document.querySelector('.git-dialog .git-repo-meta')?.textContent.includes('已同步'))
  assert.equal(git('rev-parse', 'HEAD'), git('rev-parse', 'origin/workspace-feature'))
  assert.notEqual(git('rev-parse', 'HEAD'), localFeatureHead, 'pulling remote changes must not create a local commit')
  assert.equal(git('log', '-1', '--format=%s').trim(), 'Remote update fixture')
  assert.equal(await readFile(join(repository, 'remote-update.txt'), 'utf8'), 'remote update\n')
  await fullGit.getByRole('tab', { name: '分支与远程', exact: true }).click()
  const mainBranch = fullGit.locator('.git-branch-row').filter({ has: page.locator('strong', { hasText: /^main$/ }) })
  await mainBranch.getByRole('button', { name: '分支操作', exact: true }).click()
  await page.getByRole('menuitem', { name: '切换到此分支', exact: true }).click()
  await page.getByRole('dialog', { name: '切换分支', exact: true }).getByRole('button', { name: '切换', exact: true }).click()
  await page.waitForFunction(() => document.querySelector('.git-dialog .git-branch-pill')?.textContent.includes('main'))
  await fullGit.getByRole('button', { name: '更多同步操作', exact: true }).click()
  await page.getByRole('menuitem', { name: '刷新状态', exact: true }).click()
  await page.waitForFunction(() => !document.querySelector('.git-dialog .el-loading-mask'))
  git('branch', '--set-upstream-to=origin/workspace-feature', 'main')
  await fullGit.getByRole('button', { name: 'Close this dialog', exact: true }).click()
  await fullGit.waitFor({ state: 'hidden' })
  await workspace.getByRole('button', { name: '刷新 Git', exact: true }).click()
  // The editor pull button runs stash + pull directly; it opens no dialog now.
  const waitForPullSettled = () => page.waitForFunction(() => {
    const sync = document.querySelector('.code-workspace .code-scm-sync')
    return !!sync && !sync.textContent.includes('拉取')
  })
  const editorPullButton = workspace.getByRole('button', { name: '拉取 Git 更新', exact: true })
  await editorPullButton.waitFor()
  await editorPullButton.click()
  await waitForPullSettled()
  await page.waitForFunction(() => document.querySelector('.code-workspace .code-commit-button')?.textContent.includes('提交') && !document.querySelector('.code-workspace .operation-feedback'))
  assert.equal(git('rev-parse', 'HEAD'), git('rev-parse', 'origin/workspace-feature'))
  await writeFile(join(repository, 'src/editor-local-change.txt'), 'local change\n')
  await workspace.getByRole('button', { name: '刷新 Git', exact: true }).click()
  await workspace.getByRole('textbox', { name: '提交说明', exact: true }).fill('pending editor commit')
  const headBeforeRemotePreflight = git('rev-parse', 'HEAD')
  await writeFile(join(remoteClone, 'preflight-update.txt'), 'preflight remote update\n')
  execFileSync('git', ['-C', remoteClone, 'add', 'preflight-update.txt'])
  execFileSync('git', ['-C', remoteClone, 'commit', '-m', 'Preflight remote update'], { stdio: 'ignore' })
  execFileSync('git', ['-C', remoteClone, 'push', 'origin', 'workspace-feature'], { stdio: 'ignore' })
  await workspace.getByRole('textbox', { name: '提交说明', exact: true }).press('Control+Enter')
  const remoteUpdatePrompt = page.getByRole('dialog', { name: '远程代码有更新', exact: true })
  await remoteUpdatePrompt.waitFor()
  await remoteUpdatePrompt.getByRole('button', { name: '暂不拉取', exact: true }).click()
  assert.equal(git('rev-parse', 'HEAD'), headBeforeRemotePreflight, 'a stale submit must pause before creating a local commit')
  const refreshedPullButton = workspace.getByRole('button', { name: '拉取 Git 更新', exact: true })
  await refreshedPullButton.waitFor()
  await refreshedPullButton.click()
  await waitForPullSettled()
  await page.waitForFunction(() => document.querySelector('.code-workspace .code-commit-button')?.textContent.includes('提交') && !document.querySelector('.code-workspace .operation-feedback'))
  assert.equal(git('rev-parse', 'HEAD'), git('rev-parse', 'origin/workspace-feature'))
  assert.equal(await readFile(join(repository, 'preflight-update.txt'), 'utf8'), 'preflight remote update\n')
  assert.equal(await readFile(join(repository, 'src/editor-local-change.txt'), 'utf8'), 'local change\n', 'pulling restores local work after the automatic stash')
  assert.equal(git('stash', 'list').trim(), '', 'a clean stash pop removes the automatic recovery entry')
  assert.equal(await workspace.getByRole('textbox', { name: '提交说明', exact: true }).inputValue(), 'pending editor commit', 'pulling keeps the pending commit message')
  // Recreate the user's case: local and remote diverge without overlapping
  // edits. A normal pull should create a merge commit rather than refusing
  // with the old --ff-only error.
  execFileSync('git', ['-C', remoteClone, 'pull', '--ff-only', 'origin', 'workspace-feature'], { stdio: 'ignore' })
  await writeFile(join(repository, 'local-merge.txt'), 'local merge\n')
  git('add', 'local-merge.txt'); git('commit', '-m', 'Local merged branch work')
  await writeFile(join(remoteClone, 'remote-merge.txt'), 'remote merge\n')
  execFileSync('git', ['-C', remoteClone, 'add', 'remote-merge.txt'])
  execFileSync('git', ['-C', remoteClone, 'commit', '-m', 'Remote diverged work'], { stdio: 'ignore' })
  execFileSync('git', ['-C', remoteClone, 'push', 'origin', 'workspace-feature'], { stdio: 'ignore' })
  await workspace.getByRole('button', { name: '刷新 Git', exact: true }).click()
  const divergedPullButton = workspace.getByRole('button', { name: '拉取 Git 更新', exact: true })
  await divergedPullButton.waitFor()
  await divergedPullButton.click()
  await waitForPullSettled()
  await page.waitForFunction(() => !document.querySelector('.code-workspace .operation-feedback'))
  assert.equal(git('rev-list', '--parents', '-n', '1', 'HEAD').trim().split(/\s+/).length, 3, 'diverged pull creates a merge commit')
  assert.match(git('log', '-1', '--format=%s').trim(), /^Merge (?:remote-tracking )?branch ['"]workspace-feature['"]/, 'diverged pull reports a merge commit')
  assert.equal(await readFile(join(repository, 'remote-merge.txt'), 'utf8'), 'remote merge\n')
  assert.equal(await page.getByRole('dialog', { name: /^合并修订 · / }).count(), 0)
  assert.equal(await page.getByRole('dialog', { name: '解决 Git 冲突', exact: true }).count(), 0)
  // When the same lines changed on both sides, normal pull must leave the
  // repository in a real merge-conflict state and open the manual resolver.
  await writeFile(join(repository, 'pull-conflict.txt'), 'base\n')
  git('add', 'pull-conflict.txt'); git('commit', '-m', 'Pull conflict base')
  execFileSync('git', ['-C', repository, 'push', remote, 'HEAD:workspace-feature'], { stdio: 'ignore' })
  execFileSync('git', ['-C', remoteClone, 'pull', '--ff-only'], { stdio: 'ignore' })
  await writeFile(join(repository, 'pull-conflict.txt'), 'local version\n')
  git('add', 'pull-conflict.txt'); git('commit', '-m', 'Local pull conflict version')
  await writeFile(join(remoteClone, 'pull-conflict.txt'), 'remote version\n')
  execFileSync('git', ['-C', remoteClone, 'add', 'pull-conflict.txt'])
  execFileSync('git', ['-C', remoteClone, 'commit', '-m', 'Remote pull conflict version'], { stdio: 'ignore' })
  execFileSync('git', ['-C', remoteClone, 'push', 'origin', 'workspace-feature'], { stdio: 'ignore' })
  await workspace.getByRole('button', { name: '刷新 Git', exact: true }).click()
  const conflictPullButton = workspace.getByRole('button', { name: '拉取 Git 更新', exact: true })
  await conflictPullButton.waitFor()
  await conflictPullButton.click()
  const pullConflictCenter = page.getByRole('dialog', { name: '解决 Git 冲突', exact: true })
  await pullConflictCenter.locator('.git-conflict-table').waitFor()
  await pullConflictCenter.locator('.git-conflict-file-row').first().waitFor()
  assert.equal(await pullConflictCenter.locator('.git-conflict-table-head > span').allTextContents().then(items => items.length), 3, 'the conflict table exposes file, current branch and incoming branch columns')
  assert.equal(await pullConflictCenter.locator('.git-conflict-file-row').count(), 1)
  assert.equal(await pullConflictCenter.locator('.git-conflict-file-row.is-selected .git-conflict-side-cell .el-button').count(), 2, 'the selected file exposes one accept action per side')
  assert.equal(await pullConflictCenter.locator('.git-merge-sidebar').count(), 0)
  assert.notEqual(git('ls-files', '-u').trim(), '', 'an unresolved pull conflict remains in the Git index')
  assert.match(await readFile(join(repository, 'pull-conflict.txt'), 'utf8'), /<<<<<<< HEAD[\s\S]*local version[\s\S]*=======[\s\S]*remote version[\s\S]*>>>>>>>/)
  await page.screenshot({ path: join(shots, 'git-conflict-center.png') })
  await pullConflictCenter.getByRole('button', { name: '关闭', exact: true }).click()
  await pullConflictCenter.waitFor({ state: 'hidden' })
  await fullGit.getByRole('button', { name: '中止', exact: true }).click()
  await page.getByRole('dialog', { name: '中止合并', exact: true }).getByRole('button', { name: '中止合并', exact: true }).click()
  await page.waitForFunction(() => !document.querySelector('.git-dialog .git-conflict-summary'))
  assert.equal(git('ls-files', '-u').trim(), '', 'aborting the pull merge clears the unmerged index')
  // Restore the fixture's upstream alignment so later commit/polling scenarios
  // are not blocked by the deliberate divergence used for this conflict.
  git('push', '--force', 'origin', 'HEAD:workspace-feature')
  git('fetch', 'origin')
  assert.equal(git('rev-list', '--left-right', '--count', 'HEAD...origin/workspace-feature').trim(), '0\t0')
  await fullGit.getByRole('button', { name: 'Close this dialog', exact: true }).click()
  await fullGit.waitFor({ state: 'hidden' })
  console.log('editor submit keeps the pending message; pull merges clean divergence and opens the dedicated conflict center for conflicts')
  await workspace.getByRole('button', { name: '打开 Git 管理', exact: true }).click()
  await fullGit.waitFor()
  await fullGit.getByRole('button', { name: '更多同步操作', exact: true }).click()
  await page.getByRole('menuitem', { name: '刷新状态', exact: true }).click()
  await page.waitForFunction(() => !document.querySelector('.git-dialog .el-loading-mask'))
  console.log('remote-ahead detection changes both submit buttons to pull and fast-forwards without creating a commit')
  await fullGit.getByRole('button', { name: 'Close this dialog', exact: true }).click()
  await fullGit.waitFor({ state: 'hidden' })
  // Real merge conflict, resolved inside the editor with version-protected saves.
  await writeFile(join(repository, 'conflict.txt'), 'header\nalpha\none\ntwo\nomega\nfooter\n')
  await writeFile(join(repository, 'conflict-second.txt'), 'second base\n')
  git('add', 'conflict.txt', 'conflict-second.txt'); git('commit', '-m', 'Conflict base')
  git('switch', '-c', 'conflict-feature')
  await writeFile(join(repository, 'conflict.txt'), 'header\nincoming-alpha\none\ntwo\nthree\nomega\nfooter\n')
  await writeFile(join(repository, 'conflict-second.txt'), 'incoming second\n')
  git('add', 'conflict.txt', 'conflict-second.txt'); git('commit', '-m', 'Incoming version')
  git('switch', 'main')
  await writeFile(join(repository, 'conflict.txt'), 'header\ncurrent-alpha\nomega\nfooter\n')
  await writeFile(join(repository, 'conflict-second.txt'), 'current second\n')
  git('add', 'conflict.txt', 'conflict-second.txt'); git('commit', '-m', 'Current version')
  await workspace.getByRole('button', { name: '打开 Git 管理', exact: true }).click()
  await fullGit.waitFor()
  await page.waitForFunction(() => document.querySelector('.git-dialog .git-branch-pill')?.textContent.includes('main'))
  await fullGit.getByRole('button', { name: '更多同步操作', exact: true }).click()
  await page.getByRole('menuitem', { name: '刷新状态', exact: true }).click()
  await fullGit.getByRole('tab', { name: '分支与远程', exact: true }).click()
  const featureBranch = fullGit.locator('.git-branch-row').filter({ has: page.locator('strong', { hasText: /^conflict-feature$/ }) })
	  await featureBranch.getByRole('button', { name: '分支操作', exact: true }).click()
	  await page.getByRole('menuitem', { name: '合并到此分支…', exact: true }).click()
	  const mergePreview = page.getByRole('dialog', { name: '合并分支', exact: true })
	  await mergePreview.getByText('Incoming version', { exact: true }).waitFor()
	  await mergePreview.getByRole('button', { name: '合并到此分支', exact: true }).click()
  const mergeConflictCenter = page.getByRole('dialog', { name: '解决 Git 冲突', exact: true })
  await mergeConflictCenter.locator('.git-conflict-file-row.is-selected').waitFor()
  assert.equal(await mergeConflictCenter.locator('.git-conflict-file-row').count(), 2, 'both conflicted files appear in the dedicated list')
  assert.equal(await mergeConflictCenter.locator('.git-conflict-table-head > span').nth(1).innerText(), '当前分支 · main')
  assert.match(await mergeConflictCenter.locator('.git-conflict-table-head > span').nth(2).innerText(), /^传入分支 · /)
  const secondConflictRow = mergeConflictCenter.locator('.git-conflict-file-row').filter({ hasText: 'conflict-second.txt' })
  await secondConflictRow.click()
  assert.equal(await secondConflictRow.locator('.git-conflict-side-cell .el-button').count(), 2, 'accept actions follow the selected conflict row')
  assert.equal(await mergeConflictCenter.locator('.git-conflict-file-row').filter({ hasText: 'conflict.txt' }).locator('.git-conflict-side-cell .el-button').count(), 0)
  await mergeConflictCenter.locator('.git-conflict-file-row').filter({ hasText: 'conflict.txt' }).click()
  await mergeConflictCenter.getByRole('button', { name: '关闭', exact: true }).click()
  await mergeConflictCenter.waitFor({ state: 'hidden' })
  await fullGit.getByRole('button', { name: 'Close this dialog', exact: true }).click()
  await fullGit.waitFor({ state: 'hidden' })
  const priorFileTabs = await workspace.locator('.code-document-tab').count()
  await workspace.locator('.code-conflict-file').filter({ hasText: 'conflict.txt' }).click()
  await mergeConflictCenter.locator('.git-conflict-file-row.is-selected').waitFor()
  await mergeConflictCenter.getByRole('button', { name: '手动合并', exact: true }).click()
  const mergeDialog = page.getByRole('dialog', { name: '合并修订 · conflict.txt', exact: true })
  await mergeDialog.locator('.git-compare-editor.is-merge').waitFor()
  assert.equal(await mergeDialog.locator('.git-merge-map-column').count(), 2, 'the merge view keeps two narrow line-mapping columns')
  assert.equal(await mergeDialog.locator('.git-merge-sidebar').count(), 0, 'the fixed navigation sidebar no longer consumes code width')
  assert.equal(await workspace.locator('.code-document-tab').count(), priorFileTabs, 'conflict opens a dialog without a file or Git tab')
  // Marker lines fold into block bars, the sides highlight only their own
  // conflict rows, and the differing tokens stay readable inside the block.
  const resultPane = mergeDialog.locator('.git-compare-body .result')
  await resultPane.locator('.git-conflict-bar').first().waitFor()
  assert.equal(await resultPane.locator('.git-conflict-bar').count(), 2, 'each conflict folds its marker lines into two bars')
  assert.equal(await resultPane.locator('.cm-line').filter({ hasText: '<<<<<<<' }).count(), 0, 'the start marker is hidden')
  assert.equal(await resultPane.locator('.cm-line').filter({ hasText: '=======' }).count(), 0, 'the separator marker is hidden')
  assert.equal(await resultPane.locator('.cm-line').filter({ hasText: '>>>>>>>' }).count(), 0, 'the end marker is hidden')
  assert.equal(await mergeDialog.locator('.git-compare-body .left .git-line-conflict').count(), 1, 'left pane highlights exactly its conflict rows')
  assert.equal(await mergeDialog.locator('.git-compare-body .right .git-line-conflict').count(), 4, 'right pane highlights exactly its conflict rows')
  assert((await resultPane.locator('.git-word-change').count()) >= 1, 'differing tokens are marked inside the result block')
  await mergeDialog.getByRole('button', { name: 'AI 分析', exact: true }).click()
  const analysisDialog = page.getByRole('dialog', { name: 'AI 冲突分析', exact: true })
  await analysisDialog.locator('.git-merge-ai-result').filter({ hasText: '保留当前分支修改即可解决冲突。' }).waitFor()
  await analysisDialog.getByRole('button', { name: 'Close this dialog', exact: true }).click()
  await analysisDialog.waitFor({ state: 'hidden' })
  await page.screenshot({ path: join(shots, 'git-workspace-merge.png') })
  await mergeDialog.getByRole('button', { name: '接受左侧', exact: true }).first().click()
  await page.waitForFunction(() => document.querySelector('.code-workspace-tab.active .code-tab-dirty'))
  await mergeDialog.getByRole('button', { name: '关闭', exact: true }).click()
  await page.getByRole('dialog', { name: '关闭合并', exact: true }).getByRole('button', { name: '取消', exact: true }).click()
  await mergeDialog.getByRole('button', { name: '保存并标记已解决', exact: true }).click()
  await mergeDialog.waitFor({ state: 'hidden' })
  const remainingConflictRow = mergeConflictCenter.locator('.git-conflict-file-row').filter({ hasText: 'conflict-second.txt' })
  await remainingConflictRow.waitFor()
  assert.equal(await mergeConflictCenter.locator('.git-conflict-file-row').count(), 1, 'the resolved file leaves the conflict list')
  await remainingConflictRow.getByRole('button', { name: '接受当前', exact: true }).click()
  const resolveSecond = page.getByRole('dialog', { name: '解决合并冲突', exact: true })
  await resolveSecond.getByRole('button', { name: '使用当前分支版本', exact: true }).click()
  await mergeConflictCenter.locator('.git-conflict-empty').waitFor()
  const beforeMergeCommit = git('rev-parse', 'HEAD')
  await mergeConflictCenter.getByRole('button', { name: '接受并完成', exact: true }).click()
  await mergeConflictCenter.waitFor({ state: 'hidden' })
  await page.waitForFunction(() => !document.querySelector('.git-dialog .git-conflict-summary'))
  assert.equal(await readFile(join(repository, 'conflict.txt'), 'utf8'), 'header\ncurrent-alpha\nomega\nfooter\n')
  assert.equal(await readFile(join(repository, 'conflict-second.txt'), 'utf8'), 'current second\n')
  assert.equal(git('ls-files', '-u').trim(), '')
  assert.notEqual(git('rev-parse', 'HEAD'), beforeMergeCommit, 'continuing the merge creates the merge commit')
  assert.match(git('log', '-1', '--pretty=%s'), /Merge branch 'conflict-feature'|合并分支/, 'the merge commit is recorded in history')
  assert.equal(existsSync(join(repository, '.git', 'MERGE_HEAD')), false, 'MERGE_HEAD is cleared after continuing')
  await page.screenshot({ path: join(shots, 'git-workspace.png') })
  await fullGit.getByRole('button', { name: 'Close this dialog', exact: true }).click()
  await fullGit.waitFor({ state: 'hidden' })
  await fileTab().click()
  console.log('Git dialogs for history/details, staging, AI commit message, branches, remote push/fetch, dedicated conflict list and three-pane merge verified')

  await content.click(); await page.keyboard.press('Control+End'); await page.keyboard.type('// local change\n')
  await writeFile(application, saved + '// external change\n')
  await page.keyboard.press('Control+s')
  await workspace.locator('.code-conflict-banner').waitFor()
  assert.equal(await readFile(application, 'utf8'), saved + '// external change\n')
  const draft = await page.evaluate(path => window.codeTest.text(path), application)
  await workspace.getByRole('button', { name: '比较远程版本', exact: true }).click()
  await diffDialog.locator('.cm-mergeView').waitFor()
  assert((await diffText('a')).includes('// external change'))
  assert((await diffText('b')).includes('// local change'))
  await closeDiff()
  await page.getByRole('button', { name: '关闭代码编辑器', exact: true }).click()
  await page.getByRole('dialog', { name: '关闭代码编辑器', exact: true }).waitFor()
  await page.locator('.el-message-box__headerbtn').click()
  assert.equal(await workspace.count(), 1)
  await workspace.getByRole('button', { name: '返回终端', exact: true }).click()
  await terminal.waitFor()
  await page.locator('.code-workspace-tab').click()
  await fileTab().click()
  assert.equal(await page.evaluate(path => window.codeTest.text(path), application), draft)
  console.log('stage/commit, concurrent write protection, remote comparison and tab switching verified')

  await workspace.getByRole('button', { name: '重新加载文件', exact: true }).click()
  await page.getByRole('dialog', { name: '重新加载文件', exact: true }).getByRole('button', { name: '重新加载', exact: true }).click()
  await page.waitForFunction(path => window.codeTest.text(path).includes('external change'), application)
  await page.locator('.el-overlay.is-message-box:visible').waitFor({ state: 'hidden' })
  await page.evaluate(() => window.codeTest.clearMessages())
  await page.locator('.el-message:visible').last().waitFor({ state: 'hidden' })
  await page.evaluate(async () => { const { applyInterfaceTheme } = await import('/src/themePresets.ts'); applyInterfaceTheme('light') })
  await page.screenshot({ path: join(shots, 'editor-light.png') })
  await page.evaluate(async () => { const { applyInterfaceTheme } = await import('/src/themePresets.ts'); applyInterfaceTheme('dark') })
  await workspace.getByRole('button', { name: '返回终端', exact: true }).click()
  cwd = join(repository, 'src')
  const previousQueries = directories.length
  await openCode()
  await workspace.locator('.code-tree-entry > span').filter({ hasText: /^windows.txt$/ }).waitFor()
  assert.equal(await page.locator('.code-workspace-tab').count(), 2)
  assert(directories.length > previousQueries, 'reopen must query current directory again')
  assert.equal(directories.at(-1), cwd)
  await workspace.locator('.code-tree-entry > span').filter({ hasText: /^windows.txt$/ }).click()
  const windows = join(repository, 'src/windows.txt')
  await page.waitForFunction(path => window.codeTest.view(path), windows)
  content = workspace.locator('.code-document-surface:visible .cm-content[contenteditable=true]')
  await content.click(); await page.keyboard.press('Control+End'); await page.keyboard.type('third'); await page.keyboard.press('Enter'); await page.keyboard.press('Control+s')
  await page.waitForFunction(() => !document.querySelector('.code-workspace-tab.active .code-tab-dirty'))
  assert.equal(await readFile(windows, 'utf8'), 'first\r\nsecond\r\nthird\r\n')
  await workspace.getByRole('button', { name: '设置换行符', exact: true }).click()
  await page.locator('.editor-status-popper:visible').getByRole('button', { name: 'LF · Linux / macOS', exact: true }).click()
  await page.waitForFunction(path => window.codeTest.text(path) === 'first\nsecond\nthird\n', windows)
  assert.equal(await page.evaluate(path => window.codeTest.view(path).state.doc.lines, windows), 4)
  assert.equal(await readFile(windows, 'utf8'), 'first\r\nsecond\r\nthird\r\n', 'line ending conversion only changes the unsaved buffer')
  await workspace.getByRole('button', { name: '设置换行符', exact: true }).click()
  await page.locator('.editor-status-popper:visible').getByRole('button', { name: 'CRLF · Windows', exact: true }).click()
  await page.waitForFunction(path => window.codeTest.text(path) === 'first\r\nsecond\r\nthird\r\n', windows)

  await page.evaluate(() => window.codeTest.clearMessages())
  await page.locator('.el-message:visible').last().waitFor({ state: 'hidden' })
  await page.setViewportSize({ width: 390, height: 844 })
  await workspace.getByRole('button', { name: '文件', exact: true }).click()
  await page.screenshot({ path: join(shots, 'editor-mobile.png') })
  const overflow = await workspace.evaluate(el => el.scrollWidth > el.clientWidth)
  assert.equal(overflow, false)
  await page.setViewportSize({ width: 1500, height: 960 })
  await workspace.getByRole('button', { name: '返回终端', exact: true }).click()
  directoryUnavailable = true
	  const staleDirectory = cwd
	  cwd = join(repository, 'missing-current-directory')
  await terminal.click({ button: 'right', position: { x: 180, y: 90 } })
  await page.getByRole('menu', { name: '终端操作', exact: true }).getByRole('button', { name: '代码编辑器', exact: true }).click()
	  await page.locator('.el-message').filter({ hasText: '无法读取终端当前目录。请先连接终端并在 Shell 中进入项目目录' }).waitFor()
  assert.equal(await page.locator('.code-workspace:visible').count(), 0, 'a failed cwd query must not silently use the previous directory')
  assert.equal(await page.locator('.code-workspace-tab').count(), 2)
	  cwd = staleDirectory
  directoryUnavailable = false
  await openCode()
  assert.equal(await page.locator('.code-workspace-tab').count(), 2, 'opening the same directory reuses its workspace')

  // Ordinary SSH uses an explicit OSC 7 path when tmux directory queries are unavailable.
  session.sessionMode = 'normal'; directoryUnavailable = true
  await page.reload()
  await terminal.waitFor()
  await page.waitForFunction(() => window.testSockets?.at(-1)?.readyState === 1 && window.testSockets.at(-1).onmessage)
  const osc = Buffer.from(`\x1b]7;file://fixture${encodeURI(cwd)}\x07`).toString('base64')
  await page.evaluate(data => window.testSockets.at(-1).receive({ type: 'output', data }), osc)
  await page.waitForTimeout(150)
  await openCode()
  await workspace.getByRole('button', { name: '文件', exact: true }).click()
  await workspace.locator('.code-tree-entry > span').filter({ hasText: /^windows.txt$/ }).waitFor()
  assert.equal(await workspace.locator('.code-project-identity strong').textContent(), 'src')
  // A full reload recovers drafts without replacing a concurrent remote edit.
  await page.waitForFunction(path => window.codeTest.view(path), windows)
  const originalWindows = await readFile(windows, 'utf8')
  await workspace.locator('.code-document-surface:visible .cm-content').click()
  await page.keyboard.press('Control+End'); await page.keyboard.type('// recovery draft')
  const recoveryDraft = await page.evaluate(path => window.codeTest.text(path), windows)
  await workspace.getByRole('separator', { name: '调整侧栏宽度' }).focus(); await page.keyboard.press('Home'); await page.keyboard.press('ArrowRight')
  await workspace.getByRole('button', { name: '源代码管理', exact: true }).click()
  if (!await workspace.locator('.code-git-change-tree').count()) await workspace.getByRole('button', { name: '切换为按目录排列', exact: true }).first().click()
  await workspace.getByRole('textbox', { name: '提交说明', exact: true }).fill('remember this commit message')
  await page.evaluate(() => window.dispatchEvent(new Event('pagehide')))
  const rememberedWidth = await workspace.getByRole('separator', { name: '调整侧栏宽度' }).getAttribute('aria-valuenow')
  await writeFile(windows, originalWindows + 'external writer\r\n')
  const reopenAfterReload = async () => {
    await page.reload(); await terminal.waitFor()
    await page.waitForFunction(() => window.testSockets?.at(-1)?.readyState === 1 && window.testSockets.at(-1).onmessage)
    await page.evaluate(data => window.testSockets.at(-1).receive({ type: 'output', data }), osc)
    await openCode(); await page.waitForFunction(path => window.codeTest.view(path), windows)
  }
  await reopenAfterReload()
  await workspace.getByRole('button', { name: '恢复草稿', exact: true }).waitFor()
  assert.equal(await workspace.getByRole('separator', { name: '调整侧栏宽度' }).getAttribute('aria-valuenow'), rememberedWidth)
  assert.equal(await workspace.getByRole('textbox', { name: '提交说明', exact: true }).inputValue(), 'remember this commit message')
  assert(await workspace.locator('.code-git-change-tree').count() >= 1, 'Git tree view survives reload')
  assert.equal(await page.evaluate(path => window.codeTest.text(path), windows), originalWindows + 'external writer\r\n')
  await workspace.getByRole('button', { name: '恢复草稿', exact: true }).click()
  assert.equal(await page.evaluate(path => window.codeTest.text(path), windows), recoveryDraft)
  await workspace.locator('.code-conflict-banner').waitFor()
  assert.equal(await readFile(windows, 'utf8'), originalWindows + 'external writer\r\n')
  await workspace.locator('.code-document-surface:visible .cm-content').click(); await page.keyboard.press('Control+s')
  assert.equal(await readFile(windows, 'utf8'), originalWindows + 'external writer\r\n')
  await workspace.getByRole('button', { name: '重新加载文件', exact: true }).click()
  await page.getByRole('dialog', { name: '重新加载文件', exact: true }).getByRole('button', { name: '重新加载', exact: true }).click()
  await page.waitForFunction(path => window.codeTest.text(path).includes('external writer'), windows)
  await workspace.locator('.code-document-surface:visible .cm-content').click(); await page.keyboard.press('Control+End'); await page.keyboard.type('discard me')
  await page.evaluate(() => window.dispatchEvent(new Event('pagehide')))
  await reopenAfterReload()
  await workspace.getByRole('button', { name: '丢弃草稿', exact: true }).click()
  await page.getByRole('dialog', { name: '丢弃恢复草稿', exact: true }).getByRole('button', { name: '丢弃草稿', exact: true }).click()
  await workspace.locator('.code-recovery-banner').waitFor({ state: 'hidden' })
  assert.equal(await page.evaluate(path => window.codeTest.text(path), windows), originalWindows + 'external writer\r\n')
  console.log('workspace metadata and drafts survive reload; stale recovery never overwrites remote edits; explicit draft discard verified')
  // Changes made outside the editor appear automatically without expanding
  // a directory that the user has deliberately collapsed.
  await writeFile(join(repository, 'src/auto-one.txt'), 'changed outside editor\n')
  await workspace.getByRole('region', { name: '未暂存更改' }).getByRole('button', { name: '查看未暂存 src/auto-one.txt', exact: true }).waitFor()
  const sourceDirectory = page.locator('.code-git-change-tree .el-tree-node__content').filter({ has: page.locator('.code-tree-entry').filter({ hasText: /^src$/ }) }).first()
  await sourceDirectory.waitFor()
  await sourceDirectory.locator('.el-tree-node__expand-icon').click({ force: true })
  assert.equal(await sourceDirectory.locator('..').getAttribute('aria-expanded'), 'false')
  await writeFile(join(repository, 'src/auto-two.txt'), 'another external change\n')
  await page.waitForFunction(() => document.querySelector('.code-git-panel')?.textContent.includes('auto-two.txt'))
  assert.equal(await sourceDirectory.locator('..').getAttribute('aria-expanded'), 'false')
  await page.waitForFunction(() => !document.querySelector('button[aria-label="刷新 Git"]')?.disabled)
  // Hold a polling response open: existing controls, input focus, rows and
  // directory expansion must stay unchanged throughout the background read.
  await workspace.getByRole('textbox', { name: '提交说明', exact: true }).fill('keep my input')
  await sourceDirectory.evaluate(el => { window.codeTest.stableGitNode = el })
  const pollingStarted = new Promise(resolve => { statusStarted = resolve })
  delayedStatus = true
  await page.evaluate(() => window.dispatchEvent(new Event('focus')))
  await Promise.race([pollingStarted, new Promise((_, reject) => setTimeout(() => reject(new Error('background Git poll did not start')), 12000))])
  assert.equal(await workspace.locator('.code-git-panel').getAttribute('aria-busy'), 'false')
  assert.equal(await workspace.getByRole('button', { name: '刷新 Git', exact: true }).isEnabled(), true, 'background reads never flash disabled controls')
  await workspace.locator('.code-commit-scope').getByRole('button', { name: /^全部 \d+$/ }).click()
  assert.equal(await workspace.locator('.code-commit-button').isEnabled(), true)
  await workspace.getByRole('textbox', { name: '提交说明', exact: true }).type(' while polling')
  releaseStatus()
  await page.waitForTimeout(150)
  assert.equal(await sourceDirectory.evaluate(el => el === window.codeTest.stableGitNode), true, 'unchanged rows retain their DOM identity')
  assert.equal(await sourceDirectory.locator('..').getAttribute('aria-expanded'), 'false')
  assert.equal(await workspace.getByRole('textbox', { name: '提交说明', exact: true }).inputValue(), 'keep my input while polling')
  await rm(join(repository, 'src/auto-one.txt')); await rm(join(repository, 'src/auto-two.txt'))
  console.log('external Git changes update silently; delayed polling preserves enabled controls, row identity, input and collapsed directories')
  await workspace.getByRole('button', { name: '刷新 Git', exact: true }).click()
  const smartCommitMessage = 'Commit all unstaged changes from workspace'
  await workspace.getByRole('textbox', { name: '提交说明', exact: true }).fill(smartCommitMessage)
  const smartCommitButton = workspace.locator('.code-commit-button')
  // The button title appends the commit scope, e.g. "，仅创建提交".
  assert.match(await smartCommitButton.getAttribute('title'), /^暂存全部 \d+ 个更改并提交/)
  await smartCommitButton.click()
  await page.locator('.el-message').filter({ hasText: '提交已创建' }).waitFor()
  assert.equal(git('log', '-1', '--format=%s').trim(), smartCommitMessage)
  assert.equal(git('status', '--porcelain').trim(), '')
  console.log('merged commit stages and submits every current change')
  // Build and release panel: local reruns and remote CI trigger share one surface.
  try { git('remote', 'set-url', 'origin', 'git@github.com:acme/demo.git') } catch { git('remote', 'add', 'origin', 'git@github.com:acme/demo.git') }
  await mkdir(join(repository, '.github/workflows'), { recursive: true })
  await writeFile(join(repository, '.github/workflows/ci.yml'), [
    'name: CI',
    'on: [push]',
    'jobs:',
    '  build:',
    '    runs-on: ubuntu-latest',
    '    steps:',
    '      - run: npm run build',
    '  test:',
    '    runs-on: ubuntu-latest',
    '    steps:',
    '      - run: npm test',
    '  deploy:',
    '    runs-on: ubuntu-latest',
    '    steps:',
    '      - run: ./deploy.sh',
  ].join('\n'))
  await page.evaluate(() => {
    window.__agentCommands = []
    window.__agentHold = false
    window.__agentResult = { success: false, delta: 'src/app.ts:2:3: error TS1005\nbuild failed\n', error: 'exit 1' }
    // Replace the transport with a local fake: the agent socket never leaves the page.
    window.WebSocket = class {
      static CONNECTING = 0
      static OPEN = 1
      static CLOSING = 2
      static CLOSED = 3
      constructor(url) {
        this.url = String(url)
        this.readyState = 0
        this.onmessage = null
        this.onerror = null
        this.onclose = null
        queueMicrotask(() => {
          this.readyState = 1
          if (this.url.endsWith('/agent')) this.receive({ type: 'ready' })
        })
      }
      receive(message) {
        this.onmessage?.({ data: JSON.stringify(message) })
      }
      send(data) {
        const message = JSON.parse(data)
        window.__agentCommands.push(message)
        if (message.type !== 'command' || String(message.requestID).startsWith('cancel-') || window.__agentHold) return
        const result = window.__agentResult
        setTimeout(() => {
          this.receive({ type: 'delta', requestID: message.requestID, delta: result.delta })
          this.receive({ type: 'done', requestID: message.requestID, success: result.success, error: result.error })
        }, 25)
      }
      close() {
        this.readyState = 3
        this.onclose?.()
      }
    }
  })
  await workspace.getByRole('button', { name: '构建与发布', exact: true }).click()
  const buildPanel = workspace.locator('.code-build-panel')
  await buildPanel.locator('.code-build-job-main').first().waitFor()
  assert.equal(await buildPanel.locator('.code-build-source').innerText(), 'GitHub · ci.yml')
  const buildRow = buildPanel.locator('.code-build-job').nth(0)
  await buildRow.getByRole('button', { name: '运行作业', exact: true }).click()
  await buildRow.locator('.code-build-line').filter({ hasText: 'error TS1005' }).waitFor()
  assert.match(await buildRow.locator('.code-build-log').innerText(), /build failed/)
  await buildPanel.screenshot({ path: join(shots, 'editor-build.png') })
  await buildRow.locator('.code-build-line.link').first().click()
  await page.waitForFunction(path => {
    const view = window.codeTest.view(path)
    return !!view && view.state.doc.lineAt(view.state.selection.main.head).number === 2
  }, join(repository, 'src/app.ts'))
  await page.evaluate(() => { window.__agentHold = true })
  const testRow = buildPanel.locator('.code-build-job').nth(1)
  await testRow.getByRole('button', { name: '运行作业', exact: true }).click()
  await testRow.locator('.code-build-dot[data-state="running"]').waitFor()
  await testRow.getByRole('button', { name: '取消作业', exact: true }).click()
  await testRow.locator('.code-build-dot[data-state="canceled"]').waitFor()
  const cancellation = await page.evaluate(() => ({
    canceled: window.__agentCommands.some(message => message.type === 'cancel'),
    killed: window.__agentCommands.some(message => message.type === 'command' && String(message.command).includes('kill -TERM')),
  }))
  assert.deepEqual(cancellation, { canceled: true, killed: true })
  await page.evaluate(() => { window.__agentHold = false; window.__agentResult = { success: true, delta: 'deployed\n' } })
  await buildPanel.getByRole('button', { name: /^发布/ }).click()
  await buildPanel.getByRole('button', { name: '确认发布', exact: true }).click()
  const releaseBox = page.locator('.el-message-box:visible')
  await releaseBox.waitFor()
  assert.match(await releaseBox.innerText(), /分支 main/)
  assert.match(await releaseBox.innerText(), /提交 [0-9a-f]{7,}/)
  await releaseBox.getByRole('button', { name: '运行发布', exact: true }).click()
  await page.locator('.el-message').filter({ hasText: 'deploy 已完成' }).waitFor()
  assert.match(await buildPanel.innerText(), /deployed/)
  await buildPanel.screenshot({ path: join(shots, 'editor-build-release.png') })
  await buildPanel.getByRole('button', { name: '触发远端 CI', exact: true }).click()
  const remoteBox = page.locator('.el-message-box:visible')
  await remoteBox.waitFor()
  assert.match(await remoteBox.innerText(), /gh/)
  await remoteBox.getByRole('button', { name: '触发', exact: true }).click()
  await page.waitForFunction(() => window.__agentCommands.some(message => message.type === 'command' && String(message.command).includes('gh workflow run')))
  const ciLink = buildPanel.locator('a[aria-label="打开 CI 页面"]')
  await ciLink.waitFor()
  assert.equal(await ciLink.getAttribute('href'), 'https://github.com/acme/demo/actions')
  console.log('build panel loads GitHub Actions, streams logs, jumps to source, cancels process groups and guards releases')
  assert.deepEqual(errors, [])
  assert(blobs.some(item => item.revision === 'HEAD'))
  assert(commands.every(command => command.includes(repository.replace(/'/g, `'\\''`)) || command.includes(cwd.replace(/'/g, `'\\''`))))
  console.log('PASS: project content search and line navigation; hunk discard; batch upload/copy/delete and directory picker; docked terminal and native shortcuts; draft recovery and workspace memory; automatic Git updates; resizable dialogs; resizable sidebar; full-change diff scrolling, overview and navigation; Git directory view and dialogs for history, branches, remotes, AI and protected merge; terminal context entry; fresh cwd and failed query; normal SSH OSC 7; lazy tree; SFTP integration; unified Git changes and deletion; multiple documents and undo; filename search; guarded save/conflict; merged stage/commit; source tab switching; CRLF preservation; mobile layout')
} catch (error) {
  const failedPage = browser?.contexts()[0]?.pages()[0]
  if (failedPage) {
    await failedPage.screenshot({ path: fileURLToPath(new URL('../../.tmp/code-workspace-screenshots/failure.png', import.meta.url)) })
    console.error(await failedPage.evaluate(() => ({ dialogs: [...document.querySelectorAll('[role=dialog]')].map(el => ({ text: el.textContent?.slice(0, 250), display: getComputedStyle(el).display })), messages: [...document.querySelectorAll('.el-message')].map(el => el.textContent), tabs: [...document.querySelectorAll('.code-document-tab')].map(el => el.textContent) })))
  }
  throw error
} finally {
  await browser?.close(); await server?.close(); await rm(temporary, { recursive: true, force: true })
}
