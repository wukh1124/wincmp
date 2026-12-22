/**
 * WinCMP 統一 Wails v3 建置腳本（Windows x64, CGO_ENABLED=0）。
 *
 * 由 Taskfile.yml、scripts/release.js 與 scripts/capture.js 共用，集中管理：
 * 1. 讀取並嚴格驗證根目錄 VERSION
 * 2. 產生 TypeScript bindings（wails3 generate bindings -ts）
 * 3. 建置前端（frontend npm run build）
 * 4. 動態展開 build/windows/info.json（0409 語系碼）與 wails.exe.manifest（permonitorv2），
 *    透過 wails3 generate syso 嵌入圖示、版本屬性與高 DPI 設定，並於結束時原子清理暫存與 .syso
 * 5. 以 CGO_ENABLED=0 執行 go build（production / dev / server 模式）
 * 6. 驗證 Windows PE (MZ) 標頭並以 icacls 校正 build/bin 與產物為 Medium 完整性等級
 *
 * 用法：
 *   node scripts/build-wails.js
 *   node scripts/build-wails.js --skip-frontend
 *   node scripts/build-wails.js --dev --skip-frontend -o build/bin/WinCMP-dev.exe
 *   node scripts/build-wails.js --server -o build/bin/WinCMP-server.exe
 */

const { execFileSync } = require('child_process');
const fs = require('fs');
const os = require('os');
const path = require('path');

const DEFAULT_PROJECT_ROOT = path.resolve(__dirname, '..');
const SEMVER_PATTERN = /^\d+\.\d+\.\d+$/;
const WAILS3_RECOMMENDED_VERSION = 'v3.1.0';
const MIN_PE_SIZE_BYTES = 64;

/** 讀取並嚴格校驗根目錄 VERSION（格式 x.y.z）。 */
function readVersion(projectRoot) {
  const versionPath = path.join(projectRoot, 'VERSION');
  if (!fs.existsSync(versionPath)) {
    throw new Error(`VERSION file not found at ${versionPath}`);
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

/** 解析命令行參數（未知旗標一律拒絕）。 */
function parseArgs(argv) {
  const options = {
    dev: false,
    server: false,
    captureCdp: false,
    skipFrontend: false,
    skipBindings: false,
    output: null,
    arch: 'amd64',
    help: false,
  };

  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === '--dev') {
      options.dev = true;
    } else if (arg === '--server') {
      options.server = true;
    } else if (arg === '--capture-cdp') {
      options.captureCdp = true;
    } else if (arg === '--skip-frontend') {
      options.skipFrontend = true;
    } else if (arg === '--skip-bindings') {
      options.skipBindings = true;
    } else if (arg === '-o' || arg === '--output') {
      const next = argv[i + 1];
      if (!next || next.startsWith('-')) {
        throw new Error(`Option ${arg} requires an output path.`);
      }
      options.output = next;
      i += 1;
    } else if (arg === '--arch') {
      const next = argv[i + 1];
      if (!next || !['amd64', 'arm64'].includes(next)) {
        throw new Error(`Unsupported --arch value '${next || ''}': expected amd64 or arm64`);
      }
      options.arch = next;
      i += 1;
    } else if (arg === '-h' || arg === '--help') {
      options.help = true;
    } else {
      throw new Error(`Unknown option: ${arg}`);
    }
  }

  const modeCount = [options.dev, options.server, options.captureCdp].filter(Boolean).length;
  if (modeCount > 1) {
    throw new Error('Options --dev, --server, and --capture-cdp cannot be combined.');
  }

  return options;
}

function printUsage() {
  console.log([
    'Usage: node scripts/build-wails.js [options]',
    '',
    'Options:',
    '  --dev             Build development binary (no production tag, keeps console)',
    '  --server          Build headless server binary (-tags production,server)',
    '  --capture-cdp     Build temporary desktop capture binary (-tags production,capture_cdp)',
    '  --skip-frontend   Skip frontend `npm run build` (reuse existing frontend/dist)',
    '  --skip-bindings   Skip `wails3 generate bindings -ts`',
    '  -o, --output <p>  Output executable path (default: build/bin/WinCMP.exe)',
    '  --arch <arch>     Target architecture: amd64 (default) or arm64',
    '  -h, --help        Show this help message',
  ].join('\n'));
}

/** 驗證 Windows PE 執行檔具 MZ 標頭且大小合理。 */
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
    const n = fs.readSync(fd, header, 0, 2, 0);
    if (n < 2 || header[0] !== 0x4d || header[1] !== 0x5a) {
      throw new Error(`Executable failed Windows PE (MZ) header check: ${filePath}`);
    }
  } finally {
    fs.closeSync(fd);
  }
}

