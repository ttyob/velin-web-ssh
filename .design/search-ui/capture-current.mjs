import { mkdir } from 'node:fs/promises'
import { chromium } from 'file:///www/wwwroot/webssh.dev/web/node_modules/playwright-core/index.mjs'

const base = process.env.SEARCH_SHOT_URL || 'http://127.0.0.1:5288'
const out = new URL('./', import.meta.url).pathname

const user = { id: 'u-admin', username: 'admin', role: 'admin', disabled: false }

const host = (id, name, address, groupName, tags, username, protocol = 'ssh') => ({
  id, name, address, protocol, port: 22, username, credentialID: 'cred-1', hasPassword: true,
  groupName, sortOrder: 0, tags, notes: '', initialDirectory: '',
  connectTimeout: 15, keepaliveInterval: 30, maxRetries: 2, terminalType: 'xterm-256color',
  sessionMode: 'tmux', jumpHostID: '', rdpMode: 'web', rdpQuality: 'crisp',
  rdpClipboard: true, rdpAudio: false, rdpDrive: false, status: 'online', latency: 18,
})

const hosts = [
  host('h1', '生产数据库', '10.24.8.16', '生产环境 / 华东 / 数据库', '生产,MySQL,P0', 'deploy'),
  host('h2', '生产应用 01', '10.24.8.21', '生产环境 / 华东 / 应用集群', '生产,Java,P0', 'ops'),
  host('h3', '生产应用 02', '10.24.8.22', '生产环境 / 华东 / 应用集群', '生产,Java,P1', 'ops'),
  host('h4', '生产缓存', '10.24.8.30', '生产环境 / 华东 / 中间件', '生产,Redis,P1', 'redis'),
  host('h5', '生产网关', '10.24.8.5', '生产环境 / 华东 / 入口', '生产,Nginx,P0', 'ops'),
  host('h6', '预发布数据库', '10.24.9.16', '预发布 / 数据', '预发布,MySQL', 'deploy'),
  host('h7', '预发布应用服务器', 'staging.internal.example.com', '预发布 / 应用集群', '预发布,K8s', 'ubuntu'),
  host('h8', '测试环境', '10.24.10.11', '测试', '测试,临时', 'tester'),
  host('h9', '跳板机', '10.24.0.2', '基础设施 / 入口', '堡垒机,P0', 'bastion'),
  host('h10', '构建服务器', '10.24.0.9', '基础设施 / CI', 'CI,Jenkins', 'ci'),
  host('h11', '日志服务器', '10.24.7.8', '监控 / 日志', '日志,ELK', 'logs'),
  host('h12', '演示大屏', '10.24.20.4', '演示', '演示,VNC', 'demo', 'vnc'),
]

const sessions = [
  { id: 's1', hostID: 'h1', name: '生产数据库 · deploy', status: 'attached', createdAt: new Date().toISOString(), updatedAt: new Date().toISOString() },
  { id: 's2', hostID: 'h2', name: '生产应用 01 · ops', status: 'detached', createdAt: new Date().toISOString(), updatedAt: new Date().toISOString() },
]

const webServices = [
  { id: 'w1', name: 'Grafana 监控', targetURL: 'http://10.24.7.20:3000', groupName: '监控', sortOrder: 0 },
  { id: 'w2', name: 'Jenkins', targetURL: 'http://10.24.0.9:8080', groupName: 'CI', sortOrder: 1 },
]

const routes = {
  '/api/auth/me': user,
  '/api/hosts': hosts,
  '/api/credentials': [{ id: 'cred-1', name: '默认密钥', username: 'deploy', type: 'key' }],
  '/api/sessions': sessions,
  '/api/workspace': { layout: { tabs: [], active: '' }, version: 1 },
  '/api/preferences': {},
  '/api/web-services': webServices,
  '/api/auth/lock-pin': { configured: false },
}

const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH || '/usr/bin/chromium',
  headless: true,
  args: ['--no-sandbox'],
})

try {
  const context = await browser.newContext({
    viewport: { width: 1440, height: 900 },
    deviceScaleFactor: 2,
    colorScheme: 'dark',
    locale: 'zh-CN',
  })
  const page = await context.newPage()
  const errors = []
  page.on('pageerror', error => errors.push(error.message))
  await page.route('**/api/**', async route => {
    const pathname = new URL(route.request().url()).pathname
    const body = routes[pathname] ?? {}
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) })
  })

  await page.goto(base + '/workspace')
  await page.waitForSelector('input[placeholder="搜索主机、分组或标签"]', { timeout: 15000 })
  await page.evaluate(() => document.fonts.ready)
  await page.waitForTimeout(700)
  await mkdir(out, { recursive: true })

  await page.screenshot({ path: out + 'current-workspace.png' })

  const search = page.locator('input[placeholder="搜索主机、分组或标签"]')
  await search.click()
  await search.fill('生产')
  await page.waitForTimeout(400)
  await page.screenshot({ path: out + 'current-search-hosts.png' })

  await search.fill('mysql')
  await page.waitForTimeout(400)
  await page.screenshot({ path: out + 'current-search-tags.png' })

  await search.fill('')
  await page.keyboard.press('Escape')
  await page.keyboard.press('Control+Shift+P')
  await page.waitForSelector('.palette', { timeout: 5000 })
  await page.locator('.palette input').fill('生产')
  await page.waitForTimeout(400)
  await page.screenshot({ path: out + 'current-palette.png' })

  await page.locator('.palette input').fill('10.24.8')
  await page.waitForTimeout(300)
  await page.screenshot({ path: out + 'current-palette-address.png' })

  if (errors.length) console.log('PAGE ERRORS: ' + errors.join(' | '))
  console.log('saved')
  await context.close()
} finally {
  await browser.close()
}
