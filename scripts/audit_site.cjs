#!/usr/bin/env node
// Optional real-Chrome audit. Uses an already cached Lighthouse; never installs
// dependencies, deploys, contacts agents or writes into a research root.
const http = require('node:http');
const fs = require('node:fs');
const path = require('node:path');
const {promisify} = require('node:util');
const execFile = promisify(require('node:child_process').execFile);
const {browser} = require('./lib/browser.cjs');

(async () => {
  const root = path.resolve(__dirname, '../dist');
  const output = process.argv[2];
  if (!output || !path.isAbsolute(output) || !output.startsWith('/tmp/')) throw new Error('Provide an explicit /tmp/ evidence directory');
  fs.mkdirSync(output, {recursive:true, mode:0o700});
  const server = http.createServer((req,res) => {
    const url = new URL(req.url, 'http://localhost');
    if (url.pathname.startsWith('/api/registry/v1/')) {
      res.setHeader('Content-Type','application/json');
      res.end(JSON.stringify({recipes:[],plugins:[],skills:[]})); return;
    }
    const file = path.resolve(root, '.' + decodeURIComponent(url.pathname === '/' ? '/index.html' : url.pathname));
    if (!file.startsWith(root + path.sep)) {res.writeHead(403);res.end();return;}
    fs.readFile(file,(err,body) => {
      if(err){res.writeHead(404);res.end();return;}
      const mime={'.html':'text/html','.js':'text/javascript','.css':'text/css','.png':'image/png','.webp':'image/webp','.svg':'image/svg+xml','.json':'application/json','.xml':'application/xml'};
      res.setHeader('Content-Type',mime[path.extname(file)] || 'application/octet-stream');
      // Deterministic light-palette fixture: suppress only the authored dark
      // media override, including linked CSS. This is not OS-theme acceptance.
      if (url.searchParams.get('palette') === 'light' && ['.html','.css'].includes(path.extname(file))) {
        body = Buffer.from(body.toString().replaceAll('(prefers-color-scheme:dark)','not all').replaceAll('(prefers-color-scheme: dark)','not all').replace(/href="\.\/content\.css(?:\?[^"\s]*)?"/g, href => href.slice(0,-1)+(href.includes('?')?'&':'?')+'palette=light"'));
      }
      res.end(body);
    });
  });
  await new Promise(resolve => server.listen(0,'127.0.0.1',resolve));
  const full = new Set(['index','docs','storefront','gallery','journal','releases']);
  let failed = false;
  try {
    const files = fs.readdirSync(root).filter(x=>x.endsWith('.html') && x !== '404.html').sort();
    let jobs = process.argv[3] === '--light-only' ? ['guide-first-project','capabilities','docs','gallery','storefront','index','reference','reference-settings','reference-preferences'].map(slug=>({file:slug+'.html',light:true})) : files.map(file=>({file,light:false}));
    if ((process.argv[3] || '').startsWith('--page=')) {
      const selected = process.argv[3].slice(7) + '.html';
      if(!files.includes(selected)) throw new Error('Page is not in the built publication set');
      jobs = [{file:selected,light:false}];
    }
    for(const {file,light} of jobs) {
      const slug = file.slice(0,-5)+(light?'-light':''), report = path.join(output,slug+'.json');
      const cloneMark = browser.cloneMark();
      try { await execFile('npm',['exec','--offline','--','lighthouse',`http://127.0.0.1:${server.address().port}/${file}${light?'?palette=light':''}`,
        '--quiet','--chrome-flags=--headless --disable-gpu','--output=json','--output-path='+report,
        '--only-categories='+ (full.has(slug) ? 'performance,accessibility,best-practices,seo' : 'accessibility,seo')],
        {timeout:90000,maxBuffer:1024*1024,env:{...process.env,CHROME_PATH:browser.path()}}); }
      finally { browser.removeNewClones(cloneMark); } // lighthouse's launcher ends Chrome itself; drop the clone it leaves
      const data = JSON.parse(fs.readFileSync(report,'utf8'));
      const scores = Object.fromEntries(Object.entries(data.categories).map(([k,v])=>[k,Math.round(v.score*100)]));
      const issues = Object.values(data.audits).filter(x=> x.scoreDisplayMode === 'binary' && x.score === 0).map(x=>x.id);
      console.log(JSON.stringify({page:slug,scores,issues}));
      if(scores.accessibility !== 100 || scores.seo !== 100) failed = true;
    }
  } finally { await new Promise(resolve=>server.close(resolve)); }
  // Scores are scoped to local automated checks with an empty-registry fixture.
  // Human usability, live headers, hosting injections and downloads are separate.
  if(failed) process.exitCode=1;
})().catch(err=>{console.error(err.message);process.exitCode=1;});
