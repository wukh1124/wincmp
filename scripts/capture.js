/**
 * WinCMP 自動化截圖工具（預設 Wails v3 桌面 WebView2 CDP 唯讀模式 + Playwright；可選 `--server` 無頭模式）。
 *
 * 預設模式會臨時建置並啟動 `-tags production,capture_cdp` 隔離執行檔（不寫改 conf/wincmp.json），
 * 透過真實 WebView2 CDP 擷取 16 張雙主題截圖（含真實 WebView2 RAM/CPU 與 Caddy/MariaDB 狀態），
 * 結束後自動關閉並清理暫存執行檔與隔離 WebView2 資料夾。
 *
 * 用法：
 *   node scripts/capture.js
 *   node scripts/capture.js --sync-website
 *   node scripts/capture.js --server
 *   node scripts/capture.js --output-dir <dir> --skip-build
 */

const fs = require('fs');
const os = require('os');
const path = require('path');
const http = require('http');
const { execFileSync, execSync, spawn } = require('child_process');
const { runBuild: runWails3Build } = require('./build-wails.js');

const PROJECT_ROOT = path.resolve(__dirname, '..');
const FRONTEND_DIR = path.join(PROJECT_ROOT, 'frontend');
const DEFAULT_SCREENSHOT_DIR = path.join(PROJECT_ROOT, 'screenshot');
const BACKUP_DIR = path.join(DEFAULT_SCREENSHOT_DIR, 'backup');
const DEV_DATA_DIR = path.join(PROJECT_ROOT, 'build', 'dev');
const CAPTURE_EXE_REL = path.join('build', 'bin', 'WinCMP-capture.exe');
const CAPTURE_EXE = path.join(PROJECT_ROOT, CAPTURE_EXE_REL);
const SERVER_EXE_REL = path.join('build', 'bin', 'WinCMP-server.exe');
const SERVER_EXE = path.join(PROJECT_ROOT, SERVER_EXE_REL);
const DEFAULT_SERVER_URL = 'http://localhost:34115';
const DEFAULT_CDP_PORT = 9222;

/** 解析命令行參數。 */
function parseArgs(argv) {
  const options = {
    syncWebsite: false,
    useServerMode: false,
    noSpawn: false,
    skipBuild: false,
    outputDir: DEFAULT_SCREENSHOT_DIR,
    customOutput: false,
    url: DEFAULT_SERVER_URL,
    cdpPort: DEFAULT_CDP_PORT,
  };

  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === '--sync-website') {
      options.syncWebsite = true;
    } else if (arg === '--server') {
      options.useServerMode = true;
    } else if (arg === '--no-spawn') {
      options.noSpawn = true;
    } else if (arg === '--skip-build') {
      options.skipBuild = true;
    } else if (arg === '--output-dir') {
      const next = argv[i + 1];
      if (!next || next.startsWith('-')) {
        throw new Error('--output-dir 需要指定目錄路徑');
      }
      options.outputDir = path.resolve(next);
      options.customOutput = true;
      i += 1;
    } else if (arg === '--url') {
      const next = argv[i + 1];
      if (!next || next.startsWith('-')) {
        throw new Error('--url 需要指定伺服器位址');
      }
      options.url = next.replace(/\/+$/, '');
      i += 1;
    } else if (arg === '--cdp-port') {
      const next = Number(argv[i + 1]);
      if (!Number.isInteger(next) || next < 1024 || next > 65535) {
        throw new Error('--cdp-port 需為 1024-65535 之間的整數');
      }
      options.cdpPort = next;
      i += 1;
    } else if (arg === '-h' || arg === '--help') {
      console.log([
        'Usage: node scripts/capture.js [options]',
        '',
        'Options:',
        '  --sync-website       Capture and sync screenshots to website/',
        '  --server             Use headless Wails v3 `-tags server` mode instead of WebView2 CDP',
        '  --no-spawn           Connect to an already running server/CDP endpoint instead of spawning',
        '  --skip-build         Reuse existing WinCMP-capture.exe / WinCMP-server.exe when spawning',
        '  --output-dir <path>  Override screenshot output directory (skips backup of screenshot/)',
        '  --url <url>          Override target server URL in --server mode (default: http://localhost:34115)',
        '  --cdp-port <port>    Override WebView2 CDP port (default: 9222)',
      ].join('\n'));
      process.exit(0);
    } else {
      throw new Error(`不支援的參數: ${arg}`);
    }
  }
  return options;
}

