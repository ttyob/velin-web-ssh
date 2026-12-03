import { mkdir } from 'node:fs/promises'
import { chromium } from 'file:///www/wwwroot/webssh.dev/web/node_modules/playwright-core/index.mjs'

const base = process.env.SHOT_URL || 'http://127.0.0.1:5288'
const outDir = process.env.SHOT_OUT || '/www/wwwroot/webssh.dev/.design/readme/out'
const only = process.argv.slice(2)
const want = (name) => !only.length || only.includes(name)

const now = '2026-12-02T11:30:00Z'
const user = { id: 'u-admin', username: 'admin', role: 'admin', disabled: false }

const host = (id, name, address, groupName, tags, username, protocol = 'ssh') => ({
  id, name, address, protocol, port: 22, username, credentialID: 'cred-1', hasPassword: true,
  groupName, sortOrder: 0, tags, notes: '', initialDirectory: '',
  connectTimeout: 15, keepaliveInterval: 30, maxRetries: 2, terminalType: 'xterm-256color',
  sessionMode: 'tmux', jumpHostID: '', rdpMode: 'web', rdpQuality: 'crisp',
  rdpClipboard: true, rdpAudio: false, rdpDrive: false, status: 'online', latency: 16,
})

const hosts = [
  host('h1', '生产数据库', '10.24.8.16', '生产环境 / 华东 / 数据库', '生产,MySQL,P0', 'deploy'),
  host('h2', '生产应用 01', '10.24.8.21', '生产环境 / 华东 / 应用集群', '生产,Java,P0', 'ops'),
  host('h3', '生产应用 02', '10.24.8.22', '生产环境 / 华东 / 应用集群', '生产,Java,P1', 'ops'),
  host('h4', '生产缓存', '10.24.8.30', '生产环境 / 华东 / 中间件', '生产,Redis,P1', 'redis'),
  host('h5', '生产网关', '10.24.8.5', '生产环境 / 华东 / 入口', '生产,Nginx,P0', 'ops'),
  host('h6', '预发布数据库', '10.24.9.16', '预发布 / 数据', '预发布,MySQL', 'deploy'),
  host('h7', '预发布应用', '10.24.9.21', '预发布 / 应用集群', '预发布,K8s', 'ubuntu'),
  host('h8', '跳板机', '10.24.0.2', '基础设施 / 入口', '堡垒机,P0', 'bastion'),
  host('h9', '构建服务器', '10.24.0.9', '基础设施 / CI', 'CI,Jenkins', 'ci'),
  host('h10', '日志服务器', '10.24.7.8', '监控 / 日志', '日志,ELK', 'logs'),
]

// SFTP 直接落在组件目录，截图聚焦文件列表与传输面板。
hosts[0].initialDirectory = '/srv/velin/web/src/components'

const webServices = [
  { id: 'w1', name: 'Grafana 监控', targetURL: 'http://10.24.7.20:3000', groupName: '监控', sortOrder: 0 },
  { id: 'w2', name: 'Jenkins', targetURL: 'http://10.24.0.9:8080', groupName: 'CI', sortOrder: 1 },
]

const credentials = [{ id: 'cred-1', name: '默认密钥', username: 'deploy', type: 'key' }]

let sessionSeq = 0
const sessionFor = (hostID) => {
  sessionSeq += 1
  const target = hosts.find((item) => item.id === hostID) || hosts[0]
  return {
    id: 'sess-' + sessionSeq, hostID, name: target.name, status: 'attached',
    sessionMode: 'tmux', createdAt: now, updatedAt: now,
  }
}

const entry = (path, directory, size, modifiedAt) => ({
  name: path.split('/').filter(Boolean).at(-1), path, directory,
  symlink: false, size, mode: directory ? 'drwxr-xr-x' : '-rw-r--r--', modifiedAt,
})

const projectFiles = [
  entry('/srv/velin/cmd', true, 4096, '2026-11-28T14:02:00Z'),
  entry('/srv/velin/docs', true, 4096, '2026-12-01T10:14:00Z'),
  entry('/srv/velin/internal', true, 4096, '2026-12-02T08:40:00Z'),
  entry('/srv/velin/web', true, 4096, '2026-12-02T09:12:00Z'),
  entry('/srv/velin/compose.yaml', false, 1752, '2026-10-30T14:48:00Z'),
  entry('/srv/velin/go.mod', false, 7063, '2026-11-30T09:35:00Z'),
  entry('/srv/velin/README.md', false, 3954, '2026-11-28T17:11:00Z'),
  entry('/srv/velin/install.sh', false, 4414, '2026-11-28T16:42:00Z'),
]

