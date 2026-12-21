/**
 * WinCMP 自動化發行打包腳本（Wails Windows App）。
 *
 * 取代既有 bat/release.ps1 與根目錄 release.bat（見 AGENTS.md §1 腳本規範）：
 * 1. 讀取並嚴格校驗根目錄 VERSION
 * 2. 透過 Wails 編譯發行版（支援 --skip-build 沿用既有產物）並校正 Medium 完整性等級
 * 3. 組裝 ../wincmp-release-only/wincmp_vX.Y.Z/（模板 + 合併官方 conf + 執行檔 + 清理多餘檔案）
 * 4. 產出 wincmp-vX.Y.Z-win-x64.zip 與獨立自動更新檔 WinCMP_vX.Y.Z.exe
 * 5. 校驗 release_note/vX.Y.Z/ 雙語說明與發布日期行
 * 6. 產生標準 UTF-8（無 BOM）SHA-256 checksums.txt
 * 7. 非 CI 環境自動執行 scripts/sync-website.js 同步本地官網預覽資源
 *
 * 用法：
 *   node scripts/release.js
 *   node scripts/release.js --skip-build
 *   node scripts/release.js --output-dir <dir> --skip-website-sync
 */

const crypto = require('crypto');
const { execFileSync } = require('child_process');
const fs = require('fs');
const path = require('path');

const DEFAULT_PROJECT_ROOT = path.resolve(__dirname, '..');
const SEMVER_PATTERN = /^\d+\.\d+\.\d+$/;
const ARCH = 'x64';
const REQUIRED_RELEASE_DOCS = ['readme.md', 'LICENSE', 'THIRD-PARTY-NOTICES.md'];
const MIN_PE_SIZE_BYTES = 64;

/** 讀取並嚴格驗證 VERSION（防止路徑遍歷與參數注入）。 */
function readVersion(projectRoot) {
  const versionPath = path.join(projectRoot, 'VERSION');
  if (!fs.existsSync(versionPath)) {
    throw new Error(`VERSION file not found at ${versionPath}. Make sure you run this script within the WinCMP project.`);
  }

  let version = fs.readFileSync(versionPath, 'utf8').trim();
  if (version.startsWith('v')) {
    version = version.slice(1);
  }
  if (!SEMVER_PATTERN.test(version)) {
    throw new Error(`Invalid VERSION format '${version}': expected semantic version x.y.z`);
  }
  return version;
}

/** 格式化本地日期為 YYYY-MM-DD。 */
function formatLocalDate(date = new Date()) {
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, '0');
  const day = String(date.getDate()).padStart(2, '0');
  return `${year}-${month}-${day}`;
}

/** 解析命令行參數（未知旗標一律拒絕）。 */
function parseArgs(argv) {
  const options = {
    skipBuild: false,
    skipWebsiteSync: false,
    outputDir: null,
    help: false,
  };

  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === '--skip-build') {
      options.skipBuild = true;
    } else if (arg === '--skip-website-sync') {
      options.skipWebsiteSync = true;
    } else if (arg === '--output-dir') {
      const next = argv[i + 1];
      if (!next || next.startsWith('-')) {
        throw new Error('Option --output-dir requires a directory path.');
      }
      options.outputDir = next;
      i += 1;
    } else if (arg === '-h' || arg === '--help') {
      options.help = true;
    } else {
      throw new Error(`Unknown option: ${arg}`);
    }
  }

  return options;
}

function printUsage() {
  console.log([
    'Usage: node scripts/release.js [options]',
    '',
    'Options:',
    '  --skip-build          Skip `wails build` and reuse existing build/bin/wincmp.exe',
    '  --skip-website-sync   Skip local scripts/sync-website.js execution',
    '  --output-dir <path>   Override output parent directory (default: ../wincmp-release-only)',
    '  -h, --help            Show this help message',
  ].join('\n'));
}

