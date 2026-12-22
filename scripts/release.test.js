/**
 * scripts/release.js 自動化單元與整合測試（使用 Node 內建 node:test）。
 * 所有檔案操作皆隔離於系統暫存目錄，不更動工作區與 ../wincmp-release-only。
 */

const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const test = require('node:test');

const {
  assertValidPEFile,
  extractReleaseDate,
  generateChecksums,
  parseArgs,
  readVersion,
  runRelease,
  validateReleaseNotes,
} = require('./release.js');

const {
  parseArgs: parseBuildArgs,
  renderVersionTemplate,
} = require('./build-wails.js');

/** 建立含合法 MZ 標頭的假 Windows 執行檔內容。 */
function makeFakePEBuffer(label = 'wincmp-test') {
  const buf = Buffer.alloc(128, 0);
  buf[0] = 0x4d; // 'M'
  buf[1] = 0x5a; // 'Z'
  buf.write(label, 64, 'utf8');
  return buf;
}

/** 建立隔離的最小 WinCMP 模擬專案目錄。 */
function createMockProject(version = '2.1.16') {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'wincmp-release-test-'));
  const outputDir = path.join(root, 'release-out');

  fs.writeFileSync(path.join(root, 'VERSION'), `${version}\n`, 'utf8');
  fs.writeFileSync(path.join(root, 'THIRD-PARTY-NOTICES.md'), '# Third-Party Notices\n', 'utf8');

  // 模擬 Wails 建置產物
  const buildBin = path.join(root, 'build', 'bin');
  fs.mkdirSync(buildBin, { recursive: true });
  fs.writeFileSync(path.join(buildBin, 'wincmp.exe'), makeFakePEBuffer(`v${version}`));

  // 模擬 packaging/wincmp 模板（含專屬 cacert.pem、.gitkeep、.example、logs、data 子目錄）
  const pkgRoot = path.join(root, 'packaging', 'wincmp');
  fs.mkdirSync(path.join(pkgRoot, 'bin', 'php'), { recursive: true });
  fs.mkdirSync(path.join(pkgRoot, 'conf', 'ssl'), { recursive: true });
  fs.mkdirSync(path.join(pkgRoot, 'data', 'backup', 'hosts'), { recursive: true });
  fs.mkdirSync(path.join(pkgRoot, 'data', 'mariadb'), { recursive: true });
  fs.mkdirSync(path.join(pkgRoot, 'logs'), { recursive: true });
  fs.mkdirSync(path.join(pkgRoot, 'www'), { recursive: true });

  fs.writeFileSync(path.join(pkgRoot, 'readme.md'), '# WinCMP\n', 'utf8');
  fs.writeFileSync(path.join(pkgRoot, 'LICENSE'), 'MIT\n', 'utf8');
  fs.writeFileSync(path.join(pkgRoot, 'bin', 'php', '.gitkeep'), '', 'utf8');
  fs.writeFileSync(path.join(pkgRoot, 'conf', 'ssl', 'cacert.pem'), 'FAKE-CERT-BUNDLE\n', 'utf8');
  fs.writeFileSync(path.join(pkgRoot, 'data', 'backup', 'hosts', '.gitkeep'), '', 'utf8');
  fs.writeFileSync(path.join(pkgRoot, 'data', 'backup', 'hosts', 'stale.bak'), 'old', 'utf8');
  fs.writeFileSync(path.join(pkgRoot, 'data', 'mariadb', 'temp.log'), 'old', 'utf8');
  fs.writeFileSync(path.join(pkgRoot, 'logs', 'app.log'), 'stale log', 'utf8');
  fs.writeFileSync(path.join(pkgRoot, 'www', 'sample.example'), 'example', 'utf8');

  // 模擬專案官方 conf/（含 embedded.go 與 .gitkeep，但不含 cacert.pem）
  const confRoot = path.join(root, 'conf');
  fs.mkdirSync(path.join(confRoot, 'ssl'), { recursive: true });
  fs.writeFileSync(path.join(confRoot, 'wincmp.json'), '{"version":1}\n', 'utf8');
  fs.writeFileSync(path.join(confRoot, 'embedded.go'), 'package conf\n', 'utf8');
  fs.writeFileSync(path.join(confRoot, 'ssl', '.gitkeep'), '', 'utf8');

  // 模擬已存在的雙語 release notes 與過時 release_info.json
  const noteDir = path.join(root, 'release_note', `v${version}`);
  fs.mkdirSync(noteDir, { recursive: true });
  fs.writeFileSync(
    path.join(noteDir, 'release_notes.md'),
    `# WinCMP v${version}\n\nRelease date: 2026-12-21\n\n## What's Changed\n\n- Test entry.\n`,
    'utf8'
  );
  fs.writeFileSync(
    path.join(noteDir, 'release_notes_zh.md'),
    `# WinCMP v${version}\n\n發布日期：2026-12-21\n\n## What's Changed\n\n- 測試條目。\n`,
    'utf8'
  );
  fs.writeFileSync(path.join(root, 'release_note', 'release_info.json'), '{"old":true}', 'utf8');

  return { root, outputDir };
}

