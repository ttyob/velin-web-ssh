import assert from 'node:assert/strict'
import { mkdir, readFile } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import { createServer } from 'vite'
import { chromium } from 'playwright-core'

const main = await readFile(new URL('../src/main.ts', import.meta.url), 'utf8')
const styles = [...main.matchAll(/^import "([^"]+\.css)";/gm)]
  .map(([, path]) => `import ${JSON.stringify(path.startsWith('./') ? '/src/' + path.slice(2) : path)}`)
  .join('\n')
const entry = `${styles}
import { createApp, h } from 'vue'
import ElementPlus from 'element-plus'
import MyFileSharesDialog from '/src/components/MyFileSharesDialog.vue'
createApp({ render: () => h(MyFileSharesDialog, { modelValue: true }) }).use(ElementPlus).mount('#app')`

const server = await createServer({
  root: fileURLToPath(new URL('..', import.meta.url)),
  server: { host: '127.0.0.1', port: 0, proxy: {} },
  cacheDir: 'node_modules/.vite-file-shares',
  optimizeDeps: { esbuildOptions: { target: 'esnext' } },
  plugins: [{
    name: 'file-shares-fixture',
    resolveId: id => id === '/__file_shares.js' ? id : undefined,
    load: id => id === '/__file_shares.js' ? entry : undefined,
    configureServer(vite) {
      vite.middlewares.use('/__file_shares.html', (_request, response) => {
        response.setHeader('Content-Type', 'text/html')
        response.end('<div id="app"></div><script type="module" src="/__file_shares.js"></script>')
      })
    },
  }],
})

const now = Date.now()
const shares = [
  {
    id: 'active-share', hostID: 'host-1', sessionID: 'session-1', fileName: 'release-notes.pdf',
    remotePath: '/srv/releases/release-notes.pdf', hostName: '生产服务器', fileSize: 7340032, downloadCount: 12,
    passwordRequired: true, expiresAt: new Date(now + 86400000).toISOString(), createdAt: new Date(now - 3600000).toISOString(),
    active: true, url: '/file-share/active-token',
  },
  {
    id: 'public-share', hostID: 'host-1', sessionID: 'session-1', fileName: 'public-report.csv',
    remotePath: '/home/dev/public-report.csv', hostName: '生产服务器', fileSize: 2048, downloadCount: 0,
    passwordRequired: false, expiresAt: new Date(now + 7200000).toISOString(), createdAt: new Date(now - 1800000).toISOString(),
    active: true, url: '/file-share/public-token',
  },
  {
    id: 'expired-share', hostID: 'host-2', sessionID: '', fileName: 'old-backup.zip',
    remotePath: '/srv/backups/old-backup.zip', hostName: '备份服务器', fileSize: 0, downloadCount: 3,
    passwordRequired: false, expiresAt: new Date(now - 3600000).toISOString(), createdAt: new Date(now - 86400000).toISOString(),
    active: false, revokedAt: new Date(now - 3600000).toISOString(), url: '/file-share/expired-token',
  },
]
const requests = []
const errors = []
let browser
const shots = fileURLToPath(new URL('../../artifacts/file-shares/', import.meta.url))
await mkdir(shots, { recursive: true })