/** 驗證目標執行檔具備 Windows PE 的 MZ 標頭且大小合理。 */
function assertValidPEFile(filePath) {
  if (!fs.existsSync(filePath)) {
    throw new Error(`Executable not found: ${filePath}`);
  }
  const stat = fs.statSync(filePath);
  if (!stat.isFile() || stat.size < MIN_PE_SIZE_BYTES) {
    throw new Error(`Executable is invalid or truncated (${stat.size} bytes): ${filePath}`);
  }

  const header = Buffer.alloc(2);
  const fd = fs.openSync(filePath, 'r');
  try {
    const bytesRead = fs.readSync(fd, header, 0, 2, 0);
    if (bytesRead < 2 || header[0] !== 0x4d || header[1] !== 0x5a) {
      throw new Error(`Executable failed Windows PE (MZ) header check: ${filePath}`);
    }
  } finally {
    fs.closeSync(fd);
  }
}

/** 驗證 ZIP 檔案具備標準 PK 檔頭且非空。 */
function assertValidZipFile(filePath) {
  if (!fs.existsSync(filePath)) {
    throw new Error(`Zip archive was not created: ${filePath}`);
  }
  const stat = fs.statSync(filePath);
  if (!stat.isFile() || stat.size < 22) {
    throw new Error(`Zip archive is empty or truncated (${stat.size} bytes): ${filePath}`);
  }

  const header = Buffer.alloc(2);
  const fd = fs.openSync(filePath, 'r');
  try {
    const bytesRead = fs.readSync(fd, header, 0, 2, 0);
    if (bytesRead < 2 || header[0] !== 0x50 || header[1] !== 0x4b) {
      throw new Error(`Zip archive failed PK header check: ${filePath}`);
    }
  } finally {
    fs.closeSync(fd);
  }
}

/**
 * 遞迴合併複製目錄（不刪除目標既有檔案，保留如 packaging/wincmp/conf/ssl/cacert.pem）。
 * 跳過符號連結以避免意外越界讀取。
 */
function copyDirMergeSync(srcDir, dstDir) {
  if (!fs.existsSync(srcDir)) {
    throw new Error(`Source directory not found: ${srcDir}`);
  }
  fs.mkdirSync(dstDir, { recursive: true });

  const entries = fs.readdirSync(srcDir, { withFileTypes: true });
  for (const entry of entries) {
    if (entry.isSymbolicLink()) {
      continue;
    }
    const srcPath = path.join(srcDir, entry.name);
    const dstPath = path.join(dstDir, entry.name);
    if (entry.isDirectory()) {
      copyDirMergeSync(srcPath, dstPath);
    } else if (entry.isFile()) {
      fs.copyFileSync(srcPath, dstPath);
    }
  }
}

/** 遞迴移除符合條件的檔案並回傳已刪除數量。 */
function removeMatchingFilesSync(rootDir, predicate) {
  let removed = 0;
  if (!fs.existsSync(rootDir)) {
    return removed;
  }

  const entries = fs.readdirSync(rootDir, { withFileTypes: true });
  for (const entry of entries) {
    const fullPath = path.join(rootDir, entry.name);
    if (entry.isDirectory()) {
      removed += removeMatchingFilesSync(fullPath, predicate);
    } else if (entry.isFile() && predicate(entry.name, fullPath)) {
      fs.unlinkSync(fullPath);
      removed += 1;
    }
  }
  return removed;
}

/** 清空目錄頂層的普通檔案（保留目錄與子目錄結構）。 */
function clearDirectoryFilesSync(dirPath) {
  if (!fs.existsSync(dirPath)) {
    return 0;
  }
  let removed = 0;
  const entries = fs.readdirSync(dirPath, { withFileTypes: true });
  for (const entry of entries) {
    if (entry.isFile()) {
      fs.unlinkSync(path.join(dirPath, entry.name));
      removed += 1;
    }
  }
  return removed;
}

