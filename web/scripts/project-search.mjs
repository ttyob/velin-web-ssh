import assert from 'node:assert/strict';
import { mkdir } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { createServer } from 'vite';
import { chromium } from 'playwright-core';
const shots = fileURLToPath(new URL('../../.tmp/project-search/', import.meta.url));
await mkdir(shots, {recursive:true});
const entry = `import {createApp,h} from 'vue';
import ElementPlus from 'element-plus';import 'element-plus/dist/index.css';
import '/src/styles.css';import '/src/styles-code-workspace.css';
import {applyInterfaceTheme} from '/src/themePresets.ts';import Search from '/src/components/CodeProjectSearch.vue';
applyInterfaceTheme('dark');window.opened=[];
createApp({render:()=>h('main',{class:'code-workspace',style:'width:310px;height:850px;margin:20px;background:var(--surface);border:1px solid var(--line);overflow:auto;display:block'},[h(Search,{hostID:'host',sessionID:'session',rootPath:'/repo',stateKey:'search-test',onOpen:(...args)=>window.opened.push(args)})])}).use(ElementPlus).mount('#app');`;
let server,browser;let canceled=0;const requests=[];
try {
 server=await createServer({root:fileURLToPath(new URL('..',import.meta.url)),cacheDir:`${shots}/vite-cache`,optimizeDeps:{esbuildOptions:{target:'esnext'}},server:{host:'127.0.0.1',port:0,proxy:{}},plugins:[{name:'search-test',resolveId:id=>id==='/__search.js'?id:undefined,load:id=>id==='/__search.js'?entry:undefined,configureServer(vite){
  vite.middlewares.use('/__search.html',(_,res)=>{res.setHeader('Content-Type','text/html');res.end('<div id="app"></div><script type="module" src="/__search.js"></script>')});
  vite.middlewares.use('/api/csrf',(_,res)=>{res.setHeader('Content-Type','application/json');res.end('{"token":"test"}')});
  vite.middlewares.use('/api/sftp/host/search/stream',async(req,res)=>{
   let text='';for await(const chunk of req)text+=chunk;const input=JSON.parse(text);requests.push(input);
   assert.equal(req.headers['x-csrf-token'],'test');res.setHeader('Content-Type','application/x-ndjson');
   const send=value=>res.write(JSON.stringify(value)+'\n');
   send({type:'start'});send({type:'engine',engine:'rg'});
   const match=(line,path='/repo/src/main.ts')=>({path,line,column:6,text:'汉字😀 needle 内容',start:5,end:11});
   send({type:'matches',matches:[match(2)]});
   if(input.query==='slow'){
    const timer=setTimeout(()=>{send({type:'matches',matches:[match(8,'/repo/src/utils/helpers.ts')]});send({type:'done',files:70,elapsedMs:1400});res.end()},1400);
    res.on('close',()=>{clearTimeout(timer);if(!res.writableEnded)canceled++});return;
   }
   if(input.query==='error'){send({type:'error',message:'远程目录读取失败'});res.end();return}
   if(input.query==='broken'){res.end();return}
   if(input.query==='large')send({type:'matches',matches:Array.from({length:249},(_,i)=>match(i+3))});
   else send({type:'matches',matches:[match(9,'/repo/src/utils/helpers.ts')]});
   // Split a UTF-8 character across network chunks.
   const end=Buffer.from(JSON.stringify({type:'warning',message:'测试中文提示'})+'\n');const split=end.indexOf(Buffer.from('中'))+1;
   res.write(end.subarray(0,split));setTimeout(()=>{res.write(end.subarray(split));send({type:'done',files:80,limited:input.query==='limit',elapsedMs:165});res.end()},25);
  });
 }}]});await server.listen();
 browser=await chromium.launch({headless:true,args:['--no-sandbox']});const page=await browser.newPage({viewport:{width:850,height:930}});const errors=[];page.on('pageerror',e=>errors.push(e.message));page.setDefaultTimeout(10000);
 await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/__search.html`);
 const input=page.getByRole('textbox',{name:'搜索项目内容',exact:true});
 assert.equal(await page.getByRole('textbox',{name:'搜索目录',exact:true}).count(),0);
 await input.fill('slow');await input.press('Enter');await page.getByRole('button',{name:'src/main.ts:2:6',exact:true}).waitFor();
 await page.getByRole('button',{name:'停止搜索',exact:true}).waitFor();assert.equal(await page.getByRole('button',{name:'src/utils/helpers.ts:8:6',exact:true}).count(),0,'first result arrives before search completes');
 await page.getByRole('button',{name:'停止搜索',exact:true}).click();await page.getByText('已停止 · 结果不完整',{exact:false}).waitFor();
 await page.waitForFunction(()=>document.querySelector('.search-results-toolbar')?.textContent.includes('已停止'));
 await input.fill('needle');assert.equal(await page.locator('.code-content-match-row').count(),0,'edited query invalidates previous results');await input.press('Enter');await page.getByText('搜索完成 · 0.2s',{exact:true}).waitFor();
 assert.equal(await page.locator('.code-content-match-row input').count(),0,'checkboxes only appear in replace mode');
 await page.getByRole('button',{name:'src/main.ts:2:6',exact:true}).click();assert.deepEqual(await page.evaluate(()=>window.opened.at(-1)),['/repo/src/main.ts',2,6,6,{query:'needle',caseSensitive:false,regex:false}]);
 await page.getByRole('button',{name:'下一处匹配',exact:true}).click();assert.deepEqual(await page.evaluate(()=>window.opened.at(-1)),['/repo/src/utils/helpers.ts',9,6,6,{query:'needle',caseSensitive:false,regex:false}]);
 await page.getByRole('button',{name:'全部收起',exact:true}).click();assert.equal(await page.locator('.code-content-match-row').count(),0);await page.getByRole('button',{name:'全部展开',exact:true}).click();assert.equal(await page.locator('.code-content-match-row').count(),2);
 await page.screenshot({path:`${shots}/search-results-dark.png`});
 await page.getByRole('button',{name:'搜索范围与筛选',exact:true}).click();await page.getByRole('checkbox',{name:'包含忽略文件',exact:true}).check();await page.getByRole('checkbox',{name:'包含隐藏文件',exact:true}).check();await page.getByRole('textbox',{name:'包含文件类型',exact:true}).fill('*.ts');await input.press('Enter');await page.getByText('搜索完成 · 0.2s',{exact:true}).waitFor();assert.equal(requests.at(-1).includeIgnored,true);assert.equal(requests.at(-1).hidden,true);assert.equal(requests.at(-1).include,'*.ts');
 await page.getByRole('button',{name:'搜索范围与筛选',exact:true}).click();
 await input.fill('large');await input.press('Enter');await page.getByText('搜索完成 · 0.2s',{exact:true}).waitFor();assert.equal(await page.locator('.code-content-match-row').count(),100);await page.getByRole('button',{name:/再显示 100 处匹配/}).click();assert.equal(await page.locator('.code-content-match-row').count(),200);
 await input.fill('limit');await input.press('Enter');await page.getByRole('button',{name:'提高至 10,000 处并重搜',exact:true}).waitFor();await page.getByRole('button',{name:'提高至 10,000 处并重搜',exact:true}).click();await page.getByRole('button',{name:'提高至 20,000 处并重搜',exact:true}).waitFor();assert.equal(requests.at(-1).limit,10000);
 await input.fill('error');await input.press('Enter');await page.getByRole('alert').filter({hasText:'远程目录读取失败'}).waitFor();assert.equal(await page.locator('.code-content-match-row').count(),1,'retain partial results and mark failure');
 await input.fill('broken');await input.press('Enter');await page.getByRole('alert').filter({hasText:'搜索连接已中断'}).waitFor();
 await input.fill('needle');await input.press('Enter');await page.getByText('搜索完成 · 0.2s',{exact:true}).waitFor();await page.evaluate(async()=>{const {applyInterfaceTheme}=await import('/src/themePresets.ts');applyInterfaceTheme('light')});await page.screenshot({path:`${shots}/search-results-light.png`});
 assert.ok(canceled>0,'cancel closes streaming connection');assert.deepEqual(errors,[]);console.log('PASS: incremental results, cancellation, invalidation, UTF-8 chunks, filtering, match navigation, grouping, bounded rendering, limit retry and partial failures');
} finally {await browser?.close();await server?.close()}
