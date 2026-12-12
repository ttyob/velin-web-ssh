import assert from 'node:assert/strict'
import { mkdir, readFile } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import { createServer } from 'vite'
import { chromium } from 'playwright-core'

// Use the real Agent and transport with isolated API/WebSocket peers. No SSH
// commands leave this browser fixture.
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
const commands = [
  { id: 'first', command: "printf '%s\\n' ready > /tmp/agent-approval-example", reason: '写入示例文件，需要确认后执行', requiresApproval: true },
  { id: 'second', command: Array.from({ length: 24 }, (_, i) => `printf '%s\\n' '${i}: ${'long command content '.repeat(10)}'`).join('\n'), reason: '检查较长命令的换行与滚动', requiresApproval: true },
]
const permissionCommands = {
  always: { id: 'permission-always', command: "printf '%s\\n' permission-always-safe", reason: '安全命令也应遵循每次询问', requiresApproval: false },
  dangerous: { id: 'permission-dangerous', command: "printf '%s\\n' permission-dangerous-safe", reason: '危险询问模式应自动执行安全命令', requiresApproval: false },
  all: { id: 'permission-all', command: "printf '%s\\n' permission-all-risky", reason: '全部允许模式应自动执行全部命令', requiresApproval: true },
}
const pendingAnalysisLead = '我会先检查当前状态。'
const pendingAnalysis = pendingAnalysisLead + '\n\n' + '任务说明\n\n'.repeat(40)
const artifacts = new URL('../../.tmp/agent-approval/', import.meta.url)
await mkdir(artifacts, { recursive: true })
let browser
try {
  await server.listen()
  browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || '/usr/bin/chromium', args: ['--no-sandbox'] })
  for (const [name, viewport] of [['desktop', { width: 1440, height: 900 }], ['mobile', { width: 390, height: 780 }]]) {
    const context = await browser.newContext({ viewport })
    const page = await context.newPage()
    const errors = [], protocolErrors = [], chats = [], executions = []
    page.on('pageerror', error => errors.push(error.message))
    await page.route('**/api/**', route => {
      const path = new URL(route.request().url()).pathname
      let json = {}
      if (path === '/api/csrf') json = { token: 'approval-fixture' }
      if (path.endsWith('/agent')) json = { state: 'connected', aiConfigured: true, model: 'fixture-model' }
      if (path === '/api/agent/models') json = { models: [{ id: 'fixture-model', contextWindow: 128000 }], defaultModel: 'fixture-model' }
      return route.fulfill({ json })
    })
    await page.routeWebSocket('**/ws/hosts/*/agent', socket => {
      socket.send(JSON.stringify({ type: 'ready' }))
      socket.onMessage(raw => {
        const request = JSON.parse(String(raw))
        if (request.type === 'chat') {
          chats.push(request)
          const history = Array.isArray(request.messages) ? request.messages : []
          if (history[0]?.role !== 'user' || history.at(-1)?.role !== 'user' || history.some((message, index) => index > 0 && message.role === history[index - 1].role)) protocolErrors.push('history roles are not normalized')
          if (history.some(message => typeof message.content !== 'string' || !message.content.trim() || Buffer.byteLength(message.content) > 32000)) protocolErrors.push('history contains invalid content')
          const latestUser = [...(request.messages || [])].reverse().find(message => message.role === 'user')?.content || ''
          let response = { message: '已收到补充说明。', commands: [], model: 'fixture-model' }
          if (latestUser.includes('部署示例任务')) {
            response = { message: '', commands, model: 'fixture-model' }
            socket.send(JSON.stringify({ type: 'delta', requestID: request.requestID, delta: pendingAnalysis }))
          } else if (latestUser.includes('权限测试：每次询问')) {
            response = { message: '安全命令等待确认。', commands: [permissionCommands.always], model: 'fixture-model' }
          } else if (latestUser.includes('权限测试：危险询问')) {
            response = { message: '安全命令直接执行。', commands: [permissionCommands.dangerous], model: 'fixture-model' }
          } else if (latestUser.includes('权限测试：全部允许')) {
            response = { message: '危险命令直接执行。', commands: [permissionCommands.all], model: 'fixture-model' }
          } else if (latestUser.trim().endsWith('错误后重试')) {
            response = { message: '错误后重试成功。', commands: [], model: 'fixture-model' }
          } else if (latestUser.trim().endsWith('超时后重试')) {
            response = { message: '超时后重试成功。', commands: [], model: 'fixture-model' }
          } else if (latestUser.trim().endsWith('模拟无响应')) {
            return
          } else if (latestUser.trim().endsWith('触发错误')) {
            socket.send(JSON.stringify({ type: 'error', requestID: request.requestID, code: 'invalid_request', message: '参数错误' }))
            return
          }
          socket.send(JSON.stringify({ type: 'done', requestID: request.requestID, response: {
            ...response,
          } }))
        } else if (request.type === 'command') {
          executions.push(request.command)
          socket.send(JSON.stringify({ type: 'done', requestID: request.requestID, success: true, output: 'fixture result' }))
        }
      })
    })
    await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/__agent_approval__.html`)
    await page.evaluate(() => localStorage.setItem('velin-agent-conversations:approval-host', JSON.stringify([{
      id: 'seeded-corrupt-history', title: '损坏历史恢复', updatedAt: new Date().toISOString(), messages: [], proposals: [],
      history: [
        { role: 'assistant', content: 'leading response' },
        { role: 'user', content: '' },
        { role: 'user', content: `${'x'.repeat(40000)}\n保留的任务尾部` },
        { role: 'invalid', content: 'skip me' },
      ],
    }])))
    await page.evaluate(() => window.agentHarness.open())
    const agent = page.getByRole('dialog', { name: '后台 Agent · 测试主机', exact: true })
    const input = agent.getByPlaceholder('输入要在主机上完成的任务')
    const approval = agent.getByRole('region', { name: '需要确认执行', exact: true })
    const permissionSelect = agent.locator('.agent-permission-control .el-select')
    await permissionSelect.getByText('危险询问', { exact: true }).waitFor()
    await input.fill('部署示例任务')
    await input.press('Enter')
    await approval.waitFor()
    await page.waitForFunction(text => document.querySelector('.agent-chat-log')?.textContent.includes(text), pendingAnalysisLead)
    assert(await approval.evaluate(element => !element.contains(document.activeElement)), 'a proposal must not move focus to an approval button')
    assert.equal(await page.locator('.agent-command-approval-layer').count(), 0)

    const fits = async () => {
      const [bar, composer, window] = await Promise.all([
        approval.boundingBox(), agent.locator('.agent-chat-input').boundingBox(), agent.boundingBox(),
      ])
      assert(bar.x >= window.x && bar.x + bar.width <= window.x + window.width, `${name}: confirmation stays inside the Agent`)
      assert(bar.y >= window.y && bar.y + bar.height <= composer.y, `${name}: confirmation floats above the input`)
      assert(bar.height < window.height / 2, `${name}: confirmation stays compact`)
      assert(await approval.evaluate(element => element.scrollWidth <= element.clientWidth + 1), 'long commands must not widen the confirmation')
    }
    await fits()
    await page.screenshot({ path: new URL(`${name}-pending.png`, artifacts).pathname })

    // A click inside or outside the Agent, unrelated Enter, and Escape must
    // preserve the pending command without approving or cancelling it.
    if (name === 'desktop') {
      await page.locator('#outside').click()
      await page.locator('#outside-input').press('Enter')
      await page.locator('#outside-input').press('Escape')
    }
    await agent.locator('.agent-window-title').click()
    await input.press('Escape')
    assert.equal(await approval.locator('pre').innerText(), commands[0].command)
    assert.deepEqual(executions, [])
    await input.fill('补充说明，不执行待确认命令')
    await input.press('Enter')
    await page.waitForFunction(() => document.querySelector('.agent-chat-log')?.textContent.includes('已收到补充说明'))
    assert.equal(chats.length, 2)
    assert.deepEqual(executions, [], 'Enter in the draft must send a message, never approve a command')

    // Suspended Agent windows must not respond to keys on the active page.
    await page.evaluate(() => window.agentHarness.suspend(true))
    await page.locator('#outside-input').press('Enter')
    assert.deepEqual(executions, [])
    await page.evaluate(() => window.agentHarness.suspend(false))
    await approval.waitFor()
    await approval.getByRole('button', { name: '确认执行', exact: true }).click()
    await page.waitForFunction(() => document.querySelector('.agent-command-approval pre')?.textContent.startsWith("printf '%s\\n' '0:"))
    assert.deepEqual(executions, [commands[0].command], 'only the explicitly confirmed command executes')
    await fits()

    await page.evaluate(() => { document.querySelector('.agent-window-body').scrollTop = 0 })
    await fits()
    await page.evaluate(() => window.agentHarness.theme('light'))
    await page.screenshot({ path: new URL(`${name}-long-command.png`, artifacts).pathname })
    await approval.getByRole('button', { name: '取消', exact: true }).click()
    await approval.waitFor({ state: 'hidden' })
    assert.deepEqual(executions, [commands[0].command], 'cancelling the next command must not execute it')

    const selectPermission = async label => {
      await page.waitForFunction(() => !document.querySelector('.agent-permission-control .el-select__wrapper')?.classList.contains('is-disabled'))
      await permissionSelect.click()
      const option = page.locator('.agent-permission-select-popper .el-select-dropdown__item').filter({ hasText: label })
      await option.waitFor()
      await option.click()
      await permissionSelect.getByText(label, { exact: true }).waitFor()
    }
    const waitForCommandResult = command => page.waitForFunction(value => [...document.querySelectorAll('.agent-result-command')].some(element => element.textContent?.includes(value)), command).catch(error => { console.error(JSON.stringify({ viewport: name, command, executions, chats }, null, 2)); throw error })

    await selectPermission('每次询问')
    await input.fill('权限测试：每次询问')
    await input.press('Enter')
    await approval.waitFor()
    assert.equal(await approval.locator('pre').innerText(), permissionCommands.always.command)
    assert(!executions.includes(permissionCommands.always.command), 'every-command mode must not auto-execute safe commands')
    await selectPermission('危险询问')
    await waitForCommandResult(permissionCommands.always.command)
    await approval.waitFor({ state: 'hidden' })
    assert(executions.includes(permissionCommands.always.command), 'danger-only mode must release pending safe commands')
    await input.fill('权限测试：危险询问')
    await input.press('Enter')
    await waitForCommandResult(permissionCommands.dangerous.command)
    assert(executions.includes(permissionCommands.dangerous.command), 'danger-only mode must auto-execute new safe commands')

    await selectPermission('全部允许')
    await page.waitForFunction(() => JSON.parse(localStorage.getItem('velin-agent-preferences:approval-host') || '{}').permissionLevel === 'all')
    await input.fill('权限测试：全部允许')
    await input.press('Enter')
    await waitForCommandResult(permissionCommands.all.command)
    assert.equal(await approval.count(), 0, 'allow-all mode must auto-execute dangerous commands')
    assert(executions.includes(permissionCommands.all.command))
    assert.deepEqual(executions, [commands[0].command, permissionCommands.always.command, permissionCommands.dangerous.command, permissionCommands.all.command])

    await input.fill('触发错误')
    await input.press('Enter')
    await page.waitForFunction(() => document.body.textContent?.includes('参数错误'))
    await input.fill('错误后重试')
    await input.press('Enter')
    await page.waitForFunction(() => document.querySelector('.agent-chat-log')?.textContent.includes('错误后重试成功'))

    await input.fill('模拟无响应')
    await input.press('Enter')
    await page.waitForFunction(() => document.body.textContent?.includes('超过 3 分钟未返回数据'))
    await input.fill('超时后重试')
    await input.press('Enter')
    await page.waitForFunction(() => document.querySelector('.agent-chat-log')?.textContent.includes('超时后重试成功'))
    assert.deepEqual(protocolErrors, [], 'chat history must stay normalized after failures')
    assert.deepEqual(errors, [])
    await context.close()
    console.log(`${name}: inline approval, permission levels, history recovery, request timeout, retries, outside clicks, draft Enter, suspension, queue, long commands and cancellation passed`)
  }
} finally {
  await browser?.close()
  await server.close()
}