/** 遞迴清空 data/ 所有子目錄內的檔案，但完整保留空子目錄結構。 */
function clearSubdirectoryFilesSync(dataDir) {
  if (!fs.existsSync(dataDir)) {
    return 0;
  }
  let removed = 0;
  const entries = fs.readdirSync(dataDir, { withFileTypes: true });
  for (const entry of entries) {
    if (entry.isDirectory()) {
      const subDir = path.join(dataDir, entry.name);
      removed += clearDirectoryFilesSync(subDir);
      removed += clearSubdirectoryFilesSync(subDir);
    }
  }
  return removed;
}

/** 檢查 Windows 上正式版 WinCMP.exe 是否正在執行，避免 build 覆寫失敗。 */
function isWinCMPRunningOnWindows() {
  if (process.platform !== 'win32') {
    return false;
  }
  try {
    const out = execFileSync('tasklist', ['/FI', 'IMAGENAME eq WinCMP.exe', '/NH'], {
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'ignore'],
    });
    return /(?:^|\r?\n)WinCMP\.exe\s+/i.test(out);
  } catch {
    return false;
  }
}

/** 將目錄或執行檔校正回 Medium 完整性等級，避免 Low IL 導致 WebView2 閃退。 */
function repairMediumIntegrityLevel(targetPath, isDir) {
  if (process.platform !== 'win32' || !fs.existsSync(targetPath)) {
    return;
  }
  const level = isDir ? '(OI)(CI)Medium' : 'Medium';
  try {
    execFileSync('icacls', [targetPath, '/setintegritylevel', level], {
      stdio: 'ignore',
    });
  } catch (err) {
    console.warn(`    [Warn] Could not set Medium integrity level on ${targetPath}: ${err.message}`);
  }
}

/** 尋找建置完成的 Wails 執行檔。 */
function resolveBuiltExe(projectRoot) {
  const candidates = [
    path.join(projectRoot, 'build', 'bin', 'wincmp.exe'),
    path.join(projectRoot, 'build', 'bin', 'WinCMP.exe'),
  ];
  for (const candidate of candidates) {
    if (fs.existsSync(candidate)) {
      return candidate;
    }
  }
  throw new Error(`Could not find built executable at ${candidates[0]}`);
}

/** 執行 Wails 發行版編譯。 */
function buildWailsRelease(projectRoot, version, env = process.env) {
  if (!env.GITHUB_ACTIONS && isWinCMPRunningOnWindows()) {
    throw new Error('WinCMP.exe is currently running. Please close WinCMP before building a release.');
  }

  try {
    execFileSync('wails', ['version'], { cwd: projectRoot, stdio: 'ignore' });
  } catch {
    throw new Error(
      "Wails CLI not found! Please install it using 'go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.0'."
    );
  }

  const ldflags = `-s -w -X main.AppVersion=v${version}`;
  console.log(`    -> Running 'wails build -clean -ldflags "${ldflags}" -o wincmp.exe'...`);
  try {
    execFileSync('wails', ['build', '-clean', '-ldflags', ldflags, '-o', 'wincmp.exe'], {
      cwd: projectRoot,
      stdio: 'inherit',
    });
  } catch (err) {
    throw new Error(`Wails compilation failed: ${err.message}`);
  }

  const buildBinDir = path.join(projectRoot, 'build', 'bin');
  const builtExe = resolveBuiltExe(projectRoot);
  repairMediumIntegrityLevel(buildBinDir, true);
  repairMediumIntegrityLevel(builtExe, false);
  console.log('    -> Wails build succeeded!');
  return builtExe;
}

/** 依序尋找 7-Zip：常見安裝路徑優先，其次 PATH。 */
function find7z() {
  const candidates = [
    'C:\\Program Files\\7-Zip\\7z.exe',
    'C:\\Program Files (x86)\\7-Zip\\7z.exe',
  ];
  for (const candidate of candidates) {
    if (fs.existsSync(candidate)) {
      return candidate;
    }
  }
  try {
    execFileSync('7z', ['i'], { stdio: 'ignore' });
    return '7z';
  } catch {
    return null;
  }
}

