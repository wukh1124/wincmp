const { chromium } = require('playwright');
const path = require('path');
const fs = require('fs');

// 擷圖固定偏好：字體小 S、英文介面（不受開發機 conf / localStorage 影響）
const CAPTURE_FONT_SIZE = 'small';
const CAPTURE_LANGUAGE = 'en-US';
const TARGET_URL = (process.env.WINCMP_CAPTURE_URL || 'http://localhost:34115').replace(/\/+$/, '');
const OUTPUT_ROOT = process.env.WINCMP_CAPTURE_OUTPUT_DIR
    ? path.resolve(process.env.WINCMP_CAPTURE_OUTPUT_DIR)
    : path.join(__dirname, '..', '..', 'screenshot');

/**
 * FNV-1a 32-bit hash（與 Wails v3 pkg/application/bindings.go hash.Fnv 一致）
 * 用於精準匹配 /wails/runtime 請求中的 methodID。
 */
function fnv1a32(str) {
    let h = 2166136261;
    for (let i = 0; i < str.length; i += 1) {
        h ^= str.charCodeAt(i);
        h = Math.imul(h, 16777619);
    }
    return h >>> 0;
}

const METHOD_IDS = {
    GetConfig: fnv1a32('main.App.GetConfig'),
    SaveConfig: fnv1a32('main.App.SaveConfig'),
    SaveQuickSettings: fnv1a32('main.App.SaveQuickSettings'),
};

/**
 * 透過 Wails v3 HTTP Runtime (Call.ByName) 呼叫後端方法，完全不依賴 window.go。
 */
async function callWailsByName(page, methodName, ...args) {
    return page.evaluate(
        async ({ methodName: name, args: callArgs }) => {
            const res = await fetch('/wails/runtime', {
                method: 'POST',
                headers: {
                    'Content-Type': 'application/json',
                    'x-wails-client-id': 'wincmp-capture',
                },
                body: JSON.stringify({
                    object: 0,
                    method: 0,
                    args: {
                        'call-id': 'cap-' + Math.random().toString(36).slice(2),
                        methodName: name,
                        args: callArgs,
                    },
                }),
            });
            const text = await res.text();
            if (!res.ok) {
                throw new Error(`HTTP ${res.status}: ${text}`);
            }
            if (!text) return null;
            return JSON.parse(text);
        },
        { methodName, args }
    );
}