/** 讀取根目錄 VERSION。 */
function getTargetVersion() {
  const versionPath = path.join(PROJECT_ROOT, 'VERSION');
  if (!fs.existsSync(versionPath)) {
    throw new Error(`找不到 VERSION 檔案: ${versionPath}`);
  }
  return fs.readFileSync(versionPath, 'utf8').trim().replace(/^v/, '');
}

/** 從 git tag 取得發布前的上一版本號。 */
function getPreviousVersion(newVersion) {
  try {
    const out = execSync('git tag -l --sort=-v:refname', {
      cwd: PROJECT_ROOT,
      encoding: 'utf8',
    });
    const tags = out
      .split(/\r?\n/)
      .map((t) => t.trim().replace(/^v/, ''))
      .filter(Boolean);
    for (const t of tags) {
      if (t && t !== newVersion) {
        return t;
      }
    }
  } catch {
    console.warn('   [Warn] 讀取 git tags 失敗');
  }
  return 'unknown';
}

/** 遞迴複製目錄。 */
function copyDirSync(src, dst) {
  if (!fs.existsSync(src)) return;
  fs.mkdirSync(dst, { recursive: true });
  const entries = fs.readdirSync(src, { withFileTypes: true });
  for (const entry of entries) {
    const srcPath = path.join(src, entry.name);
    const dstPath = path.join(dst, entry.name);
    if (entry.isDirectory()) {
      copyDirSync(srcPath, dstPath);
    } else if (entry.isFile()) {
      fs.copyFileSync(srcPath, dstPath);
    }
  }
}

/** 備份當前截圖到 screenshot/backup/v{prev}/。 */
function backupExistingScreenshots(prevVersion) {
  const themes = ['dark', 'sketch'];
  const hasExisting = themes.some((td) => fs.existsSync(path.join(DEFAULT_SCREENSHOT_DIR, td)));

  if (!hasExisting) {
    console.log('[1/4] 無現有截圖，跳過備份。');
    return;
  }

  const targetBackup = path.join(BACKUP_DIR, `v${prevVersion}`);
  console.log(`[1/4] 正在備份現有截圖 -> screenshot/backup/v${prevVersion}/ ...`);

  if (fs.existsSync(targetBackup)) {
    fs.rmSync(targetBackup, { recursive: true, force: true });
  }
  fs.mkdirSync(targetBackup, { recursive: true });

  for (const td of themes) {
    const src = path.join(DEFAULT_SCREENSHOT_DIR, td);
    const dst = path.join(targetBackup, td);
    if (fs.existsSync(src)) {
      copyDirSync(src, dst);
      console.log(`   -> 已備份 ${td}`);
    }
  }
}

/** 透過 HTTP GET 取得 JSON（失敗回傳 null）。 */
function httpGetJson(url, timeoutMs = 2500) {
  return new Promise((resolve) => {
    const req = http.get(url, (res) => {
      let body = '';
      res.on('data', (chunk) => { body += chunk; });
      res.on('end', () => {
        if (res.statusCode !== 200) {
          resolve(null);
          return;
        }
        try {
          resolve(JSON.parse(body));
        } catch {
          resolve(null);
        }
      });
    });
    req.on('error', () => resolve(null));
    req.setTimeout(timeoutMs, () => {
      req.destroy();
      resolve(null);
    });
  });
}