/** 壓縮發行目錄為標準 .zip（保留頂層 wincmp_vX.Y.Z/ 目錄結構）。 */
function compressReleaseDir(releaseParentDir, releaseDirName, zipFile, sevenZipPath = find7z()) {
  if (fs.existsSync(zipFile)) {
    fs.unlinkSync(zipFile);
  }

  if (sevenZipPath) {
    console.log('    -> 7-Zip found. Compressing to .zip...');
    try {
      execFileSync(sevenZipPath, ['a', '-tzip', zipFile, releaseDirName, '-mx5'], {
        cwd: releaseParentDir,
        stdio: 'pipe',
      });
    } catch (err) {
      const detail = [err.stdout, err.stderr]
        .filter(Boolean)
        .map((buf) => buf.toString('utf8').trim())
        .filter(Boolean)
        .join('\n');
      throw new Error(`7-Zip compression failed: ${detail || err.message}`);
    }
  } else {
    console.log('    -> 7-Zip not found. Using PowerShell Compress-Archive for .zip fallback...');
    // 透過環境變數傳遞路徑，避免字串插值導致指令注入或引號跳脫問題
    execFileSync(
      'powershell',
      [
        '-NoProfile',
        '-Command',
        'Compress-Archive -LiteralPath $env:WINCMP_ZIP_SRC -DestinationPath $env:WINCMP_ZIP_DST -Force',
      ],
      {
        cwd: releaseParentDir,
        env: {
          ...process.env,
          WINCMP_ZIP_SRC: releaseDirName,
          WINCMP_ZIP_DST: zipFile,
        },
        stdio: 'inherit',
      }
    );
  }

  assertValidZipFile(zipFile);
  console.log(`    -> Successfully generated: ${zipFile}`);
}

/** 從 release notes 內文擷取 YYYY-MM-DD 發布日期。 */
function extractReleaseDate(text) {
  if (!text || !text.trim()) {
    return null;
  }
  const patterns = [
    /^Release\s*date\s*[:\uFF1A]\s*(\d{4}-\d{2}-\d{2})/im,
    /^(?:\u767C\u5E03\u65E5\u671F|\u53D1\u5E03\u65E5\u671F)\s*[:\uFF1A]\s*(\d{4}-\d{2}-\d{2})/im,
  ];
  for (const pattern of patterns) {
    const match = text.match(pattern);
    if (match) {
      return match[1];
    }
  }
  return null;
}