// 定義每個要截圖的頁面、切換操作與檔案名稱
const screenshotTasks = [
    { name: 'dashboard', selector: '#nav-btn-dashboard', action: async () => { } },
    {
        name: 'add_new_project', selector: '#nav-btn-projects', action: async (page) => {
            await page.waitForTimeout(300);
            // 點擊新增專案按鈕
            await page.click('#btn-add-project');
            await page.waitForTimeout(500); // 等待 Drawer 展開動畫
        }
    },
    {
        name: 'projects', selector: null, action: async (page) => {
            // 直接點擊取消關閉 Drawer，不用點擊 Sidebar，以免被遮罩攔截點擊
            const cancelBtn = page.locator('#btn-cancel-add');
            if (await cancelBtn.isVisible()) {
                await cancelBtn.click();
                await page.waitForTimeout(500); // 等待 Drawer 關閉動畫
            }
            // 點擊第一筆專案的 "..." 按鈕展開操作選單，方便展示選單項目
            const menuTrigger = page.locator('button.project-action-menu-trigger').first();
            if (await menuTrigger.isVisible()) {
                await menuTrigger.click();
                await page.waitForTimeout(300);
            }
        }
    },
    {
        name: 'project_terminal', selector: '#nav-btn-projects', action: async (page) => {
            // 確保 Drawer 已關閉
            const cancelBtn = page.locator('#btn-cancel-add');
            if (await cancelBtn.isVisible()) {
                await cancelBtn.click();
                await page.waitForTimeout(500);
            }
            // 若操作選單未展開，先點擊第一筆專案的 "..." 按鈕打開選單
            const terminalBtn = page.locator('button.btn-open-terminal').first();
            if (!(await terminalBtn.isVisible())) {
                const menuTrigger = page.locator('button.project-action-menu-trigger').first();
                if (await menuTrigger.isVisible()) {
                    await menuTrigger.click();
                    await page.waitForTimeout(300);
                }
            }
            // 點擊選單中的「開啟專案終端」按鈕 (使用 btn-open-terminal class)
            if (await terminalBtn.isVisible()) {
                await terminalBtn.click();
                await page.waitForTimeout(1200); // 等待終端展開動畫與 PTY 啟動
            }
        }
    },
    {
        name: 'db_explorer', selector: null, action: async (page, ctx) => {
            // 在進入 db_explorer 前，關閉前面的專案終端，避免遮罩遮擋點擊
            const closeTerminalBtn = page.locator('#btn-close-terminal');
            if (await closeTerminalBtn.isVisible()) {
                await closeTerminalBtn.click();
                await page.waitForTimeout(500); // 等待關閉動畫
            }

            // 確保 MariaDB 可用，避免擷取到 "MariaDB is not running"
            if (ctx && ctx.ensureMariaDB) {
                await ctx.ensureMariaDB();
            }

            await page.click('#nav-btn-db_explorer');
            await page.waitForTimeout(600); // 等待頁面載入與 QueryDatabases

            // 等待並點擊 'information_schema' 資料庫，再等待資料表渲染
            const schemaBtn = page.locator('button', { hasText: 'information_schema' }).first();
            try {
                try {
                    await schemaBtn.waitFor({ state: 'visible', timeout: 3000 });
                } catch (_) {
                    // 若首次查詢撞到剛啟動瞬間導致 DATABASES (0)，點擊 Refresh 再等一次
                    const refreshBtn = page.locator('button', { hasText: /^(Refresh|重新整理)$/ }).first();
                    if (await refreshBtn.isVisible()) {
                        await refreshBtn.click();
                    }
                    await schemaBtn.waitFor({ state: 'visible', timeout: 5000 });
                }
                await schemaBtn.click();
                await page.waitForTimeout(800); // 等待資料表載入與渲染
            } catch (_) {
                console.warn('   [db_explorer] 未看到 information_schema 按鈕（請確認本機 MariaDB 狀態與埠口設定）');
            }
        }
    },
    {
        name: 'resource_monitor', selector: '#nav-btn-resources', action: async (page) => {
            // 等待資源數據載入完成（h1 標題出現代表已離開 Loading 狀態）
            const heading = page.locator('h1', { hasText: /^(Resources|資源監控)$/ });
            try {
                await heading.waitFor({ state: 'visible', timeout: 15000 });
                await page.waitForTimeout(600); // 等待進度條 transition (0.5s) 與數值繪製穩定
            } catch (_) {
                console.warn('   [resource_monitor] 等待資源數據載入超時，將以目前畫面截圖');
            }
        }
    },
    { name: 'settings', selector: '#nav-btn-settings', action: async () => { } },
    {
        name: 'wincmp_dependencies', selector: '#nav-btn-dashboard', action: async (page) => {
            await page.waitForTimeout(300);
            // 點擊儀表板上的「依賴庫管理」按鈕以打開 DependencyManager 彈窗
            await page.click('#btn-open-dep-manager');
            await page.waitForTimeout(600); // 等待彈窗動畫
        }
    },
];

// 支援的主題列表（Carbon 對應官網的暗色版，Sketch 對應手繪版）
// Cycle 順序 carbon -> cream -> sketch -> carbon
const themes = [
    { id: 'carbon', folder: 'dark', htmlAttr: 'carbon' },
    { id: 'sketch', folder: 'sketch', htmlAttr: 'sketch' }
];

/**
 * 讀取目前頁面的字體 / 語系 / 主題 / 側邊欄狀態，供驗證與補償切換使用
 */