test('readVersion 解析標準與帶 v 前綴版本並拒絕非法輸入', () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'wincmp-ver-test-'));
  try {
    fs.writeFileSync(path.join(tmpDir, 'VERSION'), '2.1.16\r\n', 'utf8');
    assert.equal(readVersion(tmpDir), '2.1.16');

    fs.writeFileSync(path.join(tmpDir, 'VERSION'), 'v3.0.1\n', 'utf8');
    assert.equal(readVersion(tmpDir), '3.0.1');

    // 拒絕路徑遍歷或指令注入字元
    for (const bad of ['../evil', '2.1.0; calc.exe', '2.1', '']) {
      fs.writeFileSync(path.join(tmpDir, 'VERSION'), bad, 'utf8');
      assert.throws(() => readVersion(tmpDir), /Invalid VERSION format/);
    }
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('parseArgs 解析已知旗標並拒絕未知選項', () => {
  assert.deepEqual(parseArgs(['--skip-build', '--skip-website-sync', '--output-dir', 'out']), {
    skipBuild: true,
    skipWebsiteSync: true,
    outputDir: 'out',
    help: false,
  });
  assert.throws(() => parseArgs(['--unknown-flag']), /Unknown option/);
  assert.throws(() => parseArgs(['--output-dir']), /requires a directory path/);
});

test('assertValidPEFile 辨識合法 MZ 標頭並攔截損毀或 HTML 檔案', () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'wincmp-pe-test-'));
  try {
    const validPath = path.join(tmpDir, 'good.exe');
    fs.writeFileSync(validPath, makeFakePEBuffer());
    assert.doesNotThrow(() => assertValidPEFile(validPath));

    const htmlPath = path.join(tmpDir, '404.exe');
    fs.writeFileSync(htmlPath, '<html><body>404 Not Found</body></html>'.repeat(3), 'utf8');
    assert.throws(() => assertValidPEFile(htmlPath), /PE \(MZ\) header/);

    const tinyPath = path.join(tmpDir, 'tiny.exe');
    fs.writeFileSync(tinyPath, Buffer.from([0x4d, 0x5a]));
    assert.throws(() => assertValidPEFile(tinyPath), /invalid or truncated/);
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('extractReleaseDate 支援英文、繁體中文與簡體中文日期行', () => {
  assert.equal(extractReleaseDate('# WinCMP\nRelease date: 2026-12-21\n'), '2026-12-21');
  assert.equal(extractReleaseDate('# WinCMP\n發布日期：2026-12-21\n'), '2026-12-21');
  assert.equal(extractReleaseDate('# WinCMP\n发布日期: 2026-12-21\n'), '2026-12-21');
  assert.equal(extractReleaseDate('# WinCMP\nNo date here\n'), null);
});

test('validateReleaseNotes 缺漏時自動補寫無 BOM UTF-8 stub 並清除舊 release_info.json', () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'wincmp-notes-test-'));
  try {
    fs.mkdirSync(path.join(tmpDir, 'release_note'), { recursive: true });
    fs.writeFileSync(path.join(tmpDir, 'release_note', 'release_info.json'), '{}', 'utf8');

    const res = validateReleaseNotes(tmpDir, '2.1.16', '2026-12-21');
    assert.equal(res.wroteEnStub, true);
    assert.equal(res.wroteZhStub, true);
    assert.equal(res.notesDate, '2026-12-21');
    assert.equal(res.removedObsoleteInfo, true);
    assert.equal(fs.existsSync(path.join(tmpDir, 'release_note', 'release_info.json')), false);

    // 確認寫出檔案不含 UTF-8 BOM (EF BB BF)
    const rawEn = fs.readFileSync(res.enReleaseFile);
    assert.notDeepEqual(rawEn.subarray(0, 3), Buffer.from([0xef, 0xbb, 0xbf]));
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('generateChecksums 產出無 BOM UTF-8 且精確相符之 SHA-256 清單', () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'wincmp-sum-test-'));
  try {
    const fileA = path.join(tmpDir, 'WinCMP_v2.1.16.exe');
    const fileB = path.join(tmpDir, 'wincmp-v2.1.16-win-x64.zip');
    fs.writeFileSync(fileA, 'exe-payload', 'utf8');
    fs.writeFileSync(fileB, 'zip-payload', 'utf8');

    const { checksumsFile } = generateChecksums(tmpDir);
    const raw = fs.readFileSync(checksumsFile);
    assert.notDeepEqual(raw.subarray(0, 3), Buffer.from([0xef, 0xbb, 0xbf]));

    const text = raw.toString('utf8');
    const expectedHashA = crypto.createHash('sha256').update('exe-payload').digest('hex');
    const expectedHashB = crypto.createHash('sha256').update('zip-payload').digest('hex');
    assert.match(text, new RegExp(`^${expectedHashB}  wincmp-v2\\.1\\.16-win-x64\\.zip$`, 'm'));
    assert.match(text, new RegExp(`^${expectedHashA}  WinCMP_v2\\.1\\.16\\.exe$`, 'm'));
    assert.equal(text.includes('checksums.txt'), false);
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('runRelease 完整組裝發行包（含合併 conf 保留 cacert.pem、清理規則、壓縮與 checksums）', () => {
  const { root, outputDir } = createMockProject('2.1.16');
  try {
    const result = runRelease({
      projectRoot: root,
      outputDir,
      skipBuild: true,
      skipWebsiteSync: true,
      env: { GITHUB_ACTIONS: 'true' },
    });

    // 1. 執行檔（固定 WinCMP.exe 與版本化獨立更新檔）
    assert.equal(fs.existsSync(result.targetExe), true);
    assert.equal(fs.existsSync(result.standaloneExe), true);
    assert.equal(path.basename(result.targetExe), 'WinCMP.exe');
    assert.equal(path.basename(result.standaloneExe), 'WinCMP_v2.1.16.exe');

    // 2. conf 合併複製：官方 wincmp.json 存在、embedded.go 移除、模板 cacert.pem 保留
    assert.equal(fs.existsSync(path.join(result.targetDir, 'conf', 'wincmp.json')), true);
    assert.equal(fs.existsSync(path.join(result.targetDir, 'conf', 'embedded.go')), false);
    assert.equal(
      fs.readFileSync(path.join(result.targetDir, 'conf', 'ssl', 'cacert.pem'), 'utf8'),
      'FAKE-CERT-BUNDLE\n'
    );

    // 3. 清理規則：.gitkeep / .example / logs 檔案 / data 子目錄檔案均已清空，但空目錄保留
    assert.equal(fs.existsSync(path.join(result.targetDir, 'bin', 'php', '.gitkeep')), false);
    assert.equal(fs.existsSync(path.join(result.targetDir, 'conf', 'ssl', '.gitkeep')), false);
    assert.equal(fs.existsSync(path.join(result.targetDir, 'www', 'sample.example')), false);
    assert.equal(fs.existsSync(path.join(result.targetDir, 'logs', 'app.log')), false);
    assert.equal(fs.existsSync(path.join(result.targetDir, 'logs')), true);
    assert.equal(fs.existsSync(path.join(result.targetDir, 'data', 'backup', 'hosts', 'stale.bak')), false);
    assert.equal(fs.existsSync(path.join(result.targetDir, 'data', 'backup', 'hosts')), true);
    assert.equal(fs.existsSync(path.join(result.targetDir, 'data', 'mariadb', 'temp.log')), false);
    assert.equal(fs.existsSync(path.join(result.targetDir, 'data', 'mariadb')), true);

    // 4. 必備文件齊全
    assert.deepEqual(result.missingFiles, []);
    assert.equal(fs.existsSync(path.join(result.targetDir, 'THIRD-PARTY-NOTICES.md')), true);

    // 5. ZIP 壓縮包與無 BOM checksums.txt 存在且內容正確
    assert.equal(fs.existsSync(result.zipFile), true);
    assert.equal(fs.existsSync(result.checksumsFile), true);
    const checksumText = fs.readFileSync(result.checksumsFile, 'utf8');
    assert.equal(checksumText.includes('wincmp-v2.1.16-win-x64.zip'), true);
    assert.equal(checksumText.includes('WinCMP_v2.1.16.exe'), true);

    // 6. Notes 未被 stub 覆寫且舊 release_info.json 已移除
    assert.equal(result.notesResult.wroteEnStub, false);
    assert.equal(result.notesResult.wroteZhStub, false);
    assert.equal(result.notesResult.notesDate, '2026-12-21');
    assert.equal(result.notesResult.removedObsoleteInfo, true);
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
});

test('runRelease 在未安裝 7-Zip 時可安全 Fallback 至 PowerShell Compress-Archive', { skip: process.platform !== 'win32' }, () => {
  const { root, outputDir } = createMockProject('2.1.17');
  try {
    const result = runRelease({
      projectRoot: root,
      outputDir,
      skipBuild: true,
      skipWebsiteSync: true,
      sevenZipPath: null,
      env: { GITHUB_ACTIONS: 'true' },
    });

    assert.equal(fs.existsSync(result.zipFile), true);
    assert.equal(fs.statSync(result.zipFile).size > 22, true);
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
});

test('build-wails.js renderVersionTemplate 展開 {{VERSION}} 並攔截未解析佔位符', () => {
  const rendered = renderVersionTemplate('{"file_version":"{{VERSION}}","v":"{{VERSION}}.0"}', '2.2.0');
  assert.equal(rendered, '{"file_version":"2.2.0","v":"2.2.0.0"}');

  assert.throws(() => renderVersionTemplate('{{.Info.ProductVersion}}', '2.2.0'), /Unresolved template placeholder/);
  assert.throws(() => renderVersionTemplate('{{VERSION}}', 'invalid'), /Invalid version/);
});

test('build-wails.js parseArgs 驗證互斥與合法旗標', () => {
  assert.deepEqual(parseBuildArgs(['--server', '--skip-bindings', '-o', 'build/bin/WinCMP-server.exe']), {
    dev: false,
    server: true,
    captureCdp: false,
    skipFrontend: false,
    skipBindings: true,
    output: 'build/bin/WinCMP-server.exe',
    arch: 'amd64',
    help: false,
  });
  assert.equal(parseBuildArgs(['--capture-cdp']).captureCdp, true);
  assert.throws(() => parseBuildArgs(['--dev', '--server']), /cannot be combined/);
  assert.throws(() => parseBuildArgs(['--server', '--capture-cdp']), /cannot be combined/);
  assert.throws(() => parseBuildArgs(['--arch', '386']), /Unsupported --arch/);
});