/** 校驗雙語 Release Notes；缺漏時寫入 UTF-8（無 BOM）stub 並警告，並移除舊版 release_info.json。 */
function validateReleaseNotes(projectRoot, version, today = formatLocalDate()) {
  const releaseNoteDir = path.join(projectRoot, 'release_note');
  const versionDir = path.join(releaseNoteDir, `v${version}`);
  const enReleaseFile = path.join(versionDir, 'release_notes.md');
  const zhReleaseFile = path.join(versionDir, 'release_notes_zh.md');

  if (!fs.existsSync(versionDir)) {
    fs.mkdirSync(versionDir, { recursive: true });
    console.log(`    -> Created release note directory: ${versionDir}`);
  }

  let wroteEnStub = false;
  if (!fs.existsSync(enReleaseFile) || fs.statSync(enReleaseFile).size < 20) {
    const enTemplate = [
      `# WinCMP v${version}`,
      '',
      `Release date: ${today}`,
      '',
      'This release introduces new features, updates, and fixes to WinCMP.',
      '',
      "## What's Changed",
      '',
      '- Maintenance updates and stability improvements.',
      '',
      '## Getting Started',
      `1. Download \`wincmp-v${version}-win-x64.zip\`.`,
      '2. Extract the archive to any folder on your system.',
      '3. Double-click `WinCMP.exe` to launch the control panel.',
      '',
    ].join('\n');
    fs.writeFileSync(enReleaseFile, enTemplate, 'utf8');
    wroteEnStub = true;
    console.warn(`    [Warn] English release notes missing/empty, wrote stub: ${enReleaseFile}`);
  } else {
    console.log(`    -> English release notes present: ${enReleaseFile}`);
  }

  let wroteZhStub = false;
  if (!fs.existsSync(zhReleaseFile) || fs.statSync(zhReleaseFile).size < 20) {
    const zhTemplate = [
      `# WinCMP v${version}`,
      '',
      `發布日期：${today}`,
      '',
      '此版本為 WinCMP 帶來了新的功能、更新與修正。',
      '',
      "## What's Changed",
      '',
      '- 維護更新與穩定性優化。',
      '',
      '## Getting Started',
      `1. 下載 \`wincmp-v${version}-win-x64.zip\`。`,
      '2. 解壓縮至您系統中的任何資料夾。',
      '3. 按兩下 `WinCMP.exe` 啟動控制面板。',
      '',
    ].join('\n');
    fs.writeFileSync(zhReleaseFile, zhTemplate, 'utf8');
    wroteZhStub = true;
    console.warn(`    [Warn] Chinese release notes missing/empty, wrote stub: ${zhReleaseFile}`);
  } else {
    console.log(`    -> Chinese release notes present: ${zhReleaseFile}`);
  }

  const enText = fs.existsSync(enReleaseFile) ? fs.readFileSync(enReleaseFile, 'utf8') : '';
  const zhText = fs.existsSync(zhReleaseFile) ? fs.readFileSync(zhReleaseFile, 'utf8') : '';
  const notesDate = extractReleaseDate(enText) || extractReleaseDate(zhText);
  if (!notesDate) {
    console.warn('    [Warn] Release notes missing date line (Release date: YYYY-MM-DD / 發布日期：YYYY-MM-DD)');
  } else {
    console.log(`    -> Release date from notes: ${notesDate}`);
  }

  // 若舊檔仍存在則移除，避免與 VERSION 重複維護
  const infoJsonPath = path.join(releaseNoteDir, 'release_info.json');
  let removedObsoleteInfo = false;
  if (fs.existsSync(infoJsonPath)) {
    fs.unlinkSync(infoJsonPath);
    removedObsoleteInfo = true;
    console.warn('    -> Removed obsolete release_info.json');
  }

  return {
    enReleaseFile,
    zhReleaseFile,
    wroteEnStub,
    wroteZhStub,
    notesDate,
    removedObsoleteInfo,
  };
}

/** 以串流分塊計算單一檔案的 SHA-256（小寫 hex）。 */
function computeFileSHA256(filePath) {
  const hash = crypto.createHash('sha256');
  const fd = fs.openSync(filePath, 'r');
  const chunkSize = 1024 * 1024;
  const buffer = Buffer.allocUnsafe(chunkSize);
  try {
    let bytesRead = 0;
    while ((bytesRead = fs.readSync(fd, buffer, 0, chunkSize, null)) > 0) {
      hash.update(bytesRead === chunkSize ? buffer : buffer.subarray(0, bytesRead));
    }
  } finally {
    fs.closeSync(fd);
  }
  return hash.digest('hex');
}

/** 產生標準 UTF-8（無 BOM）checksums.txt，涵蓋輸出父目錄下所有發行檔案。 */
function generateChecksums(releaseParentDir) {
  const checksumsFile = path.join(releaseParentDir, 'checksums.txt');
  if (fs.existsSync(checksumsFile)) {
    fs.unlinkSync(checksumsFile);
  }

  const fileNames = fs
    .readdirSync(releaseParentDir, { withFileTypes: true })
    .filter((entry) => entry.isFile() && entry.name.toLowerCase() !== 'checksums.txt')
    .map((entry) => entry.name)
    .sort((a, b) => a.toLowerCase().localeCompare(b.toLowerCase()));

  const lines = fileNames.map((name) => {
    const digest = computeFileSHA256(path.join(releaseParentDir, name));
    return `${digest}  ${name}`;
  });

  const content = lines.length > 0 ? `${lines.join('\n')}\n` : '';
  fs.writeFileSync(checksumsFile, content, 'utf8');
  return { checksumsFile, entries: lines };
}

