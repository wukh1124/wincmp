import React, { useState, useEffect } from 'react';
import { Cpu, HardDrive, Server, Layers, RefreshCw, AlertTriangle } from 'lucide-react';
import { t, useLanguage } from '../i18n';
import { resourceStore, ResourceState } from './resourceStore';

export default function ResourceMonitor() {
  useLanguage(); // 訂閱語系變更
  const [state, setState] = useState<ResourceState>(() => resourceStore.getState());

  useEffect(() => {
    const unsubscribe = resourceStore.subscribe(setState);
    // 首次進入優先讀取後端新鮮快照（靜默，不觸發手動整理按鈕動畫）
    resourceStore.fetchSilent();

    // 定時輪詢 (每 2 秒)
    const timer = setInterval(() => {
      resourceStore.fetchSilent();
    }, 2000);

    return () => {
      unsubscribe();
      clearInterval(timer);
    };
  }, []);

  const { data, loading, error, isRefreshing } = state;

  if (loading && !data) {
    return (
      <div className="p-6 overflow-y-auto h-full select-none animate-pulse">
        {/* 標頭骨架 */}
        <div className="flex justify-between items-center mb-4">
          <div className="flex items-baseline gap-3">
            <h1 className="text-xl font-bold tracking-tight" style={{ color: 'var(--fg)' }}>{t("資源監控")}</h1>
            <p className="text-xs" style={{ color: 'var(--muted)' }}>
              {t("即時監控系統總體、主程式、Web 視窗介面及各背景服務的 CPU 與 RAM 使用狀況")}
            </p>
          </div>
          <div className="h-9 w-24 rounded-lg" style={{ background: 'var(--card)', border: '1px solid var(--border)' }} />
        </div>

        <div className="space-y-6">
        {/* 總覽卡骨架 */}
        <div className="rounded-xl p-5 grid grid-cols-1 md:grid-cols-2 gap-6" style={{ background: 'var(--card)', border: '1px solid var(--border)' }}>
          <div className="space-y-2.5">
            <div className="h-4 w-40 rounded" style={{ background: 'var(--bg-deep)' }} />
            <div className="h-2.5 w-full rounded-full" style={{ background: 'var(--bg-deep)' }} />
          </div>
          <div className="space-y-2.5">
            <div className="h-4 w-44 rounded" style={{ background: 'var(--bg-deep)' }} />
            <div className="h-2.5 w-full rounded-full" style={{ background: 'var(--bg-deep)' }} />
          </div>
        </div>

        {/* 核心與介面卡片骨架 */}
        <div className="grid grid-cols-1 md:grid-cols-2 gap-6">
          {[0, 1].map((idx) => (
            <div key={idx} className="rounded-xl p-5 space-y-5" style={{ background: 'var(--card)', border: '1px solid var(--border)' }}>
              <div className="flex items-center gap-3">
                <div className="w-9 h-9 rounded-lg" style={{ background: 'var(--bg-deep)' }} />
                <div className="space-y-2">
                  <div className="h-4 w-36 rounded" style={{ background: 'var(--bg-deep)' }} />
                  <div className="h-2.5 w-24 rounded" style={{ background: 'var(--bg-deep)' }} />
                </div>
              </div>
              <div className="grid grid-cols-2 gap-4">
                <div className="h-8 rounded" style={{ background: 'var(--bg-deep)' }} />
                <div className="h-8 rounded" style={{ background: 'var(--bg-deep)' }} />
              </div>
              <div className="h-1.5 w-full rounded-full" style={{ background: 'var(--bg-deep)' }} />
            </div>
          ))}
        </div>
        </div>
      </div>
    );
  }

  if (error && !data) {
    return (
      <div className="p-6 text-center select-none">
        <div
          className="rounded-xl p-6 inline-block max-w-md"
          style={{ background: 'var(--status-error-bg)', border: '1px solid color-mix(in srgb, var(--status-error) 20%, transparent)' }}
        >
          <span className="font-bold flex items-center justify-center gap-1.5 mb-2" style={{ color: 'var(--status-error)' }}>
            <AlertTriangle size={16} />
            <span>{t("載入資源監控失敗")}</span>
          </span>
          <span className="text-xs block break-all font-mono mb-4" style={{ color: 'color-mix(in srgb, var(--status-error) 80%, transparent)' }}>
            {error}
          </span>
          <button
            onClick={() => resourceStore.manualRefresh()}
            disabled={isRefreshing}
            className="px-4 py-2 rounded-lg text-xs font-semibold transition"
            style={{ background: 'var(--status-error)', color: 'var(--accent-on)' }}
          >
            {t("重新嘗試")}
          </button>
        </div>
      </div>
    );
  }

  const core = data?.core ?? { cpu: 0, ram: 0 };
  const web = data?.web ?? { cpu: 0, ram: 0 };
  const services = data?.services ?? {};
  const svcKeys = Object.keys(services);

  // 計算加總
  let totalCpu = core.cpu + web.cpu;
  let totalRam = core.ram + web.ram;
  svcKeys.forEach(key => {
    totalCpu += services[key].cpu;
    totalRam += services[key].ram;
  });

  return (
    <div className="p-6 overflow-y-auto h-full select-none">

      {/* 標頭：與下方卡片間距統一為 16px，對齊資料庫瀏覽分頁 */}
      <div className="flex justify-between items-center mb-4">
        <div className="flex items-baseline gap-3">
          <h1 className="text-xl font-bold tracking-tight flex items-center gap-2" style={{ color: 'var(--fg)' }}>
            {t("資源監控")}
          </h1>
          <p className="text-xs" style={{ color: 'var(--muted)' }}>
            {t("即時監控系統總體、主程式、Web 視窗介面及各背景服務的 CPU 與 RAM 使用狀況")}
          </p>
        </div>
        <button
          onClick={() => resourceStore.manualRefresh()}
          disabled={isRefreshing}
          className={`px-3 py-2 rounded-lg text-xs font-semibold border flex items-center gap-1.5 transition duration-200 ${isRefreshing ? 'opacity-50' : ''}`}
          style={{
            borderColor: 'var(--border)',
            background: 'var(--card)',
            color: 'var(--fg-2)',
          }}
        >
          <RefreshCw size={13} className={isRefreshing ? 'animate-spin' : ''} />
          <span>{isRefreshing ? t('整理中...') : t('手動整理')}</span>
        </button>
      </div>

      <div className="space-y-6">
      {/* 1. WinCMP 環境總體佔用 */}
      <div
        className="rounded-xl p-5 grid grid-cols-1 md:grid-cols-2 gap-6 items-center"
        style={{ background: 'var(--card)', border: '1px solid var(--border)', boxShadow: 'var(--shadow-sm)' }}
      >
        {/* CPU */}
        <div className="space-y-2">
          <div className="flex justify-between items-center text-xs font-semibold uppercase tracking-wider" style={{ color: 'var(--muted)' }}>
            <span className="flex items-center gap-1.5">
              <Cpu size={14} style={{ color: 'var(--status-info)' }} /> {t("WinCMP CPU 總佔用")}
            </span>
            <span className="font-mono text-sm" style={{ color: 'var(--fg)' }}>{totalCpu.toFixed(1)}%</span>
          </div>
          <div className="w-full h-2.5 rounded-full overflow-hidden" style={{ background: 'var(--input-bg)' }}>
            <div
              style={{
                width: `${Math.min(totalCpu, 100)}%`,
                height: '100%',
                borderRadius: '9999px',
                transition: 'all 0.5s',
                background: totalCpu > 80 ? 'var(--status-error)' : totalCpu > 50 ? 'var(--status-warn)' : 'var(--status-info)',
              }}
            />
          </div>
        </div>

        {/* RAM */}
        <div className="space-y-2">
          <div className="flex justify-between items-center text-xs font-semibold uppercase tracking-wider" style={{ color: 'var(--muted)' }}>
            <span className="flex items-center gap-1.5">
              <HardDrive size={14} style={{ color: 'var(--accent-muted)' }} /> {t("WinCMP 記憶體 (RAM) 總佔用")}
            </span>
            <span className="font-mono text-sm" style={{ color: 'var(--fg)' }}>{totalRam} MB</span>
          </div>
          <div className="w-full h-2.5 rounded-full overflow-hidden" style={{ background: 'var(--input-bg)' }}>
            <div
              style={{
                width: `${Math.min(totalRam / 5, 100)}%`,
                height: '100%',
                borderRadius: '9999px',
                transition: 'all 0.5s',
                background: 'var(--accent)',
              }}
            />
          </div>
        </div>
      </div>

      {/* 2. 核心與介面資源 */}
      <div className="grid grid-cols-1 md:grid-cols-2 gap-6">

        {/* WinCMP 核心 (Go 後端) */}
        <div
          className="rounded-xl p-5 flex flex-col justify-between transition duration-200 relative overflow-hidden"
          style={{
            background: 'var(--card)',
            border: '1px solid var(--border)',
            boxShadow: 'var(--shadow-sm)',
          }}
          onMouseEnter={e => (e.currentTarget.style.borderColor = 'var(--border-strong)')}
          onMouseLeave={e => (e.currentTarget.style.borderColor = 'var(--border)')}
        >
          <div>
            <div className="flex items-center gap-3 mb-4">
              <div className="p-2 rounded-lg" style={{ background: 'var(--status-info-bg)', color: 'var(--status-info)' }}>
                <Server size={18} />
              </div>
              <div>
                <h4 className="font-bold text-sm" style={{ color: 'var(--fg)' }}>{t("WinCMP 核心 (Go 後端)")}</h4>
                <p className="text-[10px] font-semibold uppercase tracking-wider" style={{ color: 'var(--meta)' }}>Core Process</p>
              </div>
            </div>
            <div className="grid grid-cols-2 gap-4 text-xs">
              <div className="space-y-1">
                <span className="font-semibold" style={{ color: 'var(--meta)' }}>{t("CPU 佔用率")}</span>
                <span className="block font-bold text-sm" style={{ color: 'var(--fg)' }}>{core.cpu.toFixed(1)}%</span>
              </div>
              <div className="space-y-1">
                <span className="font-semibold" style={{ color: 'var(--meta)' }}>{t("記憶體 (RAM)")}</span>
                <span className="block font-bold text-sm" style={{ color: 'var(--fg)' }}>{core.ram} MB</span>
              </div>
            </div>
          </div>
          <div className="mt-5 pt-3" style={{ borderTop: '1px solid var(--border-soft)' }}>
            <div className="w-full h-1.5 rounded-full overflow-hidden" style={{ background: 'var(--input-bg)' }}>
              <div
                style={{
                  width: `${Math.min(core.cpu * 5, 100)}%`,
                  height: '100%',
                  borderRadius: '9999px',
                  transition: 'all 0.5s',
                  background: 'var(--status-info)',
                }}
              />
            </div>
          </div>
        </div>

        {/* Web 視窗介面 (WebView2) */}
        <div
          className="rounded-xl p-5 flex flex-col justify-between transition duration-200 relative overflow-hidden"
          style={{
            background: 'var(--card)',
            border: '1px solid var(--border)',
            boxShadow: 'var(--shadow-sm)',
          }}
          onMouseEnter={e => (e.currentTarget.style.borderColor = 'var(--border-strong)')}
          onMouseLeave={e => (e.currentTarget.style.borderColor = 'var(--border)')}
        >
          <div>
            <div className="flex items-center gap-3 mb-4">
              <div className="p-2 rounded-lg" style={{ background: 'var(--accent-muted)', color: 'var(--accent)' }}>
                <Layers size={18} />
              </div>
              <div>
                <h4 className="font-bold text-sm" style={{ color: 'var(--fg)' }}>{t("Web 視窗介面 (WebView2)")}</h4>
                <p className="text-[10px] font-semibold uppercase tracking-wider" style={{ color: 'var(--meta)' }}>UI Render Engine</p>
              </div>
            </div>
            <div className="grid grid-cols-2 gap-4 text-xs">
              <div className="space-y-1">
                <span className="font-semibold" style={{ color: 'var(--meta)' }}>{t("CPU 佔用率")}</span>
                <span className="block font-bold text-sm" style={{ color: 'var(--fg)' }}>{web.cpu.toFixed(1)}%</span>
              </div>
              <div className="space-y-1">
                <span className="font-semibold" style={{ color: 'var(--meta)' }}>{t("記憶體 (RAM)")}</span>
                <span className="block font-bold text-sm" style={{ color: 'var(--fg)' }}>{web.ram} MB</span>
              </div>
            </div>
          </div>
          <div className="mt-5 pt-3" style={{ borderTop: '1px solid var(--border-soft)' }}>
            <div className="w-full h-1.5 rounded-full overflow-hidden" style={{ background: 'var(--input-bg)' }}>
              <div
                style={{
                  width: `${Math.min(web.cpu * 5, 100)}%`,
                  height: '100%',
                  borderRadius: '9999px',
                  transition: 'all 0.5s',
                  background: 'var(--accent)',
                }}
              />
            </div>
          </div>
        </div>

      </div>

      {/* 3. 啟動中的依賴服務 */}
      <div className="space-y-4 pt-2">
        <div className="flex items-center gap-2 pb-2" style={{ borderBottom: '1px solid var(--border-soft)' }}>
          <Server size={15} style={{ color: 'var(--status-ok)' }} />
          <h3 className="font-bold text-sm" style={{ color: 'var(--fg-2)' }}>{t("啟動中的依賴服務")}</h3>
        </div>

        {svcKeys.length > 0 ? (
          <div className="rounded-xl overflow-hidden" style={{ background: 'var(--card)', border: '1px solid var(--border)', boxShadow: 'var(--shadow-sm)' }}>
            <div className="overflow-x-auto">
              <table className="w-full text-left border-collapse">
                <thead>
                  <tr
                    className="border-b text-[10px] font-bold uppercase tracking-wider"
                    style={{ borderColor: 'var(--border)', background: 'var(--bg-deep)', color: 'var(--meta)' }}
                  >
                    <th className="px-5 py-3">{t("服務名稱")}</th>
                    <th className="px-5 py-3 w-28 whitespace-nowrap">{t("狀態")}</th>
                    <th className="px-5 py-3">{t("CPU 佔用")}</th>
                    <th className="px-5 py-3">{t("記憶體 (RAM)")}</th>
                    <th className="px-5 py-3 font-mono">{t("進程 ID (PIDs)")}</th>
                  </tr>
                </thead>
                <tbody className="text-xs font-semibold" style={{ color: 'var(--fg-2)' }}>
                  {svcKeys.map((key) => {
                    const svc = services[key];
                    return (
                      <tr
                        key={key}
                        className="transition duration-150"
                        style={{ borderBottom: '1px solid var(--border-soft)' }}
                        onMouseEnter={e => (e.currentTarget.style.background = 'var(--card-hover)')}
                        onMouseLeave={e => (e.currentTarget.style.background = 'transparent')}
                      >
                        <td className="px-5 py-4 flex items-center gap-2">
                          <span className="font-bold" style={{ color: 'var(--fg)' }}>{svc.name}</span>
                        </td>
                        <td className="px-5 py-4 whitespace-nowrap">
                          <span
                            className="inline-flex items-center gap-1 text-[11px] px-2 py-0.5 rounded-full whitespace-nowrap"
                            style={{
                              color: 'var(--status-ok)',
                              background: 'var(--status-ok-bg)',
                              border: '1px solid color-mix(in srgb, var(--status-ok) 15%, transparent)',
                            }}
                          >
                            <span className="relative flex" style={{ width: '8px', height: '8px' }}>
                              <span className="animate-ping absolute top-0 left-0 inline-flex h-full w-full rounded-full opacity-75" style={{ background: 'var(--status-ok)' }}></span>
                              <span className="absolute top-0 left-0 inline-flex rounded-full h-full w-full" style={{ background: 'var(--status-ok)' }}></span>
                            </span>
                            {t("運行中")}
                          </span>
                        </td>
                        <td className="px-5 py-4 font-mono" style={{ color: 'var(--fg)' }}>{svc.cpu.toFixed(1)}%</td>
                        <td className="px-5 py-4 font-mono" style={{ color: 'var(--fg)' }}>{svc.ram} MB</td>
                        <td className="px-5 py-4 font-mono text-[10px]" style={{ color: 'var(--muted)' }}>
                          [{svc.pids.join(', ')}]
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          </div>
        ) : (
          <div
            className="rounded-xl p-8 text-center select-none text-xs"
            style={{ background: 'var(--card)', border: '1px solid var(--border)', color: 'var(--meta)' }}
          >
            {t("目前沒有啟動中的子服務。請前往「儀表板」啟動 Caddy、PHP 或 MariaDB 服務。")}
          </div>
        )}
      </div>
      </div>

    </div>
  );
}
