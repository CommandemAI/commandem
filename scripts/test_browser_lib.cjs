'use strict';
// A fake launcher records which binary ran and how it was told to stop.
// No real browser is started.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawn} = require('node:child_process');
const {createBrowser, SYSTEM_CHROME} = require('./lib/browser.cjs');

const root = fs.mkdtempSync(path.join(os.tmpdir(), 'browser-lib-'));
const results = [];
async function test(id, body) {
  try { await body(); results.push({id, verdict: 'PASS'}); }
  catch (error) { results.push({id, verdict: 'FAIL', error: error.message}); }
  console.log(JSON.stringify(results.at(-1)));
}
function fake(name, ignoreTerm, cloneDir) {
  const bin = path.join(root, name), rec = bin + '.rec';
  const trap = ignoreTerm ? `trap 'echo TERM-IGNORED >> "${rec}"' TERM` : `trap 'echo TERM >> "${rec}"; exit 0' TERM`;
  fs.writeFileSync(bin, `#!/bin/bash\necho "BIN $0" >> "${rec}"\n${trap}\nmkdir -p "${cloneDir}/clone-$$"\nwhile true; do sleep 0.05; done\n`, {mode: 0o755});
  return {bin, rec};
}
const wait = async cond => { for (let i = 0; i < 200 && !cond(); i++) await new Promise(r => setTimeout(r, 25)); };

(async () => {
  const tmp = path.join(root, 'T'); fs.mkdirSync(tmp);
  const clones = path.join(root, 'X', 'com.google.Chrome.code_sign_clone'); fs.mkdirSync(clones, {recursive: true});
  fs.mkdirSync(path.join(clones, 'older-clone'));

  await test('prefers_newest_managed_headless_shell_over_system_chrome', () => {
    const home = path.join(root, 'home');
    for (const b of [1223, 1243]) {
      const d = path.join(home, `Library/Caches/ms-playwright/chromium_headless_shell-${b}/chrome-headless-shell-mac-arm64`);
      fs.mkdirSync(d, {recursive: true}); fs.writeFileSync(path.join(d, 'chrome-headless-shell'), '#!/bin/sh\n', {mode: 0o755});
    }
    const b = createBrowser({env: {}, home, tmp});
    assert.match(b.path(), /chromium_headless_shell-1243/);
    assert.deepEqual(b.args(['--headless=new', '--x']), ['--headless', '--x']);
    assert.equal(createBrowser({env: {}, home: path.join(root, 'nohome'), tmp}).path(), SYSTEM_CHROME);
    assert.deepEqual(createBrowser({env: {}, home: path.join(root, 'nohome'), tmp}).args(['--headless=new']), ['--headless=new']);
  });
  await test('sigterm_first_then_removes_only_its_own_clone', async () => {
    const f = fake('fake-a', false, clones);
    const b = createBrowser({env: {COMMANDEM_CHROME: f.bin}, home: path.join(root, 'nohome'), tmp, grace: 3000});
    assert.equal(b.path(), f.bin);
    const mark = b.cloneMark();
    const child = spawn(b.path(), [], {stdio: 'ignore'});
    await wait(() => fs.existsSync(f.rec) && fs.readdirSync(clones).length === 2);
    assert.equal(await b.stop(child, mark), true);
    const rec = fs.readFileSync(f.rec, 'utf8');
    assert.match(rec, new RegExp('BIN ' + f.bin)); assert.match(rec, /^TERM$/m);
    assert.deepEqual(fs.readdirSync(clones), ['older-clone']);
  });
  await test('escalates_to_sigkill_after_the_grace_period', async () => {
    const f = fake('fake-b', true, clones);
    const b = createBrowser({env: {COMMANDEM_CHROME: f.bin}, home: path.join(root, 'nohome'), tmp, grace: 300});
    const child = spawn(b.path(), [], {stdio: 'ignore'});
    await wait(() => fs.existsSync(f.rec));
    assert.equal(await b.stop(child, b.cloneMark()), false);
    assert.equal(child.signalCode, 'SIGKILL');
  });
  fs.rmSync(root, {recursive: true, force: true});
  if (results.some(r => r.verdict !== 'PASS')) process.exitCode = 1;
})();