const webFiles = [
  entry('/srv/velin/web/src', true, 4096, '2026-12-02T09:12:00Z'),
  entry('/srv/velin/web/index.html', false, 812, '2026-10-30T11:20:00Z'),
  entry('/srv/velin/web/package.json', false, 2874, '2026-11-28T16:42:00Z'),
  entry('/srv/velin/web/vite.config.ts', false, 1024, '2026-10-30T11:20:00Z'),
]

const componentsFiles = [
  entry('/srv/velin/web/src/components/CodeWorkspace.vue', false, 96384, '2026-12-02T09:12:00Z'),
  entry('/srv/velin/web/src/components/FileManagerDialog.vue', false, 31872, '2026-12-01T20:41:00Z'),
  entry('/srv/velin/web/src/components/RemoteFileTree.vue', false, 22140, '2026-12-01T18:06:00Z'),
  entry('/srv/velin/web/src/components/GitSurface.vue', false, 45208, '2026-12-02T08:58:00Z'),
  entry('/srv/velin/web/src/components/TerminalPane.vue', false, 74102, '2026-12-02T09:02:00Z'),
  entry('/srv/velin/web/src/components/WorkspaceSidebar.vue', false, 12840, '2026-12-02T09:12:00Z'),
  entry('/srv/velin/web/src/components/styles-code-workspace.css', false, 18760, '2026-12-02T07:34:00Z'),
]

const rootFiles = [
  entry('/etc', true, 4096, '2026-11-20T08:00:00Z'),
  entry('/home', true, 4096, '2026-11-24T08:00:00Z'),
  entry('/opt', true, 4096, '2026-10-30T12:00:00Z'),
  entry('/srv', true, 4096, '2026-12-02T09:12:00Z'),
  entry('/var', true, 4096, '2026-12-02T06:00:00Z'),
]

const srvFiles = [
  entry('/srv/backups', true, 4096, '2026-12-02T03:00:00Z'),
  entry('/srv/logs', true, 4096, '2026-12-02T09:00:00Z'),
  entry('/srv/velin', true, 4096, '2026-12-02T09:12:00Z'),
]

const fileListings = new Map([
  ['/', rootFiles],
  ['/srv', srvFiles],
  ['/srv/velin', projectFiles],
  ['/srv/velin/web', webFiles],
  ['/srv/velin/web/src', [entry('/srv/velin/web/src/components', true, 4096, '2026-12-02T09:12:00Z'), entry('/srv/velin/web/src/views', true, 4096, '2026-12-02T08:20:00Z'), entry('/srv/velin/web/src/main.ts', false, 512, '2026-10-30T11:20:00Z'), entry('/srv/velin/web/src/styles.css', false, 24180, '2026-12-01T16:22:00Z')]],
  ['/srv/velin/web/src/components', componentsFiles],
])

const vueFile = [
  '<script setup lang="ts">',
  'import { computed, ref } from "vue";',
  'import { Search, Server, FolderOpen, TerminalSquare } from "@lucide/vue";',
  'import type { Host } from "../types";',
  '',
  'const props = defineProps<{ hosts: Host[]; activeID?: string }>();',
  'const emit = defineEmits<{ connect: [Host]; files: [Host] }>();',
  '',
  'const query = ref("");',
  'const visible = computed(() => {',
  '  const needle = query.value.trim().toLowerCase();',
  '  if (!needle) return props.hosts;',
  '  return props.hosts.filter((host) =>',
  '    [host.name, host.address, host.groupName, host.tags]',
  '      .join(" ")',
  '      .toLowerCase()',
  '      .includes(needle),',
  '  );',
  '});',
  '</script>',
  '',
  '<template>',
  '  <aside class="workspace-sidebar">',
  '    <header class="sidebar-search">',
  '      <Search :size="15" />',
  '      <input v-model="query" placeholder="搜索主机、分组或标签" />',
  '    </header>',
  '',
  '    <ul class="host-list">',
  '      <li v-for="host in visible" :key="host.id" class="host-row">',
  '        <Server :size="15" class="host-icon" />',
  '        <button class="host-copy" @dblclick="connect(host)">',
  '          <strong>{{ host.name }}</strong>',
  '          <span>{{ host.address }}</span>',
  '        </button>',
  '        <button class="row-action" title="SFTP" @click="files(host)">',
  '          <FolderOpen :size="14" />',
  '        </button>',
  '      </li>',
  '    </ul>',
  '',
  '    <footer class="sidebar-footer">',
  '      <TerminalSquare :size="14" />',
  '      <span>{{ visible.length }} 台主机</span>',
  '    </footer>',
  '  </aside>',
  '</template>',
  '',
  '<style scoped>',
  '.workspace-sidebar { display: flex; flex-direction: column; gap: 8px; }',
  '.host-row { display: flex; align-items: center; gap: 8px; padding: 6px 8px; }',
  '.host-row:hover { background: rgba(77, 124, 254, 0.12); }',
  '</style>',
  '',
].join('\n')