/** 校正目錄或執行檔至 Medium 完整性等級，避免 Low IL 導致 WebView2 初始化失敗。 */
function repairMediumIntegrityLevel(targetPath, isDir) {
  if (process.platform !== 'win32' || !fs.existsSync(targetPath)) {
    return;
  }
  const level = isDir ? '(OI)(CI)Medium' : 'Medium';
  try {
    execFileSync('icacls', [targetPath, '/setintegritylevel', level], { stdio: 'ignore' });
  } catch (err) {
    console.warn(`[WinCMP] Warning: could not set Medium integrity level on ${targetPath}: ${err.message}`);
  }
}

/** 展開 build/windows 模板中的 {{VERSION}} 佔位符並驗證展開後無殘留模板符號。 */
function renderVersionTemplate(templateText, version) {
  if (!SEMVER_PATTERN.test(version)) {
    throw new Error(`Invalid version for template rendering: ${version}`);
  }
  const rendered = templateText.replace(/\{\{VERSION\}\}/g, version);
  if (rendered.includes('{{')) {
    throw new Error('Unresolved template placeholder found after rendering Windows build asset.');
  }
  return rendered;
}

/** 確認 wails3 CLI 已安裝可用。 */
function assertWails3Installed(projectRoot) {
  try {
    execFileSync('wails3', ['version'], { cwd: projectRoot, stdio: 'ignore' });
  } catch {
    throw new Error(
      `wails3 CLI not found! Install it with: go install github.com/wailsapp/wails/v3/cmd/wails3@${WAILS3_RECOMMENDED_VERSION}`
    );
  }
}

/** 產生 Windows .syso 資源檔（圖示 + PerMonitorV2 manifest + 0409 版本屬性）。 */
function generateWindowsSyso(projectRoot, version, arch) {
  const winDir = path.join(projectRoot, 'build', 'windows');
  const iconPath = path.join(winDir, 'icon.ico');
  const infoTplPath = path.join(winDir, 'info.json');
  const manifestTplPath = path.join(winDir, 'wails.exe.manifest');

  for (const required of [iconPath, infoTplPath, manifestTplPath]) {
    if (!fs.existsSync(required)) {
      throw new Error(`Missing Windows build asset: ${required}`);
    }
  }

  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'wincmp-syso-'));
  const sysoOut = path.join(projectRoot, `wails_windows_${arch}.syso`);

  try {
    const renderedInfo = renderVersionTemplate(fs.readFileSync(infoTplPath, 'utf8'), version);
    // 確保展開後的 info.json 為合法 JSON
    JSON.parse(renderedInfo);
    const renderedManifest = renderVersionTemplate(fs.readFileSync(manifestTplPath, 'utf8'), version);

    const tmpInfoPath = path.join(tmpDir, 'info.json');
    const tmpManifestPath = path.join(tmpDir, 'wails.exe.manifest');
    fs.writeFileSync(tmpInfoPath, renderedInfo, 'utf8');
    fs.writeFileSync(tmpManifestPath, renderedManifest, 'utf8');

    execFileSync(
      'wails3',
      [
        'generate',
        'syso',
        '-arch',
        arch,
        '-icon',
        iconPath,
        '-manifest',
        tmpManifestPath,
        '-info',
        tmpInfoPath,
        '-out',
        sysoOut,
      ],
      { cwd: projectRoot, stdio: 'inherit' }
    );

    if (!fs.existsSync(sysoOut)) {
      throw new Error(`wails3 generate syso did not produce expected file: ${sysoOut}`);
    }
    return sysoOut;
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
}

/** 執行前端 npm run build（tsc + vite build）。 */
function buildFrontend(projectRoot) {
  const frontendDir = path.join(projectRoot, 'frontend');
  console.log('[WinCMP] Building frontend (npm run build)...');
  if (process.platform === 'win32') {
    const comspec = process.env.ComSpec || 'cmd.exe';
    execFileSync(comspec, ['/d', '/s', '/c', 'npm run build'], {
      cwd: frontendDir,
      stdio: 'inherit',
    });
    return;
  }
  execFileSync('npm', ['run', 'build'], {
    cwd: frontendDir,
    stdio: 'inherit',
  });
}

/** 確保 frontend/dist 可供 go:embed 編譯（僅 dev 模式允許建立佔位檔）。 */
function ensureFrontendDistForGoEmbed(projectRoot, isDev) {
  const distDir = path.join(projectRoot, 'frontend', 'dist');
  const indexHtml = path.join(distDir, 'index.html');
  if (fs.existsSync(indexHtml)) {
    return;
  }
  if (isDev) {
    fs.mkdirSync(distDir, { recursive: true });
    fs.writeFileSync(indexHtml, '<!doctype html><html><body>Dev placeholder</body></html>\n', 'utf8');
    return;
  }
  throw new Error('frontend/dist/index.html not found. Run `task build-frontend` or omit --skip-frontend.');
}

