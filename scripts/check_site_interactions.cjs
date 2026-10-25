#!/usr/bin/env node
// Real pointer/focus checks. No dependencies, account calls or app installs.
const fs = require('node:fs');
const path = require('node:path');
const http = require('node:http');
const {createHash} = require('node:crypto');
const {spawn} = require('node:child_process');
const {createCdpEventTap, createNavigationGate, siteNavigationPlan} = require('./lib/cdp-navigation.cjs');
const {createRuntimeErrorObserver} = require('./lib/runtime-error-observer.cjs');
const {proseProblems} = require('./lib/prose-interaction.cjs');
const delay = ms => new Promise(resolve => setTimeout(resolve, ms));

(async () => {
  const output = process.argv[2];
  if (!output || !path.isAbsolute(output) || !output.startsWith('/tmp/')) throw Error('Provide an explicit /tmp/ evidence directory');
  fs.mkdirSync(output, {recursive:true, mode:0o700});
  const live = process.argv.includes('--live'), observe = process.argv.includes('--observe');
  const root = path.resolve(__dirname, '../dist');
  const galleryDelivery = {responseCount:0, bodySha256:null, mixedBodies:false};
  const server = http.createServer((req,res) => {
    const url = new URL(req.url, 'http://localhost');
    if (url.pathname.startsWith('/api/registry/')) {
      res.setHeader('Content-Type','application/json');
      res.end(JSON.stringify({recipes:[],plugins:[],skills:[]})); return;
    }
    const file = path.resolve(root, '.'+decodeURIComponent(url.pathname === '/' ? '/index.html' : url.pathname));
    if (!file.startsWith(root+path.sep)) {res.writeHead(403);res.end();return;}
    fs.readFile(file,(err,body) => {
      if(err){res.writeHead(404);res.end();return;}
      res.setHeader('Content-Type',({'.html':'text/html','.js':'text/javascript','.css':'text/css','.png':'image/png','.webp':'image/webp','.svg':'image/svg+xml','.json':'application/json'})[path.extname(file)] || 'application/octet-stream');
      if (url.pathname === '/gallery.html') {
        const bodySha256 = createHash('sha256').update(body).digest('hex');
        res.once('finish', () => {
          galleryDelivery.responseCount++;
          if (galleryDelivery.bodySha256 !== null && galleryDelivery.bodySha256 !== bodySha256)
            galleryDelivery.mixedBodies = true;
          galleryDelivery.bodySha256 = bodySha256;
        });
      }
      res.end(body);
    });
  });
  if(!live) await new Promise(resolve=>server.listen(0,'127.0.0.1',resolve));
  const base = live ? 'https://commandem.app' : 'http://127.0.0.1:'+server.address().port;
  const cases=[['index','.hero .btn'],['docs','.topic'],['journal','.tile h3 a'],
    ['storefront','.card'],['gallery','.card'],['playground','.btn:not(:disabled)'],
    ['guide-first-project','.prose p a']];
  const errorObserver = createRuntimeErrorObserver({baseUrl: base,
    declaredPageUrls: cases.map(([page]) => base+'/'+page+'.html')});
  let phase = 'startup';
  const chrome = spawn('/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',[
    '--headless=new','--disable-gpu','--no-first-run','--no-default-browser-check',
    '--disable-background-networking','--remote-debugging-pipe',
    ...(process.platform==='darwin'?['--use-mock-keychain']:[]),
    '--user-data-dir='+fs.mkdtempSync(path.join(output,'chrome-'))
  ],{stdio:['ignore','ignore','ignore','pipe','pipe']});
  const cdpEvents = createCdpEventTap();
  let navigationGate;
  let seq=0,buffer='',session,protocolError,runtimeErrors=[];
  const pending = new Map();
  chrome.on('error',err=>{navigationGate?.transportClosed();protocolError=err;for(const p of pending.values()) p.reject(err);});
  chrome.on('exit',()=>{navigationGate?.transportClosed();for(const p of pending.values()) p.reject(Error('Chrome exited'));});
  chrome.stdio[4].on('data',chunk=>{
    buffer+=chunk.toString();let end;
    while((end=buffer.indexOf('\0'))>=0){
      const msg=JSON.parse(buffer.slice(0,end));buffer=buffer.slice(end+1);
      cdpEvents.dispatch(msg);
      if(msg.sessionId===session && (msg.method==='Runtime.exceptionThrown' || msg.method==='Runtime.consoleAPICalled' && msg.params.type==='error' || msg.method==='Log.entryAdded' && msg.params.entry.level==='error')) { runtimeErrors.push(msg.method); errorObserver.record(msg, {phase}); }
      if(pending.has(msg.id)) {const p=pending.get(msg.id);pending.delete(msg.id);clearTimeout(p.timer);msg.error?p.reject(Error(JSON.stringify(msg.error))):p.resolve(msg.result);}
    }
  });
  const call=(method,params={},sid=session)=>new Promise((resolve,reject)=>{
    if(protocolError){reject(protocolError);return;}
    const id=++seq,timer=setTimeout(()=>{pending.delete(id);reject(Error('CDP timeout: '+method));},30000);
    pending.set(id,{resolve,reject,timer});
    chrome.stdio[3].write(JSON.stringify({id,method,params,...(sid?{sessionId:sid}:{})})+'\0');
  });
  const evaluate=async expression=>{
    const r=await call('Runtime.evaluate',{expression,returnByValue:true,awaitPromise:true});
    if(r.exceptionDetails) throw Error(r.exceptionDetails.text+' '+JSON.stringify(r.exceptionDetails.exception));
    return r.result.value;
  };
  const sample = selector => `(() => {
    const node=document.querySelector(${JSON.stringify(selector)});if(!node) throw Error('Missing target');
    const surface=node.closest('.tile') || node;
    const rect=surface.getBoundingClientRect(),hit=surface.getClientRects()[0],s=getComputedStyle(surface),a=getComputedStyle(node);
    const numeric = value => Number.isFinite(value) ? value : null;
    const rectangle = value => value ? {x:numeric(value.x),y:numeric(value.y),width:numeric(value.width),height:numeric(value.height)} : null;
    let guideDiagnostic = null;
    if (${JSON.stringify(selector)} === '.prose p a') {
      const range = document.createRange(); range.selectNodeContents(node);
      const textRects = range.getClientRects();
      const textRectCount = textRects.length;
      const boundedTextRects = [];
      for (let i=0;i<Math.min(textRectCount,8);i++) boundedTextRects.push(rectangle(textRects[i]));
      const paragraph = node.closest('p');
      guideDiagnostic = {element:rectangle(rect),textRange:{count:textRectCount,truncated:textRectCount>8,
        rects:boundedTextRects},paragraph:rectangle(paragraph?.getBoundingClientRect()),
        padding:['Top','Right','Bottom','Left'].map(side=>numeric(parseFloat(a['padding'+side]))),
        margin:['Top','Right','Bottom','Left'].map(side=>numeric(parseFloat(a['margin'+side]))),
        scroll:{x:numeric(scrollX),y:numeric(scrollY)},sampleMs:numeric(performance.now())};
    }
    return {...(guideDiagnostic ? {guideDiagnostic} : {}),x:rect.x,y:rect.y,width:rect.width,height:rect.height,transform:s.transform,
      hitX:hit.x+hit.width/2,hitY:hit.y+hit.height/2,
      opacity:s.opacity,background:s.backgroundColor,border:s.borderTopColor,rail:s.borderLeftColor,
      shadow:s.boxShadow,color:a.color,decoration:a.textDecorationLine,transition:s.transitionProperty,
      duration:s.transitionDuration,hover:node.matches(':hover'),focus:node.matches(':focus-visible'),
      outline:s.outlineStyle,outlineWidth:s.outlineWidth};
  })()`;
  const inspect = async (selector, prose=false, regression='') => {
    await call('Input.dispatchMouseEvent',{type:'mouseMoved',x:0,y:0});
    await evaluate(`document.querySelector(${JSON.stringify(selector)}).scrollIntoView({block:'center',behavior:'instant'})`);
    await delay(220);
    const before=await evaluate(sample(selector));
    await call('Input.dispatchMouseEvent',{type:'mouseMoved',x:before.hitX,y:before.hitY});
    await delay(240);
    const after=await evaluate(sample(selector));
    const problems=[];
    if(!after.hover) problems.push('pointer missed target');
    if(after.transform!==before.transform || (!prose && ['x','y','width','height'].some(k=>Math.abs(after[k]-before[k])>.1))) problems.push('target moved');
    if(after.opacity!==before.opacity) problems.push('target faded');
    if(!prose && after.decoration!=='none') problems.push('structural underline');
    if(prose) problems.push(...proseProblems(before,after));
    if(selector==='.card' && after.rail!==before.rail) problems.push('kind rail changed');
    if(!observe && !regression && problems.length) throw Error(problems.join(', '));
    if(regression && !problems.includes(regression)) throw Error(regression+': control did not fail');
    return {before,after,problems};
  };
  const navigate = async (page,palette,width) => {
    runtimeErrors=[];
    errorObserver.reset(); phase = 'navigation';
    await call('Emulation.setDeviceMetricsOverride',{width,height:1000,deviceScaleFactor:1,mobile:false});
    await call('Emulation.setEmulatedMedia',{features:[{name:'prefers-color-scheme',value:palette},{name:'prefers-reduced-motion',value:'no-preference'}]});
    const receipt = await navigationGate.navigate(siteNavigationPlan({base, page, live, htmlSuffix: true}));
    phase = 'inspection';
    return receipt;
  };
  try {
    const target=await call('Target.createTarget',{url:'about:blank'},null);
    session=(await call('Target.attachToTarget',{targetId:target.targetId,flatten:true},null)).sessionId;
    navigationGate = createNavigationGate({call, events: cdpEvents, getSessionId: () => session, delay});
    await call('Page.enable');await call('Runtime.enable');await call('Log.enable');
    await call('Emulation.setFocusEmulationEnabled',{enabled:true});
    for(const palette of ['dark','light']) for(const width of [1280,390]) for(const [page,selector] of cases){
      await navigate(page,palette,width);
      const nav=await inspect('.site-links a:not([aria-current])');
      if(page==='index'){
        const png=await call('Page.captureScreenshot',{format:'png'});
        fs.writeFileSync(path.join(output,`${observe?'before':'after'}-navigation-${palette}-${width}.png`),Buffer.from(png.data,'base64'));
      }
      const target=await inspect(selector,page==='guide-first-project');
      await evaluate(`document.querySelector(${JSON.stringify(selector)}).focus({preventScroll:true,focusVisible:true})`);
      const focused=await evaluate(sample(selector));
      if(!observe && (!focused.focus || focused.outline==='none' || parseFloat(focused.outlineWidth)<2)) throw Error(page+': missing focus');
      await evaluate(`document.activeElement.blur()`);
      if(!observe && await evaluate('document.documentElement.scrollWidth>innerWidth+1')) throw Error(page+': overflow');
      const png=await call('Page.captureScreenshot',{format:'png'});
      fs.writeFileSync(path.join(output,`${observe?'before':'after'}-${page}-${palette}-${width}.png`),Buffer.from(png.data,'base64'));
      await call('Emulation.setEmulatedMedia',{features:[{name:'prefers-color-scheme',value:palette},{name:'prefers-reduced-motion',value:'reduce'}]});
      const reduced=await evaluate(sample(selector));
      if(!observe && reduced.duration.split(',').some(v=>parseFloat(v)!==0)) throw Error(page+': reduced motion ignored');
      const protectedStates=[];
      for(const protectedSelector of ['button:disabled','button[aria-pressed="true"]']){
        if(!await evaluate(`!!document.querySelector(${JSON.stringify(protectedSelector)})`)) continue;
        const state=await inspect(protectedSelector);
        if(!observe && ['background','opacity','rail','border'].some(k=>state.before[k]!==state.after[k])) throw Error(page+': protected control changed');
        protectedStates.push({selector:protectedSelector,...state});
      }
      if(!observe && page==='index'){
        await call('Emulation.setEmulatedMedia',{features:[{name:'prefers-color-scheme',value:palette},{name:'prefers-reduced-motion',value:'reduce'}]});
        const hovered=await inspect(selector);
        await call('Input.dispatchMouseEvent',{type:'mousePressed',button:'left',clickCount:1,x:hovered.after.hitX,y:hovered.after.hitY});
        const pressed=await evaluate(sample(selector));
        await call('Input.dispatchMouseEvent',{type:'mouseMoved',x:0,y:0,buttons:1});
        await call('Input.dispatchMouseEvent',{type:'mouseReleased',button:'left',clickCount:1,x:0,y:0});
        if(pressed.background===hovered.after.background || pressed.transform!==hovered.after.transform) throw Error('Pressed action lacks stable feedback');
      }
      if(!observe && runtimeErrors.length) throw Error(page+': browser errors '+runtimeErrors.join(', '));
      console.log(JSON.stringify({page,palette,width,nav,target,protectedStates,runtimeErrors}));
    }
    if(!observe && !live){
      await navigate('index','dark',1280);
      await evaluate(`{const s=document.createElement('style');s.textContent='.hero .btn:hover{transform:translateY(-8px)!important}';document.head.appendChild(s);}`);
      const control=await inspect('.hero .btn',false,'target moved');
      console.log(JSON.stringify({control:'movement rejected',problems:control.problems}));
      await navigate('storefront','dark',1280);
      const railBefore=await evaluate(`getComputedStyle(document.querySelector('.card')).borderLeftColor`);
      const plantedRail='rgb(1, 2, 3)';
      if(typeof railBefore!=='string' || !railBefore || railBefore===plantedRail) throw Error('kind rail control: mutation not distinct');
      await evaluate(`{const s=document.createElement('style');s.textContent='.card:hover{border-left-color:${plantedRail}!important}';document.head.appendChild(s);}`);
      const rail=await inspect('.card',false,'kind rail changed');
      if(rail.before.rail!==railBefore || rail.after.rail!==plantedRail) throw Error('kind rail control: mutation not delivered');
      console.log(JSON.stringify({control:'kind rail regression rejected',problems:rail.problems}));
    }
  } catch(error) {
    console.error(JSON.stringify({kind:'browser_failure_facts',phase,runtime:errorObserver.snapshot()}));
    throw error;
  } finally {
    phase = 'cleanup';
    navigationGate?.dispose();
    try {await call('Browser.close',{},null);} catch {}
    if(chrome.exitCode===null) {chrome.kill('SIGTERM');const stop=setTimeout(()=>{if(chrome.exitCode===null) chrome.kill('SIGKILL');},2000);stop.unref();}
    if(!live) await new Promise(resolve=>server.close(resolve));
    console.error(JSON.stringify({kind:'gallery_fixture_delivery', category:'gallery_document', ...galleryDelivery}));
  }
})().catch(err=>{console.error(err.message);process.exitCode=1;});