const textFile = (path, content, language = 'vue') => ({
  content, version: 'v1', statVersion: 'st1', size: Buffer.byteLength(content), readOnly: false,
})

const terminalHistory = [
  '\u001b[90mLast login: Tue Dec  2 09:58:12 2026 from 10.24.9.4\u001b[0m',
  '\u001b[38;5;114mdeploy@prod-db\u001b[0m:\u001b[38;5;111m~\u001b[0m$ cd /srv/velin',
  '\u001b[38;5;114mdeploy@prod-db\u001b[0m:\u001b[38;5;111m/srv/velin\u001b[0m$ git status -sb',
  '\u001b[38;5;180m## main...origin/main\u001b[0m',
  '\u001b[38;5;203m M\u001b[0m internal/api/workspace_files.go',
  '\u001b[38;5;203m M\u001b[0m web/src/components/TerminalPane.vue',
  '\u001b[38;5;203m M\u001b[0m web/src/components/HostResourceList.vue',
  '\u001b[38;5;114mdeploy@prod-db\u001b[0m:\u001b[38;5;111m/srv/velin\u001b[0m$ docker compose ps',
  '\u001b[90mNAME                IMAGE                          STATUS\u001b[0m',
  'velin-web-1         ghcr.io/ttyob/velin-web-ssh    \u001b[38;5;114mUp 3 hours (healthy)\u001b[0m',
  'velin-db-1          postgres:16-alpine             \u001b[38;5;114mUp 3 hours (healthy)\u001b[0m',
  '\u001b[38;5;114mdeploy@prod-db\u001b[0m:\u001b[38;5;111m/srv/velin\u001b[0m$ ',
].join('\r\n')

const terminalTail = [
  'curl -s localhost:8377/api/health',
  '{"status":"ok","version":"0.9.4","uptime":"3h12m"}',
  '',
].join('\r\n')

const b64 = (text) => Buffer.from(text, 'utf8').toString('base64')

const gitStatus = {
  repository: '/srv/velin',
  branch: 'main',
  branches: [],
  upstream: 'origin/main',
  ahead: 2,
  behind: 0,
  staged: [],
  changes: [
    { path: 'internal/api/workspace_files.go', status: 'M', staged: false, additions: 24, deletions: 6 },
    { path: 'web/src/components/TerminalPane.vue', status: 'M', staged: false, additions: 58, deletions: 12 },
    { path: 'web/src/components/HostResourceList.vue', status: 'M', staged: false, additions: 31, deletions: 4 },
  ],
  clean: false,
}

const archiveTask = {
  id: 'arc-1', hostId: 'h1', action: 'compress', state: 'running',
  stage: '打包中', progress: 78, total: 5, done: 3,
  directory: '/srv/velin/web/src', name: 'components-2026-12-02.tar.gz',
  format: 'tar.gz',
}

const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH || '/usr/bin/chromium',
  headless: true,
  args: ['--no-sandbox', '--force-color-profile=srgb', '--font-render-hinting=none'],
})

const context = await browser.newContext({
  viewport: { width: 1600, height: 960 },
  deviceScaleFactor: 2,
  colorScheme: 'dark',
  locale: 'zh-CN',
  timezoneId: 'Asia/Shanghai',
})