async function readUiState(page) {
    return page.evaluate(() => {
        const buttons = Array.from(document.querySelectorAll('button'));
        const findBySvg = (cls) =>
            buttons.find((b) => b.querySelector(`svg.${cls}`)) || null;

        const fontBtn = findBySvg('lucide-type');
        const langBtn = findBySvg('lucide-languages');
        const paletteBtn = findBySvg('lucide-palette');
        const sidebar = document.querySelector('aside');
        const sidebarWidth = sidebar ? sidebar.getBoundingClientRect().width : 0;
        const bodyText = document.body ? document.body.innerText : '';

        return {
            fontSizeAttr: document.documentElement.getAttribute('data-font-size') || '',
            themeAttr: document.documentElement.getAttribute('data-theme') || 'carbon',
            fontBtnLabel: (fontBtn && fontBtn.textContent ? fontBtn.textContent.trim() : ''),
            langBtnLabel: (langBtn && langBtn.textContent ? langBtn.textContent.trim() : ''),
            langBtnTitle: (langBtn && langBtn.getAttribute('title')) || '',
            paletteBtnLabel: (paletteBtn && paletteBtn.textContent ? paletteBtn.textContent.trim() : ''),
            sidebarCollapsed: sidebarWidth > 0 && sidebarWidth < 100,
            sidebarWidth,
            looksEnglish: bodyText.includes('Dashboard') && bodyText.includes('Projects') && !bodyText.includes('儀表板'),
            looksChinese: bodyText.includes('儀表板') || bodyText.includes('專案管理'),
        };
    });
}

/**
 * 確保側邊欄為展開狀態（projects 頁預設會自動收合，官網截圖需一致展開）
 */
async function ensureSidebarExpanded(page) {
    const state = await readUiState(page);
    if (!state.sidebarCollapsed) {
        return true;
    }
    const toggleSidebarBtn = page.locator('#btn-toggle-sidebar');
    if (await toggleSidebarBtn.isVisible()) {
        await toggleSidebarBtn.click();
        await page.waitForTimeout(500);
        const after = await readUiState(page);
        return !after.sidebarCollapsed;
    }
    return false;
}

/**
 * 確保擷圖偏好（字體 S、英文）已套用；必要時點擊側欄快速切換鈕補償
 */
async function ensureCapturePreferences(page) {
    await page.waitForTimeout(800);

    await page.evaluate((fontSize) => {
        document.documentElement.setAttribute('data-font-size', fontSize);
    }, CAPTURE_FONT_SIZE);
    await page.waitForTimeout(200);

    await ensureSidebarExpanded(page);

    let state = await readUiState(page);
    let fontOk = state.fontSizeAttr === CAPTURE_FONT_SIZE;
    let langOk = state.looksEnglish || state.langBtnTitle.includes('English');

    if (!fontOk) {
        const fontBtn = page.locator('button:has(svg.lucide-type)');
        for (let i = 0; i < 3 && !fontOk; i += 1) {
            if (!(await fontBtn.isVisible())) break;
            await fontBtn.click();
            await page.waitForTimeout(400);
            state = await readUiState(page);
            fontOk = state.fontSizeAttr === CAPTURE_FONT_SIZE;
        }
    }

    if (!langOk) {
        const langBtn = page.locator('button:has(svg.lucide-languages)');
        for (let i = 0; i < 2 && !langOk; i += 1) {
            if (!(await langBtn.isVisible())) break;
            await langBtn.click();
            await page.waitForTimeout(400);
            state = await readUiState(page);
            langOk = state.looksEnglish || state.langBtnTitle.includes('English');
        }
    }

    state = await readUiState(page);
    return {
        fontOk: state.fontSizeAttr === CAPTURE_FONT_SIZE,
        langOk: state.looksEnglish || state.langBtnTitle.includes('English'),
        state,
    };
}

/**
 * 將主題切換到指定 id，最多嘗試 maxAttempts 次
 */
async function switchTheme(page, theme, maxAttempts = 6) {
    for (let attempts = 0; attempts < maxAttempts; attempts += 1) {
        const currentThemeAttr = await page.evaluate(() => {
            return document.documentElement.getAttribute('data-theme') || 'carbon';
        });

        if (currentThemeAttr === theme.htmlAttr) {
            return true;
        }

        const paletteBtn = page.locator('button:has(svg.lucide-palette)');
        if (!(await paletteBtn.isVisible())) {
            console.error('找不到主題切換按鈕 (lucide-palette)！');
            return false;
        }
        await paletteBtn.click();
        await page.waitForTimeout(700);
    }
    return false;
}