/** 主發行流程（可注入設定供測試隔離呼叫）。 */
function runRelease(config = {}) {
  const projectRoot = path.resolve(config.projectRoot || DEFAULT_PROJECT_ROOT);
  const env = config.env || process.env;
  const skipBuild = Boolean(config.skipBuild);
  const skipWebsiteSync = Boolean(config.skipWebsiteSync);

  console.log('===================================================');
  console.log('     WinCMP Automated Release Wizard (Wails)       ');
  console.log('===================================================');

  // [1] 讀取 VERSION
  console.log('[1] Reading Version from VERSION...');
  const version = readVersion(projectRoot);
  console.log(`    -> Version detected: v${version}`);

  // [2] 編譯 Wails 發行檔
  let builtExe;
  if (skipBuild) {
    console.log('[2] Skipping Wails build (--skip-build)...');
    builtExe = resolveBuiltExe(projectRoot);
    console.log(`    -> Reusing executable: ${builtExe}`);
  } else {
    console.log('[2] Compiling release build with Wails...');
    builtExe = buildWailsRelease(projectRoot, version, env);
  }

  // [3] 準備乾淨發布目錄
  const releaseParentDir = config.outputDir
    ? path.resolve(config.outputDir)
    : path.resolve(projectRoot, '..', 'wincmp-release-only');
  const releaseDirName = `wincmp_v${version}`;
  const targetDir = path.join(releaseParentDir, releaseDirName);

  // 路徑邊界檢查：確保 targetDir 嚴格位於 releaseParentDir 底下
  if (path.dirname(targetDir) !== releaseParentDir) {
    throw new Error(`Unsafe target release directory resolved: ${targetDir}`);
  }

  console.log('[3] Preparing clean release directory...');
  console.log(`    -> Release Parent: ${releaseParentDir}`);
  console.log(`    -> Target Directory: ${targetDir}`);

  fs.mkdirSync(releaseParentDir, { recursive: true });
  if (fs.existsSync(targetDir)) {
    console.log('    -> Target directory already exists, cleaning old files...');
    fs.rmSync(targetDir, { recursive: true, force: true });
  }
  fs.mkdirSync(targetDir, { recursive: true });

  // [4] 複製發布模板與官方 conf/（合併複製以保留 packaging/wincmp/conf/ssl/cacert.pem）
  console.log('[4] Copying release template and official configuration...');
  const templateDir = path.join(projectRoot, 'packaging', 'wincmp');
  if (!fs.existsSync(templateDir)) {
    throw new Error(`Template directory packaging/wincmp not found at ${templateDir}`);
  }
  copyDirMergeSync(templateDir, targetDir);

  const confSource = path.join(projectRoot, 'conf');
  const confTarget = path.join(targetDir, 'conf');
  copyDirMergeSync(confSource, confTarget);

  const embeddedGo = path.join(confTarget, 'embedded.go');
  if (fs.existsSync(embeddedGo)) {
    fs.unlinkSync(embeddedGo);
  }

  // [5] 驗證 PE 標頭並複製執行檔（zip 內固定 WinCMP.exe 以維持工作列釘選；父目錄版本化 exe 供自動更新）
  console.log('[5] Copying executable...');
  assertValidPEFile(builtExe);

  const targetExe = path.join(targetDir, 'WinCMP.exe');
  fs.copyFileSync(builtExe, targetExe);
  repairMediumIntegrityLevel(targetExe, false);
  console.log('    -> Created executable: WinCMP.exe');

  const standaloneExe = path.join(releaseParentDir, `WinCMP_v${version}.exe`);
  fs.copyFileSync(builtExe, standaloneExe);
  repairMediumIntegrityLevel(standaloneExe, false);
  console.log(`    -> Created standalone executable for updates: ${standaloneExe}`);

  // [6] 清理多餘與測試檔案
  console.log('[6] Cleaning redundant and test files...');
  const gitkeepCount = removeMatchingFilesSync(targetDir, (name) => name === '.gitkeep');
  if (gitkeepCount > 0) {
    console.log(`    -> Cleaned ${gitkeepCount} .gitkeep files`);
  }

  const exampleCount = removeMatchingFilesSync(targetDir, (name) => name.endsWith('.example'));
  if (exampleCount > 0) {
    console.log(`    -> Cleaned ${exampleCount} .example files`);
  }

  const logsPath = path.join(targetDir, 'logs');
  if (fs.existsSync(logsPath)) {
    clearDirectoryFilesSync(logsPath);
    console.log('    -> Cleared logs/ directory');
  }

  const dataPath = path.join(targetDir, 'data');
  if (fs.existsSync(dataPath)) {
    clearSubdirectoryFilesSync(dataPath);
    console.log('    -> Cleared data/ subdirectory contents');
  }

  const noticeSource = path.join(projectRoot, 'THIRD-PARTY-NOTICES.md');
  if (fs.existsSync(noticeSource)) {
    fs.copyFileSync(noticeSource, path.join(targetDir, 'THIRD-PARTY-NOTICES.md'));
  }

  // [7] 驗證必備文件
  console.log('[7] Verifying required documentation...');
  const missingFiles = REQUIRED_RELEASE_DOCS.filter(
    (file) => !fs.existsSync(path.join(targetDir, file))
  );
  if (missingFiles.length > 0) {
    console.warn(`    [Warning] Missing files: ${missingFiles.join(', ')}`);
  } else {
    console.log('    -> All required documentation verified!');
  }

  // [8] 壓縮發行套件
  console.log('[8] Compressing release package...');
  const zipFile = path.join(releaseParentDir, `wincmp-v${version}-win-${ARCH}.zip`);
  compressReleaseDir(releaseParentDir, releaseDirName, zipFile, config.sevenZipPath);

  // [9] 驗證雙語 Release Notes
  console.log('[9] Validating Release Notes in release_note directory...');
  const notesResult = validateReleaseNotes(projectRoot, version);

  // [10] 產生 SHA-256 checksums.txt（UTF-8 無 BOM）
  console.log('[10] Generating checksums.txt for release assets...');
  const checksumResult = generateChecksums(releaseParentDir);
  console.log(`    -> Generated checksums.txt at: ${checksumResult.checksumsFile}`);

  // [11] 非 CI 環境同步本地官網資源
  if (!env.GITHUB_ACTIONS && !skipWebsiteSync) {
    console.log('[11] Syncing local website assets...');
    const syncWebsiteScript = path.join(projectRoot, 'scripts', 'sync-website.js');
    if (fs.existsSync(syncWebsiteScript)) {
      try {
        execFileSync(process.execPath, [syncWebsiteScript], {
          cwd: projectRoot,
          stdio: 'inherit',
        });
      } catch (err) {
        console.warn(`    [Warn] Failed to sync local website assets: ${err.message}`);
      }
    } else {
      console.warn('    [Warn] Skipping website sync (scripts/sync-website.js not found).');
    }
  }

  console.log('===================================================');
  console.log('[Success] Automated release completed successfully!');
  console.log(`Saved to: ${zipFile}`);
  console.log('===================================================');

  return {
    version,
    releaseParentDir,
    targetDir,
    targetExe,
    standaloneExe,
    zipFile,
    checksumsFile: checksumResult.checksumsFile,
    missingFiles,
    notesResult,
  };
}

function main() {
  try {
    const options = parseArgs(process.argv.slice(2));
    if (options.help) {
      printUsage();
      return;
    }
    runRelease(options);
  } catch (err) {
    console.error(`[Error] ${err.message}`);
    process.exit(1);
  }
}

if (require.main === module) {
  main();
}

module.exports = {
  assertValidPEFile,
  assertValidZipFile,
  clearDirectoryFilesSync,
  clearSubdirectoryFilesSync,
  compressReleaseDir,
  computeFileSHA256,
  copyDirMergeSync,
  extractReleaseDate,
  find7z,
  formatLocalDate,
  generateChecksums,
  parseArgs,
  readVersion,
  removeMatchingFilesSync,
  resolveBuiltExe,
  runRelease,
  validateReleaseNotes,
};