await context.addInitScript(({ history, tail }) => {
  const RealWebSocket = window.WebSocket
  class DemoWebSocket {
    static CONNECTING = 0
    static OPEN = 1
    static CLOSING = 2
    static CLOSED = 3
    constructor(url) {
      this.url = String(url)
      this.readyState = 0
      this.binaryType = 'arraybuffer'
      this.listeners = {}
      setTimeout(() => this.start(), 150)
    }
    start() {
      this.readyState = 1
      this.dispatch('open', { type: 'open' })
      this.push({ type: 'pong' })
      this.push({
        type: 'hello', status: 'attached', clientID: 'demo', controller: 'demo',
        streamID: 'demo-stream', offset: 0, historySize: 0, truncated: false, geometryVersion: 1,
      })
      this.push({ type: 'replay', data: history, replayFinal: true })
      this.push({ type: 'replay_end' })
      setTimeout(() => this.push({ type: 'output', data: tail, offset: 4096 }), 500)
    }
    push(message) {
      this.dispatch('message', { data: JSON.stringify(message) })
    }
    dispatch(type, event) {
      const handler = this['on' + type]
      if (typeof handler === 'function') handler(event)
      for (const listener of this.listeners[type] || []) listener(event)
    }
    addEventListener(type, listener) {
      ;(this.listeners[type] ||= []).push(listener)
    }
    removeEventListener(type, listener) {
      this.listeners[type] = (this.listeners[type] || []).filter((item) => item !== listener)
    }
    send() {}
    close() {
      this.readyState = 3
      this.dispatch('close', { type: 'close' })
    }
  }
  window.WebSocket = DemoWebSocket
  window.__realWebSocket = RealWebSocket
}, { history: b64(terminalHistory), tail: b64(terminalTail) })

const page = await context.newPage()
const pageErrors = []
page.on('pageerror', (error) => pageErrors.push(error.message))
page.on('console', (message) => {
  if (message.type() === 'error') pageErrors.push('console: ' + message.text().slice(0, 180))
})

const requested = new Set()
await page.route('**/api/**', async (route) => {
  const request = route.request()
  const url = new URL(request.url())
  const path = url.pathname
  requested.add(request.method() + ' ' + path)
  const json = (body, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) })

  if (path === '/api/csrf') return json({ token: 'demo-token' })
  if (path === '/api/auth/me') return json(user)
  if (path === '/api/auth/lock-pin') return json({ configured: false })
  if (path === '/api/hosts') return json(hosts)
  if (path === '/api/credentials') return json(credentials)
  if (path === '/api/web-services') return json(webServices)
  if (path === '/api/preferences') return json({})
  if (path === '/api/workspace' && request.method() === 'GET') return json({ layout: { tabs: [], active: '' }, version: 1 })
  if (path === '/api/workspace') return json({ ok: true })
  if (path === '/api/sessions' && request.method() === 'GET') return json([])
  if (path === '/api/sessions' && request.method() === 'POST') {
    const body = JSON.parse(request.postData() || '{}')
    return json(sessionFor(body.hostID))
  }
  if (/^\/api\/hosts\/[^/]+\/test$/.test(path)) return json({ ok: true })
  if (/^\/api\/hosts\/[^/]+$/.test(path) && request.method() === 'GET') return json(hosts[0])
  if (/^\/api\/sessions\/[^/]+\/directory$/.test(path)) return json({ path: '/srv/velin/web/src/components' })
  if (/^\/api\/sftp\/[^/]+\/list$/.test(path)) {
    const target = url.searchParams.get('path') || '.'
    if (target === '.' || target === '~' || target === '') return json({ path: '/srv/velin', entries: projectFiles })
    return json({ path: target, entries: fileListings.get(target) || [] })
  }
  if (/^\/api\/sftp\/[^/]+\/text$/.test(path)) {
    const target = url.searchParams.get('path') || ''
    if (target.endsWith('WorkspaceSidebar.vue')) return json(textFile(target, vueFile))
    return json(textFile(target, '// ' + target + '\n'))
  }
  if (/^\/api\/sftp\/[^/]+\/git\/status$/.test(path) || /\/git-status$/.test(path)) return json(gitStatus)
  if (/\/git\/branches$/.test(path)) return json({ branches: [] })
  if (/\/git\/remotes$/.test(path)) return json({ remotes: [] })
  if (/\/git\/branch-overview$/.test(path)) return json({})
  if (/\/archive\/[^/]+$/.test(path) && request.method() === 'GET') {
    return json({ task: archiveTask })
  }
  if (/\/archive$/.test(path)) {
    return json({ tasks: [archiveTask] })
  }
  if (/\/versions$/.test(path)) return json({ files: [] })
  if (/\/transfer-status$/.test(path)) return json({ path: '', size: 0, exists: true })
  if (/^\/api\/hosts\/[^/]+\/agent\/workspace-files$/.test(path))
    return json({
      root: url.searchParams.get('root') || '/srv/velin',
      limited: false,
      files: [
        'cmd/velin/main.go',
        'internal/api/workspace_files.go',
        'internal/sftp/archive.go',
        'web/src/components/CodeWorkspace.vue',
        'web/src/components/FileManagerDialog.vue',
        'web/src/components/RemoteFileTree.vue',
        'web/src/components/TerminalPane.vue',
        'web/src/components/WorkspaceSidebar.vue',
        'web/src/styles-code-workspace.css',
        'web/src/views/WorkspaceView.vue',
        'README.md',
        'compose.yaml',
        'go.mod',
      ],
    })
  if (/\/api\/hosts\/[^/]+\/monitor/.test(path)) return json({})
  if (path === '/api/hosts/reorder') return json({ ok: true })
  return json({})
})

