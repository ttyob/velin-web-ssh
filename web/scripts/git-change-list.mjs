import assert from 'node:assert/strict';
import { mkdir } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';
import { chromium } from 'playwright-core';

const shots = fileURLToPath(new URL('../../.tmp/git-change-list/', import.meta.url));
await mkdir(shots, { recursive: true });
const longPath = 'src/components/feature/settings/a-very-long-settings-component-filename.vue';
const changes = [
  { index: ' ', worktree: 'M', path: longPath },
  { index: '?', worktree: '?', path: 'src/components/feature/settings/new-file.ts' },
  { index: ' ', worktree: 'D', path: 'src/deleted.ts' },
  { index: 'M', worktree: 'M', path: 'src/mixed.ts' },
  { index: 'U', worktree: 'U', path: 'src/conflict.ts' },
  { index: ' ', worktree: 'M', path: 'src-old/outside.ts' },
];
const entry = `
import {createApp,h,ref} from 'vue';
import ElementPlus from 'element-plus';
import 'element-plus/dist/index.css';
import '/src/styles.css';
import '/src/styles-code-workspace.css';
import {applyInterfaceTheme} from '/src/themePresets.ts';
import Changes from '/src/components/CodeGitChanges.vue';
applyInterfaceTheme('dark');
const changes=ref(${JSON.stringify(changes)}),tree=ref(true),busy=ref(false),group=ref('worktree');
const events=[];
window.gitChangesTest={events,add(change){changes.value=[...changes.value,change]},busy(value){busy.value=value},group(value){group.value=value}};
const emit=name=>change=>events.push({name,path:change.path});
const directoryEmit=name=>(path,changes)=>events.push({name,path,files:changes?.map(change=>change.path)});
createApp({render:()=>h('main',{class:'code-workspace',style:'width:300px;height:760px;border:1px solid var(--line);margin:30px;display:flex;flex-direction:column;background:var(--surface)'},[
h(Changes,{changes:changes.value,tree:tree.value,group:group.value,busy:busy.value,storageKey:'git-change-list:'+group.value,repository:"/repo's project",onDirectoryToggle:directoryEmit('directory-toggle'),onDirectoryDiscard:directoryEmit('directory-discard'),onDirectoryIgnore:directoryEmit('directory-ignore'),onReveal:path=>events.push({name:'reveal',path}),onOpenDirectory:path=>events.push({name:'open-directory',path}),onRefresh:()=>events.push({name:'refresh'}),onToggleView:()=>tree.value=!tree.value,onCompare:emit('compare'),onEdit:emit('edit'),onToggle:emit('toggle'),onDiscard:emit('discard'),onIgnore:emit('ignore')})])}).use(ElementPlus).mount('#app');
`;
let server, browser, page;
try {
  server = await createServer({ root: fileURLToPath(new URL('..', import.meta.url)), cacheDir: `${shots}/vite-cache`, server: { host: '127.0.0.1', port: 0, proxy: {} }, optimizeDeps: { esbuildOptions: { target: 'esnext' } }, plugins: [{ name: 'git-change-list-test', resolveId: id => id === '/__changes.js' ? id : undefined, load: id => id === '/__changes.js' ? entry : undefined, configureServer(vite) { vite.middlewares.use('/__changes.html', (_, res) => { res.setHeader('Content-Type', 'text/html'); res.end('<div id="app"></div><script type="module" src="/__changes.js"></script>'); }); } }] });
  await server.listen();
  browser = await chromium.launch({ ...(process.env.CHROMIUM_PATH ? { executablePath: process.env.CHROMIUM_PATH } : {}), headless: true, args: ['--no-sandbox'] });
  const context = await browser.newContext({ viewport: { width: 1100, height: 850 } });
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  page = await context.newPage(); const errors = [];
  page.on('pageerror', error => errors.push(error.message)); page.setDefaultTimeout(12000);
  const url = `http://127.0.0.1:${server.httpServer.address().port}/__changes.html`;
  await page.goto(url);
  const file = path => page.getByRole('button', { name: `查看未暂存 ${path}`, exact: true });
  const directory = name => page.locator('.code-tree-entry').filter({ hasText: new RegExp(`^${name}$`) }).locator('..');
  const expanded = name => directory(name).locator('..').getAttribute('aria-expanded');
  const menu = page.getByRole('menu', { name: /Git 文件操作 ·/ });
  await file(longPath).waitFor();
  assert.equal(await page.locator('.code-change-action').count(), 0);
  assert.equal(await page.locator('.code-change-row').first().locator('button').count(), 1);
  assert.equal(await page.locator('.code-change-row').first().locator('.file-type-icon').count(), 1, 'every changed file starts with its file-type icon');
  assert.equal(await file(longPath).locator('.file-type-icon').getAttribute('data-file-kind'), 'vue');
  assert.equal(await file('src/components/feature/settings/new-file.ts').locator('.file-type-icon').getAttribute('data-file-kind'), 'typescript');
  assert.equal(await file(longPath).locator('[aria-label="修改"]').textContent(), 'M');
  assert.equal(await file('src/components/feature/settings/new-file.ts').locator('[aria-label="新增（未跟踪）"]').textContent(), 'A');
  assert.equal(await file('src/deleted.ts').locator('[aria-label="删除"]').textContent(), 'D');
  assert.equal(await file('src/conflict.ts').locator('[aria-label="冲突"]').textContent(), 'U');
  const alignment = await file(longPath).evaluate(el => ({ gap: el.getBoundingClientRect().right - el.querySelector('.code-change-status').getBoundingClientRect().right, clipped: el.querySelector('.code-change-name').scrollWidth > el.querySelector('.code-change-name').clientWidth }));
  assert.ok(alignment.gap <= 3 && alignment.clipped, 'status stays at the right edge; long filename gets all remaining width');
  await file(longPath).click({ button: 'right' }); await menu.waitFor();
  assert.equal(await menu.getByRole('menuitem').count(), 11);
  await menu.getByRole('menuitem', { name: '复制相对路径', exact: true }).click();
  assert.equal(await page.evaluate(() => navigator.clipboard.readText()), longPath);
  await file(longPath).focus(); await page.keyboard.press('Shift+F10'); await menu.waitFor();
  assert.equal(await menu.getByRole('menuitem', { name: '查看差异', exact: true }).evaluate(el => document.activeElement === el), true);
  await page.keyboard.press('End'); assert.equal(await menu.getByRole('menuitem', { name: '刷新变更', exact: true }).evaluate(el => document.activeElement === el), true);
  await page.keyboard.press('Escape'); await menu.waitFor({ state: 'hidden' });
  assert.equal(await file(longPath).evaluate(el => document.activeElement === el), true);
  await file(longPath).dispatchEvent('pointerdown', { pointerType: 'touch', button: 0, clientX: 100, clientY: 150 });
  await menu.waitFor();
  await file(longPath).dispatchEvent('pointerup', { pointerType: 'touch', button: 0 });
  await page.keyboard.press('Escape');
  // Long press consumes its following click; wait before testing the normal click.
  await page.waitForTimeout(820);
  await file(longPath).click(); assert.deepEqual(await page.evaluate(() => window.gitChangesTest.events.at(-1)), { name: 'compare', path: longPath });
  for (const [label, event] of [['打开文件', 'edit'], ['暂存更改', 'toggle'], ['放弃更改', 'discard'], ['添加到 .gitignore', 'ignore']]) {
    await file(longPath).click({ button: 'right' }); await menu.getByRole('menuitem', { name: label, exact: true }).click();
    assert.deepEqual(await page.evaluate(() => window.gitChangesTest.events.at(-1)), { name: event, path: longPath });
  }
  await file('src/deleted.ts').click({ button: 'right' }); assert.equal(await menu.getByRole('menuitem', { name: '打开文件', exact: true }).isDisabled(), true); await page.keyboard.press('Escape');
  await page.evaluate(() => window.gitChangesTest.busy(true));
  await file(longPath).click({ button: 'right' });
  assert.equal(await menu.getByRole('menuitem', { name: '暂存更改', exact: true }).isDisabled(), true);
  assert.equal(await menu.getByRole('menuitem', { name: '查看差异', exact: true }).isEnabled(), true);
  await page.keyboard.press('Escape'); await page.evaluate(() => window.gitChangesTest.busy(false));
  const folderMenu = page.getByRole('menu', { name: /Git 目录操作 ·/ });
  const folder = path => page.getByRole('button', { name: `目录 ${path}`, exact: true });
  await folder('src/components/feature/settings').click({ button: 'right' }); await folderMenu.waitFor();
  assert.match(await folderMenu.locator('header').innerText(), /2 个变更/);
  await folderMenu.getByRole('menuitem', { name: '复制绝对路径', exact: true }).click();
  assert.equal(await page.evaluate(() => navigator.clipboard.readText()), "/repo's project/src/components/feature/settings");
  await folder('src/components/feature/settings').focus(); await page.keyboard.press('Shift+F10'); await folderMenu.waitFor();
  await page.keyboard.press('Escape');
  assert.equal(await folder('src/components/feature/settings').evaluate(el => document.activeElement === el), true);
  for (const [label,name] of [['在文件树中定位','reveal'],['打开目录','open-directory'],['暂存目录更改（2）','directory-toggle'],['放弃目录更改（2）','directory-discard'],['将目录加入 .gitignore','directory-ignore']]) {
    await folder('src/components/feature/settings').click({ button: 'right' });
    await folderMenu.getByRole('menuitem', { name: label, exact: true }).click();
    const result=await page.evaluate(()=>window.gitChangesTest.events.at(-1));
    assert.equal(result.name,name);assert.equal(result.path,'src/components/feature/settings');
    if(result.files)assert.deepEqual(result.files.sort(),[longPath,'src/components/feature/settings/new-file.ts'].sort());
  }
  await folder('src').click({ button: 'right' });
  assert.equal(await folderMenu.getByRole('menuitem', { name: /放弃目录更改/ }).isDisabled(),true,'conflicted subtree cannot be discarded in bulk');
  await page.keyboard.press('Escape');
  await folder('src/components/feature/settings').click({ button: 'right' });
  await folderMenu.screenshot({ path: `${shots}/directory-context-menu.png` });
  await folderMenu.getByRole('menuitem', { name: '收起此目录及子目录', exact: true }).click();
  assert.equal(await expanded('settings'),'false');
  await folder('src/components').click({ button: 'right' });
  await folderMenu.getByRole('menuitem', { name: '展开全部子目录', exact: true }).click();
  await file(longPath).waitFor();
  await folder('src/components/feature/settings').dispatchEvent('pointerdown',{pointerType:'touch',button:0,clientX:100,clientY:150});
  await folderMenu.waitFor();
  await folder('src/components/feature/settings').dispatchEvent('pointerup',{pointerType:'touch',button:0});
  await page.keyboard.press('Escape');
  await page.evaluate(()=>window.gitChangesTest.busy(true));
  await folder('src/components/feature/settings').click({button:'right'});
  assert.equal(await folderMenu.getByRole('menuitem',{name:'暂存目录更改（2）',exact:true}).isDisabled(),true);
  await page.keyboard.press('Escape');await page.evaluate(()=>window.gitChangesTest.busy(false));
  assert.equal(await expanded('settings'), 'true');
  await directory('src').locator('.el-tree-node__expand-icon').click();
  assert.equal(await expanded('src'), 'false');
  assert.equal(await expanded('src-old'), 'true', 'similarly named sibling is unaffected');
  await page.evaluate(() => window.gitChangesTest.add({ index: '?', worktree: '?', path: 'src/components/feature/settings/new-after-refresh.ts' }));
  assert.equal(await expanded('src'), 'false', 'new changes never reopen a collapsed parent');
  await page.reload(); await directory('src').waitFor();
  assert.equal(await expanded('src'), 'false', 'collapse survives reload');
  await directory('src').locator('.el-tree-node__expand-icon').click();
  assert.equal(await expanded('components'), 'false', 'reopening a parent leaves descendants collapsed');
  await directory('components').locator('.el-tree-node__expand-icon').click(); assert.equal(await expanded('feature'), 'false');
  await directory('feature').locator('.el-tree-node__expand-icon').click(); assert.equal(await expanded('settings'), 'false');
  await directory('settings').locator('.el-tree-node__expand-icon').click(); await file(longPath).waitFor();
  await page.getByRole('button', { name: '全部折叠变更目录', exact: true }).click(); assert.equal(await expanded('src'), 'false'); assert.equal(await expanded('src-old'), 'false');
  await page.getByRole('button', { name: '全部展开变更目录', exact: true }).click(); await file(longPath).waitFor();
  await page.waitForTimeout(350); // Capture after Element Plus finishes expanding the tree.
  await page.locator('.code-workspace').screenshot({ path: `${shots}/compact-tree.png` });
  await file(longPath).click({ button: 'right' }); await menu.screenshot({ path: `${shots}/context-menu.png` }); await page.keyboard.press('Escape');
  await page.getByRole('button', { name: '切换为按文件排列', exact: true }).click(); await file(longPath).waitFor();
  assert.equal(await file(longPath).locator('small').textContent(), 'src/components/feature/settings');
  await page.evaluate(() => window.gitChangesTest.group('staged'));
  const staged = page.getByRole('button', { name: '查看已暂存 src/mixed.ts', exact: true });
  await staged.click({ button: 'right' }); assert.equal(await menu.getByRole('menuitem', { name: '取消暂存', exact: true }).count(), 1); await page.keyboard.press('Escape');
  await page.getByRole('button',{name:'切换为按目录排列',exact:true}).click();
  await folder('src').click({button:'right'});
  assert.equal(await folderMenu.getByRole('menuitem',{name:/取消目录暂存/}).count(),1);
  assert.equal(await folderMenu.getByRole('menuitem',{name:/放弃目录更改/}).count(),0,'staged folders only unstage; working files are preserved');
  await folderMenu.getByRole('menuitem',{name:/取消目录暂存/}).click();
  assert.equal(await page.evaluate(()=>window.gitChangesTest.events.at(-1).name),'directory-toggle');
  assert.deepEqual(errors, []);
  console.log('PASS: compact Git rows; context actions/copy/deleted/busy; keyboard/focus; recursive parent collapse; persisted state; refresh stability; expand/collapse all; tree/list/staged views; folder context/keyboard/long-press/copy/scoped batches/conflict guard.');
} catch (error) { if (page) await page.screenshot({ path: `${shots}/failure.png` }); throw error; }
finally { await browser?.close(); await server?.close(); }