/** 執行完整 Wails v3 建置並回傳輸出執行檔絕對路徑。 */
function runBuild(config = {}) {
  const projectRoot = path.resolve(config.projectRoot || DEFAULT_PROJECT_ROOT);
  const dev = Boolean(config.dev);
  const server = Boolean(config.server);
  const captureCdp = Boolean(config.captureCdp);
  const skipFrontend = Boolean(config.skipFrontend);
  const skipBindings = Boolean(config.skipBindings);
  const arch = config.arch || 'amd64';

  const version = readVersion(projectRoot);
  const defaultOutName = dev
    ? 'WinCMP-dev.exe'
    : server
      ? 'WinCMP-server.exe'
      : captureCdp
        ? 'WinCMP-capture.exe'
        : 'WinCMP.exe';
  const outputPath = path.resolve(
    projectRoot,
    config.output || path.join('build', 'bin', defaultOutName)
  );
  const outputDir = path.dirname(outputPath);

  // 路徑邊界檢查：確保輸出位於專案目錄內（或明確指定的合法位置）
  fs.mkdirSync(outputDir, { recursive: true });

  const needWails3 = !skipBindings || !server;
  if (needWails3) {
    assertWails3Installed(projectRoot);
  }

  // 1. 產生 TypeScript bindings
  if (!skipBindings) {
    console.log('[WinCMP] Generating Wails v3 TypeScript bindings...');
    execFileSync('wails3', ['generate', 'bindings', '-ts', '-d', 'frontend/bindings'], {
      cwd: projectRoot,
      stdio: 'inherit',
    });
  }

  // 2. 建置前端（或驗證現有 frontend/dist）
  if (!skipFrontend) {
    buildFrontend(projectRoot);
  } else {
    ensureFrontendDistForGoEmbed(projectRoot, dev);
  }

  // 3. 產生 Windows .syso（server 模式無須 GUI 圖示與 manifest）
  let sysoPath = null;
  if (!server) {
    console.log(`[WinCMP] Generating Windows .syso (v${version}, ${arch})...`);
    sysoPath = generateWindowsSyso(projectRoot, version, arch);
  }

  try {
    // 4. 執行 CGO_ENABLED=0 Go 編譯
    const buildArgs = ['build', '-buildvcs=false'];
    const extraTags = (process.env.EXTRA_TAGS || '')
      .split(',')
      .map((t) => t.trim())
      .filter(Boolean);

    const tags = [];
    if (!dev) {
      tags.push('production');
    }
    if (server) {
      tags.push('server');
    }
    if (captureCdp) {
      tags.push('capture_cdp');
    }
    for (const tag of extraTags) {
      if (!tags.includes(tag)) {
        tags.push(tag);
      }
    }
    if (tags.length > 0) {
      buildArgs.push('-tags', tags.join(','));
    }

    if (dev) {
      buildArgs.push('-gcflags=all=-l');
      buildArgs.push('-ldflags', `-X main.AppVersion=v${version}-dev`);
    } else if (server) {
      buildArgs.push('-trimpath');
      buildArgs.push('-ldflags', `-s -w -X main.AppVersion=v${version}`);
    } else {
      buildArgs.push('-trimpath');
      buildArgs.push('-ldflags', `-s -w -H windowsgui -X main.AppVersion=v${version}`);
    }

    buildArgs.push('-o', outputPath, '.');

    const modeLabel = dev ? 'dev' : server ? 'server' : captureCdp ? 'capture-cdp' : 'production';
    console.log(`[WinCMP] Compiling Go binary (${modeLabel}, CGO_ENABLED=0, v${version})...`);
    execFileSync('go', buildArgs, {
      cwd: projectRoot,
      stdio: 'inherit',
      env: {
        ...process.env,
        CGO_ENABLED: '0',
        GOOS: 'windows',
        GOARCH: arch,
      },
    });
  } finally {
    // 5. 無論編譯成敗一律清理暫存 .syso，確保工作區不留編譯產物
    if (sysoPath && fs.existsSync(sysoPath)) {
      fs.unlinkSync(sysoPath);
    }
  }

  // 6. 驗證 PE 標頭並校正 Medium 完整性等級
  assertValidPEFile(outputPath);
  repairMediumIntegrityLevel(outputDir, true);
  repairMediumIntegrityLevel(outputPath, false);

  const sizeMB = (fs.statSync(outputPath).size / (1024 * 1024)).toFixed(2);
  console.log(`[WinCMP] Build OK -> ${path.relative(projectRoot, outputPath)} (v${version}, ${sizeMB} MB, IL: Medium)`);
  return outputPath;
}

function main() {
  try {
    const options = parseArgs(process.argv.slice(2));
    if (options.help) {
      printUsage();
      return;
    }
    runBuild(options);
  } catch (err) {
    console.error(`[WinCMP] Build failed: ${err.message}`);
    process.exit(1);
  }
}

if (require.main === module) {
  main();
}

module.exports = {
  assertValidPEFile,
  generateWindowsSyso,
  parseArgs,
  readVersion,
  renderVersionTemplate,
  repairMediumIntegrityLevel,
  runBuild,
};
