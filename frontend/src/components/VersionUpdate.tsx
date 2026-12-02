import React, { useState, useEffect } from 'react';
import { ArrowUpCircle, Info, ShieldAlert, Check, RefreshCw, Sparkles, ExternalLink } from 'lucide-react';
import { BrowserOpenURL } from '../../wailsjs/runtime/runtime';
import { t, useLanguage } from '../i18n';
import { updateStore, UpdateState } from './updateStore';
import { RELEASES_URL } from '../links';

// 輕量級 Regex Markdown 渲染器
function renderMarkdown(md: string): string {
  if (!md) return '';

  // 1. 將文字按行拆分，並過濾掉空白的行
  const lines = md.split(/\r?\n/).filter(line => line.trim() !== '');

  // 2. 逐行解析並轉譯
  const htmlLines = lines.map(line => {
    // 轉義 HTML 特殊字元防止 XSS
    let processed = line
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;');

    // 處理粗體: **text**
    processed = processed.replace(/\*\*([^\*]+)\*\*/g, '<strong style="color:var(--fg)" class="font-bold">$1</strong>');

    // 處理行內 code: `code`
    processed = processed.replace(/`([^`\n]+)`/g, '<code style="background:var(--surface);color:var(--status-warn);font-family:var(--font-mono)" class="px-1 py-0.5 rounded text-[11px]">$1</code>');

    // 標題 1: # Header
    if (/^#\s+(.+)$/.test(processed)) {
      return processed.replace(/^#\s+(.+)$/, '<h1 style="color:var(--fg);border-bottom:1px solid var(--border-soft);padding-bottom:6px;margin-top:14px;margin-bottom:10px" class="text-base font-bold">$1</h1>');
    }
    // 標題 2: ## Header
    if (/^##\s+(.+)$/.test(processed)) {
      return processed.replace(/^##\s+(.+)$/, '<h2 style="color:var(--fg-2);margin-top:20px;margin-bottom:8px" class="text-sm font-bold flex items-center gap-1">$1</h2>');
    }
    // 標題 3: ### Header
    if (/^###\s+(.+)$/.test(processed)) {
      return processed.replace(/^###\s+(.+)$/, '<h3 style="color:var(--muted);margin-top:14px;margin-bottom:6px" class="text-xs font-bold">$1</h3>');
    }
    // 無序清單: - list
    if (/^[-\*]\s+(.+)$/.test(processed)) {
      return processed.replace(/^[-\*]\s+(.+)$/, '<li style="color:var(--muted);margin-bottom:6px" class="ml-4 list-disc text-xs leading-normal">$1</li>');
    }

    // 一般文字段落，包在 div 中並加入微調的 margin 避免粘連
    return `<div style="margin-bottom:10px;color:var(--muted)" class="text-xs leading-normal">${processed}</div>`;
  });

  return htmlLines.join('');
}

// 版本比較工具 (v1 < v2 回傳 -1，v1 > v2 回傳 1，相等回傳 0)
function compareVersions(v1: string, v2: string): number {
  const clean = (v: string) => (v || '').replace(/^v/, '').split('-')[0];
  const p1 = clean(v1).split('.');
  const p2 = clean(v2).split('.');
  for (let i = 0; i < Math.max(p1.length, p2.length); i++) {
    const n1 = parseInt(p1[i] || '0', 10);
    const n2 = parseInt(p2[i] || '0', 10);
    if (n1 < n2) return -1;
    if (n1 > n2) return 1;
  }
  return 0;
}

// 格式化發布時間為使用者本地時區日期 (YYYY-MM-DD)，消除 UTC 時間差
function formatLocalDate(dateStr: string): string {
  if (!dateStr) return '';
  try {
    const d = new Date(dateStr);
    if (isNaN(d.getTime())) return dateStr.substring(0, 10);
    const y = d.getFullYear();
    const m = String(d.getMonth() + 1).padStart(2, '0');
    const day = String(d.getDate()).padStart(2, '0');
    return `${y}-${m}-${day}`;
  } catch {
    return dateStr.substring(0, 10);
  }
}

export default function VersionUpdate() {
  const lang = useLanguage();
  const [state, setState] = useState<UpdateState>(() => updateStore.getState());

  useEffect(() => {
    const unsubscribe = updateStore.subscribe(setState);
    updateStore.ensureInitialized();
    return unsubscribe;
  }, []);

  const {
    currentVersion,
    releaseInfo,
    isLoading,
    isManualChecking,
    updateStatus,
    downloadProgress,
    errorMessage,
  } = state;

  // 判斷當前版本是否高於官方最新 Release（開發預覽 / 測試模式）
  const isDevHigher = releaseInfo && currentVersion
    ? compareVersions(currentVersion, releaseInfo.latest_version) > 0
    : false;

  // 取得對應語系的更新日誌內容
  const getNotesContent = () => {
    if (!releaseInfo) return '';
    const isZh = lang === 'zh-TW';
    const notes = isZh
      ? (releaseInfo.release_notes_zh || releaseInfo.release_notes)
      : (releaseInfo.release_notes_en || releaseInfo.release_notes);
    return renderMarkdown(notes);
  };

  const publishedDate = releaseInfo ? formatLocalDate(releaseInfo.published_at) : '';
  const releaseRepoUrl = RELEASES_URL;

  return (
    <div className="flex flex-col h-full overflow-hidden">
      {/* 標頭 */}
      <div className="p-6 pb-4 flex justify-between items-center select-none shrink-0" style={{ borderBottom: '1px solid var(--border-soft)' }}>
        <div className="flex items-baseline gap-3">
          <h1 className="text-xl font-bold tracking-tight" style={{ color: 'var(--fg)' }}>{t("版本更新")}</h1>
          <p className="text-xs" style={{ color: 'var(--muted)' }}>{t("檢查 WinCMP 最新發布版本，並進行一鍵自動替換升級")}</p>
        </div>
        <button
          onClick={() => updateStore.manualCheck()}
          disabled={isManualChecking || updateStatus === 'downloading'}
          className={`px-3 py-2 rounded-lg text-xs font-semibold border flex items-center gap-1.5 transition duration-200 ${isManualChecking || updateStatus === 'downloading' ? 'opacity-60' : ''}`}
          style={{
            borderColor: 'var(--border)',
            background: 'var(--card)',
            color: 'var(--fg-2)',
          }}
          title={t("檢查 WinCMP 最新版本")}
        >
          <RefreshCw size={13} className={isManualChecking ? 'animate-spin' : ''} />
          <span>{isManualChecking ? t('檢查中...') : t('檢查更新')}</span>
        </button>
      </div>

      {/* 內容區：單層卡片 + 分區標題 */}
      <div className="flex-1 overflow-y-auto p-6 text-xs">
        <div className="w-full space-y-6">

          {isLoading && !releaseInfo ? (
            // 輕量骨架屏：僅首次無快取時顯示
            <div className="space-y-6 animate-pulse select-none">
              <div className="rounded-xl p-5 flex flex-col sm:flex-row sm:items-center justify-between gap-4" style={{ background: 'var(--card)', border: '1px solid var(--border)', boxShadow: 'var(--shadow-sm)' }}>
                <div className="flex items-center gap-3.5">
                  <div className="w-10 h-10 rounded-lg" style={{ background: 'var(--bg-deep)' }} />
                  <div className="space-y-2">
                    <div className="h-4 w-44 rounded" style={{ background: 'var(--bg-deep)' }} />
                    <div className="h-3 w-56 rounded" style={{ background: 'var(--bg-deep)' }} />
                  </div>
                </div>
                <div className="flex items-center gap-5">
                  <div className="h-9 w-20 rounded" style={{ background: 'var(--bg-deep)' }} />
                  <div className="h-9 w-20 rounded" style={{ background: 'var(--bg-deep)' }} />
                </div>
              </div>
              <div className="space-y-3">
                <div className="h-4 w-28 rounded" style={{ background: 'var(--bg-deep)' }} />
                <div className="rounded-xl p-6 space-y-3" style={{ background: 'var(--card)', border: '1px solid var(--border)' }}>
                  <div className="h-4 w-40 rounded" style={{ background: 'var(--bg-deep)' }} />
                  <div className="h-3 w-full rounded" style={{ background: 'var(--bg-deep)' }} />
                  <div className="h-3 w-5/6 rounded" style={{ background: 'var(--bg-deep)' }} />
                  <div className="h-3 w-4/6 rounded" style={{ background: 'var(--bg-deep)' }} />
                </div>
              </div>
            </div>
          ) : !releaseInfo ? (
            // 獲取失敗狀態
            <div className="rounded-xl p-6 flex flex-col items-center justify-center text-center space-y-3 select-none" style={{ background: 'var(--card)', border: '1px solid color-mix(in srgb, var(--status-error) 25%, transparent)', boxShadow: 'var(--shadow-sm)' }}>
              <Info size={24} style={{ color: 'var(--status-error)' }} />
              <div>
                <div className="font-semibold text-xs" style={{ color: 'var(--status-error)' }}>{t("無法獲取最新版本資訊")}</div>
                <div className="text-xs mt-1" style={{ color: 'var(--muted)' }}>{t("請檢查網路連線或稍後再試")}</div>
              </div>
              <button
                onClick={() => updateStore.manualCheck()}
                disabled={isManualChecking}
                className="px-4 py-1.5 rounded-lg text-xs font-semibold border transition duration-150"
                style={{ borderColor: 'var(--border)', background: 'var(--surface)', color: 'var(--fg-2)' }}
              >
                {t("重新嘗試")}
              </button>
            </div>
          ) : (
            <>
              {/* 1. 獨立版本狀態卡 */}
              <div className="rounded-xl p-5" style={{ background: 'var(--card)', border: '1px solid var(--border)', boxShadow: 'var(--shadow-sm)' }}>
                <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4 select-none">
                  {releaseInfo.has_update ? (
                    <>
                      <div className="flex items-center gap-3.5">
                        <div className="p-2.5 rounded-lg shrink-0" style={{ background: 'color-mix(in srgb, var(--status-info) 15%, transparent)', color: 'var(--status-info)' }}>
                          <ArrowUpCircle size={20} />
                        </div>
                        <div>
                          <h3 className="font-bold text-sm" style={{ color: 'var(--status-info)' }}>
                            {t("有新版本可更新：%s", releaseInfo.latest_version)}
                          </h3>
                          <p className="text-xs mt-1" style={{ color: 'var(--muted)' }}>
                            {t("目前 %s -> 最新 %s · %s", currentVersion || '---', releaseInfo.latest_version, publishedDate)}
                          </p>
                        </div>
                      </div>
                      {updateStatus === 'idle' && (
                        <button
                          onClick={() => updateStore.startUpdate()}
                          className="px-5 py-2.5 rounded-lg text-xs font-semibold flex items-center gap-1.5 transition duration-200 active:scale-[0.98] shrink-0 version-update-btn"
                          style={{ background: 'var(--accent)', color: 'var(--accent-on)', boxShadow: 'var(--shadow-md)' }}
                        >
                          <span>{t("立即更新")}</span>
                        </button>
                      )}
                    </>
                  ) : isDevHigher ? (
                    <>
                      <div className="flex items-center gap-3.5">
                        <div className="p-2.5 rounded-lg shrink-0" style={{ background: 'color-mix(in srgb, var(--accent) 15%, transparent)', color: 'var(--accent)' }}>
                          <Sparkles size={20} />
                        </div>
                        <div>
                          <h3 className="font-bold text-sm" style={{ color: 'var(--accent)' }}>{t("開發預覽版本")}</h3>
                          <p className="text-xs mt-1" style={{ color: 'var(--muted)' }}>
                            {t("本機 %s 高於官方最新 %s", currentVersion, releaseInfo.latest_version)}
                          </p>
                        </div>
                      </div>
                      <div className="flex items-center gap-5 shrink-0 pr-1">
                        <div className="flex flex-col items-end">
                          <span className="text-[10px] font-semibold uppercase tracking-wider" style={{ color: 'var(--muted)' }}>{t("當前版本")}</span>
                          <span className="text-sm font-bold mt-0.5" style={{ color: 'var(--fg)', fontFamily: 'var(--font-mono)' }}>{currentVersion || '---'}</span>
                        </div>
                        <div className="h-7 w-[1px]" style={{ background: 'var(--border-soft)' }} />
                        <div className="flex flex-col items-end">
                          <span className="text-[10px] font-semibold uppercase tracking-wider" style={{ color: 'var(--muted)' }}>{t("官方最新")}</span>
                          <span className="text-sm font-bold mt-0.5" style={{ color: 'var(--fg-2)', fontFamily: 'var(--font-mono)' }}>{releaseInfo.latest_version}</span>
                        </div>
                      </div>
                    </>
                  ) : (
                    <>
                      <div className="flex items-center gap-3.5">
                        <div className="p-2.5 rounded-lg shrink-0" style={{ background: 'color-mix(in srgb, var(--status-ok) 15%, transparent)', color: 'var(--status-ok)' }}>
                          <Check size={20} />
                        </div>
                        <div>
                          <h3 className="font-bold text-sm" style={{ color: 'var(--status-ok)' }}>{t("目前已是最新版本")}</h3>
                          <p className="text-xs mt-1" style={{ color: 'var(--muted)' }}>
                            {t("最新發布 %s · %s", releaseInfo.latest_version, publishedDate)}
                          </p>
                        </div>
                      </div>
                      <div className="flex items-center gap-5 shrink-0 pr-1">
                        <div className="flex flex-col items-end">
                          <span className="text-[10px] font-semibold uppercase tracking-wider" style={{ color: 'var(--muted)' }}>{t("當前版本")}</span>
                          <span className="text-sm font-bold mt-0.5" style={{ color: 'var(--fg)', fontFamily: 'var(--font-mono)' }}>{currentVersion || '---'}</span>
                        </div>
                        <div className="h-7 w-[1px]" style={{ background: 'var(--border-soft)' }} />
                        <div className="flex flex-col items-end">
                          <span className="text-[10px] font-semibold uppercase tracking-wider" style={{ color: 'var(--muted)' }}>{t("最新版本")}</span>
                          <span className="text-sm font-bold mt-0.5" style={{ color: 'var(--fg-2)', fontFamily: 'var(--font-mono)' }}>{releaseInfo.latest_version}</span>
                        </div>
                      </div>
                    </>
                  )}
                </div>

                {/* 下載進度條 / 成功 / 失敗（自然展開於狀態卡內部下方） */}
                {releaseInfo.has_update && updateStatus === 'downloading' && (
                  <div className="mt-4 pt-4 space-y-2.5" style={{ borderTop: '1px solid var(--border-soft)' }}>
                    <div className="flex justify-between items-center text-[11px] font-bold uppercase select-none" style={{ color: 'var(--muted)' }}>
                      <span className="flex items-center gap-1.5">
                        <RefreshCw size={12} className="animate-spin" style={{ color: 'var(--status-info)' }} />
                        {t("更新準備中...")}
                      </span>
                      <span style={{ fontFamily: 'var(--font-mono)' }}>
                        {downloadProgress.currentMB.toFixed(2)} MB / {downloadProgress.totalMB.toFixed(2)} MB ({Math.round(downloadProgress.percent * 100)}%)
                      </span>
                    </div>
                    <div className="w-full h-2 rounded-full overflow-hidden" style={{ background: 'var(--bg-deep)', border: '1px solid var(--border)' }}>
                      <div
                        className="h-full rounded-full transition-all duration-150 ease-out animate-pulse"
                        style={{ background: 'var(--status-info)', width: `${downloadProgress.percent * 100}%` }}
                      />
                    </div>
                  </div>
                )}

                {releaseInfo.has_update && updateStatus === 'completed' && (
                  <div className="mt-4 pt-4 font-semibold flex items-center gap-2" style={{ borderTop: '1px solid var(--border-soft)', color: 'var(--status-ok)' }}>
                    <Check size={16} />
                    <span>{t("更新成功，即將重啟...")}</span>
                  </div>
                )}

                {releaseInfo.has_update && updateStatus === 'error' && (
                  <div className="mt-4 pt-4 space-y-3" style={{ borderTop: '1px solid var(--border-soft)' }}>
                    <div className="flex flex-col gap-1" style={{ color: 'var(--status-error)' }}>
                      <span className="font-bold text-xs">{t("更新失敗")}</span>
                      <span className="text-[11px] opacity-85" style={{ fontFamily: 'var(--font-mono)' }}>{errorMessage}</span>
                    </div>

                    <div className="text-xs leading-relaxed" style={{ color: 'var(--muted)' }}>
                      {t("提示：如果因防毒軟體攔截或系統權限不足導致自動更新失敗，建議您前往 GitHub 手動下載最新版本的 ZIP 壓縮包，解壓覆蓋即可。")}
                    </div>

                    <div className="flex items-center gap-3">
                      <button
                        onClick={() => updateStore.startUpdate()}
                        className="btn-custom-hover px-4 py-2 rounded-lg font-semibold transition duration-200 text-xs active:scale-[0.98]"
                        style={{ background: 'var(--surface)', border: '1px solid var(--border)', color: 'var(--fg-2)' }}
                      >
                        <span>{t("重試更新")}</span>
                      </button>
                      <button
                        onClick={() => BrowserOpenURL(releaseRepoUrl)}
                        className="px-4 py-2 rounded-lg font-semibold transition duration-200 text-xs active:scale-[0.98]"
                        style={{ background: 'color-mix(in srgb, var(--status-info) 10%, transparent)', border: '1px solid color-mix(in srgb, var(--status-info) 20%, transparent)', color: 'var(--status-info)' }}
                      >
                        <span>{t("手動下載 ZIP 更新")}</span>
                      </button>
                    </div>
                  </div>
                )}
              </div>

              {/* SmartScreen 獨立提醒條 */}
              {releaseInfo.has_update && (
                <div className="p-3.5 rounded-xl flex gap-3 text-xs" style={{ background: 'color-mix(in srgb, var(--status-warn) 8%, var(--card))', border: '1px solid color-mix(in srgb, var(--status-warn) 20%, transparent)', color: 'var(--status-warn)' }}>
                  <ShieldAlert size={16} className="shrink-0 mt-0.5 opacity-85" />
                  <div className="leading-normal">
                    {t("更新重啟後若遇到 Windows SmartScreen 警告，請點選「其他資訊」並選擇「仍要執行」。")}
                  </div>
                </div>
              )}

              {/* 2. 版本更新說明分區（分區標題 + 單層卡片） */}
              <div className="space-y-3">
                <div className="flex items-center justify-between pb-2 select-none" style={{ borderBottom: '1px solid var(--border-soft)' }}>
                  <h3 className="font-bold text-sm" style={{ color: 'var(--fg-2)' }}>
                    {releaseInfo.has_update ? t("新版本更新說明") : t("版本更新說明")}
                  </h3>
                  <button
                    type="button"
                    onClick={() => BrowserOpenURL(releaseRepoUrl)}
                    className="inline-flex items-center gap-1 text-xs font-semibold transition-opacity hover:opacity-80"
                    style={{ color: 'var(--status-info)' }}
                  >
                    <span>{t("在 GitHub 查看")}</span>
                    <ExternalLink size={12} />
                  </button>
                </div>

                <div
                  className="rounded-xl p-6 leading-normal text-xs"
                  style={{ background: 'var(--card)', border: '1px solid var(--border)', boxShadow: 'var(--shadow-sm)' }}
                  dangerouslySetInnerHTML={{ __html: getNotesContent() || `<span style="color:var(--muted)">${t("無詳細更新說明")}</span>` }}
                />
              </div>
            </>
          )}

        </div>
      </div>
    </div>
  );
}
