import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import { createServer } from 'vite'
import { chromium } from 'playwright-core'

const main = await readFile(new URL('../src/main.ts', import.meta.url), 'utf8')
const styles = [...main.matchAll(/^import "([^"]+\.css)";/gm)]
  .map(([, path]) => `import ${JSON.stringify(path.startsWith('./') ? '/src/' + path.slice(2) : path)}`)
  .join('\n')
const entry = `
import { createApp, h, ref } from 'vue'
import ElementPlus from 'element-plus'
import AgentDialog from '/src/components/AgentDialog.vue'
import { applyAccent, applyInterfaceTheme } from '/src/themePresets.ts'
${styles}
applyAccent('#5b8cff')
applyInterfaceTheme('dark')
const nativeSetTimeout = window.setTimeout.bind(window)
window.setTimeout = (handler, timeout = 0, ...args) => nativeSetTimeout(handler, timeout >= 60000 ? 300 : timeout, ...args)
const open = ref(false), suspended = ref(false)
window.agentHarness = {
  open() { open.value = true },
  suspend(value) { suspended.value = value },
  theme(value) { applyInterfaceTheme(value) },
}
createApp({ render: () => h('main', [
  h('button', { id: 'outside', style: 'position:fixed;top:0;left:0' }, 'Outside Agent'),
  h('input', { id: 'outside-input', 'aria-label': 'Outside input', style: 'position:fixed;top:24px;left:0;width:90px' }),
  h(AgentDialog, {
    modelValue: open.value,
    'onUpdate:modelValue': value => { open.value = value },
    suspended: suspended.value,
    host: { id: 'approval-host', name: '测试主机', address: 'test.invalid', username: 'dev', credentialID: 'saved' },
  }),
]) }).use(ElementPlus).mount('#app')
`
const server = await createServer({
  root: fileURLToPath(new URL('..', import.meta.url)),
  server: { host: '127.0.0.1', port: 0, proxy: {} },
  optimizeDeps: { esbuildOptions: { target: 'esnext' } },
  plugins: [{
    name: 'agent-approval-fixture',
    resolveId(id) { if (id === '/__agent_approval__.js') return id },
    load(id) { if (id === '/__agent_approval__.js') return entry },
    configureServer(vite) {
      vite.middlewares.use('/__agent_approval__.html', (_req, res) => {
        res.setHeader('Content-Type', 'text/html')
        res.end('<div id="app"></div><script type="module" src="/__agent_approval__.js"></script>')
      })
    },
  }],
})

