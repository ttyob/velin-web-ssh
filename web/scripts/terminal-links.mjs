import assert from 'node:assert/strict'
import { fileURLToPath } from 'node:url'
import { createServer } from 'vite'
import { chromium } from 'playwright-core'

// Exercise the real pane and xterm Linkifier. Calling ILink.activate directly
// cannot detect overlapping provider ranges or mouse-event interception.
const entry = `
import { createApp, h, reactive } from 'vue'
import ElementPlus from 'element-plus'
import 'element-plus/dist/index.css'
import TerminalPane from '/src/components/TerminalPane.vue'
import { createTerminalLinkProvider } from '/src/terminalLinks'
import '/src/styles.css'
import '/src/styles-refresh.css'
import '/src/styles-polish.css'
import '@xterm/xterm/css/xterm.css'
window.messages = []
class TestSocket {
  static OPEN = 1
  static CONNECTING = 0
  readyState = 1
  constructor() {
    window.testSocket = this
    queueMicrotask(() => {
      this.onopen?.()
      this.onmessage({ data: JSON.stringify({ type: 'hello', clientID: 'test', controller: 'test', historySize: 0 }) })
      this.onmessage({ data: JSON.stringify({ type: 'replay_end' }) })
    })
  }
  send(data) { window.messages.push(JSON.parse(data)) }
  close() { this.readyState = 3 }
}
window.WebSocket = TestSocket
window.session = reactive({ id: 'link-test', hostID: 'link-host', name: 'Links', sessionMode: 'tmux', status: 'attached' })
window.preferences = reactive({ terminalTheme: 'velin', fontSize: 14, lineHeight: 1.2, fontWeight: 400, letterSpacing: 0, background: '#111318', cursorStyle: 'block', cursorBlink: false })
window.links = line => new Promise(resolve => createTerminalLinkProvider(window.terminal, () => {}).provideLinks(
  line, links => resolve(links.map(link => ({ text: link.text, range: link.range }))),
))
createApp({ render: () => h(TerminalPane, { session: window.session, visible: true, preferences: window.preferences }) }).use(ElementPlus).mount('#app')
`
const server = await createServer({
  root: fileURLToPath(new URL('..', import.meta.url)),
  server: { host: '127.0.0.1', port: 0, open: false },
  optimizeDeps: { esbuildOptions: { target: 'esnext' } },
  plugins: [{
    name: 'terminal-links-test', enforce: 'pre',
    resolveId(id) { if (id === '/__terminal_links__.js') return id },
    load(id) { if (id === '/__terminal_links__.js') return entry },
    transform(source, id) {
      if (id.endsWith('/src/components/TerminalPane.vue')) return source.replace(
        'terminal.open(container.value!);', 'terminal.open(container.value!); window.terminal = terminal;')
    },
    configureServer(vite) {
      vite.middlewares.use('/__terminal_links__.html', (_req, res) => {
        res.setHeader('Content-Type', 'text/html')
        res.end('<style>body{margin:0;overflow:hidden}#app{position:fixed;inset:0;width:900px;height:600px}</style><div id="app"></div><script type="module" src="/__terminal_links__.js"></script>')
      })
    },
  }],
})
let browser
try {
  await server.listen()
  browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || '/usr/bin/chromium', headless: true, args: ['--no-sandbox'] })
  const windows = process.argv.includes('--windows')
  const page = await browser.newPage({ viewport: { width: 1100, height: 800 },
    ...(windows ? { userAgent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/130.0.0.0 Safari/537.36 Edg/130.0.0.0' } : {}),
  })
  if (windows) await page.addInitScript(() => Object.defineProperty(navigator, 'platform', { get: () => 'Win32' }))
  const errors = []
  page.on('pageerror', error => errors.push(error.message))
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.route('**/api/**', route => route.fulfill({ json: route.request().url().endsWith('/csrf') ? { token: 'test' } : {} }))
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/__terminal_links__.html`)
  await page.waitForFunction(() => window.terminal && window.messages.some(m => m.type === 'resize'))
  await page.waitForFunction(() => !document.querySelector('.terminal-resize-snapshot'))
  const paint = async (text, cols = 100) => {
    await page.mouse.move(1000, 700)
    await page.evaluate(() => window.scrollTo(0, 0))
    await page.evaluate(async ({ text, cols }) => {
      window.terminal.reset()
      window.terminal.resize(cols, 24)
      await new Promise(resolve => window.terminal.write(text, () => requestAnimationFrame(() => requestAnimationFrame(resolve))))
      window.messages.length = 0
    }, { text, cols })
    await page.waitForFunction(() => !document.querySelector('.terminal-resize-snapshot'))
  }
  const click = async (column, row = 0, button = 'left') => {
    const point = await page.locator('.terminal-canvas > .xterm .xterm-screen').evaluate((element, { column, row }) => {
      const box = element.getBoundingClientRect()
      return { x: box.left + (column + .5) * box.width / window.terminal.cols,
        y: box.top + (row + .5) * box.height / window.terminal.rows }
    }, { column, row })
    // Enter a different row first: xterm caches provider replies by row and
    // retains its last cell across mouseleave/reset.
    await page.waitForFunction(({ x, y }) => Boolean(document.elementFromPoint(x, y)?.closest('.xterm')), point, { timeout: 1000 }).catch(async error => {
      console.error('Blocked link point', point, await page.evaluate(({ x, y }) => document.elementFromPoint(x, y)?.outerHTML.slice(0, 1000), point))
      throw error
    })
    await page.mouse.move(point.x, point.y + 25)
    await page.mouse.move(point.x, point.y)
    await page.mouse.click(point.x, point.y, { button })
    return point
  }
  const preview = async (url, column, row = 0) => {
    await click(column, row)
    await page.locator('.terminal-link-dialog').waitFor({ state: 'visible', timeout: 3000 }).catch(async error => {
      console.error('Link activation failed', url, await page.evaluate(() => {
        const linkifier = window.terminal._core.linkifier
        return { current: linkifier?._currentLink?.link.text, down: linkifier?._mouseDownLink?.link.text,
          selection: window.terminal.getSelection(), modes: window.terminal.modes, messages: window.messages }
      }))
      throw error
    })
    assert.equal(await page.locator('.terminal-link-preview code').textContent(), new URL(url).href)
    assert.equal(await page.locator('.terminal-link-qr svg').count(), 1, 'URL preview must render a QR code')
    if (process.env.TERMINAL_LINK_SCREENSHOT) await page.screenshot({ path: process.env.TERMINAL_LINK_SCREENSHOT })
    await page.getByRole('button', { name: '复制链接' }).click()
    assert.equal(await page.evaluate(() => navigator.clipboard.readText()), new URL(url).href)
    await page.locator('.terminal-link-dialog .el-dialog__headerbtn').click()
    await page.locator('.terminal-link-dialog').waitFor({ state: 'hidden' })
  }

  const basic = 'https://example.com/login?token=regression-test'
  await paint(basic)
  await preview(basic, 10)
  console.log('Ordinary URL: physical click opens QR preview and copies complete URL')

  await paint(basic)
  const point = await click(10, 0, 'right')
  await page.evaluate(() => new Promise(resolve => requestAnimationFrame(resolve)))
  assert.equal(await page.locator('.terminal-link-dialog:visible').count(), 0, 'right-clicking a URL must retain the context menu gesture')
  await page.mouse.move(point.x, point.y)
  await page.mouse.down()
  await page.mouse.move(point.x + 80, point.y, { steps: 10 })
  await page.mouse.up()
  assert.ok(await page.evaluate(() => window.terminal.hasSelection()), 'fixture must actually select URL text')
  assert.equal(await page.locator('.terminal-link-dialog:visible').count(), 0, 'dragging within a URL must select text without opening a QR preview')
  console.log('Right clicks and URL text selection do not activate the URL')

  // Balanced delimiters belong to URL paths/query strings; only the extra
  // prose/Markdown closing delimiter should be removed.
  for (const [text, url] of [
    ['(https://example.com/wiki/Function_(math)).', 'https://example.com/wiki/Function_(math)'],
    ['https://[::1]:8080/', 'https://[::1]:8080/'],
    ['https://[::1]', 'https://[::1]'],
    ['(https://example.com/image.png)', 'https://example.com/image.png'],
    ['https://example.com/search?q=[abc]', 'https://example.com/search?q=[abc]'],
  ]) {
    await paint(text)
    const links = await page.evaluate(() => window.links(1))
    assert.deepEqual(links.map(link => link.text), [url], text)
  }
  console.log('URL delimiters: balanced parentheses, brackets and IPv6 are preserved')

  // A visual URL continuation can itself look like an image path. xterm
  // removes intersecting links in provider order, so the full URL must win.
  const first = 'https://example.com/download?file='
  const url = first + 'image.png'
  await paint(`  (${first}\r\n  image.png)`)
  for (const row of [0, 1]) {
    const links = await page.evaluate(line => window.links(line), row + 1)
    assert.equal(links.length, 1, 'a URL must not overlap a fragment image link')
    assert.equal(links[0].text, url)
    await preview(url, 5, row)
  }
  console.log('Visual URL ending in an image name: both rows open the full URL')

  const wrapped = 'https://example.com/long/path?token=12345678901234567890'
  await paint(wrapped, 24)
  for (const row of [0, 1, 2]) {
    const links = await page.evaluate(line => window.links(line), row + 1)
    assert.equal(links[0].text, wrapped)
    await preview(wrapped, 3, row)
  }
  console.log('Native xterm wrapping: every row opens the full URL')

  // Cell coordinates must account for wide characters before a URL, and image
  // paths outside reconstructed URLs must keep their own click targets.
  await paint('中文 https://example.com/page ./clipboard/photo.png')
  const independent = await page.evaluate(() => window.links(1))
  assert.deepEqual(independent.map(link => link.text), ['https://example.com/page', './clipboard/photo.png'])
  assert.deepEqual(independent[0].range.start, { x: 6, y: 1 })
  await preview('https://example.com/page', 8)

  for (const mode of ['tmux', 'normal']) {
    await page.evaluate(mode => { window.session.sessionMode = mode }, mode)
    await paint('\x1b[?1049h\x1b[?1000h\x1b[?1006h' + basic)
    await preview(basic, 10)
  }
  console.log('Wide cells, independent image links and mouse-aware tmux/SSH clicks passed')
  assert.deepEqual(errors, [])
  console.log(`Terminal link browser regressions passed (${windows ? 'Windows DOM' : 'Canvas'})`)
} finally {
  await browser?.close()
  await server.close()
}