const shoot = async (name) => {
  await mkdir(outDir, { recursive: true })
  await page.mouse.move(1590, 950)
  await page.waitForTimeout(320)
  await page.screenshot({ path: outDir + '/' + name + '.png', scale: 'css' })
  console.log('saved', name)
}

try {
  await page.goto(base + '/workspace', { waitUntil: 'domcontentloaded' })
  await page.waitForSelector('.host-row', { timeout: 20000 })
  await page.evaluate(() => document.fonts.ready)

  if (want('workspace')) {
    await page.locator('.host-row', { hasText: '生产应用 01' }).first().dblclick()
    await page.waitForTimeout(700)
    await page.locator('.host-row', { hasText: '生产应用 02' }).first().dblclick()
    await page.waitForTimeout(700)
    await page.locator('.host-row', { hasText: '生产数据库' }).first().dblclick()
    await page.waitForSelector('.terminal-pane:visible .xterm-screen', { timeout: 20000 })
    await page.waitForTimeout(1400)
    await shoot('velin-workspace')
  }

  if (want('sftp')) {
    const row = page.locator('.host-row', { hasText: '生产数据库' }).first()
    await row.dblclick()
    await page.waitForSelector('.terminal-pane:visible .xterm-screen', { timeout: 20000 })
    await page.waitForTimeout(1200)
    await row.hover()
    await row.locator('.row-menu').click()
    await page.locator('.host-context-menu .action-files').click()
    await page.waitForSelector('.explorer-file-row:has-text("WorkspaceSidebar.vue")', { timeout: 25000 })
    await page.waitForTimeout(1800)
    const file = page.locator('.explorer-file-row', { hasText: 'WorkspaceSidebar.vue' }).first()
    await file.click()
    await file.hover()
    await page.waitForTimeout(900)
    await shoot('velin-sftp')
    await page.keyboard.press('Escape')
    await page.waitForTimeout(400)
  }

  if (want('editor')) {
    await page.locator('.xterm-screen:visible').first().click({ button: 'right' })
    await page.locator('.pane-context-menu button', { hasText: '代码编辑器' }).click()
    await page.waitForSelector('.code-workspace', { timeout: 15000 })
    await page.waitForSelector('.code-file-tree .el-tree-node', { timeout: 20000 })
    await page.waitForTimeout(1200)
    await page.locator('.code-file-tree .el-tree-node__content', { hasText: 'WorkspaceSidebar.vue' }).first().click()
    await page.waitForSelector('.code-document-surface .cm-content', { timeout: 20000 })
    await page.waitForTimeout(1800)
    await shoot('velin-editor')
  }

  console.log('requests:', [...requested].sort().join(' | '))
  if (pageErrors.length) console.log('ERRORS:', pageErrors.slice(0, 8).join(' || '))
} finally {
  await context.close()
  await browser.close()
}