/**
 * 擷圖前後驗證：字體 S、英文、主題 id 是否正確
 */
async function logCaptureState(page, theme, stage) {
    const pref = await ensureCapturePreferences(page);
    const themeOk = pref.state.themeAttr === theme.htmlAttr;
    const fontLabel = pref.state.fontBtnLabel || '(unknown)';
    const langLabel = pref.state.langBtnTitle || pref.state.langBtnLabel || '(unknown)';

    if (pref.fontOk && pref.langOk && themeOk) {
        console.log(`   [OK] [${stage}] theme=${pref.state.themeAttr}, font=${fontLabel}, lang=${langLabel}`);
    } else {
        console.warn(`   [Warn] [${stage}] theme=${pref.state.themeAttr} (expect ${theme.htmlAttr}), font=${fontLabel}, lang=${langLabel}, looksEnglish=${pref.state.looksEnglish}`);
    }
    return { ...pref, themeOk };
}

(async () => {
    const browser = await chromium.launch({ headless: true });
    let startedMariaDBVersion = null;
    let page = null;

    try {
        const context = await browser.newContext({
            viewport: { width: 1264, height: 729 },
            deviceScaleFactor: 2,
            locale: 'en-US',
        });

        // 在 HTML/JS 載入前鎖定側邊欄與字體偏好（僅存在於 headless 暫時性瀏覽器 profile）
        await context.addInitScript((opts) => {
            try {
                localStorage.setItem('wincmp-font-size', opts.fontSize);
                localStorage.setItem('wincmp-sidebar-locked', 'true');
                localStorage.setItem('wincmp_sidebar_locked', 'true');
            } catch (_) { /* ignore */ }
        }, { fontSize: CAPTURE_FONT_SIZE });

        page = await context.newPage();

        // 透過 Playwright route 攔截 Wails v3 /wails/runtime：
        // 1) GetConfig 回應動態覆寫為截圖偏好（關閉 onboarding、字體 small、英文語系）
        // 2) SaveConfig / SaveQuickSettings 直接短路，搭配後端 --capture-readonly 雙重保護不改寫 conf
        await page.route('**/wails/runtime*', async (route) => {
            const req = route.request();
            if (req.method() === 'POST') {
                try {
                    const body = JSON.parse(req.postData() || '{}');
                    if (body.object === 0 && body.method === 0 && body.args) {
                        const mid = body.args.methodID;
                        const mname = body.args.methodName;

                        if (mid === METHOD_IDS.GetConfig || mname === 'main.App.GetConfig') {
                            const response = await route.fetch();
                            const cfg = await response.json();
                            if (cfg && cfg.global) {
                                cfg.global.wincmp_onboarding_shown = true;
                                cfg.global.wincmp_dep_onboarding_shown = true;
                                cfg.global.wincmp_sidebar_guide_shown = true;
                                cfg.global.font_size = CAPTURE_FONT_SIZE;
                                cfg.global.language = CAPTURE_LANGUAGE;
                            }
                            await route.fulfill({
                                response,
                                contentType: 'application/json',
                                body: JSON.stringify(cfg),
                            });
                            return;
                        }

                        if (
                            mid === METHOD_IDS.SaveConfig ||
                            mid === METHOD_IDS.SaveQuickSettings ||
                            mname === 'main.App.SaveConfig' ||
                            mname === 'main.App.SaveQuickSettings'
                        ) {
                            await route.fulfill({
                                status: 200,
                                contentType: 'application/json',
                                body: 'null',
                            });
                            return;
                        }
                    }
                } catch (_) {
                    // 非 JSON 或非標準 runtime payload，放行
                }
            }
            await route.continue();
        });

        console.log(`[WinCMP] 連線至 Wails v3 伺服器: ${TARGET_URL}...`);
        console.log(`[WinCMP] 擷圖偏好: font=${CAPTURE_FONT_SIZE}, language=${CAPTURE_LANGUAGE}`);

        try {
            await page.goto(TARGET_URL);
            await page.waitForLoadState('networkidle');
        } catch (err) {
            console.error(`無法連線到 Wails v3 伺服器 (${TARGET_URL}): ${err.message}`);
            process.exitCode = 1;
            return;
        }

        const bootPref = await ensureCapturePreferences(page);
        if (!bootPref.fontOk) {
            console.warn(`[Warn] 字體可能未切換到 S：fontSizeAttr=${bootPref.state.fontSizeAttr}, fontBtn=${bootPref.state.fontBtnLabel}`);
        }
        if (!bootPref.langOk) {
            console.warn(`[Warn] 語系可能未切換到英文：lang=${bootPref.state.langBtnTitle || bootPref.state.langBtnLabel}, looksEnglish=${bootPref.state.looksEnglish}`);
        }
        if (bootPref.fontOk && bootPref.langOk) {
            console.log('[WinCMP] 已確認擷圖偏好: font=S, language=English');
        }

        // 供 db_explorer 截圖前確認/啟動 MariaDB：
        // 若本機目標埠口已有可用資料庫（含外部實例），直接使用且結束時不誤停；
        // 僅當無可用連線時才啟動受管 MariaDB 並於結束後還原停止。
        const ensureMariaDB = async () => {
            try {
                const existingDbs = await callWailsByName(page, 'main.App.QueryDatabases');
                if (Array.isArray(existingDbs) && existingDbs.length > 0) {
                    console.log(`   [db_explorer] 偵測到可用 MariaDB 連線（共 ${existingDbs.length} 個資料庫）`);
                    return true;
                }
            } catch (_) {
                // 尚未可連線，繼續檢查是否需要啟動
            }

            try {
                const alreadyRunning = await callWailsByName(page, 'main.App.IsMariaDBRunning');
                if (alreadyRunning) {
                    console.log('   [db_explorer] 受管 MariaDB 已在運行');
                    return true;
                }

                const scan = await callWailsByName(page, 'main.App.GetScanResult');
                const version = scan && Array.isArray(scan.MariaDBList) && scan.MariaDBList.length > 0
                    ? (scan.MariaDBList[0].Version || '')
                    : '';
                const cfg = await callWailsByName(page, 'main.App.GetConfig');
                const isExternal = !!(cfg && cfg.global && cfg.global.mariadb_external);

                if (!version && !isExternal) {
                    console.warn('   [db_explorer] 未安裝 MariaDB 且未啟用外部資料庫');
                    return false;
                }

                await callWailsByName(page, 'main.App.StartMariaDB', version);

                let connected = false;
                for (let i = 0; i < 20; i += 1) {
                    try {
                        const dbs = await callWailsByName(page, 'main.App.QueryDatabases');
                        if (Array.isArray(dbs) && dbs.length > 0) {
                            connected = true;
                            break;
                        }
                    } catch (_) {
                        // 尚未就緒，稍後重試
                    }
                    await page.waitForTimeout(400);
                }

                // 僅在受管行程確實存活時才記錄為本次啟動，避免 3306 衝突退出後收尾誤報錯
                const managedAlive = await callWailsByName(page, 'main.App.IsMariaDBRunning');
                if (managedAlive) {
                    startedMariaDBVersion = version;
                    console.log(`   [db_explorer] 已自動啟動 MariaDB (${version || 'external'})`);
                } else if (connected) {
                    console.log('   [db_explorer] 受管 MariaDB 未常駐（可能埠口已有外部實例），但資料庫查詢已可用');
                } else {
                    console.warn('   [db_explorer] MariaDB 啟動後未存活且無法查詢（請檢查 3306 埠口佔用或日誌）');
                    return false;
                }

                await page.waitForTimeout(600);
                return connected;
            } catch (err) {
                console.warn(`   [db_explorer] 自動啟動 MariaDB 失敗: ${err.message}`);
                return false;
            }
        };

        const captureReport = [];

        for (const theme of themes) {
            console.log(`\n[主題] 切換至: [${theme.id}] -> ${path.join(OUTPUT_ROOT, theme.folder)}`);

            const themeOk = await switchTheme(page, theme);
            if (themeOk) {
                console.log(`   [OK] 成功載入主題: [${theme.id}]`);
            } else {
                console.warn('   [Warn] 主題切換可能未完全成功，將繼續執行...');
            }

            await page.waitForTimeout(500);
            const prefAfterTheme = await logCaptureState(page, theme, 'theme-ready');
            if (!prefAfterTheme.fontOk || !prefAfterTheme.langOk) {
                console.warn('   [Warn] 主題切換後偏好偏移，已嘗試補償');
                await ensureCapturePreferences(page);
            }

            const outputDir = path.join(OUTPUT_ROOT, theme.folder);
            fs.mkdirSync(outputDir, { recursive: true });
            await ensureSidebarExpanded(page);

            for (const task of screenshotTasks) {
                console.log(`[擷圖] [${theme.id}] ${task.name}`);

                if (task.selector) {
                    const navBtn = page.locator(task.selector);
                    await navBtn.click();
                    await page.waitForTimeout(400);
                }

                await task.action(page, { ensureMariaDB });
                await page.waitForTimeout(400);

                await ensureSidebarExpanded(page);
                const preShot = await readUiState(page);
                const fontStillOk = preShot.fontSizeAttr === CAPTURE_FONT_SIZE;
                const langStillOk = preShot.looksEnglish || preShot.langBtnTitle.includes('English');
                const themeStillOk = preShot.themeAttr === theme.htmlAttr;
                if (!fontStillOk || !langStillOk || !themeStillOk) {
                    console.warn(`   [pre-shot] 偏好偏移 font=${preShot.fontSizeAttr} langEnglish=${preShot.looksEnglish} theme=${preShot.themeAttr}`);
                    await ensureCapturePreferences(page);
                }

                const outputPath = path.join(outputDir, `${task.name}.png`);
                await page.screenshot({ path: outputPath });
                console.log(`   [OK] 已儲存 -> ${theme.folder}/${task.name}.png`);
                captureReport.push({
                    theme: theme.id,
                    folder: theme.folder,
                    name: task.name,
                    themeAttr: theme.htmlAttr,
                    fontOk: fontStillOk,
                    langOk: langStillOk,
                    themeOk: themeStillOk,
                });
            }

            const closeDepBtn = page.locator('#btn-close-dep-manager');
            if (await closeDepBtn.isVisible()) {
                await closeDepBtn.click();
                await page.waitForTimeout(500);
            }
        }

        // 若本次截圖腳本確實啟動並常駐了受管 MariaDB，結束前協助停止以還原狀態
        if (startedMariaDBVersion !== null) {
            try {
                const stillRunning = await callWailsByName(page, 'main.App.IsMariaDBRunning');
                if (stillRunning) {
                    await callWailsByName(page, 'main.App.StopMariaDB', startedMariaDBVersion);
                    console.log(`\n[清理] 已停止截圖期間臨時啟動的 MariaDB (${startedMariaDBVersion || 'external'})`);
                }
            } catch (err) {
                console.warn(`\n[警告] 停止臨時 MariaDB 失敗: ${err.message}`);
            }
        }

        const total = captureReport.length;
        const fontIssues = captureReport.filter((r) => !r.fontOk).length;
        const langIssues = captureReport.filter((r) => !r.langOk).length;
        const themeIssues = captureReport.filter((r) => !r.themeOk).length;

        console.log('\n===================================================');
        console.log('[完成] 自動化截圖工作結束');
        console.log(`  張數: ${total}（${themes.length} 主題 x ${screenshotTasks.length} 頁面）`);
        console.log(`  字體 S 異常: ${fontIssues}`);
        console.log(`  英文語系 異常: ${langIssues}`);
        console.log(`  主題 異常: ${themeIssues}`);
        if (fontIssues === 0 && langIssues === 0 && themeIssues === 0) {
            console.log('  驗證: 全部通過');
        } else {
            console.log('  驗證: 有項目未通過，請檢查上方 warning 與產出截圖');
            process.exitCode = 2;
        }
        console.log('===================================================');
    } finally {
        await browser.close();
    }
})();