try {
  await server.listen()
  browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || '/usr/bin/chromium', args: ['--no-sandbox'] })
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 }, permissions: ['clipboard-read', 'clipboard-write'] })
  page.setDefaultTimeout(12000)
  page.on('pageerror', error => errors.push(error.message))
  await page.route('**/api/**', async route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    let status = 200
    let body = {}
    requests.push({ method: request.method(), path })
    if (path === '/api/csrf') body = { token: 'share-fixture-csrf-token' }
    else if (path === '/api/file-shares' && request.method() === 'GET') body = shares
    else if (path === '/api/file-shares/active-share/password' && request.method() === 'PUT') {
      assert.equal(request.postDataJSON().password, 'new-secret')
      const index = shares.findIndex(item => item.id === 'active-share')
      shares[index] = { ...shares[index], passwordRequired: true }
      body = shares[index]
    } else if (path === '/api/file-shares/expired-share/record' && request.method() === 'DELETE') {
      const index = shares.findIndex(item => item.id === 'expired-share')
      if (index >= 0) shares.splice(index, 1)
      body = { ok: true }
    } else {
      status = 404
      body = { code: 'not_found', message: `Unexpected ${request.method()} ${path}` }
    }
    await route.fulfill({ status, json: body })
  })

  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/__file_shares.html`)
  const dialog = page.getByRole('dialog', { name: '我的文件分享' })
  await dialog.locator('[role="table"][aria-label="文件分享列表"]').waitFor()
  await dialog.getByText('/srv/releases/release-notes.pdf', { exact: true }).waitFor()
  await dialog.getByText('7.0 MB', { exact: true }).waitFor()
  await dialog.getByText('12', { exact: true }).first().waitFor()
  assert.equal(await dialog.locator('[role="row"]').count(), 4)

  await dialog.getByRole('tab', { name: /有效分享/ }).click()
  assert.equal(await dialog.getByText('/srv/backups/old-backup.zip', { exact: true }).count(), 0)
  assert.equal(await dialog.getByText('/home/dev/public-report.csv', { exact: true }).count(), 1)
  await dialog.getByRole('tab', { name: /已结束/ }).click()
  assert.equal(await dialog.getByText('/srv/backups/old-backup.zip', { exact: true }).count(), 1)
  await dialog.getByRole('tab', { name: /^全部/ }).click()

  await dialog.getByRole('textbox', { name: '搜索分享' }).fill('public-report')
  assert.equal(await dialog.getByText('/home/dev/public-report.csv', { exact: true }).count(), 1)
  assert.equal(await dialog.getByText('/srv/releases/release-notes.pdf', { exact: true }).count(), 0)
  await dialog.getByRole('button', { name: '清除搜索' }).click()

  await dialog.getByRole('button', { name: '查看分享详情' }).first().click()
  const detail = page.getByRole('dialog', { name: '分享详情' })
  await detail.locator('.my-share-detail-qr > div > svg').waitFor()
  assert.equal(await detail.locator('.my-share-detail-qr > div > svg').count(), 1)
  await page.waitForTimeout(350)
  const qrSizes = await detail.evaluate((element) => {
    const code = element.querySelector('.my-share-detail-qr > div > svg')
    const labelIcon = element.querySelector('.my-share-detail-qr > span > svg')
    if (!code || !labelIcon) throw new Error('QR code or label icon is missing')
    return {
      code: { width: code.getBoundingClientRect().width, height: code.getBoundingClientRect().height },
      labelIcon: { width: labelIcon.getBoundingClientRect().width, height: labelIcon.getBoundingClientRect().height },
    }
  })
  assert.deepEqual(qrSizes.code, { width: 164, height: 164 })
  assert.deepEqual(qrSizes.labelIcon, { width: 13, height: 13 })
  await detail.screenshot({ path: shots + 'detail-desktop.png' })
  await detail.getByText(/\/file-share\/active-token$/).waitFor()
  await detail.getByRole('button', { name: '复制链接' }).click()
  assert.match(await page.evaluate(() => navigator.clipboard.readText()), /\/file-share\/active-token$/)
  await detail.getByRole('button', { name: '重置密码' }).click()
  const passwordDialog = page.getByRole('dialog', { name: '重置分享密码' })
  await passwordDialog.getByLabel('新密码', { exact: true }).fill('new-secret')
  await passwordDialog.getByLabel('确认新密码', { exact: true }).fill('new-secret')
  await passwordDialog.getByRole('button', { name: '保存密码' }).click()
  await passwordDialog.waitFor({ state: 'hidden' })
  await detail.getByRole('button', { name: '关闭', exact: true }).click()

  await dialog.getByRole('tab', { name: /已结束/ }).click()
  await dialog.getByRole('button', { name: '删除分享记录' }).click()
  const confirm = page.getByRole('dialog', { name: '删除分享记录' })
  await confirm.getByRole('button', { name: '彻底删除' }).click()
  await confirm.waitFor({ state: 'hidden' })
  await dialog.getByText('还没有文件分享').waitFor({ state: 'hidden' }).catch(() => {})
  assert.equal(await dialog.getByText('/srv/backups/old-backup.zip', { exact: true }).count(), 0)
  assert(requests.some(item => item.method === 'PUT' && item.path.endsWith('/password')))
  assert(requests.some(item => item.method === 'DELETE' && item.path.endsWith('/record')))
  await page.waitForTimeout(450)
  assert.equal(await dialog.evaluate(element => element.scrollWidth > element.clientWidth), false)
  await dialog.screenshot({ path: shots + 'desktop.png' })

  await page.setViewportSize({ width: 390, height: 844 })
  await dialog.getByRole('tab', { name: /^全部/ }).click()
  await page.waitForTimeout(200)
  assert.equal(await dialog.evaluate(element => element.scrollWidth > element.clientWidth), false)
  assert.equal(await dialog.getByText('/srv/releases/release-notes.pdf', { exact: true }).count(), 1)
  await dialog.screenshot({ path: shots + 'mobile.png' })
  await dialog.getByRole('button', { name: '查看分享详情' }).first().click()
  await page.waitForFunction(() => !document.querySelector('.el-message'))
  await page.waitForTimeout(350)
  const mobileSizes = await detail.evaluate((element) => {
    const code = element.querySelector('.my-share-detail-qr > div > svg')
    const labelIcon = element.querySelector('.my-share-detail-qr > span > svg')
    if (!code || !labelIcon) throw new Error('Mobile QR code or label icon is missing')
    return {
      code: { width: code.getBoundingClientRect().width, height: code.getBoundingClientRect().height },
      labelIcon: { width: labelIcon.getBoundingClientRect().width, height: labelIcon.getBoundingClientRect().height },
    }
  })
  assert.deepEqual(mobileSizes.code, { width: 142, height: 142 })
  assert.deepEqual(mobileSizes.labelIcon, { width: 13, height: 13 })
  assert.equal(await detail.evaluate(element => element.scrollWidth > element.clientWidth), false)
  await detail.screenshot({ path: shots + 'detail-mobile.png' })
  assert.deepEqual(errors, [])
  console.log('PASS: my file shares tabs, metadata, search, QR detail, link copy, password reset, record deletion and mobile layout')
} catch (error) {
  const page = browser?.contexts()[0]?.pages()[0]
  if (page) {
    await page.screenshot({ path: shots + 'failure.png' })
    console.error(await page.locator('body').innerText())
  }
  throw error
} finally {
  await browser?.close()
  await server.close()
}
