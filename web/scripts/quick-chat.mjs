import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { mkdir, mkdtemp } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { createServer } from 'node:http';
import { randomBytes } from 'node:crypto';
import { chromium } from 'playwright-core';

const root = fileURLToPath(new URL('../../', import.meta.url));
const screenshots = `${root}.tmp/quick-chat-browser`;
await mkdir(screenshots, { recursive: true });
const fixture = await mkdtemp(`${root}.tmp/quick-chat-live-`);
const requests = [];
const provider = createServer(async (req, res) => {
  if (req.url === '/v1/models') {
    res.setHeader('Content-Type', 'application/json');
    res.end(JSON.stringify({ data: [{ id: 'test-model' }, { id: 'vision-model', reasoning_efforts: ['low', 'high'] }, { id: 'meta-llama/Llama-4-Scout-17B-16E-Instruct' }] })); return;
  }
  if (req.url !== '/v1/chat/completions') { res.writeHead(404); res.end(); return; }
  let raw = ''; for await (const chunk of req) raw += chunk;
  const body = JSON.parse(raw); requests.push(body);
  const content = body.messages.at(-1).content;
  const question = typeof content === 'string' ? content : content.find(part => part.type === 'text').text;
  res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-cache' });
  const event = data => res.write(`data: ${JSON.stringify(data)}\n\n`);
  const delta = content => event({ choices: [{ delta: { content } }] });
  event({ choices: [{ delta: { reasoning_content: '先梳理问题涉及的关键概念，再给出具体的解释。' } }] });
  if (question.includes('慢速')) {
    delta('正在整理这项任务。'); await new Promise(resolve => setTimeout(resolve, 1800));
    if (res.destroyed) return; delta('\n\n慢速回复完成，切换会话没有中断生成。');
  } else if (question.includes('停止生成')) {
    delta('这是停止前已经生成的部分回复。'); await new Promise(resolve => setTimeout(resolve, 4000));
    if (res.destroyed) return; delta('这一段不应该在停止后出现。');
  } else {
    delta('可以，我们把它拆成几个清楚的步骤。\n\n');
    delta('1. **明确目标**：先确认要解决的问题和预期结果。\n2. **分步处理**：从最小的改动开始，逐项检查。\n3. **验证结果**：运行相关检查，确认行为符合预期。\n\n');
    delta('例如，下面这段代码可以作为起点：\n\n```javascript\nconst answer = 42;\n```\n\n如果你提供具体的代码或场景，我可以继续展开。');
  }
  event({ choices: [{ delta: {}, finish_reason: 'stop' }] });
  event({ choices: [], usage: { total_tokens: 123 } }); res.end('data: [DONE]\n\n');
});
await new Promise(resolve => provider.listen(0, '127.0.0.1', resolve));
const providerURL = `http://127.0.0.1:${provider.address().port}/v1`;
const portFinder = createServer(); await new Promise(resolve => portFinder.listen(0, '127.0.0.1', resolve));
const port = portFinder.address().port; await new Promise(resolve => portFinder.close(resolve));
const base = `http://127.0.0.1:${port}`;
const password = `ChatTest-${randomBytes(12).toString('hex')}!`;
const server = spawn(`${root}dist/server/velin-linux-amd64`, [], { cwd: fixture, stdio: 'pipe', env: {
  ...process.env, HTTP_PROXY: '', HTTPS_PROXY: '', ALL_PROXY: '', NO_PROXY: '*',
  VELIN_ADDR: `127.0.0.1:${port}`, VELIN_DATA_DIR: `${fixture}/data`, VELIN_WEB_DIST: `${root}web/dist`,
  VELIN_ADMIN_USER: 'chat-test', VELIN_ADMIN_PASSWORD: password, VELIN_COOKIE_SECURE: 'false',
  VELIN_AI_BASE_URL: providerURL, VELIN_AI_MODEL: 'test-model', VELIN_AI_API_KEY: '',
} });
let output = ''; server.stdout.on('data', chunk => { output += chunk; }); server.stderr.on('data', chunk => { output += chunk; });
let browser;
try {
  for (let i = 0; ; i++) {
    if (server.exitCode !== null) throw new Error(`Test server exited: ${output.replaceAll(password, '[test password]')}`);
    try { if ((await fetch(`${base}/api/health/ready`)).ok) break; } catch {}
    if (i > 100) throw new Error('Test server did not start');
    await new Promise(resolve => setTimeout(resolve, 100));
  }
  browser = await chromium.launch({ ...(process.env.CHROMIUM_PATH ? { executablePath: process.env.CHROMIUM_PATH } : {}), headless: true, args: ['--no-sandbox'] });
  const context = await browser.newContext({ viewport: { width: 1600, height: 1000 } });
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  const page = await context.newPage(); const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  await page.goto(`${base}/login`);
  await page.getByLabel('用户名').fill('chat-test'); await page.getByLabel('密码', { exact: true }).fill(password);
  await page.getByRole('button', { name: '登录', exact: true }).click();
  await page.waitForURL(url => ['/workspace', '/change-password'].includes(url.pathname));
  if (new URL(page.url()).pathname === '/change-password') {
    await page.getByLabel('当前密码', { exact: true }).fill(password);
    await page.getByLabel('新密码', { exact: true }).fill(`${password}New`);
    await page.getByLabel('确认新密码', { exact: true }).fill(`${password}New`);
    await page.getByRole('button', { name: '修改并进入工作区', exact: true }).click();
    await page.waitForURL('**/workspace');
  }
  await page.goto(`${base}/ai`);
  const heading = page.getByRole('heading', { name: '有什么想聊的？' });
  const input = page.getByRole('textbox', { name: '输入问题', exact: true });
  const history = page.getByRole('navigation', { name: '会话列表', exact: true });
  const newChat = page.getByRole('button', { name: '新建会话', exact: true });
  const waitFinished = async () => {
    await page.getByRole('button', { name: '重新生成', exact: true }).waitFor();
    await page.waitForFunction(() => !document.querySelector('[aria-label="停止生成"]'));
  };
  const send = async text => { await input.fill(text); await page.getByRole('button', { name: '发送', exact: true }).click(); await waitFinished(); };
  await heading.waitFor();
  await page.getByRole('combobox', { name: '模型', exact: true }).selectOption('vision-model');
  await page.getByRole('combobox', { name: '推理强度', exact: true }).selectOption('high');
  await page.waitForTimeout(4200);
  assert.equal(await page.getByRole('combobox', { name: '模型', exact: true }).inputValue(), 'vision-model');
  assert.equal((await page.locator('.qa-model-echo').textContent()).trim(), 'Vision Model');
  assert.equal(await page.locator('.qa-model-picker').getAttribute('title'), 'vision-model');
  const longModel = 'meta-llama/Llama-4-Scout-17B-16E-Instruct';
  const model = page.getByRole('combobox', { name: '模型', exact: true });
  await model.selectOption(longModel);
  await page.waitForFunction(() => document.querySelector('.qa-model-echo')?.classList.contains('scrolling'));
  assert.equal(await model.inputValue(), longModel);
  assert.equal((await page.locator('.qa-model-echo').textContent()).trim(), 'Llama 4 Scout 17B 16E Instruct');
  const modelOverflow = await page.evaluate(() => {
    const echo = document.querySelector('.qa-model-echo');
    const track = echo?.firstElementChild;
    return { echo: echo?.clientWidth || 0, track: track?.scrollWidth || 0, animation: track ? getComputedStyle(track).animationName : '' };
  });
  assert.ok(modelOverflow.track > modelOverflow.echo, 'long model label must overflow the pill');
  assert.equal(modelOverflow.animation, 'qa-model-marquee');
  await model.selectOption('vision-model');
  await page.getByRole('combobox', { name: '推理强度', exact: true }).selectOption('high');
  await page.screenshot({ path: `${screenshots}/desktop-empty.png` });
  const firstTitle = '帮我整理项目的部署步骤';
  await send(firstTitle);
  assert.equal(requests[0].model, 'vision-model'); assert.equal(requests[0].reasoning_effort, 'high');
  assert.equal(await history.getByRole('button', { name: firstTitle, exact: true }).count(), 1);
  assert.equal(await page.locator('.tok-keyword').first().textContent(), 'const');
  await page.getByRole('button', { name: '复制代码', exact: true }).click();
  assert.equal(await page.evaluate(() => navigator.clipboard.readText()), 'const answer = 42;');
  await input.fill('第一条会话的未发送草稿');
  await newChat.click(); await heading.waitFor();
  assert.equal(await history.locator('.qa-history-select').count(), 1, 'new chat must preserve history without creating empty rows');
  const secondTitle = '解释 Go 中 context 的作用';
  const gif = Buffer.from('R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7', 'base64');
  await page.locator('input[type=file]').setInputFiles({ name: 'test.gif', mimeType: 'image/gif', buffer: gif });
  await page.locator('.qa-images.pending img').waitFor();
  await send(secondTitle);
  assert.equal(await history.locator('.qa-history-select').count(), 2);
  assert.equal(requests[1].messages.length, 2, 'new conversation must not inherit another history');
  assert.ok(requests[1].messages[1].content.some(part => part.type === 'image_url' && part.image_url.url.startsWith('data:image/gif;base64,')), 'image must reach the model');
  await input.fill('第二条会话的未发送草稿');
  await history.getByRole('button', { name: firstTitle, exact: true }).click();
  await page.getByText(firstTitle, { exact: true }).last().waitFor();
  assert.equal(await input.inputValue(), '第一条会话的未发送草稿');
  assert.equal(await page.locator('.qa-user-text').textContent(), firstTitle);
  await history.getByRole('button', { name: secondTitle, exact: true }).click();
  assert.equal(await input.inputValue(), '第二条会话的未发送草稿');
  await page.reload(); await waitFinished();
  assert.equal(await page.locator('.qa-user-text').textContent(), secondTitle, 'reload restores selected server conversation');
  await page.getByRole('button', { name: '搜索会话', exact: true }).click();
  await page.getByRole('textbox', { name: '搜索历史会话', exact: true }).fill('部署');
  assert.equal(await history.locator('.qa-history-select').count(), 1);
  await page.getByRole('button', { name: '取消搜索', exact: true }).click();
  await history.getByRole('button', { name: firstTitle, exact: true }).click();
  await page.getByRole('button', { name: `会话操作：${firstTitle}`, exact: true }).click();
  await page.getByRole('menuitem', { name: '重命名', exact: true }).click();
  await page.locator('.el-message-box__input input').fill('部署方案讨论');
  await page.getByRole('button', { name: '保存', exact: true }).click();
  await history.getByRole('button', { name: '部署方案讨论', exact: true }).waitFor();
  await page.getByRole('button', { name: '编辑并重发', exact: true }).click();
  await input.fill('重新梳理部署顺序'); await page.getByRole('button', { name: '发送', exact: true }).click(); await waitFinished();
  assert.equal(await page.locator('.quick-ai-message').count(), 2);
  assert.equal(await page.locator('.qa-user-text').textContent(), '重新梳理部署顺序');
  await page.getByRole('button', { name: '重新生成', exact: true }).click(); await waitFinished();
  assert.equal(await page.locator('.quick-ai-message').count(), 2);
  await newChat.click(); await input.fill('慢速任务'); await page.getByRole('button', { name: '发送', exact: true }).click();
  await page.getByText('正在整理这项任务。', { exact: true }).waitFor();
  await history.getByRole('button', { name: secondTitle, exact: true }).click();
  await page.waitForTimeout(2100);
  await history.getByRole('button', { name: '慢速任务', exact: true }).click();
  await page.getByText('慢速回复完成，切换会话没有中断生成。', { exact: true }).waitFor();
  await newChat.click(); await input.fill('测试停止生成'); await page.getByRole('button', { name: '发送', exact: true }).click();
  await page.getByText('这是停止前已经生成的部分回复。', { exact: true }).waitFor();
  await page.getByRole('button', { name: '停止生成', exact: true }).click();
  await page.getByText('生成已停止', { exact: true }).waitFor();
  assert.equal(await page.getByText('这一段不应该在停止后出现。', { exact: true }).count(), 0);
  await page.getByRole('button', { name: '会话操作：测试停止生成', exact: true }).click();
  await page.getByRole('menuitem', { name: '删除会话', exact: true }).click();
  await page.getByRole('button', { name: '删除', exact: true }).click();
  await page.waitForFunction(() => ![...document.querySelectorAll('.qa-history-select')].some(el => el.textContent.trim() === '测试停止生成'));
  await history.getByRole('button', { name: '部署方案讨论', exact: true }).click();
  await waitFinished(); await page.screenshot({ path: `${screenshots}/desktop-conversation.png` });
  await page.getByRole('button', { name: '收起侧栏', exact: true }).click();
  await page.waitForTimeout(220);
  assert.equal(await history.isVisible(), false);
  await page.screenshot({ path: `${screenshots}/desktop-collapsed.png` });
  await page.locator('.qa-expand-sidebar').click();
  await page.setViewportSize({ width: 390, height: 844 });
  await page.locator('.qa-expand-sidebar').click();
  await history.getByRole('button', { name: secondTitle, exact: true }).click();
  await page.locator('.qa-sidebar').waitFor({ state: 'hidden' });
  assert.equal(await page.locator('.qa-backdrop').count(), 0);
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true);
  await page.screenshot({ path: `${screenshots}/mobile-conversation.png` });
  await page.setViewportSize({ width: 1600, height: 1000 });
  await page.goto(`${base}/workspace`);
  await page.locator('.app-rail').waitFor({ state: 'visible' });
  assert.equal(await page.getByRole('button', { name: 'AI 聊天', exact: true }).count(), 0, 'workspace chat entry is temporarily hidden');
  assert.deepEqual(errors, []);
  console.log('Live multi-chat checks passed: real login/API/SQLite, new/switch/search/rename/delete, isolated context, draft preservation, reload, background streaming, cancellation, code copy, collapse, mobile, hidden workspace entry.');
  console.log(`Screenshots: ${screenshots}`);
} catch (error) {
  if (browser) { const pages = browser.contexts().flatMap(context => context.pages()); await pages[0]?.screenshot({ path: `${screenshots}/failure.png` }).catch(() => {}); }
  throw error;
} finally {
  await browser?.close(); server.kill('SIGTERM'); provider.closeAllConnections(); await new Promise(resolve => provider.close(resolve));
}
