import { chromium } from 'file:///www/wwwroot/webssh.dev/web/node_modules/playwright-core/index.mjs'
const out = new URL('./', import.meta.url).pathname
const names = process.argv.slice(2)
const browser = await chromium.launch({ executablePath: '/usr/bin/chromium', headless: true, args: ['--no-sandbox'] })
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, colorScheme: 'dark', locale: 'zh-CN' })
for (const n of names) {
  const page = await ctx.newPage()
  await page.goto('file://' + out + n + '.html')
  await page.evaluate(() => document.fonts.ready)
  await page.waitForTimeout(400)
  await page.screenshot({ path: out + n + '.png' })
  await page.close()
}
await browser.close()
console.log('done')

