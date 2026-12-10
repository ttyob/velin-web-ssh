import assert from 'node:assert/strict';
import {mkdir} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';
import {createServer} from 'vite';
import {chromium} from 'playwright-core';
const shots=fileURLToPath(new URL('../../.tmp/editor-search-navigation/',import.meta.url));await mkdir(shots,{recursive:true});
const entry=`import {createApp,h} from 'vue';import {createPinia} from 'pinia';import ElementPlus from 'element-plus';import 'element-plus/dist/index.css';
import '/src/styles.css';import '/src/styles-code-workspace.css';import {applyInterfaceTheme} from '/src/themePresets.ts';import Workspace from '/src/components/CodeWorkspace.vue';import {EditorView} from '@codemirror/view';
applyInterfaceTheme('dark');window.view=path=>[...document.querySelectorAll('.cm-editor')].map(el=>EditorView.findFromDOM(el)).find(view=>view?.contentDOM.getAttribute('aria-label')==='编辑 '+path);
createApp({render:()=>h('div',{style:'height:800px;width:1250px;display:flex;overflow:hidden'},[h(Workspace,{host:{id:'h',name:'Test',address:'localhost',username:'test'},sessionId:'s',rootPath:'/repo',visible:true})])}).use(createPinia()).use(ElementPlus).mount('#app');`;
const content=Array.from({length:400},(_,i)=>i===279?'汉字😀 needle first':i===329?'汉字😀 NEEDLE second':`// line ${i+1}`).join('\n');
const results=[{path:'/repo/main.ts',line:280,column:6,text:'汉字😀 needle first',start:5,end:11},{path:'/repo/main.ts',line:330,column:6,text:'汉字😀 NEEDLE second',start:5,end:11}];
let server,browser;
try {
 server=await createServer({root:fileURLToPath(new URL('..',import.meta.url)),cacheDir:`${shots}/vite-cache`,optimizeDeps:{esbuildOptions:{target:'esnext'}},server:{host:'127.0.0.1',port:0,proxy:{}},plugins:[{name:'navigation-test',resolveId:id=>id==='/__nav.js'?id:undefined,load:id=>id==='/__nav.js'?entry:undefined,configureServer(vite){vite.middlewares.use('/__nav.html',(_,res)=>{res.setHeader('Content-Type','text/html');res.end('<div id="app"></div><script type="module" src="/__nav.js"></script>')})}}]});await server.listen();
 browser=await chromium.launch({headless:true,args:['--no-sandbox']});const page=await browser.newPage({viewport:{width:1300,height:850}});page.setDefaultTimeout(15000);const errors=[];page.on('pageerror',e=>errors.push(e.message));
 await page.route('**/api/**',async route=>{
  const url=new URL(route.request().url());let body={};
  if(url.pathname==='/api/csrf')body={token:'test'};
  else if(url.pathname.endsWith('/search/stream')) return route.fulfill({contentType:'application/x-ndjson',body:[{type:'start'},{type:'matches',matches:results},{type:'done',files:1}].map(x=>JSON.stringify(x)).join('\n')+'\n'});
  else if(url.pathname.endsWith('/list'))body={path:'/repo',entries:[]};
  else if(url.pathname.endsWith('/text')){await new Promise(resolve=>setTimeout(resolve,180));body={content,version:'1',size:content.length};}
  else if(url.pathname.endsWith('/versions'))body={files:[]};
  else if(url.pathname.endsWith('/agent/status'))body={state:'disconnected'};
  else if(url.pathname.endsWith('/agent/git-status'))body={repository:'/repo',branch:'main',changes:[]};
  else if(url.pathname.endsWith('/agent/git-branches'))body={branches:[]};
  else if(url.pathname.endsWith('/agent/git-remotes'))body={remotes:[]};
  await route.fulfill({json:body});
 });
 await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/__nav.html`);
 await page.getByRole('button',{name:'项目全文搜索',exact:true}).click();await page.getByRole('textbox',{name:'搜索项目内容',exact:true}).fill('needle');await page.getByRole('textbox',{name:'搜索项目内容',exact:true}).press('Enter');
 const first=page.getByRole('button',{name:'main.ts:280:6',exact:true}),second=page.getByRole('button',{name:'main.ts:330:6',exact:true});
 // Click again while the file is loading: the latest location must win.
 await first.click();await second.click();
 const check=async(line,text)=>{
  await page.waitForFunction(({line,text})=>{const v=window.view('/repo/main.ts');if(!v)return false;const s=v.state.selection.main;return v.state.doc.lineAt(s.from).number===line&&v.state.sliceDoc(s.from,s.to)===text&&v.scrollDOM.scrollTop>0},{line,text});
  await page.waitForFunction(()=>{const v=window.view('/repo/main.ts');return v?.dom.querySelector('.cm-searchMatch-selected')});
  const rect=await page.evaluate(()=>{const v=window.view('/repo/main.ts');const p=v.coordsAtPos(v.state.selection.main.from),r=v.scrollDOM.getBoundingClientRect();return {p,r:{top:r.top,bottom:r.bottom}}});
  assert.ok(rect.p.top>=rect.r.top&&rect.p.bottom<=rect.r.bottom,'match is actually visible after mount/scroll restoration');
 };
 await check(330,'NEEDLE');
 await first.click();await check(280,'needle');
 await page.getByRole('textbox',{name:'搜索项目内容',exact:true}).focus();assert.ok(await page.locator('.cm-searchMatch').count()>0,'keyword highlight survives editor blur');
 await page.screenshot({path:`${shots}/search-location.png`});
 await second.click();await check(330,'NEEDLE');
 assert.deepEqual(errors,[]);console.log('PASS: real workspace initial file load, rapid result clicks during loading, existing tab navigation, UTF-16 selection, persistent keyword highlight and visible scroll position');
} catch(error) {
 const page=browser?.contexts()[0]?.pages()[0];if(page){console.log(await page.evaluate(()=>{const v=window.view?.('/repo/main.ts');return {html:document.querySelector('.code-document-surface')?.textContent?.slice(0,100),views:document.querySelectorAll('.cm-editor').length,selection:v?.state.selection.main.toJSON(),selected:v?.state.sliceDoc(v.state.selection.main.from,v.state.selection.main.to),scroll:v?.scrollDOM.scrollTop,marks:v?.dom.querySelectorAll('.cm-searchMatch').length}}));await page.screenshot({path:`${shots}/failure.png`})}throw error;
} finally {await browser?.close();await server?.close()}