/** 檢查 Wails v3 server /health 端點是否就緒。 */
function checkServerHealth(baseUrl) {
  return new Promise((resolve) => {
    const req = http.get(`${baseUrl}/health`, (res) => {
      res.resume();
      resolve(res.statusCode === 200);
    });
    req.on('error', () => resolve(false));
    req.setTimeout(2500, () => {
      req.destroy();
      resolve(false);
    });
  });
}

/** 輪詢等待 Wails v3 server /health 就緒。 */
async function waitForServerHealth(baseUrl, proc, timeoutMs = 25000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (proc && proc.exitCode !== null) {
      throw new Error(`WinCMP-server.exe 提早退出（exitCode=${proc.exitCode}）`);
    }
    if (await checkServerHealth(baseUrl)) {
      return;
    }
    await new Promise((r) => setTimeout(r, 300));
  }
  throw new Error(`等待 Wails v3 server 就緒逾時（${baseUrl}/health）`);
}

/** 檢查 WebView2 CDP 是否有可連線的 WinCMP 頁面目標。 */
async function hasReadyCdpPage(cdpBaseUrl) {
  const targets = await httpGetJson(`${cdpBaseUrl}/json/list`, 2000);
  if (!Array.isArray(targets)) {
    return false;
  }
  return targets.some((t) => t && t.type === 'page' && typeof t.url === 'string' && t.url.includes('wails.localhost'));
}

/** 輪詢等待 WebView2 CDP 頁面目標就緒。 */
async function waitForCdpReady(cdpBaseUrl, proc, timeoutMs = 30000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (proc && proc.exitCode !== null) {
      throw new Error(`WinCMP-capture.exe 提早退出（exitCode=${proc.exitCode}）`);
    }
    if (await hasReadyCdpPage(cdpBaseUrl)) {
      return;
    }
    await new Promise((r) => setTimeout(r, 350));
  }
  throw new Error(`等待 WebView2 CDP 目標就緒逾時（${cdpBaseUrl}/json/list）`);
}

/** 檢查 Playwright 模組。 */
function ensurePlaywrightInstalled() {
  const playwrightPkg = path.join(FRONTEND_DIR, 'node_modules', 'playwright');
  if (!fs.existsSync(playwrightPkg)) {
    console.log('   [Notice] 未偵測到 Playwright，正在安裝前端依賴...');
    execSync('npm install', { cwd: FRONTEND_DIR, stdio: 'inherit' });
    execSync('npx playwright install chromium', { cwd: FRONTEND_DIR, stdio: 'inherit' });
  }
}

/** 執行 Playwright 截圖腳本。 */
function runPlaywrightCapture(envOverrides) {
  return new Promise((resolve, reject) => {
    const captureScript = path.join(FRONTEND_DIR, 'scripts', 'capture.cjs');
    console.log('[3/4] 啟動 Playwright 進行頁面與主題擷圖...');
    const proc = spawn(process.execPath, [captureScript], {
      cwd: FRONTEND_DIR,
      stdio: 'inherit',
      env: {
        ...process.env,
        ...envOverrides,
      },
    });

    proc.on('close', (code) => {
      if (code === 0) {
        resolve();
      } else {
        reject(new Error(`截圖腳本異常退出，代碼: ${code}`));
      }
    });
    proc.on('error', (err) => reject(err));
  });
}

/** 終止本腳本啟動的暫時性 WinCMP 行程樹（含 WebView2 子進程）。 */
async function stopChildProcessTree(proc) {
  if (!proc || proc.exitCode !== null) {
    return;
  }
  if (process.platform === 'win32' && proc.pid) {
    try {
      execFileSync('taskkill', ['/PID', String(proc.pid), '/T', '/F'], { stdio: 'ignore' });
    } catch {
      // 進程可能已結束
    }
  } else {
    try {
      proc.kill('SIGINT');
    } catch {
      // ignore
    }
  }
  const deadline = Date.now() + 4000;
  while (proc.exitCode === null && Date.now() < deadline) {
    await new Promise((r) => setTimeout(r, 150));
  }
  if (proc.exitCode === null) {
    try {
      proc.kill('SIGKILL');
    } catch {
      // ignore
    }
  }
}

