'use strict';
// Shared browser launcher for the site and docs acceptance scripts.
//
// Why (2026-11-30): every launch of the system Google Chrome app on macOS
// copies the app into <cache>/com.google.Chrome.code_sign_clone and removes the
// copy only when Chrome exits gracefully. The scripts ended Chrome with a
// SIGKILL fallback after two seconds, and 3,123 clones piled up in eleven days.
// This module (1) prefers Playwright's managed chrome-headless-shell, a plain
// binary that makes no clone, (2) stops any browser with SIGTERM and waits,
// and (3) removes the clone entries its own launch left. No new dependency: it
// only locates a browser that is already installed.
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');

const SYSTEM_CHROME = '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';
const CLONE_NAME = 'com.google.Chrome.code_sign_clone';

function createBrowser({env = process.env, home = os.homedir(), tmp = os.tmpdir(), fsx = fs, grace = 5000} = {}) {
  const exists = p => { try { return fsx.statSync(p).isFile(); } catch { return false; } };
  const list = d => { try { return fsx.readdirSync(d); } catch { return []; } };
  const build = name => Number((/headless_shell-(\d+)/.exec(name) || [])[1] || 0);

  function managedShells() {
    const found = [];
    const mac = path.join(home, 'Library/Caches/ms-playwright');
    const linux = path.join(home, '.cache/ms-playwright');
    for (const root of [mac, linux]) {
      for (const dir of list(root).filter(n => n.startsWith('chromium_headless_shell-'))) {
        for (const sub of list(path.join(root, dir))) {
          for (const bin of ['chrome-headless-shell', 'headless_shell']) {
            const p = path.join(root, dir, sub, bin);
            if (exists(p)) found.push(p);
          }
        }
      }
    }
    return found.sort((a, b) => build(b) - build(a));
  }
  const isShell = p => ['chrome-headless-shell', 'headless_shell'].includes(path.basename(p));

  // COMMANDEM_CHROME wins, then the newest managed shell, then the system app.
  function resolve() {
    if (env.COMMANDEM_CHROME && exists(env.COMMANDEM_CHROME)) return env.COMMANDEM_CHROME;
    return managedShells()[0] || SYSTEM_CHROME;
  }
  // A headless shell has one mode; give it --headless instead of --headless=new.
  function args(list_) {
    return isShell(resolve()) ? list_.map(a => (a === '--headless=new' ? '--headless' : a)) : list_;
  }
  const cloneDir = () => path.join(path.dirname(path.resolve(tmp)), 'X', CLONE_NAME);
  function cloneMark() { return new Set(list(cloneDir())); }
  function removeNewClones(before) {
    let n = 0;
    for (const name of list(cloneDir())) {
      if (before.has(name)) continue;
      try { fsx.rmSync(path.join(cloneDir(), name), {recursive: true, force: true}); n++; } catch {}
    }
    return n;
  }
  // Ask the browser to exit (SIGTERM), wait up to `grace`, only then SIGKILL.
  // Resolves true when it left on its own. Removes this launch's clone after.
  async function stop(child, mark) {
    let graceful = true;
    if (child && child.exitCode === null && child.signalCode === null) {
      const exited = new Promise(r => child.once('exit', r));
      child.kill('SIGTERM');
      let timer;
      const forced = new Promise(r => { timer = setTimeout(() => r('forced'), grace); });
      if ((await Promise.race([exited, forced])) === 'forced') {
        graceful = false;
        child.kill('SIGKILL');
        await exited;
      }
      clearTimeout(timer);
    }
    if (mark && !isShell(resolve())) removeNewClones(mark);
    return graceful;
  }
  return {path: resolve, args, isShell, cloneDir, cloneMark, removeNewClones, stop, managedShells};
}

module.exports = {createBrowser, browser: createBrowser(), SYSTEM_CHROME, CLONE_NAME};
