/**
 * WinCMP 自動化截圖工具（Wails v3 `-tags server` 唯讀模式 + Playwright）。
 *
 * 預設自動編譯並以 `--capture-readonly` 啟動暫時性的 Wails v3 server（不寫改 conf/wincmp.json），
 * 擷取 16 張雙主題（dark/sketch）截圖後優雅停止並清理暫存二進位。
 *
 * 用法：
 *   node scripts/capture.js
 *   node scripts/capture.js --sync-website
 *   node scripts/capture.js --no-spawn --url http://localhost:34115
 *   node scripts/capture.js --output-dir <dir> --skip-build
 */

const fs = require('fs');
const path = require('path');
const http = require('http');
const { execSync, spawn } = require('child_process');
const { runBuild: runWails3Build } = require('./build-wails.js');

const PROJECT_ROOT = path.resolve(__dirname, '..');
const FRONTEND_DIR = path.join(PROJECT_ROOT, 'frontend');
const DEFAULT_SCREENSHOT_DIR = path.join(PROJECT_ROOT, 'screenshot');
const BACKUP_DIR = path.join(DEFAULT_SCREENSHOT_DIR, 'backup');
const DEV_DATA_DIR = path.join(PROJECT_ROOT, 'build', 'dev');
const SERVER_EXE_REL = path.join('build', 'bin', 'WinCMP-server.exe');
const SERVER_EXE = path.join(PROJECT_ROOT, SERVER_EXE_REL);
const DEFAULT_SERVER_URL = 'http://localhost:34115';

/** 解析命令行參數。 */
function parseArgs(argv) {
  const options = {
    syncWebsite: false,
    noSpawn: false,
    skipBuild: false,
    outputDir: DEFAULT_SCREENSHOT_DIR,
    customOutput: false,
    url: DEFAULT_SERVER_URL,
  };

  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === '--sync-website') {
      options.syncWebsite = true;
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
    } else if (arg === '-h' || arg === '--help') {
      console.log([
        'Usage: node scripts/capture.js [options]',
        '',
        'Options:',
        '  --sync-website       Capture and sync screenshots to website/',
        '  --no-spawn           Connect to an already running Wails v3 server instead of spawning one',
        '  --skip-build         Reuse existing build/bin/WinCMP-server.exe when spawning',
        '  --output-dir <path>  Override screenshot output directory (skips backup of screenshot/)',
        '  --url <url>          Override target server URL (default: http://localhost:34115)',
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
function runPlaywrightCapture(targetUrl, outputDir) {
  return new Promise((resolve, reject) => {
    const captureScript = path.join(FRONTEND_DIR, 'scripts', 'capture.cjs');
    console.log('[3/4] 啟動 Playwright 進行頁面與主題擷圖...');
    const proc = spawn(process.execPath, [captureScript], {
      cwd: FRONTEND_DIR,
      stdio: 'inherit',
      env: {
        ...process.env,
        WINCMP_CAPTURE_URL: targetUrl,
        WINCMP_CAPTURE_OUTPUT_DIR: outputDir,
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

/** 優雅關閉本腳本啟動的暫時性 Wails v3 server。 */
async function stopServerProcess(proc) {
  if (!proc || proc.exitCode !== null) {
    return;
  }
  try {
    proc.kill('SIGINT');
  } catch {
    // 忽略已終止狀態
  }
  const deadline = Date.now() + 3000;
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

async function main() {
  const options = parseArgs(process.argv.slice(2));

  console.log('===================================================');
  console.log('     WinCMP 自動化截圖工具 (Wails v3 Server)       ');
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

  // 2. 確認或自動啟動 Wails v3 server（唯讀模式）
  console.log(`[2/4] 檢查 Wails v3 伺服器 (${options.url}/health)...`);
  let serverProc = null;
  let builtTempServer = false;

  try {
    const alreadyRunning = await checkServerHealth(options.url);
    if (alreadyRunning) {
      console.log('   -> 偵測到執行中的 Wails v3 伺服器，將直接連線。');
    } else {
      if (options.noSpawn) {
        throw new Error(
          `無法連線至 ${options.url}/health（已指定 --no-spawn）。請先啟動 WinCMP-server.exe --capture-readonly 或移除 --no-spawn。`
        );
      }

      if (!options.skipBuild || !fs.existsSync(SERVER_EXE)) {
        console.log('   -> 建置 Wails v3 headless server 執行檔...');
        runWails3Build({
          projectRoot: PROJECT_ROOT,
          server: true,
          output: SERVER_EXE_REL,
        });
        builtTempServer = true;
      } else {
        console.log(`   -> 沿用既有伺服器執行檔: ${SERVER_EXE_REL}`);
      }

      const parsedUrl = new URL(options.url);
      const host = parsedUrl.hostname || 'localhost';
      const port = parsedUrl.port || '34115';

      console.log(`   -> 啟動唯讀模式伺服器 (${host}:${port}, WINCMP_DEV_DIR=build/dev)...`);
      serverProc = spawn(SERVER_EXE, ['--capture-readonly'], {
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

      serverProc.stdout.on('data', (chunk) => process.stdout.write(`[server] ${chunk}`));
      serverProc.stderr.on('data', (chunk) => process.stderr.write(`[server:err] ${chunk}`));

      await waitForServerHealth(options.url, serverProc, 25000);
      console.log('   -> Wails v3 伺服器已就緒。');
    }

    // 3. 確保 Playwright 就緒並截圖
    ensurePlaywrightInstalled();
    await runPlaywrightCapture(options.url, options.outputDir);
  } finally {
    if (serverProc) {
      console.log('[清理] 正在停止暫時性 Wails v3 伺服器...');
      await stopServerProcess(serverProc);
    }
    if (builtTempServer && !options.skipBuild && fs.existsSync(SERVER_EXE)) {
      try {
        fs.unlinkSync(SERVER_EXE);
      } catch {
        // 檔案尚未釋放時忽略，下次建置或 task clean 會覆蓋清理
      }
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