/** 帶重試清理暫存檔或目錄（避開 Windows 行程剛關閉時的短暫檔案鎖定）。 */
async function removeWithRetry(targetPath, isDir = false) {
  for (let attempt = 0; attempt < 5; attempt += 1) {
    if (!fs.existsSync(targetPath)) {
      return;
    }
    try {
      if (isDir) {
        fs.rmSync(targetPath, { recursive: true, force: true });
      } else {
        fs.unlinkSync(targetPath);
      }
      return;
    } catch {
      await new Promise((r) => setTimeout(r, 300));
    }
  }
}

async function main() {
  const options = parseArgs(process.argv.slice(2));
  const modeTitle = options.useServerMode ? 'Wails v3 Server' : 'Wails v3 Desktop WebView2 CDP';

  console.log('===================================================');
  console.log(`   WinCMP 自動化截圖工具 (${modeTitle})`);
  console.log('===================================================');

  const newVersion = getTargetVersion();
  const prevVersion = getPreviousVersion(newVersion);
  console.log(`[目標版本] v${newVersion}`);
  console.log(`[前一版本] v${prevVersion}`);
  console.log(`[輸出目錄] ${options.outputDir}`);

  // 1. 備份舊圖（僅在寫入正式 screenshot/ 目錄時執行）
  if (!options.customOutput) {
    backupExistingScreenshots(prevVersion);
  } else {
    console.log('[1/4] 使用自訂輸出目錄，跳過備份 screenshot/。');
  }

  let childProc = null;
  let builtTempExe = null;
  let tempWebviewDataDir = null;

  try {
    let captureEnv = {
      WINCMP_CAPTURE_OUTPUT_DIR: options.outputDir,
    };

    if (options.useServerMode) {
      // 無頭 -tags server 模式
      console.log(`[2/4] 檢查 Wails v3 伺服器 (${options.url}/health)...`);
      const alreadyRunning = await checkServerHealth(options.url);
      if (alreadyRunning) {
        console.log('   -> 偵測到執行中的 Wails v3 伺服器，將直接連線。');
      } else {
        if (options.noSpawn) {
          throw new Error(`無法連線至 ${options.url}/health（已指定 --no-spawn）。`);
        }
        if (!options.skipBuild || !fs.existsSync(SERVER_EXE)) {
          console.log('   -> 建置 Wails v3 headless server 執行檔...');
          runWails3Build({
            projectRoot: PROJECT_ROOT,
            server: true,
            output: SERVER_EXE_REL,
          });
          builtTempExe = SERVER_EXE;
        } else {
          console.log(`   -> 沿用既有伺服器執行檔: ${SERVER_EXE_REL}`);
        }

        const parsedUrl = new URL(options.url);
        const host = parsedUrl.hostname || 'localhost';
        const port = parsedUrl.port || '34115';

        console.log(`   -> 啟動唯讀模式伺服器 (${host}:${port}, WINCMP_DEV_DIR=build/dev)...`);
        childProc = spawn(SERVER_EXE, ['--capture-readonly'], {
          cwd: PROJECT_ROOT,
          env: {
            ...process.env,
            WINCMP_DEV_DIR: DEV_DATA_DIR,
            WINCMP_CAPTURE_READONLY: '1',
            WAILS_SERVER_HOST: host,
            WAILS_SERVER_PORT: String(port),
          },
          stdio: ['ignore', 'pipe', 'pipe'],
        });

        childProc.stdout.on('data', (chunk) => process.stdout.write(`[server] ${chunk}`));
        childProc.stderr.on('data', (chunk) => process.stderr.write(`[server:err] ${chunk}`));

        await waitForServerHealth(options.url, childProc, 25000);
        console.log('   -> Wails v3 伺服器已就緒。');
      }
      captureEnv.WINCMP_CAPTURE_URL = options.url;
    } else {
      // 預設：桌面 WebView2 CDP 模式（真實呈現 WebView2 RAM/CPU 與所有桌面行為）
      const cdpUrl = `http://127.0.0.1:${options.cdpPort}`;
      console.log(`[2/4] 檢查桌面 WebView2 CDP 端點 (${cdpUrl})...`);
      const alreadyReady = await hasReadyCdpPage(cdpUrl);
      if (alreadyReady) {
        console.log('   -> 偵測到執行中的 WebView2 CDP 視窗，將直接連線。');
      } else {
        if (options.noSpawn) {
          throw new Error(`無法連線至 ${cdpUrl}/json/list（已指定 --no-spawn）。`);
        }
        if (!options.skipBuild || !fs.existsSync(CAPTURE_EXE)) {
          console.log('   -> 建置截圖專用桌面執行檔 (-tags production,capture_cdp)...');
          runWails3Build({
            projectRoot: PROJECT_ROOT,
            captureCdp: true,
            output: CAPTURE_EXE_REL,
          });
          builtTempExe = CAPTURE_EXE;
        } else {
          console.log(`   -> 沿用既有截圖執行檔: ${CAPTURE_EXE_REL}`);
        }

        tempWebviewDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'wincmp-capture-wv2-'));
        console.log(`   -> 啟動唯讀桌面實例 (CDP port=${options.cdpPort}, WINCMP_DEV_DIR=build/dev)...`);
        childProc = spawn(CAPTURE_EXE, ['--capture-readonly'], {
          cwd: PROJECT_ROOT,
          env: {
            ...process.env,
            WINCMP_DEV_DIR: DEV_DATA_DIR,
            WINCMP_CAPTURE_READONLY: '1',
            WINCMP_CDP_PORT: String(options.cdpPort),
            WINCMP_WEBVIEW_USERDATA: tempWebviewDataDir,
          },
          stdio: ['ignore', 'pipe', 'pipe'],
        });

        childProc.stdout.on('data', (chunk) => process.stdout.write(`[app] ${chunk}`));
        childProc.stderr.on('data', (chunk) => process.stderr.write(`[app:err] ${chunk}`));

        await waitForCdpReady(cdpUrl, childProc, 30000);
        console.log('   -> 桌面 WebView2 CDP 已就緒。');
      }
      captureEnv.WINCMP_CAPTURE_CDP_URL = cdpUrl;
    }

    // 3. 確保 Playwright 就緒並截圖
    ensurePlaywrightInstalled();
    await runPlaywrightCapture(captureEnv);
  } finally {
    if (childProc) {
      console.log('[清理] 正在關閉暫時性 WinCMP 截圖實例...');
      await stopChildProcessTree(childProc);
    }
    if (builtTempExe && !options.skipBuild) {
      await removeWithRetry(builtTempExe, false);
    }
    if (tempWebviewDataDir) {
      await removeWithRetry(tempWebviewDataDir, true);
    }
  }

  console.log('\n===================================================');
  console.log(`[成功] v${newVersion} 截圖已更新完畢！`);
  if (!options.customOutput) {
    console.log(`歷史截圖已備份至: screenshot/backup/v${prevVersion}/`);
  }
  console.log('===================================================');

  // 4. 若指定 --sync-website，自動同步至 website/
  if (options.syncWebsite) {
    console.log('\n[同步官網] 偵測到 --sync-website，正在同步至 website/...');
    const syncScript = path.join(__dirname, 'sync-website.js');
    if (fs.existsSync(syncScript)) {
      const { syncWebsite } = require(syncScript);
      if (typeof syncWebsite === 'function') {
        syncWebsite();
      }
    }
  } else if (!options.customOutput) {
    console.log('\n提示: 如需同步截圖至官網目錄進行本地測試，可執行:');
    console.log('  node scripts/sync-website.js');
  }
}

main().catch((err) => {
  console.error('\n[執行失敗]', err.message);
  process.exit(1);
});
