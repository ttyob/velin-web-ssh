import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';
import { chromium } from 'playwright-core';

const root = fileURLToPath(new URL('..', import.meta.url));
const main = await readFile(new URL('../src/main.ts', import.meta.url), 'utf8');
const styles = [...main.matchAll(/^import "([^"]+\.css)";/gm)].map(([, path]) => `import ${JSON.stringify(path.startsWith('./') ? '/src/' + path.slice(2) : path)}`).join('\n');
const entry = `${styles}
import {createApp,h} from 'vue'; import {createPinia} from 'pinia';
import {createRouter,createWebHistory,RouterView} from 'vue-router';
import ElementPlus from 'element-plus';
import MobileEditor from '/src/views/MobileEditorView.vue';
import {EditorView} from '@codemirror/view';
window.editorView=()=>{const element=document.querySelector('.remote-code-editor .cm-editor');return element?EditorView.findFromDOM(element):undefined};
const router=createRouter({history:createWebHistory(),routes:[{path:'/:pathMatch(.*)*',component:MobileEditor}]});
createApp({render:()=>h(RouterView)}).use(createPinia()).use(router).use(ElementPlus).mount('#app');`;
let server, browser;
try {
  server = await createServer({ root, cacheDir: 'node_modules/.vite-mobile-editor-safety', server: { host: '127.0.0.1', port: 0 }, optimizeDeps: { esbuildOptions: { target: 'esnext' } },
    plugins: [{ name: 'mobile-editor-safety', resolveId: id => id === '/__mobile-editor.js' ? id : undefined,
      load: id => id === '/__mobile-editor.js' ? entry : undefined,
      configureServer(vite) { vite.middlewares.use('/__mobile-editor.html', (_, response) => {
        response.setHeader('Content-Type', 'text/html'); response.end('<div id="app"></div><script type="module" src="/__mobile-editor.js"></script>');
      }); },
    }],
  });
  await server.listen();
  browser = await chromium.launch({ executablePath: '/usr/bin/chromium', args: ['--no-sandbox'] });
  const context = await browser.newContext({ viewport: { width: 412, height: 760 } });
  const storage = {}, errors = [], writes = [];
  let content = Array.from({ length: 100 }, (_, i) => `const value${i} = ${i};`).join('\n');
  const digest = value => createHash('sha256').update(value).digest('hex');
  let fail = false, releaseSave;
  await context.addInitScript(() => { window.bridgeMessages = []; window.VelinEditor = { postMessage: value => window.bridgeMessages.push(JSON.parse(value)) }; });
  await context.route('**/native/editor-storage', async route => {
    if (route.request().method() === 'PUT') { const { key, value } = route.request().postDataJSON(); storage[key] = value; }
    await route.fulfill({ json: storage });
  });
  await context.route('**/api/**', async route => {
    const request = route.request(), url = new URL(request.url());
    let body = {}, status = 200;
    if (url.pathname === '/api/hosts') body = [{ id: 'host', name: 'Host', address: 'example.invalid', username: 'test', protocol: 'ssh' }];
    else if (url.pathname === '/api/sessions') body = [{ id: 'session', hostID: 'host', name: 'Session', status: 'attached' }];
    else if (url.pathname === '/api/csrf') body = { token: 'test' };
    else if (url.pathname.endsWith('/list')) body = { path: '/repo', entries: [{ path: '/repo/test.ts', name: 'test.ts', directory: false, size: content.length, mode: '-rw-------', modifiedAt: '' }] };
    else if (url.pathname.endsWith('/versions')) body = { files: [{ path: '/repo/test.ts', exists: true, version: digest(content) }] };
    else if (url.pathname.endsWith('/text')) {
      if (request.method() === 'PUT') {
        writes.push(request.postData());
        if (releaseSave) { const wait = releaseSave; releaseSave = undefined; await wait; }
        if (fail || request.headers()['if-match'] !== `"${digest(content)}"`) { status = fail ? 502 : 409; body = { code: fail ? 'text_save_failed' : 'file_changed', message: fail ? '测试保存失败' : '远程已修改' }; }
        else { content = request.postData(); body = { version: digest(content), bytes: content.length }; }
      } else body = { content, version: digest(content), size: content.length };
    }
    await route.fulfill({ status, json: body });
  });
  const page = await context.newPage();
  page.on('pageerror', error => errors.push(error.message));
  page.on('console', message => { if (message.type() === 'error') console.error(message.text()); });
  page.setDefaultTimeout(15000);
  const port = server.httpServer.address().port;
  const url = host => `http://${host}:${port}/__mobile-editor.html?host=host&session=session&file=%2Frepo%2Ftest.ts`;
  await page.goto(url('127.0.0.1'));
  await page.waitForFunction(() => window.editorView()?.state.doc.length > 0).catch(async error => { console.error(await page.locator('body').innerText(), errors); throw error; });
  await page.waitForTimeout(500);
  const action = (action, value = '') => page.evaluate(([action, value]) => window.velinEditor.action(action, value), [action, value]);
  const text = () => page.evaluate(() => window.editorView().state.sliceDoc());
  const initial = await text();
  await action('insert', '{安全}');
  assert((await text()).includes('{安全}'));
  await action('undo'); assert.equal(await text(), initial);
  await action('redo'); assert((await text()).includes('{安全}'));
  await action('indent'); assert((await text()).startsWith('    '));
  await action('outdent'); assert(!(await text()).startsWith('    '));
  await action('left'); await action('right');

  fail = true;
  const unsaved = await text();
  await action('save');
  await page.waitForFunction(() => window.bridgeMessages.some(message => message.type === 'state' && message.status === '保存失败'));
  assert.equal(await text(), unsaved);
  fail = false;

  await page.evaluate(() => { const view = window.editorView(); view.dispatch({ selection: { anchor: view.state.doc.line(60).from + 4 }, scrollIntoView: true }); });
  await page.waitForFunction(() => window.bridgeMessages.some(message => message.type === 'state' && message.status === '未保存'));
  await page.waitForFunction(() => window.editorView().scrollDOM.scrollTop > 100);
  await page.waitForTimeout(800);
  assert(Object.entries(storage).some(([key, value]) => key.startsWith('drafts:') && value.includes('安全')));
  const metadata = Object.entries(storage).find(([key]) => key.startsWith('velin-code-workspace:'));
  assert.equal(JSON.parse(metadata[1]).documents[0].line, 60);

  // Cancel both exit and reload requests through the same handshake.
  for (const [id, action] of [[1, 'close'], [2, 'reload']]) {
    await page.evaluate(([id, action]) => { void window.velinEditor.prepare(id, action); }, [id, action]);
    await page.locator('.el-message-box:visible').waitFor();
    await page.locator('.el-message-box:visible .el-message-box__headerbtn').click();
    await page.waitForFunction(id => window.bridgeMessages.some(message => message.type === 'navigation' && message.id === id && !message.allowed), id);
    await page.locator('.el-message-box:visible').waitFor({ state: 'hidden' });
    assert((await text()).includes('{安全}'));
  }

  // An origin change simulates the app reopening on a new loopback port.
  await page.goto(url('localhost'));
  await page.waitForFunction(() => window.editorView()?.state.doc.length > 0);
  await page.waitForFunction(() => window.editorView().state.doc.lineAt(window.editorView().state.selection.main.head).number === 60);
  await page.waitForFunction(() => window.editorView().scrollDOM.scrollTop > 100);
  const recover = page.getByRole('button', { name: /恢复草稿/ }).first();
  await recover.click();
  assert((await text()).includes('{安全}'));

  let resume;
  releaseSave = new Promise(resolve => { resume = resolve; });
  await action('save');
  await page.waitForFunction(() => window.bridgeMessages.at(-1)?.status === '保存中…');
  await page.evaluate(() => { void window.velinEditor.prepare(3, 'close'); });
  await page.waitForFunction(() => window.bridgeMessages.some(message => message.type === 'navigation' && message.id === 3 && !message.allowed));
  await action('insert', '// 保存期间继续输入');
  resume();
  await page.waitForFunction(() => window.bridgeMessages.at(-1)?.status === '已保存');
  assert.equal(content, await text());
  await action('insert', '// 仅本地冲突草稿');

  // A changed remote hash must leave the local buffer intact.
  content += '\n// changed remotely';
  const draft = await text();
  await action('save');
  await page.waitForFunction(() => window.bridgeMessages.some(message => message.type === 'state' && message.status === '远程已更新'));
  assert.equal(await text(), draft);
  assert(!content.includes('仅本地冲突草稿'));
  assert(writes.length > 0);
  assert.deepEqual(errors, []);
  console.log('PASS: native symbols, undo/redo, failed/in-flight/continued saves, navigation cancellation, origin-independent draft/position recovery and hash conflicts');
} finally { await browser?.close(); await server?.close(); }