let browser
try {
  await server.listen()
  browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || '/usr/bin/chromium', args: ['--no-sandbox'] })
  for (const viewport of [{ width: 1440, height: 900 }, { width: 390, height: 780 }]) {
    const context = await browser.newContext({ viewport })
    const page = await context.newPage()
    const errors = [], requests = [], approvals = [], cancellations = []
    page.on('pageerror', error => errors.push(error.message))
    await page.route('**/api/**', route => {
      const path = new URL(route.request().url()).pathname
      const json = path === '/api/csrf' ? { token: 'test' }
        : path === '/api/agent/models' ? { models: [{ id: 'fixture-model' }], defaultModel: 'fixture-model' }
        : { state: 'connected', aiConfigured: true, model: 'fixture-model' }
      return route.fulfill({ json })
    })
    await page.routeWebSocket('**/ws/hosts/*/agent', socket => {
      socket.send(JSON.stringify({ type: 'ready', taskLoop: true }))
      const runs = new Map()
      const event = (requestID, task) => socket.send(JSON.stringify({ type: 'task', requestID, task }))
      const finish = (id, state = 'completed') => socket.send(JSON.stringify({ type: 'done', requestID: id, run: {
        state, message: state === 'completed' ? '任务完成' : state === 'waiting_input' ? '请提供端口' : '请核查远端状态', verification: state === 'completed' ? '检查返回 healthy' : '',
        history: [{ role: 'user', content: 'original task' }, { role: 'assistant', content: '任务完成' }],
      } }))
      const command = { id: 'step-1', command: 'echo example > file', reason: '保存示例', requiresApproval: true }
      socket.onMessage(raw => {
        const request = JSON.parse(String(raw)); requests.push(request)
        if (request.type === 'run') {
          const prompt = request.messages.at(-1).content
          runs.set(request.requestID, prompt)
          event(request.requestID, { type: 'assistant_start', state: 'running' })
          event(request.requestID, { type: 'assistant_delta', delta: '接下来检查并继续处理' })
          event(request.requestID, { type: 'assistant_end', response: { message: '接下来检查并继续处理' } })
          if (prompt === '多轮任务') {
            for (const [id, cmd] of [['step-1', 'inspect'], ['step-2', 'verify']]) {
              const c = { ...command, id, command: cmd }
              event(request.requestID, { type: 'command_start', command: c, state: 'executing' })
              event(request.requestID, { type: 'command_delta', command: c, delta: 'output' })
              event(request.requestID, { type: 'command_end', command: c, output: 'healthy', success: true })
            }
            finish(request.requestID)
          } else if (prompt === '需要补充端口') {
            finish(request.requestID, 'waiting_input')
          } else if (prompt === '8080') {
            assert(request.goal.includes('需要补充端口') && request.goal.includes('8080'), 'clarification must preserve the original task goal')
            finish(request.requestID)
          } else if (prompt === '断线任务') {
            event(request.requestID, { type: 'command_start', state: 'executing', command })
            setTimeout(() => socket.close(), 30)
          } else if (prompt === '结果未知') {
            event(request.requestID, { type: 'command_start', state: 'executing', command })
            event(request.requestID, { type: 'command_end', command, output: 'SSH disconnected', success: false })
            finish(request.requestID, 'needs_check')
          } else {
            event(request.requestID, { type: 'approval', state: 'awaiting_approval', command })
          }
        } else if (request.type === 'approve') {
          approvals.push(request)
          assert.equal(request.commandID, command.id)
          if (request.approved) {
            event(request.requestID, { type: 'command_start', state: 'executing', command })
            event(request.requestID, { type: 'command_end', command, output: 'saved', success: true })
          }
          finish(request.requestID)
        } else if (request.type === 'cancel') {
          cancellations.push(request)
        }
      })
    })
    await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/__agent_approval__.html`)
    await page.evaluate(() => window.agentHarness.open())
    const dialog = page.getByRole('dialog', { name: '后台 Agent · 测试主机', exact: true })
    const input = dialog.getByPlaceholder('输入要在主机上完成的任务')
    const status = dialog.locator('.agent-task-status')
    const approval = dialog.getByRole('region', { name: '需要确认执行', exact: true })
    await input.waitFor()
    const submit = async text => { await input.fill(text); await input.press('Enter') }
    await submit('多轮任务')
    await page.waitForFunction(() => document.querySelector('.agent-task-status')?.dataset.state === 'completed')
    assert.equal(requests.filter(r => r.type === 'run').length, 1)
    assert.equal(requests.filter(r => r.type === 'chat' || r.type === 'command').length, 0, 'server owns continuation and command execution')
    assert.equal(await dialog.locator('.agent-result-summary').count(), 2)
    assert((await dialog.innerText()).includes('验证：检查返回 healthy'))

    await submit('需要补充端口')
    await page.waitForFunction(() => document.querySelector('.agent-task-status')?.dataset.state === 'waiting_input')
    await submit('8080')
    await page.waitForFunction(() => document.querySelector('.agent-task-status')?.dataset.state === 'completed')

    await submit('审批任务')
    await approval.waitFor()
    assert.equal(approvals.length, 0)
    assert.equal(await input.isDisabled(), true)
    await approval.getByRole('button', { name: '确认执行', exact: true }).click()
    await page.waitForFunction(() => document.querySelector('.agent-task-status')?.dataset.state === 'completed')
    assert.equal(approvals.length, 1)
    assert.equal(approvals[0].approved, true)

    await submit('拒绝任务')
    await approval.waitFor()
    await approval.getByRole('button', { name: '取消', exact: true }).click()
    await page.waitForFunction(() => document.querySelector('.agent-task-status')?.dataset.state === 'completed')
    assert.equal(approvals.at(-1).approved, false)

    await submit('停止任务')
    await approval.waitFor()
    await dialog.getByRole('button', { name: '停止任务', exact: true }).click()
    await page.waitForFunction(() => document.querySelector('.agent-task-status')?.dataset.state === 'stopped')
    assert.equal(cancellations.length, 1)
    await approval.waitFor({ state: 'hidden' })

    await submit('结果未知')
    await page.waitForFunction(() => document.querySelector('.agent-task-status')?.dataset.state === 'needs_check')
    const count = requests.filter(r => r.type === 'run').length
    await submit('断线任务')
    await page.waitForFunction(() => document.querySelector('.agent-task-status')?.dataset.state === 'interrupted')
    assert.equal(requests.filter(r => r.type === 'run').length, count + 1, 'lost command result is not automatically retried')
    const persisted = await page.evaluate(() => JSON.parse(localStorage.getItem('velin-agent-conversations:approval-host'))[0])
    assert.equal(persisted.taskState, 'interrupted')
    assert.deepEqual(persisted.proposals, [])
    const beforeReload = requests.length
    await page.reload()
    await page.evaluate(() => window.agentHarness.open())
    await page.waitForFunction(() => document.querySelector('.agent-task-status')?.dataset.state === 'interrupted')
    assert.equal(requests.length, beforeReload, 'reopening interrupted history must not replay commands')
    assert.deepEqual(errors, [])
    await context.close()
  }
  console.log('Agent server loop UI passed: desktop/mobile, continuation, approval, rejection, stop, unknown result and disconnect')
} finally {
  await browser?.close()
  await server.close()
}
