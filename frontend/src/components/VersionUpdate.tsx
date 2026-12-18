import React, { useState, useEffect } from 'react';
import { Info, Check, RefreshCw, ExternalLink, FileText, CloudDownload } from 'lucide-react';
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
  const htmlLines = lines.map((line, idx) => {
    // 轉義 HTML 特殊字元防止 XSS
    let processed = line
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;');

    // 處理粗體: **text**
    processed = processed.replace(/\*\*([^\*]+)\*\*/g, '<strong style="color:var(--fg)" class="font-bold">$1</strong>');

    // 處理行內 code: `code`
    processed = processed.replace(/`([^`\n]+)`/g, '<code style="background:var(--surface);color:var(--status-warn);font-family:var(--font-mono)" class="px-1 py-0.5 rounded text-[11px]">$1</code>');

    // 標題 1: # Header（首行去除上方留白以緊貼卡片內距，不加底線避免與卡片標頭分隔線過近）
    if (/^#\s+(.+)$/.test(processed)) {
      const mt = idx === 0 ? '0' : '12px';
      return processed.replace(/^#\s+(.+)$/, `<h1 style="color:var(--fg);margin-top:${mt};margin-bottom:8px" class="text-base font-bold">$1</h1>`);
    }
    // 標題 2: ## Header
    if (/^##\s+(.+)$/.test(processed)) {
      const mt = idx === 0 ? '0' : '16px';
      return processed.replace(/^##\s+(.+)$/, `<h2 style="color:var(--fg-2);margin-top:${mt};margin-bottom:6px" class="text-sm font-bold flex items-center gap-1">$1</h2>`);
    }
    // 標題 3: ### Header
    if (/^###\s+(.+)$/.test(processed)) {
      const mt = idx === 0 ? '0' : '12px';
      return processed.replace(/^###\s+(.+)$/, `<h3 style="color:var(--muted);margin-top:${mt};margin-bottom:4px" class="text-xs font-bold">$1</h3>`);
    }
    // 無序清單: - list
    if (/^[-\*]\s+(.+)$/.test(processed)) {
      return processed.replace(/^[-\*]\s+(.+)$/, '<li style="color:var(--muted);margin-bottom:5px" class="ml-4 list-disc text-xs leading-normal">$1</li>');
    }

    // 一般文字段落，包在 div 中並加入微調的 margin 避免粘連
    return `<div style="margin-bottom:8px;color:var(--muted)" class="text-xs leading-normal">${processed}</div>`;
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
    selectedVersion,
    loadingNotesVersion,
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

  const recentReleases = releaseInfo?.recent_releases && releaseInfo.recent_releases.length > 0
    ? releaseInfo.recent_releases
    : releaseInfo
      ? [{
          version: releaseInfo.latest_version,
          published_at: releaseInfo.published_at,
          release_notes: releaseInfo.release_notes,
          release_notes_zh: releaseInfo.release_notes_zh,
          release_notes_en: releaseInfo.release_notes_en,
          html_url: RELEASES_URL,
        }]
      : [];

  const activeVersion = selectedVersion || releaseInfo?.latest_version || '';
  const activeRelease = recentReleases.find((r) => r.version === activeVersion) || recentReleases[0] || null;
  const isViewingLatest = !releaseInfo || !activeRelease || activeRelease.version === releaseInfo.latest_version;
  const isLoadingSelectedNotes = !!activeRelease && loadingNotesVersion === activeRelease.version;

  // 取得對應語系的更新日誌內容
  const getNotesContent = () => {
    if (!activeRelease) return '';
    const isZh = lang === 'zh-TW';
    const notes = isZh
      ? (activeRelease.release_notes_zh || activeRelease.release_notes)
      : (activeRelease.release_notes_en || activeRelease.release_notes);
    return renderMarkdown(notes);
  };

  const publishedDate = activeRelease ? formatLocalDate(activeRelease.published_at) : '';
  const releaseRepoUrl = !isViewingLatest && activeRelease?.html_url ? activeRelease.html_url : RELEASES_URL;

  // 一句話版本摘要
  const summaryText = !releaseInfo
    ? ''
    : !isViewingLatest && activeRelease
      ? (publishedDate
          ? t("歷史版本 %s（發布於 %s）。", activeRelease.version, publishedDate)
          : t("歷史版本 %s。", activeRelease.version))
      : releaseInfo.has_update
        ? (publishedDate
            ? t("WinCMP %s 已發布（%s），目前版本為 %s。", releaseInfo.latest_version, publishedDate, currentVersion || '---')
            : t("WinCMP %s 已發布，目前版本為 %s。", releaseInfo.latest_version, currentVersion || '---'))
        : isDevHigher
          ? t("目前版本為 %s（開發預覽），官方最新為 %s。", currentVersion || '---', releaseInfo.latest_version)
          : (publishedDate
              ? t("目前已是最新版本 %s（發布於 %s）。", releaseInfo.latest_version, publishedDate)
              : t("目前已是最新版本 %s。", releaseInfo.latest_version));

  const formatVersionOptionLabel = (ver: string, idx: number) => {
    const tags: string[] = [];
    if (idx === 0) tags.push(t("最新版"));
    if (currentVersion && compareVersions(ver, currentVersion) === 0) {
      tags.push(t("目前版本"));
    }
    return tags.length > 0 ? `${ver} (${tags.join(' / ')})` : ver;
  };

  return (
    <div className="flex flex-col h-full overflow-hidden">
      {/* 標頭：統一為無底線且與下方卡片間距 16px，對齊資料庫瀏覽分頁 */}
      <div className="p-6 pb-4 flex justify-between items-center select-none shrink-0">
        <div className="flex items-baseline gap-3">
          <h1 className="text-xl font-bold tracking-tight" style={{ color: 'var(--fg)' }}>{t("版本更新")}</h1>
          <p className="text-xs" style={{ color: 'var(--muted)' }}>{t("檢查 WinCMP 最新發布版本，並進行一鍵自動替換升級")}</p>
        </div>
        <div className="flex items-center gap-2.5 shrink-0">
          <button
            onClick={() => updateStore.manualCheck()}
            disabled={isManualChecking || updateStatus === 'downloading'}
            className={`btn-custom-hover px-4 py-2.5 rounded-lg text-xs font-semibold flex items-center gap-1.5 transition duration-200 ${isManualChecking || updateStatus === 'downloading' ? 'opacity-60' : ''}`}
            style={{
              backgroundColor: 'var(--card)',
              border: '1px solid var(--border)',
              color: 'var(--fg-2)',
            }}
            title={t("檢查 WinCMP 最新版本")}
          >
            <RefreshCw size={14} className={isManualChecking ? 'animate-spin' : ''} />
            <span>{isManualChecking ? t('檢查中...') : t('檢查更新')}</span>
          </button>

          {releaseInfo?.has_update && (updateStatus === 'idle' || updateStatus === 'error') && (
            <button
              type="button"
              onClick={() => updateStore.startUpdate()}
              className="px-4 py-2.5 rounded-lg text-xs font-semibold flex items-center gap-1.5 transition duration-200 active:scale-[0.98]"
              style={{ backgroundColor: 'var(--accent)', color: 'var(--accent-on)' }}
            >
              <CloudDownload size={14} />
              <span>{updateStatus === 'error' ? t("重試更新") : t("立即更新並重啟")}</span>
            </button>
          )}
        </div>
      </div>

      {/* 內容區：單一延伸到底的更新說明卡片 */}
      <div className="flex-1 min-h-0 flex flex-col px-6 pb-6 pt-0 gap-4 overflow-hidden text-xs">
        {isLoading && !releaseInfo ? (
          // 輕量骨架屏：對齊正式版單一滿版卡片
          <div className="flex-1 min-h-0 rounded-xl p-5 flex flex-col animate-pulse select-none" style={{ backgroundColor: 'var(--card)', border: '1px solid var(--border)' }}>
            <div className="flex items-center justify-between pb-3 mb-4" style={{ borderBottom: '1px solid var(--border)' }}>
              <div className="flex items-center gap-3">
                <div className="h-4 w-32 rounded" style={{ background: 'var(--bg-deep)' }} />
                <div className="h-3.5 w-60 rounded" style={{ background: 'var(--bg-deep)' }} />
              </div>
              <div className="h-3.5 w-24 rounded" style={{ background: 'var(--bg-deep)' }} />
            </div>
            <div className="space-y-3">
              <div className="h-4 w-44 rounded" style={{ background: 'var(--bg-deep)' }} />
              <div className="h-3 w-full rounded" style={{ background: 'var(--bg-deep)' }} />
              <div className="h-3 w-5/6 rounded" style={{ background: 'var(--bg-deep)' }} />
              <div className="h-3 w-4/6 rounded" style={{ background: 'var(--bg-deep)' }} />
            </div>
          </div>
        ) : !releaseInfo ? (
          // 獲取失敗狀態
          <div className="flex-1 min-h-0 flex items-center justify-center">
            <div className="rounded-xl p-6 max-w-md w-full flex flex-col items-center justify-center text-center space-y-3 select-none" style={{ backgroundColor: 'var(--card)', border: '1px solid color-mix(in srgb, var(--status-error) 25%, transparent)' }}>
              <Info size={24} style={{ color: 'var(--status-error)' }} />
              <div>
                <div className="font-semibold text-xs" style={{ color: 'var(--status-error)' }}>{t("無法獲取最新版本資訊")}</div>
                <div className="text-xs mt-1" style={{ color: 'var(--muted)' }}>{t("請檢查網路連線或稍後再試")}</div>
              </div>
              <button
                onClick={() => updateStore.manualCheck()}
                disabled={isManualChecking}
                className="btn-custom-hover px-4 py-2 rounded-lg text-xs font-semibold border transition duration-150"
                style={{ borderColor: 'var(--border)', backgroundColor: 'var(--surface)', color: 'var(--fg-2)' }}
              >
                {t("重新嘗試")}
              </button>
            </div>
          </div>
        ) : (
          <>
            {/* 下載進度 / 更新完成 / 更新失敗即時回饋（僅執行更新時出現） */}
            {releaseInfo.has_update && updateStatus === 'downloading' && (
              <div className="rounded-xl px-4 py-3 space-y-2 shrink-0 select-none" style={{ backgroundColor: 'var(--card)', border: '1px solid var(--border)' }}>
                <div className="flex justify-between items-center text-[11px] font-semibold" style={{ color: 'var(--muted)' }}>
                  <span className="flex items-center gap-1.5">
                    <RefreshCw size={12} className="animate-spin shrink-0" style={{ color: 'var(--status-info)' }} />
                    <span>{t("更新準備中...")}</span>
                  </span>
                  <span className="tabular-nums" style={{ fontFamily: 'var(--font-mono)' }}>
                    {downloadProgress.currentMB.toFixed(2)} / {downloadProgress.totalMB.toFixed(2)} MB ({Math.round(downloadProgress.percent * 100)}%)
                  </span>
                </div>
                <div className="w-full h-1.5 rounded-full overflow-hidden" style={{ background: 'var(--bg-deep)', border: '1px solid var(--border)' }}>
                  <div
                    className="h-full rounded-full transition-all duration-150 ease-out"
                    style={{ background: 'var(--status-info)', width: `${downloadProgress.percent * 100}%` }}
                  />
                </div>
              </div>
            )}

            {releaseInfo.has_update && updateStatus === 'completed' && (
              <div className="rounded-xl px-4 py-3 text-xs font-semibold flex items-center gap-2 shrink-0 select-none" style={{ backgroundColor: 'var(--card)', border: '1px solid var(--border)', color: 'var(--status-ok)' }}>
                <Check size={14} className="shrink-0" />
                <span>{t("更新成功，即將重啟...")}</span>
              </div>
            )}

            {releaseInfo.has_update && updateStatus === 'error' && (
              <div className="rounded-xl px-4 py-3 space-y-1 shrink-0" style={{ backgroundColor: 'var(--card)', border: '1px solid color-mix(in srgb, var(--status-error) 30%, transparent)' }}>
                <div className="text-xs font-semibold" style={{ color: 'var(--status-error)' }}>
                  {t("更新失敗")}{errorMessage ? `: ${errorMessage}` : ''}
                </div>
                <div className="text-[11px] leading-relaxed" style={{ color: 'var(--muted)' }}>
                  {t("提示：如果因防毒軟體攔截或系統權限不足導致自動更新失敗，建議您前往 GitHub 手動下載最新版本的 ZIP 壓縮包，解壓覆蓋即可。")}
                </div>
              </div>
            )}

            {/* 更新說明卡片：對齊系統設定卡片風格（p-5、標題圖示與底線），一路延伸至底部 */}
            <div className="rounded-xl p-5 flex-1 min-h-0 flex flex-col" style={{ backgroundColor: 'var(--card)', border: '1px solid var(--border)' }}>
              <div className="flex items-center justify-between gap-4 pb-3 select-none shrink-0" style={{ borderBottom: '1px solid var(--border)' }}>
                <div className="flex items-center gap-3 min-w-0">
                  <h3 className="font-bold text-sm flex items-center gap-2 shrink-0" style={{ color: 'var(--fg)' }}>
                    <FileText size={14} style={{ color: 'var(--accent)' }} />
                    <span>{releaseInfo.has_update && isViewingLatest ? t("新版本更新說明") : t("版本更新說明")}</span>
                  </h3>
                  {recentReleases.length > 1 && (
                    <select
                      aria-label={t("選擇版本")}
                      value={activeVersion}
                      onChange={(e) => updateStore.selectVersion(e.target.value)}
                      className="rounded-md px-2 py-1 text-[11px] font-semibold outline-none cursor-pointer shrink-0 transition"
                      style={{
                        backgroundColor: 'var(--input-bg)',
                        border: '1px solid var(--input-border)',
                        color: 'var(--fg)',
                      }}
                    >
                      {recentReleases.map((item, idx) => (
                        <option key={item.version} value={item.version}>
                          {formatVersionOptionLabel(item.version, idx)}
                        </option>
                      ))}
                    </select>
                  )}
                  <span className="text-xs truncate" style={{ color: 'var(--muted)' }}>
                    {summaryText}
                  </span>
                </div>
                <button
                  type="button"
                  onClick={() => BrowserOpenURL(releaseRepoUrl)}
                  className="inline-flex items-center gap-1.5 text-xs font-semibold leading-none rounded-sm outline-none transition-opacity hover:opacity-70 focus-visible:ring-1 focus-visible:ring-[var(--status-info)] focus-visible:ring-offset-2 focus-visible:ring-offset-[var(--card)] shrink-0"
                  style={{ color: 'var(--status-info)' }}
                >
                  <span>{t("在 GitHub 查看")}</span>
                  <ExternalLink size="0.85em" className="shrink-0 opacity-70" />
                </button>
              </div>

              {isLoadingSelectedNotes ? (
                <div className="flex-1 min-h-0 pt-4 space-y-3 animate-pulse select-none">
                  <div className="h-4 w-40 rounded" style={{ background: 'var(--bg-deep)' }} />
                  <div className="h-3 w-full rounded" style={{ background: 'var(--bg-deep)' }} />
                  <div className="h-3 w-5/6 rounded" style={{ background: 'var(--bg-deep)' }} />
                  <div className="h-3 w-4/6 rounded" style={{ background: 'var(--bg-deep)' }} />
                </div>
              ) : (
                <div
                  className="flex-1 min-h-0 overflow-y-auto pt-4 pr-1 leading-normal text-xs select-text"
                  dangerouslySetInnerHTML={{ __html: getNotesContent() || `<span style="color:var(--muted)">${t("無詳細更新說明")}</span>` }}
                />
              )}
            </div>
          </>
        )}
      </div>
    </div>
  );
}
