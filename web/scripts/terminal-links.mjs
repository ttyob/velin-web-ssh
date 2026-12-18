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
  const nativeDialogs = []
  page.on('dialog', async dialog => { nativeDialogs.push(dialog.message()); await dialog.dismiss() })
  page.on('pageerror', error => errors.push(error.message))
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.route('**/api/**', route => route.fulfill({ json: route.request().url().endsWith('/csrf') ? { token: 'test' } : route.request().url().includes('/directory') ? { path: '/project' } : {} }))
  const pixel = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jlp0AAAAASUVORK5CYII=', 'base64')
  await page.route('**/api/sftp/**/preview-image?*', route => route.fulfill({ body: pixel, contentType: 'image/png' }))
  await page.route('https://images.example.test/**', route => route.fulfill({ body: pixel, contentType: 'image/png' }))
  await page.route('**/api/sftp/**/download?*', route => route.fulfill({ body: 'fixture', contentType: 'application/octet-stream', headers: { 'Content-Disposition': 'attachment; filename=fixture.bin' } }))
  const shareRequests = []
  let shareSequence = 0
  await page.route('**/api/sftp/**/share?*', async route => {
    const requestURL = new URL(route.request().url())
    const body = route.request().postDataJSON()
    shareSequence++
    shareRequests.push({ hostID: requestURL.pathname.split('/')[3], sessionID: requestURL.searchParams.get('session'), body })
    if (body.path.endsWith('/share-fallback.bin')) {
      await route.fulfill({ status: 500, json: { code: 'share_unavailable', message: '测试分享创建失败' } })
      return
    }
    await route.fulfill({ json: {
      id: `share-${shareSequence}`,
      hostID: requestURL.pathname.split('/')[3],
      sessionID: requestURL.searchParams.get('session'),
      remotePath: body.path,
      fileName: body.path.replace(/[\/]+$/, '').split(/[\/]/).pop() || 'remote-file',
      passwordRequired: false,
      expiresAt: '2026-12-17T12:15:00Z',
      createdAt: '2026-12-17T12:00:00Z',
      active: true,
      url: `/file-share/scan-${shareSequence}`,
    } })
  })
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
  const osc = (url, label) => `\x1b]8;;${url}\x1b\\${label}\x1b]8;;\x1b\\`
  const downloadSharedFile = async (expectedPath, hostID, column = 3) => {
    const requestIndex = shareRequests.length
    await click(column)
    const dialog = page.locator('.terminal-link-dialog')
    await dialog.waitFor({ state: 'visible', timeout: 5000 })
    await dialog.locator('.terminal-link-qr svg').waitFor({ state: 'visible', timeout: 5000 })
    assert.equal(await dialog.locator('.el-dialog__title').textContent(), '扫码下载文件')
    assert.equal(await dialog.locator('.terminal-link-qr svg').count(), 1, 'file links must render a scan download QR code')
    const request = shareRequests[requestIndex]
    assert(request, 'clicking a file link must create a temporary file share')
    assert.equal(request.hostID, hostID)
    assert.equal(request.sessionID, 'link-test')
    assert.equal(request.body.path, expectedPath)
    assert.equal(request.body.expiresInMinutes, 15)
    assert.equal(request.body.password, undefined, 'automatic terminal shares must not require a password')
    const shareURL = await dialog.locator('.terminal-link-preview code').textContent()
    assert.match(shareURL, /\/file-share\/scan-\d+$/)
    if (process.env.TERMINAL_LINK_FILE_SCREENSHOT) await dialog.screenshot({ path: process.env.TERMINAL_LINK_FILE_SCREENSHOT })
    const downloading = page.waitForEvent('download')
    await dialog.getByRole('button', { name: '直接下载', exact: true }).click()
    const file = await downloading
    const url = new URL(file.url())
    assert.equal(url.pathname, `/api/sftp/${hostID}/download`)
    assert.equal(url.searchParams.get('path'), expectedPath)
    assert.equal(url.searchParams.get('session'), 'link-test')
    await file.delete()
    await dialog.locator('.el-dialog__headerbtn').click()
    await dialog.waitFor({ state: 'hidden' })
  }
  const imagePreview = async (url, column, expectedSource, row = 0) => {
    await click(column, row)
    await page.locator('.image-preview-dialog').waitFor({ state: 'visible', timeout: 5000 })
    const image = page.locator('.image-preview-dialog img')
    assert.equal(await image.getAttribute('src'), expectedSource)
    await page.waitForFunction(() => {
      const image = document.querySelector('.image-preview-dialog img')
      return image?.complete && image.naturalWidth > 0
    })
    await page.locator('.image-preview-dialog .el-dialog__headerbtn').click()
    await page.locator('.image-preview-dialog').waitFor({ state: 'hidden' })
  }
  for (const mode of ['plain', 'tmux', 'normal']) {
    await page.evaluate(mode => { window.session.sessionMode = mode === 'plain' ? 'normal' : mode }, mode)
    const capture = mode === 'plain' ? '' : '\x1b[?1049h\x1b[?1003h\x1b[?1006h'
    await paint(capture + osc(basic, '打开网页'))
    await preview(basic, 3)
    const path = '/project/截图 with spaces.png'
    await paint(capture + osc('file:///project/%E6%88%AA%E5%9B%BE%20with%20spaces.png', '效果截图'))
    await imagePreview(path, 3, `/api/sftp/link-host/preview-image?path=${encodeURIComponent(path)}&session=link-test`)
    const sandboxPath = '/project/clipboard/preview.png'
    await paint(capture + osc('sandbox:' + sandboxPath, '效果截图'))
    await imagePreview(sandboxPath, 3, `/api/sftp/link-host/preview-image?path=${encodeURIComponent(sandboxPath)}&session=link-test`)
    const online = 'https://images.example.test/preview.png?token=fixture'
    await paint(capture + osc(online, '在线图片'))
    await imagePreview(online, 3, online)
    // A URI hidden behind another visible URL must retain native OSC priority.
    await paint(capture + osc(basic, 'https://label.example.test/incorrect'))
    await preview(basic, 6)
  }
  console.log('OSC 8: hidden URLs, encoded file paths, sandbox paths and online images use app dialogs in plain/mouse-aware terminals')

  await paint('./clipboard/photo.png')
  await imagePreview('./clipboard/photo.png', 4, '/api/sftp/link-host/preview-image?path=%2Fproject%2F.%2Fclipboard%2Fphoto.png&session=link-test')

  const embeddedPath = '.build/tmp/20261217-160930-search-page-sketches/search-option-1-large-header.png'
  await paint(`设计图：${embeddedPath}`)
  const embeddedLinks = await page.evaluate(() => window.links(1))
  assert.deepEqual(embeddedLinks.map(link => link.text), [embeddedPath], 'a prose prefix must stay outside the path link')
  await imagePreview(embeddedPath, 10, `/api/sftp/link-host/preview-image?path=${encodeURIComponent('/project/' + embeddedPath)}&session=link-test`)

  await paint(`结合刚才的 iPhone 实机截图 (${embeddedPath}) 来看`)
  const proseLinks = await page.evaluate(() => window.links(1))
  assert.deepEqual(proseLinks.map(link => link.text), [embeddedPath], 'Chinese prose and balanced parentheses must stay outside the file path')
  await imagePreview(embeddedPath, proseLinks[0].range.start.x - 1, `/api/sftp/link-host/preview-image?path=${encodeURIComponent('/project/' + embeddedPath)}&session=link-test`)

  const wrappedPrefix = '.build/tmp/20261218-170337-ios-liquid-nav-shot/ios-dark-liquid-nav.p'
  const wrappedPath = wrappedPrefix + 'ng'
  await paint(`实机截图 (${wrappedPrefix}\r\nng) 来看`)
  const firstWrappedLinks = await page.evaluate(() => window.links(1))
  const secondWrappedLinks = await page.evaluate(() => window.links(2))
  assert.deepEqual(firstWrappedLinks.map(link => link.text), [wrappedPath], 'a redraw-wrapped path must join its first fragment')
  assert.deepEqual(secondWrappedLinks.map(link => link.text), [wrappedPath], 'the continuation row must expose the same full path')
  assert.equal(firstWrappedLinks[0].range.start.y, 1)
  assert.equal(firstWrappedLinks[0].range.end.y, 2)
  await imagePreview(wrappedPath, 1, `/api/sftp/link-host/preview-image?path=${encodeURIComponent('/project/' + wrappedPath)}&session=link-test`, 1)

  const visibleRowLink = `• 设计图： ${embeddedPath}`
  await paint(osc(visibleRowLink, visibleRowLink))
  await imagePreview(embeddedPath, 13, `/api/sftp/link-host/preview-image?path=${encodeURIComponent('/project/' + embeddedPath)}&session=link-test`)
  console.log('Chinese prose, balanced delimiters, list bullets and redraw-wrapped file paths stay clickable')

  await paint(osc(basic, '打开网页的长标题跨行显示以验证实际点击范围'), 12)
  await preview(basic, 2, 1)
  for (const path of ['/project/client.apk', './client.apk', '/www/wwwroot/kaifa/danmu-linux-amd64', '/tmp/openluat_sim_switch.html', 'file:///tmp/openluat_sim_switch.html']) {
    await paint(osc(path, 'openluat_sim_switch.html'))
    const expectedPath = path.startsWith('file:') ? new URL(path).pathname : path.startsWith('/') ? path : '/project/' + path
    await downloadSharedFile(expectedPath, 'link-host')
  }
  await paint(osc('/project/share-fallback.bin', '分享失败回退'))
  const fallbackDownloading = page.waitForEvent('download')
  await click(3)
  const fallbackFile = await fallbackDownloading
  const fallbackURL = new URL(fallbackFile.url())
  assert.equal(fallbackURL.pathname, '/api/sftp/link-host/download')
  assert.equal(fallbackURL.searchParams.get('path'), '/project/share-fallback.bin')
  assert.equal(fallbackURL.searchParams.get('session'), 'link-test')
  await fallbackFile.delete()
  await page.locator('.terminal-link-dialog:visible').waitFor({ state: 'hidden' }).catch(() => {})
  assert.equal(await page.locator('.terminal-link-dialog:visible').count(), 0, 'share creation failure must close the dialog and use the original download path')
  console.log('Existing image paths, wrapped OSC labels, scan downloads and direct-download fallback passed')


  // Real Codex local-file buttons may be styled text with no OSC 8 URI.
  // The Jeex HTTP server is local, but the file must stay on this SSH host.
  await page.evaluate(() => { window.session.hostID = 'homecloud-111' })
  for (const mode of ['plain', 'tmux', 'normal']) {
    await page.evaluate(mode => { window.session.sessionMode = mode === 'plain' ? 'normal' : mode }, mode)
    const capture = mode === 'plain' ? '' : '\x1b[?1049h\x1b[?1003h\x1b[?1006h'
    const target = '/tmp/openluat_sim_switch.html'
    for (const value of [target, 'file://' + target]) {
      await paint(capture + value)
      await downloadSharedFile(target, 'homecloud-111', 7)
    }
    await paint(capture + '\x1b[4;34mopenluat_sim_switch.html\x1b[0m')
    await click(7)
    await page.locator('.el-message-box').waitFor({ state: 'visible' })
    const pathInput = page.locator('.el-message-box input')
    assert.equal(await pathInput.inputValue(), '', 'a basename must never silently guess the server or cwd')
    await pathInput.fill(target)
    await page.getByRole('button', { name: '下载文件', exact: true }).click()
    await page.locator('.el-message-box').waitFor({ state: 'hidden' })
    const dialog = page.locator('.terminal-link-dialog')
    await dialog.waitFor({ state: 'visible', timeout: 5000 })
    await dialog.locator('.terminal-link-qr svg').waitFor({ state: 'visible', timeout: 5000 })
    const request = shareRequests.at(-1)
    assert.equal(request.hostID, 'homecloud-111')
    assert.equal(request.body.path, target)
    const downloading = page.waitForEvent('download')
    await dialog.getByRole('button', { name: '直接下载', exact: true }).click()
    const file = await downloading
    const url = new URL(file.url())
    assert.equal(url.pathname, '/api/sftp/homecloud-111/download')
    assert.equal(url.searchParams.get('path'), target)
    await file.delete()
    await dialog.locator('.el-dialog__headerbtn').click()
    await dialog.waitFor({ state: 'hidden' })
    const forwarded = await page.evaluate(() => window.messages.filter(m => m.type === 'click_application' || m.type === 'input' && atob(m.data).includes('\x1b[<0;')))
    assert.deepEqual(forwarded, [], 'a file click must not also reach the Codex file viewer')
  }
  await page.evaluate(() => { window.session.hostID = 'link-host' })
  console.log('Codex HTML text links stay on SSH host 111; bare filenames prompt for the full path without forwarding clicks')

  // A TUI can repaint a title in place while the mouse stays stationary.
  // Native hover invalidation must refresh the hidden target, not reuse the old URI.
  const changedTarget = 'https://example.com/changed-target'
  await paint('\x1b[?1049h\x1b[?1003h\x1b[?1006h' + osc(basic, '打开网页'))
  const stationary = await page.locator('.terminal-canvas > .xterm .xterm-screen').evaluate(element => {
    const box = element.getBoundingClientRect()
    return { x: box.left + 3.5 * box.width / window.terminal.cols, y: box.top + .5 * box.height / window.terminal.rows }
  })
  await page.mouse.move(stationary.x, stationary.y + 25)
  await page.mouse.move(stationary.x, stationary.y)
  await page.evaluate(text => new Promise(resolve => window.terminal.write(text,
    () => requestAnimationFrame(() => requestAnimationFrame(resolve)))), '\r' + osc(changedTarget, '打开网页'))
  await page.mouse.click(stationary.x, stationary.y)
  await page.locator('.terminal-link-dialog').waitFor({ state: 'visible' })
  assert.equal(await page.locator('.terminal-link-preview code').textContent(), changedTarget)
  await page.locator('.terminal-link-dialog .el-dialog__headerbtn').click()
  await page.locator('.terminal-link-dialog').waitFor({ state: 'hidden' })
  console.log('OSC target repaint invalidates the hovered URI without moving the pointer')

  await paint(osc(basic, '打开网页'))
  const oscPoint = await click(3, 0, 'right')
  assert.equal(await page.locator('.terminal-link-dialog:visible').count(), 0)
  await page.mouse.move(oscPoint.x, oscPoint.y)
  await page.mouse.down()
  await page.mouse.move(oscPoint.x + 22, oscPoint.y, { steps: 8 })
  await page.mouse.up()
  assert.ok(await page.evaluate(() => window.terminal.hasSelection()))
  assert.equal(await page.locator('.terminal-link-dialog:visible').count(), 0, 'dragging an OSC label must not activate it')

  for (const uri of ['javascript:window.__oscInjected=1', 'data:text/html,unsafe', 'vscode://file/project/image.png']) {
    await paint(osc(uri, '不支持的链接'))
    await click(3)
    assert.equal(await page.locator('.terminal-link-dialog:visible, .image-preview-dialog:visible').count(), 0)
    assert.equal(await page.evaluate(() => window.__oscInjected), undefined)
  }
  // Match the deployed app's image policy without broadening its CSP.
  await page.evaluate(() => {
    const policy = document.createElement('meta')
    policy.httpEquiv = 'Content-Security-Policy'
    policy.content = "img-src 'self' data:"
    document.head.appendChild(policy)
  })
  const restrictedImage = 'https://images.example.test/restricted.png'
  await paint(osc(restrictedImage, '外部截图'))
  await preview(restrictedImage, 3)
  console.log('External images blocked by the existing CSP fall back to the app QR dialog')
  assert.deepEqual(nativeDialogs, [], 'OSC links must not fall through to the native navigation dialog')
  assert.deepEqual(errors, [])
  console.log(`Terminal link browser regressions passed (${windows ? 'Windows DOM' : 'Canvas'})`)
} finally {
  await browser?.close()
  await server.close()
}
