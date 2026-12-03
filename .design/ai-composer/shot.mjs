import { createRequire } from 'node:module';
import { mkdir } from 'node:fs/promises';

const require = createRequire(
  new URL('../../mobile/terminal/package.json', import.meta.url),
);
const { chromium } = require('playwright-core');
const base = process.env.VELIN_MOBILE_PREVIEW_URL || 'http://127.0.0.1:8388/';
const out = new URL('./out/', import.meta.url);
await mkdir(out, { recursive: true });

const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH || '/usr/bin/chromium',
  args: ['--no-sandbox'],
  headless: true,
});
const page = await browser.newPage({
  viewport: { width: 390, height: 844 },
  deviceScaleFactor: 2,
  isMobile: true,
  hasTouch: true,
});
const errors = [];
page.on('pageerror', (error) => errors.push(error.message));
page.on('console', (message) => {
  if (/overflowed|RenderFlex|EXCEPTION CAUGHT/.test(message.text())) {
    errors.push(message.text());
  }
});

try {
  await page.goto(base);
  await page.locator('flt-semantics-placeholder').waitFor({ state: 'attached' });
  await page.evaluate(() =>
    document.querySelector('flt-semantics-placeholder')?.click(),
  );
  await page.waitForTimeout(1200);
  const roles = await page.evaluate(() =>
    [...document.querySelectorAll('[role]')]
      .map((element) =>
        [
          element.getAttribute('role'),
          element.getAttribute('aria-label') ||
            (element.textContent || '').trim().slice(0, 16),
        ].join(':'),
      )
      .slice(0, 60),
  );
  console.log('roles:', JSON.stringify(roles));
  await page.getByRole('tab', { name: 'AI 对话' }).tap();
  await page.waitForTimeout(1600);
  await page.mouse.move(0, 0);
  await page.screenshot({ path: new URL('ai-empty.png', out).pathname });

  const aiRoles = await page.evaluate(() =>
    [...document.querySelectorAll('[role],flt-semantics')]
      .map((element) =>
        [
          element.getAttribute('role') || element.tagName.toLowerCase(),
          element.getAttribute('aria-label') ||
            (element.textContent || '').trim().slice(0, 24),
        ].join(':'),
      )
      .slice(0, 80),
  );
  console.log('aiRoles:', JSON.stringify(aiRoles));
  // The AI tab opens the session picker automatically; tap the empty-state
  // entry button only when the sheet is not already up.
  if (!aiRoles.some((entry) => entry.startsWith('group:绑定 AI CLI 会话'))) {
    await page.getByRole('button', { name: '选择 AI CLI 会话' }).first().tap();
    await page.waitForTimeout(1400);
  }
  const sheetRoles = await page.evaluate(() =>
    [...document.querySelectorAll('[role],flt-semantics')]
      .map((element) =>
        [
          element.getAttribute('role') || element.tagName.toLowerCase(),
          element.getAttribute('aria-label') ||
            (element.textContent || '').trim().slice(0, 24),
        ].join(':'),
      )
      .slice(0, 60),
  );
  console.log('sheetRoles:', JSON.stringify(sheetRoles));
  const picked = page.getByRole('button', { name: /Jeex Terminal · 移动端开发/ }).first();
  await picked.waitFor({ state: 'visible', timeout: 15000 });
  await picked.tap();
  await page.waitForTimeout(1800);

  const textbox = page.getByRole('textbox');
  if (await textbox.count()) {
    await textbox.first().tap();
    await textbox.first().fill('看一下 nginx 最近的错误日志');
    await page.waitForTimeout(700);
    await page.mouse.move(0, 0);
    await page.waitForTimeout(400);
    await page.screenshot({ path: new URL('ai-typed.png', out).pathname });
    const domInput = await page.evaluate(() => {
      const active = document.activeElement;
      return active
        ? {
            tag: active.tagName,
            outline: getComputedStyle(active).outline,
            border: getComputedStyle(active).border,
            background: getComputedStyle(active).backgroundColor,
          }
        : null;
    });
    console.log('active:', JSON.stringify(domInput));
    await page.getByRole('textbox').first().blur();
    await page.waitForTimeout(600);
    await page.mouse.move(0, 0);
    await page.screenshot({ path: new URL('ai-typed-blur.png', out).pathname });
  }
  console.log('errors:', JSON.stringify(errors));
  console.log('done:', out.pathname);
} finally {
  await browser.close();
}
