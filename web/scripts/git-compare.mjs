import assert from 'node:assert/strict'
import { mkdtemp, readFile, writeFile, mkdir, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { createServer } from 'vite'
import { chromium } from 'playwright-core'

const repo = await mkdtemp(join(tmpdir(), 'velin-merge-'))
const file = 'complete file.txt'
const git = (...args) => execFileSync('git', ['-C', repo, ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] })
const digest = text => createHash('sha256').update(text).digest('hex')
const base = Array.from({ length: 320 }, (_, i) => `line ${i + 1}: unchanged`)
base[1] = 'long line ' + '0123456789'.repeat(220)
const ours = [...base], theirs = [...base]
for (const i of [11, 139, 269]) { ours[i] = `ours ${i}`; theirs[i] = `theirs ${i}` }
let server, browser
try {
  git('init', '-b', 'main'); git('config', 'user.email', 'test@example.invalid'); git('config', 'user.name', 'Merge test')
  await writeFile(join(repo, file), base.join('\n') + '\n'); git('add', '.'); git('commit', '-m', 'base'); git('branch', 'incoming')
  await writeFile(join(repo, file), ours.join('\n') + '\n'); git('commit', '-am', 'ours')
  git('switch', 'incoming'); await writeFile(join(repo, file), theirs.join('\n') + '\n'); git('commit', '-am', 'theirs'); git('switch', 'main')
  assert.throws(() => git('merge', '--no-edit', 'incoming'))
  let working = await readFile(join(repo, file), 'utf8')
  assert.equal((working.match(/^<<<<<<< /gm) || []).length, 3)
  const main = await readFile(new URL('../src/main.ts', import.meta.url), 'utf8')
  const styles = [...main.matchAll(/^import "([^"]+\.css)";/gm)].map(([, path]) => `import ${JSON.stringify(path.startsWith('./') ? '/src/' + path.slice(2) : path)}`).join('\n')
  const entry = `
import {createApp,h,ref,nextTick} from 'vue'
import ElementPlus from 'element-plus'
import {EditorView} from '@codemirror/view'
import Dialog from '/src/components/GitCompareDialog.vue'
import {parseMergeConflicts,joinConflictSides} from '/src/gitMerge.ts'
${styles}
const open=ref(true), merge=ref(true), saved=ref(0)
window.mergeHelpers={parseMergeConflicts,joinConflictSides}
window.compareTest={
 view(side){return EditorView.findFromDOM(document.querySelector('.git-code-pane.'+side+' .cm-editor'))},
 text(side){return this.view(side).state.doc.toString()},
 readonly(){return EditorView.findFromDOM(document.querySelector('.cm-merge-b')).state.doc.toString()},
 async compare(){open.value=false;await nextTick();merge.value=false;await nextTick();open.value=true},
 saved(){return saved.value},
}
createApp({render:()=>h(Dialog,{modelValue:open.value,'onUpdate:modelValue':v=>open.value=v,host:{id:'fixture'},repository:${JSON.stringify(repo)},change:{path:${JSON.stringify(file)},index:'U',worktree:'U'},merge:merge.value,aiConfigured:false,onSaved:()=>saved.value++})}).use(ElementPlus).mount('#app')
`
  server = await createServer({ root: fileURLToPath(new URL('..', import.meta.url)), server: { host: '127.0.0.1', port: 0, proxy: {} }, cacheDir: 'node_modules/.vite-git-compare', optimizeDeps: { esbuildOptions: { target: 'esnext' } }, plugins: [{ name: 'merge-test', resolveId: id => id === '/__compare.js' ? id : undefined, load: id => id === '/__compare.js' ? entry : undefined, configureServer(vite) { vite.middlewares.use('/__compare.html', (_, response) => { response.setHeader('Content-Type', 'text/html'); response.end('<div id="app"></div><script type="module" src="/__compare.js"></script>') }) } }] })
  await server.listen()
  browser = await chromium.launch({ ...(process.env.CHROMIUM_PATH ? { executablePath: process.env.CHROMIUM_PATH } : {}), args: ['--no-sandbox'] })
  const page = await browser.newPage({ viewport: { width: 1600, height: 1000 } })
  page.setDefaultTimeout(15000)
  const errors = []
  page.on('pageerror', error => errors.push(error.message))
  await page.route('**/api/**', async route => {
    const request = route.request(), url = new URL(request.url())
    let body = {}, status = 200
    try {
      if (url.pathname === '/api/csrf') body = { token: 'fixture-token' }
      else if (url.pathname.endsWith('/agent/git-text')) {
        const revision = url.searchParams.get('revision'), spec = revision === 'HEAD' ? `HEAD:${file}` : `:${revision}:${file}`
        try { body = { content: git('show', spec), exists: true } } catch { body = { content: '', exists: false } }
        if (url.searchParams.get('mode') === 'info') body = { exists: body.exists, size: Buffer.byteLength(body.content), kind: 'text' }
      } else if (url.pathname.endsWith('/agent/git-merge/stages')) {
        const output = git('ls-files', '--stage', '-z', '--', file).split('\0').filter(Boolean)
        const stage = number => {
          const record = output.find(value => value.endsWith(`\t${file}`) && value.trim().split(/\s+/)[2] === String(number))
          if (!record) return undefined
          const [mode, oid] = record.split(/\s+/)
          return { mode, oid }
        }
        const worktreeVersion = await (async () => {
          try { return git('hash-object', '--path', file, '--', join(repo, file)).trim() }
          catch { return '' }
        })()
        body = { stages: { base: stage(1), ours: stage(2), theirs: stage(3) }, fingerprint: digest(output.join('\0')), worktreeVersion }
      } else if (url.pathname.endsWith('/agent/git-merge/resolve')) {
        const input = JSON.parse(request.postData() || '{}')
        if (input.resolution === 'delete') { try { await rm(join(repo, input.path), { force: true }) } catch {} }
        else { await writeFile(join(repo, input.path), input.content || ''); }
        git('add', '--', input.path)
        body = { ok: true }
      } else if (url.pathname.includes('/sftp/')) {
        working = await readFile(join(repo, file), 'utf8')
        if (request.method() === 'PUT') {
          if (request.headers()['if-match'] !== `"${digest(working)}"`) { status = 409; body = { message: '远程文件已被其他操作修改' } }
          else { working = request.postData(); await writeFile(join(repo, file), working); body = { version: digest(working), bytes: Buffer.byteLength(working) } }
        } else body = url.searchParams.get('mode') === 'info' ? { exists: true, size: Buffer.byteLength(working), kind: 'text' } : { content: working, version: digest(working) }
      } else if (url.pathname.endsWith('/agent/command')) { git('add', '--', file); body = { success: true, output: '' } }
      else throw new Error(url.pathname)
    } catch (error) { status = 500; body = { message: error.message } }
    await route.fulfill({ status, json: body })
  })
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/__compare.html`)
  await page.locator('.git-code-pane.result .cm-content').waitFor()
  await page.waitForFunction(() => document.querySelectorAll('.git-code-pane .git-line-conflict').length > 0)
  assert.equal(await page.locator('.git-code-pane').count(), 3)
  assert.equal(await page.evaluate(() => window.compareTest.text('result')), working)
  assert.equal(await page.locator('.git-merge-head').count(), 3)
  assert.equal(await page.locator('.git-merge-sidebar').count(), 0)
  assert.equal(await page.locator('.git-merge-map-column').count(), 2)
  assert((await page.locator('.git-apply-arrow.is-left').count()) > 0, 'gutter apply arrows are rendered between panes')
  const content = page.locator('.git-code-pane.result .cm-content')
  assert.equal(await page.getByRole('button', { name: '保存并标记已解决', exact: true }).isDisabled(), true)
  await page.getByRole('button', { name: '直接编辑', exact: true }).click()
  await page.waitForFunction(() => document.querySelectorAll('.git-code-pane:not([style*="display: none"])').length === 1)
  assert(await content.isVisible(), 'manual focus mode exposes the editable final file')
  await content.click(); await page.keyboard.press('Control+Home'); await page.keyboard.type('manual mode edit\n')
  assert((await page.evaluate(() => window.compareTest.text('result'))).startsWith('manual mode edit\n'))
  // Enter lands as its own history event, so undo until the probe prefix is
  // gone instead of assuming one keystroke restores the whole document.
  for (let i = 0; i < 3 && (await page.evaluate(() => window.compareTest.text('result'))).startsWith('manual mode edit'); i++) await page.keyboard.press('Control+z')
  assert(!(await page.evaluate(() => window.compareTest.text('result'))).startsWith('manual mode edit'))
  await page.getByRole('button', { name: '返回三栏', exact: true }).click()
  await page.waitForFunction(() => document.querySelectorAll('.git-code-pane:not([style*="display: none"])').length === 3)
  console.log('manual final-file focus mode verified')
  const shots = fileURLToPath(new URL('../../.tmp/git-compare/', import.meta.url))
  await mkdir(shots, { recursive: true })
  await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
  const layout = await page.evaluate(() => {
    const body = document.querySelector('.git-full-compare-dialog .el-dialog__body')
    const pane = document.querySelector('.git-code-pane.result').getBoundingClientRect()
    const bar = document.querySelector('.git-conflict-bar').getBoundingClientRect()
    const actions = document.querySelector('.git-conflict-bar-actions').getBoundingClientRect()
    return {
      bodyFits: body.scrollHeight <= body.clientHeight + 1,
      barFits: bar.left >= pane.left - 1 && bar.right <= pane.right + 1,
      actionsFit: actions.left >= pane.left && actions.right <= pane.right + 1,
    }
  })
  assert(layout.bodyFits, 'merge dialog body must not scroll its title strip out of view')
  assert(layout.barFits && layout.actionsFit, 'conflict band and its actions stay within the result pane')
  assert.equal(await page.locator('.git-full-compare-hint').count(), 0)
  await page.screenshot({ path: join(shots, 'three-pane.png') })
  const parsed = await page.evaluate(() => window.mergeHelpers.parseMergeConflicts('keep\n<<<<<<<<<< ours\nleft\n|||||||||| base\nold\n==========\nright\n>>>>>>>>>> theirs\ntail'))
  assert.equal(parsed.length, 1); assert.equal(parsed[0].from, 5); assert.equal(parsed[0].left, 'left\n'); assert.equal(parsed[0].right, 'right\n')
  assert.equal(parsed[0].to, 'keep\n<<<<<<<<<< ours\nleft\n|||||||||| base\nold\n==========\nright\n>>>>>>>>>> theirs\n'.length)
  console.log('three-pane loaded')
  await page.getByRole('button', { name: /采用当前分支这一块/, exact: true }).first().click()
  await page.waitForFunction(() => (window.compareTest.text('result').match(/^<<<<<<< /gm) || []).length === 2)
  // Gutter buttons are virtualized, so step to the next conflict first; its
  // arrows then render next to the incoming lines.
  await page.getByRole('button', { name: '下一处', exact: true }).click()
  await page.waitForFunction(() => document.querySelectorAll('.git-apply-arrow.is-right').length > 0)
  assert((await page.evaluate(() => document.querySelector('.git-code-pane.right .cm-scroller').scrollTop)) > 0, '下一步 jumps the panes to the next conflict')
  await page.getByRole('button', { name: /采用传入分支这一块/, exact: true }).first().click()
  await page.waitForFunction(() => (window.compareTest.text('result').match(/^<<<<<<< /gm) || []).length === 1)
  await page.getByRole('button', { name: '两侧内容', exact: true }).click()
  await page.waitForFunction(() => !window.compareTest.text('result').includes('<<<<<<<'))
  const resolved = [...base]; resolved[11] = 'ours 11'; resolved[139] = 'theirs 139'; resolved[269] = 'ours 269\ntheirs 269'
  assert.equal(await page.evaluate(() => window.compareTest.text('result')), resolved.join('\n') + '\n')
  console.log('left/right/both selected')
  await content.click(); await page.keyboard.press('Control+Home'); await page.keyboard.type('outside reset edit\n')
  const beforeReset = await page.evaluate(() => window.compareTest.text('result'))
  await page.evaluate(() => {
    const view = window.compareTest.view('result')
    const at = view.state.doc.toString().indexOf('ours 269')
    view.dispatch({ selection: { anchor: at } })
  })
  await page.getByRole('button', { name: '重置', exact: true }).click()
  await page.waitForFunction(() => window.compareTest.text('result').includes('<<<<<<<'))
  const afterReset = await page.evaluate(() => window.compareTest.text('result'))
  assert(afterReset.startsWith('outside reset edit\n'))
  assert(afterReset.includes('ours 11') && afterReset.includes('theirs 139'), 'unrelated resolved blocks must survive reset')
  assert(afterReset.includes('=======') && afterReset.includes('>>>>>>>'), 'the selected conflict must be restored as markers')
  await page.getByRole('button', { name: '接受左侧', exact: true }).last().click()
  const afterUseLeft = await page.evaluate(() => window.compareTest.text('result'))
  await page.keyboard.press('Control+Home')
  for (let i = 0; i < 2; i++) await page.keyboard.press('Control+z')
  assert.equal(await page.evaluate(() => window.compareTest.text('result')), beforeReset, 'reset and conflict choice are undoable')
  await page.keyboard.press('Control+y')
  await page.keyboard.press('Control+y')
  assert.equal(await page.evaluate(() => window.compareTest.text('result')), afterUseLeft, 'reset and conflict choice are redoable')
  console.log('mapped conflict reset preserves unrelated edits')
  // Return to the exact resolved document used by the save assertions.
  await page.evaluate(expected => {
    const view = window.compareTest.view('result')
    view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: expected } })
  }, resolved.join('\n') + '\n')
  assert.equal(await page.evaluate(() => window.compareTest.text('result')), resolved.join('\n') + '\n')
  await content.click(); await page.keyboard.press('Control+Home'); await page.keyboard.type('// edited outside conflicts\n')
  await page.keyboard.press('Control+End'); await page.keyboard.type('// edited end\n')
  const expected = '// edited outside conflicts\n' + resolved.join('\n') + '\n// edited end\n'
  assert.equal(await page.evaluate(() => window.compareTest.text('result')), expected)
  await page.keyboard.press('Control+z')
  assert.notEqual(await page.evaluate(() => window.compareTest.text('result')), expected)
  await page.keyboard.press('Control+y')
  assert.equal(await page.evaluate(() => window.compareTest.text('result')), expected)
  console.log('whole file edited; undo/redo preserved')
  const vertical = page.getByRole('scrollbar', { name: '全局纵向滚动条' })
  await vertical.focus(); await page.keyboard.press('Home')
  const vr = await vertical.boundingBox()
  await page.mouse.move(vr.x + vr.width / 2, vr.y + 25); await page.mouse.down(); await page.mouse.move(vr.x + vr.width / 2, vr.y + vr.height * .7, { steps: 12 }); await page.mouse.up()
  await page.waitForFunction(() => [...document.querySelectorAll('.git-code-pane .cm-scroller')].every(el => el.scrollTop > 500))
  console.log('vertical dragged')
  const horizontal = page.getByRole('scrollbar', { name: '全局横向滚动条' })
  await horizontal.focus(); await page.keyboard.press('Home')
  const hr = await horizontal.boundingBox()
  await page.mouse.move(hr.x + 40, hr.y + hr.height / 2); await page.mouse.down(); await page.mouse.move(hr.x + 700, hr.y + hr.height / 2, { steps: 14 }); await page.mouse.up()
  await page.waitForFunction(() => [...document.querySelectorAll('.git-code-pane .cm-scroller')].every(el => el.scrollLeft > 50))
  console.log('horizontal dragged')
  await page.getByRole('button', { name: '保存完整文件', exact: true }).click()
  await page.waitForFunction(() => window.compareTest.saved() === 1)
  assert.equal(await readFile(join(repo, file), 'utf8'), expected)
  await writeFile(join(repo, file), expected + 'external writer\n')
  await page.getByRole('button', { name: '保存完整文件', exact: true }).click()
  await page.getByText('远程文件已被其他操作修改', { exact: true }).waitFor()
  assert.equal(await readFile(join(repo, file), 'utf8'), expected + 'external writer\n')
  await writeFile(join(repo, file), expected)
  await page.getByRole('button', { name: '保存并标记已解决', exact: true }).click()
  await page.waitForFunction(() => window.compareTest.saved() === 2)
  assert.equal(git('ls-files', '-u'), ''); assert.equal(git('show', `:${file}`), expected)
  await page.evaluate(() => window.compareTest.compare())
  await page.locator('.code-diff-dialog .cm-mergeView').waitFor()
  assert.equal(await page.getByRole('dialog', { name: `文件变更对比 · ${file}`, exact: true }).count(), 1)
  assert.equal(await page.locator('.git-full-compare-dialog').count(), 0)
  assert.equal(await page.locator('.code-diff-dialog .el-dialog__footer').count(), 0)
  assert.equal(await page.locator('.code-diff-dialog .el-dialog__body').evaluate(el => getComputedStyle(el).padding), '0px')
  assert.equal(await page.evaluate(() => window.compareTest.readonly()), expected)
  assert.equal(await page.locator('.code-diff-dialog .cm-content[contenteditable="true"]').count(), 0)
  assert(await page.locator('.code-diff-dialog .cm-collapsedLines').count() > 0)
  await page.getByRole('button', { name: '折叠未修改代码', exact: true }).click()
  assert(await page.locator('.code-diff-dialog .cm-mergeView').evaluate(el => el.scrollHeight > el.clientHeight * 2))
  assert.equal(await page.locator('.code-diff-dialog .cm-changedText').count(), 0)
  const diffHorizontal = page.getByLabel('代码横向滚动', { exact: true })
  await diffHorizontal.waitFor()
  const dr = await diffHorizontal.boundingBox()
  await page.mouse.move(dr.x + 30, dr.y + dr.height / 2); await page.mouse.down(); await page.mouse.move(dr.x + 500, dr.y + dr.height / 2, { steps: 12 }); await page.mouse.up()
  await page.waitForFunction(() => [...document.querySelectorAll('.cm-mergeViewEditor .cm-scroller')].every(el => el.scrollLeft > 100))
  await page.locator('.cm-mergeView').evaluate(el => { el.scrollTop = 2000 })
  await page.waitForFunction(() => document.querySelector('.cm-mergeView').scrollTop > 1500)
  assert(await diffHorizontal.isVisible())
  assert(Number(await diffHorizontal.getAttribute('aria-valuenow')) > 100)
  await diffHorizontal.focus(); await page.keyboard.press('Home')
  await page.locator('.cm-mergeView').evaluate(el => { el.scrollTop = 0 })
  await page.screenshot({ path: join(shots, 'two-pane.png') })
  assert.deepEqual(errors, [])
  console.log('PASS: real Git conflicts; left/right/both; edit outside conflicts and undo; full save/stage; concurrent write protection; global scrollbar dragging; shared read-only comparison dialog')
} finally { await browser?.close(); await server?.close(); await rm(repo, { recursive: true, force: true }) }
