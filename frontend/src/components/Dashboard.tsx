import React, { useState, useEffect } from 'react';
import { Play, Square, RefreshCw, Cpu, Database, Server, AlertTriangle, Package, LayoutGrid, Terminal, X, Zap } from 'lucide-react';
import {
  GetConfig, SaveConfig, ScanServices, GetScanResult, GetServicesStateSnapshot,
  StartCaddy, StopCaddy, ReloadCaddy, StartMariaDB, StopMariaDB,
  StartMailpit, StopMailpit, StartRedis, StopRedis, RestartRedis, StartPHP, StopPHP,
  CheckMissingCoreDependencies, EnablePHPRedisExtension,
  GetCLIStatus, SetDefaultCLIPHP, SaveCLISettings
} from '../../bindings/wincmp/app';
import * as wincmpConfig from '../../bindings/wincmp/internal/config/models';
import * as wincmpMain from '../../bindings/wincmp/models';
import * as scanner from '../../bindings/wincmp/internal/scanner/models';
import DependencyManager from './DependencyManager';
import CLIManagerModal from './CLIManagerModal';
import PhpLifecycleBadge from './PhpLifecycleBadge';
import { buildPhpLifecycleIndex } from '../phpLifecycle';
import { Events } from '@wailsio/runtime';
import { t, useLanguage } from '../i18n';

let logsAutoExpanded = false;

// 模組層級快取：保留最新狀態，避免切換 Tab 時重新掛載造成按鈕閃爍與狀態丟失
let cachedServicesStatus: Record<string, boolean | undefined> | null = null;
let cachedRestoringServices: Record<string, boolean | undefined> | null = null;
let cachedRestorePending = false;
let cachedScanResult: scanner.ScanResult | null = null;
let cachedConfig: any = null;
let isInitialLoaded = false;

function ServiceButtonSkeleton() {
  return (
    <div
      className="w-full py-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1 select-none pointer-events-none animate-pulse"
      style={{
        background: 'var(--surface-active, var(--surface))',
        border: '1px solid var(--border-soft)',
        color: 'transparent',
      }}
    >
      <Square size={12} className="opacity-0" />
      <span className="opacity-0">WinCMP</span>
    </div>
  );
}

// ServiceStatusBadge 顯示服務運行狀態；背景自動啟動時不顯示閃爍或旋轉動畫
function ServiceStatusBadge({ ready, running, restoring }: { ready: boolean; running: boolean; restoring: boolean }) {
  return (
    <div className="flex items-center gap-1.5 text-[11px] shrink-0 min-h-[16px]">
      {!ready ? (
        <span className="inline-block w-11 h-3.5 rounded animate-pulse" style={{ background: 'var(--surface-active, var(--surface))' }} />
      ) : restoring && !running ? (
        <>
          <span className="inline-flex rounded-full" style={{ width: '7px', height: '7px', background: 'var(--status-warn, var(--status-info))' }} />
          <span className="font-bold" style={{ color: 'var(--status-warn, var(--status-info))' }}>
            {t("啟動中...")}
          </span>
        </>
      ) : (
        <>
          <span className="relative flex" style={{ width: '7px', height: '7px' }}>
            {running && <span className="animate-ping absolute top-0 left-0 inline-flex h-full w-full rounded-full opacity-75" style={{ background: 'var(--status-ok)' }}></span>}
            <span className="absolute top-0 left-0 inline-flex rounded-full h-full w-full" style={{ background: running ? 'var(--status-ok)' : 'var(--meta)' }}></span>
          </span>
          <span className="font-bold" style={{ color: running ? 'var(--status-ok)' : 'var(--muted)' }}>
            {running ? t("運行中") : t("已停止")}
          </span>
        </>
      )}
    </div>
  );
}

// RestoringServiceButton 顯示自動恢復進行中的靜態停用按鈕，避免與手動點擊動效混淆
function RestoringServiceButton() {
  return (
    <button
      type="button"
      disabled
      className="w-full py-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1 select-none cursor-default"
      style={{
        background: 'var(--surface-active, var(--surface))',
        border: '1px solid var(--border)',
        color: 'var(--fg-2)',
        opacity: 0.85,
      }}
    >
      <Play size={12} /> {t("自動啟動中...")}
    </button>
  );
}

export default function Dashboard() {
  useLanguage();
  const [config, setConfig] = useState<any>(() => cachedConfig);
  const [scanResult, setScanResult] = useState<scanner.ScanResult | null>(() => cachedScanResult);
  const [servicesStatus, setServicesStatus] = useState<Record<string, boolean | undefined>>(() => cachedServicesStatus || {});
  const [restoringServices, setRestoringServices] = useState<Record<string, boolean | undefined>>(() => cachedRestoringServices || {});
  const [restorePending, setRestorePending] = useState<boolean>(() => cachedRestorePending);
  const [isStatusReady, setIsStatusReady] = useState(isInitialLoaded);
  const [loadingServices, setLoadingServices] = useState<Record<string, boolean>>({});
  const [isScanning, setIsScanning] = useState(false);
  const [showDepManager, setShowDepManager] = useState(false);
  const [showCLIManager, setShowCLIManager] = useState(false);
  const [cliDefaultPHP, setCliDefaultPHP] = useState<string>('');
  const [cliEnabled, setCliEnabled] = useState<boolean>(true);
  const [switchingCLIBranch, setSwitchingCLIBranch] = useState<string | null>(null);
  const [missingCore, setMissingCore] = useState<{ caddy: boolean }>({ caddy: false });
  const [dismissedWarnings, setDismissedWarnings] = useState<Record<string, boolean>>({});
  const [isStartingWarningService, setIsStartingWarningService] = useState(false);

  // PHP 分支支援狀態查表（EOL / 即將停止支援），供服務卡片標示
  const phpLifecycle = buildPhpLifecycleIndex(scanResult?.PHPLifecycle);

  useEffect(() => {
    const handleDepsUpdated = () => {
      handleScan(false);
    };
    const handleCLIUpdated = (ev: Event) => {
      const snap = (ev as CustomEvent<wincmpMain.CLIStatusSnapshot>)?.detail;
      if (snap) {
        setCliDefaultPHP(snap.sync?.default_php || '');
        setCliEnabled(!!snap.settings?.enabled);
      }
    };
    window.addEventListener('wincmp_deps_updated', handleDepsUpdated);
    window.addEventListener('wincmp_cli_updated', handleCLIUpdated);
    return () => {
      window.removeEventListener('wincmp_deps_updated', handleDepsUpdated);
      window.removeEventListener('wincmp_cli_updated', handleCLIUpdated);
    };
  }, []);

  const applySnapshot = (snap?: Partial<wincmpMain.ServicesStateSnapshot> | null) => {
    if (!snap) return;
    const statuses = snap.statuses || {};
    const restoring = snap.restoring || {};
    const pending = !!snap.restore_pending;

    cachedServicesStatus = statuses;
    cachedRestoringServices = restoring;
    cachedRestorePending = pending;
    isInitialLoaded = true;

    setServicesStatus(statuses);
    setRestoringServices(restoring);
    setRestorePending(pending);
    setIsStatusReady(true);
  };

  useEffect(() => {
    let active = true;
    async function initData() {
      try {
        // 並行請求以大幅降低延遲，避免各 RPC 串行等待
        const [cfg, scan, snap, missing, cliSnap] = await Promise.all([
          GetConfig(),
          GetScanResult(),
          GetServicesStateSnapshot(),
          CheckMissingCoreDependencies(),
          GetCLIStatus().catch(() => null),
        ]);
        if (!active) return;
        cachedConfig = cfg;
        cachedScanResult = scan;

        setConfig(cfg);
        setScanResult(scan);
        applySnapshot(snap);
        setMissingCore({ caddy: !!missing?.caddy });
        if (cliSnap) {
          setCliDefaultPHP(cliSnap.sync?.default_php || '');
          setCliEnabled(!!cliSnap.settings?.enabled);
        }
      } catch (err) {
        console.error("初始化資料失敗:", err);
      }
    }
    initData();

    const unsubscribe = Events.On('services_status_changed', (ev: Events.WailsEvent) => {
      applySnapshot(ev?.data);
    });
    const unsubscribeCLI = Events.On('cli_status_changed', (ev: Events.WailsEvent) => {
      const data = ev?.data;
      if (data && typeof data.default_php === 'string') {
        setCliDefaultPHP(data.default_php);
      }
      if (data && typeof data.enabled === 'boolean') {
        setCliEnabled(data.enabled);
      }
    });
    return () => {
      active = false;
      unsubscribe();
      unsubscribeCLI();
    };
  }, []);

  useEffect(() => {
    const timer = setInterval(() => { updateStatus(); }, 2000);
    return () => clearInterval(timer);
  }, [scanResult]);

  const updateStatus = async () => {
    try {
      const snap = await GetServicesStateSnapshot();
      applySnapshot(snap);
    } catch (err) {
      console.error("更新服務狀態失敗:", err);
    }
  };

  const handleScan = async (isManual = false) => {
    if (isManual) {
      setIsScanning(true);
    }
    const startTime = Date.now();
    try {
      const res = await ScanServices();
      cachedScanResult = res;
      setScanResult(res);
      await updateStatus();
      const missing = await CheckMissingCoreDependencies();
      setMissingCore({ caddy: !!missing?.caddy });

      if (isManual) {
        // 保證至少 500ms 視覺過渡，避免本機掃描過快造成無感瞬閃
        const elapsed = Date.now() - startTime;
        if (elapsed < 500) {
          await new Promise((resolve) => setTimeout(resolve, 500 - elapsed));
        }
      }
    } catch (err) {
      console.error("掃描二進位服務失敗:", err);
    } finally {
      if (isManual) {
        setIsScanning(false);
      }
    }
  };

  const triggerAutoExpandLogs = () => {
    if (!logsAutoExpanded) {
      logsAutoExpanded = true;
      window.dispatchEvent(new CustomEvent('wincmp_auto_expand_logs'));
    }
  };

  const handleServiceAction = async (serviceName: string, action: 'start' | 'stop' | 'reload', extraInfo?: any) => {
    const key = `${serviceName}-${action}`;
    setLoadingServices(prev => ({ ...prev, [key]: true }));
    const startTime = Date.now();
    try {
      if (serviceName === 'caddy') {
        if (action === 'start') { await StartCaddy(extraInfo.Version, extraInfo.ExePath); triggerAutoExpandLogs(); }
        else if (action === 'stop') await StopCaddy();
        else if (action === 'reload') await ReloadCaddy();
      } else if (serviceName.startsWith('mariadb')) {
        const version = extraInfo.Version;
        if (action === 'start') { await StartMariaDB(version); triggerAutoExpandLogs(); }
        else if (action === 'stop') await StopMariaDB(version);
      } else if (serviceName === 'mailpit') {
        if (action === 'start') {
          await StartMailpit(extraInfo.Version, extraInfo.ExePath, config?.global?.mailpit_smtp_port || 1025, config?.global?.mailpit_http_port || 8025, config?.global?.mailpit_use_db || false);
          triggerAutoExpandLogs();
        } else if (action === 'stop') await StopMailpit();
      } else if (serviceName === 'redis') {
        const redisPort = config?.global?.redis_port || 6379;
        if (action === 'start') {
          await StartRedis(extraInfo.Version, extraInfo.ExePath, redisPort);
          triggerAutoExpandLogs();
        } else if (action === 'stop') await StopRedis();
        else if (action === 'reload') await RestartRedis(extraInfo.Version, extraInfo.ExePath, redisPort);
      } else if (serviceName.startsWith('php')) {
        const version = extraInfo.Version;
        if (action === 'start') { await StartPHP(version); triggerAutoExpandLogs(); }
        else if (action === 'stop') await StopPHP(version);
      }
      await updateStatus();

      // 重載（reload）保證至少 500ms 視覺過渡，避免操作瞬時完成造成使用者無感
      if (action === 'reload') {
        const elapsed = Date.now() - startTime;
        if (elapsed < 500) {
          await new Promise((resolve) => setTimeout(resolve, 500 - elapsed));
        }
      }
    } catch (err: any) { (window as any).customAlert(`${t("操作失敗")}: ${err}`); }
    finally { setLoadingServices(prev => ({ ...prev, [key]: false })); }
  };

  const handlePHPProcessChange = async (majorMin: string, count: number) => {
    try {
      const latestCfg = (await GetConfig()) || config;
      if (!latestCfg) return;
      const newCfg = wincmpConfig.WincmpConfig.createFrom({
        ...latestCfg,
        global: {
          ...latestCfg.global,
          php: {
            ...(latestCfg.global?.php || {}),
            processes: {
              ...(latestCfg.global?.php?.processes || {}),
              [majorMin]: count,
            },
          },
        },
      });
      await SaveConfig(newCfg);
      cachedConfig = newCfg;
      setConfig(newCfg);
    } catch (err) {
      (window as any).customAlert(`${t("保存設定失敗")}: ${err}`);
    }
  };

  const handleDisableCLI = async (branch: string) => {
    setSwitchingCLIBranch(branch);
    try {
      const currentSnap = await GetCLIStatus();
      const baseSettings = currentSnap?.settings || new wincmpConfig.CLISettings({
        enabled: false,
        default_php: branch,
        include_composer: true,
        auto_branch_alias: true,
        custom_aliases: {},
        custom_ide_settings: [],
      });
      const nextSettings = new wincmpConfig.CLISettings({
        ...baseSettings,
        enabled: false,
        custom_aliases: { ...(baseSettings.custom_aliases || {}) },
        custom_ide_settings: [...(baseSettings.custom_ide_settings || [])],
      });
      const nextSnap = await SaveCLISettings(nextSettings);
      if (nextSnap) {
        setCliDefaultPHP(nextSnap.sync?.default_php || '');
        setCliEnabled(!!nextSnap.settings?.enabled);
        window.dispatchEvent(new CustomEvent('wincmp_cli_updated', { detail: nextSnap }));
      }
    } catch (err) {
      (window as any).customAlert(`${t("停用 PHP CLI 失敗")}: ${err}`);
    } finally {
      setSwitchingCLIBranch(null);
    }
  };

  const handleEnablePHPRedis = async () => {
    try {
      await EnablePHPRedisExtension();
      await (window as any).customAlert(t("已成功平滑啟用 php.ini 中的 Redis 擴充！若 PHP 已在運行，請重啟 PHP 服務以生效。"));
      const res = await ScanServices();
      setScanResult(res);
    } catch (err: any) {
      (window as any).customAlert(`${t("啟用失敗")}: ${err}`);
    }
  };

  const isRunning = (key: string) => !!servicesStatus[key];
  const isRestoring = (key: string, fallbackLastEnabled?: boolean, extraKey?: string) => {
    if (isRunning(key)) return false;
    if (restoringServices[key] || (extraKey && restoringServices[extraKey])) return true;
    return restorePending && !!config?.global?.restore_last_state && !!fallbackLastEnabled;
  };

  const handleStartStoppedCaddy = async (caddy: scanner.ServiceInfo) => {
    setIsStartingWarningService(true);
    setLoadingServices(prev => ({ ...prev, ['caddy-start']: true }));
    try {
      await StartCaddy(caddy.Version, caddy.ExePath);
      triggerAutoExpandLogs();
    } catch (err: any) {
      (window as any).customAlert(`${t("操作失敗")}: ${err}`);
    } finally {
      setLoadingServices(prev => ({ ...prev, ['caddy-start']: false }));
      await updateStatus();
      setIsStartingWarningService(false);
    }
  };

  const handleStartStoppedPhp = async (targets: scanner.PHPVersionInfo[]) => {
    if (targets.length === 0) return;
    setIsStartingWarningService(true);
    try {
      for (const php of targets) {
        const key = `php-${php.Version}-start`;
        setLoadingServices(prev => ({ ...prev, [key]: true }));
        try {
          await StartPHP(php.Version);
        } finally {
          setLoadingServices(prev => ({ ...prev, [key]: false }));
        }
      }
      triggerAutoExpandLogs();
    } catch (err: any) {
      (window as any).customAlert(`${t("操作失敗")}: ${err}`);
    } finally {
      await updateStatus();
      setIsStartingWarningService(false);
    }
  };

  // 依優先度決定單一儀表板警告（同時僅顯示最高優先度的一條）：
  // 1. Caddy 未安裝 -> 2. 啟用中 PHP 專案所需 PHP 未安裝 -> 3. 有啟用中專案時 Caddy 未啟動 -> 4. 啟用中 PHP 專案所需 PHP 未啟動
  const activeWarning = (() => {
    if (missingCore.caddy) {
      return {
        key: 'caddy-missing',
        severity: 'error' as const,
        title: t("偵測到核心依賴 Caddy 缺失"),
        description: t("本機未安裝 Caddy Web 伺服器。請先完成依賴安裝以確保服務正常運作。"),
        actionType: 'download' as const,
        caddyTarget: undefined as scanner.ServiceInfo | undefined,
        phpTargets: [] as scanner.PHPVersionInfo[],
      };
    }

    if (!config || !scanResult) return null;

    const enabledProjects = (config.projects || []).filter((p: any) => !!p?.enabled);
    if (enabledProjects.length === 0) return null;

    const enabledPhpProjects = enabledProjects.filter(
      (p: any) => p?.type === 'php' || p?.type === 'laravel'
    );

    const phpList: scanner.PHPVersionInfo[] = scanResult.PHPList || [];
    const missingVersions: string[] = [];
    const seenMissing = new Set<string>();
    let hasUnversionedMissingPhp = false;

    const stoppedTargets: scanner.PHPVersionInfo[] = [];
    const seenStopped = new Set<string>();

    for (const proj of enabledPhpProjects) {
      const ver = String(proj.php_version || '').trim();
      if (!ver) {
        if (phpList.length === 0) {
          hasUnversionedMissingPhp = true;
        }
        continue;
      }

      const matched = phpList.find((p) => p.MajorMin === ver || p.Version === ver);
      if (!matched) {
        if (!seenMissing.has(ver)) {
          seenMissing.add(ver);
          missingVersions.push(ver);
        }
        continue;
      }

      if (isStatusReady) {
        const serviceKey = `php-${matched.Version}`;
        const running = isRunning(serviceKey);
        const restoring = isRestoring(serviceKey, config?.global?.last_service_state?.php?.[matched.Version]);
        if (!running && !restoring && !seenStopped.has(matched.Version)) {
          seenStopped.add(matched.Version);
          stoppedTargets.push(matched);
        }
      }
    }

    if (missingVersions.length > 0) {
      const sorted = [...missingVersions].sort();
      const labels = sorted.map((v) => `PHP ${v}`).join(t("、"));
      return {
        key: `php-missing:${sorted.join(',')}`,
        severity: 'error' as const,
        title: t("偵測到專案所需的 %s 未安裝", labels),
        description: t("專案管理中有啟用中的專案使用 %s，但本機尚未安裝該版本。請先完成依賴安裝以確保服務正常運作。", labels),
        actionType: 'download' as const,
        caddyTarget: undefined as scanner.ServiceInfo | undefined,
        phpTargets: [] as scanner.PHPVersionInfo[],
      };
    }

    if (hasUnversionedMissingPhp) {
      return {
        key: 'php-missing:none',
        severity: 'error' as const,
        title: t("偵測到專案所需的 PHP 環境未安裝"),
        description: t("專案管理中有啟用中的 PHP 專案，但本機尚未安裝任何 PHP 版本。請先完成依賴安裝以確保服務正常運作。"),
        actionType: 'download' as const,
        caddyTarget: undefined as scanner.ServiceInfo | undefined,
        phpTargets: [] as scanner.PHPVersionInfo[],
      };
    }

    // 有任何啟用中的專案時，優先於 PHP 啟動檢查確認 Caddy 是否已啟動
    const caddy = scanResult.CaddyList?.[0];
    if (caddy && isStatusReady) {
      const caddyRunning = isRunning('caddy');
      const caddyRestoring = isRestoring('caddy', config?.global?.last_service_state?.caddy);
      if (!caddyRunning && !caddyRestoring) {
        return {
          key: 'caddy-stopped',
          severity: 'warn' as const,
          title: t("偵測到 Caddy 反向代理服務尚未啟動"),
          description: t("專案管理中有啟用中的專案，但 Caddy Web 伺服器目前未運行。請啟動 Caddy 以確保網站網域可正常存取。"),
          actionType: 'start_caddy' as const,
          caddyTarget: caddy,
          phpTargets: [] as scanner.PHPVersionInfo[],
        };
      }
    }

    if (stoppedTargets.length > 0) {
      const sorted = [...stoppedTargets].sort((a, b) => a.MajorMin.localeCompare(b.MajorMin));
      const labels = sorted.map((p) => `PHP ${p.MajorMin || p.Version}`).join(t("、"));
      return {
        key: `php-stopped:${sorted.map((p) => p.Version).join(',')}`,
        severity: 'warn' as const,
        title: t("偵測到專案所需的 %s 尚未啟動", labels),
        description: t("專案管理中有啟用中的專案使用 %s，但對應的 PHP-CGI 服務目前未運行。請啟動服務以確保網站正常存取。", labels),
        actionType: 'start_php' as const,
        caddyTarget: undefined as scanner.ServiceInfo | undefined,
        phpTargets: sorted,
      };
    }

    return null;
  })();

  // ─── Reusable Styles ──────────────────────────────────────
  const cardStyle: React.CSSProperties = {
    background: 'var(--card)',
    border: '1px solid var(--border)',
    borderRadius: 'var(--radius-lg)',
    padding: 20,
    boxShadow: 'var(--shadow-sm)',
  };


  return (
    <div className="p-6 overflow-y-auto h-full space-y-6">

      {/* ─── Priority Warning Banner (Single Active) ────────── */}
      {activeWarning && !dismissedWarnings[activeWarning.key] && (() => {
        const isWarn = activeWarning.severity === 'warn';
        const toneColor = isWarn ? 'var(--status-warn)' : 'var(--status-error)';
        const toneBg = isWarn ? 'var(--status-warn-bg)' : 'var(--status-error-bg)';
        return (
          <div className="relative rounded-xl p-4 pr-10 md:pr-14 flex flex-col md:flex-row justify-between items-start md:items-center gap-4" style={{ background: toneBg, border: `1px solid ${toneColor}`, boxShadow: 'var(--shadow-md)' }}>
            <div className="flex items-center gap-3 flex-1 min-w-0">
              <div className="p-2.5 rounded-lg shrink-0" style={{ background: toneBg, color: toneColor }}>
                <AlertTriangle size={18} />
              </div>
              <div className="flex-1 min-w-0">
                <span className="font-bold block text-sm" style={{ color: toneColor }}>{activeWarning.title}</span>
                <span className="text-xs mt-0.5 block" style={{ color: 'var(--fg-2)' }}>
                  {activeWarning.description}
                </span>
              </div>
            </div>
            <div className="flex items-center gap-3 w-full md:w-auto shrink-0">
              {activeWarning.actionType === 'download' ? (
                <button onClick={() => setShowDepManager(true)} className="flex-1 md:flex-none px-4 py-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1.5 transition whitespace-nowrap" style={{ background: 'var(--status-error)', color: '#fff' }}>
                  <Package size={14} /> {t("立即下載")}
                </button>
              ) : (
                <button
                  onClick={() => {
                    if (activeWarning.actionType === 'start_caddy' && activeWarning.caddyTarget) {
                      handleStartStoppedCaddy(activeWarning.caddyTarget);
                    } else {
                      handleStartStoppedPhp(activeWarning.phpTargets);
                    }
                  }}
                  disabled={isStartingWarningService}
                  className="flex-1 md:flex-none px-4 py-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1.5 transition whitespace-nowrap"
                  style={{ background: 'var(--status-ok)', color: '#fff', opacity: isStartingWarningService ? 0.7 : 1 }}
                >
                  <Play size={14} /> {isStartingWarningService ? t("啟動中...") : t("立即啟動")}
                </button>
              )}
            </div>
            <button
              onClick={() => setDismissedWarnings(prev => ({ ...prev, [activeWarning.key]: true }))}
              className="absolute top-3 right-3 p-1 rounded-lg transition"
              style={{ color: 'var(--muted)' }}
              title={t("關閉")}
            >
              <X size={16} />
            </button>
          </div>
        );
      })()}

      {/* ─── Header ─────────────────────────────────────────── */}
      <div className="flex justify-between items-center select-none">
        <div className="flex items-baseline gap-3">
          <h1 className="text-xl font-bold tracking-tight" style={{ color: 'var(--fg)' }}>{t("儀表板")}</h1>
          <p className="text-xs" style={{ color: 'var(--muted)' }}>{t("管理 Caddy, MariaDB, PHP-CGI 與背景開發服務")}</p>
        </div>
        <div className="flex gap-2.5">
          <button
            onClick={() => handleScan(true)}
            disabled={isScanning}
            className="btn-custom-hover px-3 py-2 rounded-lg text-xs font-semibold flex items-center gap-1.5 transition duration-200 cursor-pointer"
            style={{
              background: 'var(--card)',
              border: '1px solid var(--border)',
              color: 'var(--fg-2)',
              opacity: isScanning ? 0.7 : 1
            }}
            title={t("重新掃描 bin/ 目錄下的所有服務二進位檔與版本")}
          >
            <RefreshCw size={13} className={isScanning ? 'animate-spin' : ''} />
            {isScanning ? t("掃描中...") : t("重新掃描服務")}
          </button>
        </div>
      </div>



      {/* ─── Core System Services ───────────────────────────── */}
      <div className="space-y-4">
        <div className="flex items-center gap-2 select-none border-b pb-2" style={{ borderColor: 'var(--border-soft)' }}>
          <LayoutGrid size={15} style={{ color: 'var(--status-info)' }} />
          <h3 className="font-bold text-sm" style={{ color: 'var(--fg)' }}>{t("核心系統服務")}</h3>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-6">
          {/* Caddy */}
          {(() => {
            const caddy = scanResult?.CaddyList?.[0];
            const running = isRunning('caddy');
            const restoring = isRestoring('caddy', config?.global?.last_service_state?.caddy);
            const loadingStart = loadingServices['caddy-start'];
            const loadingStop = loadingServices['caddy-stop'];
            const loadingReload = loadingServices['caddy-reload'];

            return (
              <div className="rounded-xl flex flex-col justify-between relative overflow-hidden transition-all duration-200" style={{ ...cardStyle, borderColor: running ? 'var(--border-strong)' : 'var(--border)' }}>
                <div>
                  <div className="flex justify-between items-center select-none mb-3">
                    <div className="flex items-center gap-2">
                      <div className="p-1.5 rounded-lg flex items-center justify-center shrink-0" style={{ background: running ? 'var(--status-info-bg)' : 'var(--surface)', color: running ? 'var(--status-info)' : 'var(--muted)' }}>
                        <Server size={16} />
                      </div>
                      <h4 className="font-bold text-sm tracking-tight" style={{ color: 'var(--fg)' }}>Caddy</h4>
                    </div>
                    <ServiceStatusBadge ready={isStatusReady} running={running} restoring={restoring} />
                  </div>

                  <div className="space-y-1">
                    <p className="text-xs font-semibold" style={{ color: 'var(--fg-2)' }}>{t("反向代理")}</p>
                    <p className="text-[11px] font-medium" style={{ color: 'var(--meta)' }}>{t("版本: ")}{caddy ? caddy.Version : t("未安裝")}</p>
                    <p className="text-[11px]" style={{ color: 'var(--muted)', fontFamily: 'var(--font-mono)' }}>{t("埠口: ")}80, 443, 2019</p>
                  </div>
                </div>

                <div className="mt-5 pt-3.5 flex gap-2" style={{ borderTop: '1px solid var(--border-soft)' }}>
                  {!isStatusReady ? (
                    <ServiceButtonSkeleton />
                  ) : !running && restoring ? (
                    <RestoringServiceButton />
                  ) : !running ? (
                    <button onClick={() => handleServiceAction('caddy', 'start', caddy)} disabled={loadingStart || !caddy} className="w-full py-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1 transition select-none" style={{ background: 'var(--status-ok)', color: '#fff', opacity: loadingStart || !caddy ? 0.5 : 1 }}>
                      <Play size={12} /> {loadingStart ? t("啟動中...") : t("啟動服務")}
                    </button>
                  ) : (
                    <>
                      <button onClick={() => handleServiceAction('caddy', 'stop', caddy)} disabled={loadingStop} className="btn-danger-hover flex-1 py-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1 transition select-none" style={{ background: 'var(--status-error-bg)', border: '1px solid var(--status-error)', color: 'var(--status-error)' }}>
                        <Square size={12} /> {loadingStop ? t("停止中...") : t("停止")}
                      </button>
                      <button onClick={() => handleServiceAction('caddy', 'reload', caddy)} disabled={loadingReload} className="btn-custom-hover flex-1 py-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1 transition select-none" style={{ background: 'var(--input-bg)', border: '1px solid var(--border)', color: 'var(--fg-2)' }}>
                        <RefreshCw size={12} className={loadingReload ? 'animate-spin' : ''} /> {loadingReload ? t("重載中...") : t("重載")}
                      </button>
                    </>
                  )}
                </div>
              </div>
            );
          })()}

          {/* MariaDB */}
          {(() => {
            const mariadb = scanResult?.MariaDBList?.[0];
            const serviceKey = mariadb ? `mariadb-${mariadb.Version}` : 'mariadb-none';
            const running = isRunning(serviceKey);
            const restoring = isRestoring(serviceKey, config?.global?.last_service_state?.mariadb, 'mariadb-external');
            const loadingStart = loadingServices[`${serviceKey}-start`];
            const loadingStop = loadingServices[`${serviceKey}-stop`];
            const dbPort = config?.global?.mariadb_port || 3306;

            return (
              <div className="rounded-xl flex flex-col justify-between relative overflow-hidden transition-all duration-200" style={{ ...cardStyle, borderColor: running ? 'var(--border-strong)' : 'var(--border)' }}>
                <div>
                  <div className="flex justify-between items-center select-none mb-3">
                    <div className="flex items-center gap-2">
                      <div className="p-1.5 rounded-lg flex items-center justify-center shrink-0" style={{ background: running ? 'var(--status-ok-bg)' : 'var(--surface)', color: running ? 'var(--status-ok)' : 'var(--muted)' }}>
                        <Database size={16} />
                      </div>
                      <h4 className="font-bold text-sm tracking-tight" style={{ color: 'var(--fg)' }}>MariaDB</h4>
                    </div>
                    <ServiceStatusBadge ready={isStatusReady} running={running} restoring={restoring} />
                  </div>

                  <div className="space-y-1">
                    <p className="text-xs font-semibold" style={{ color: 'var(--fg-2)' }}>{t("資料庫")}</p>
                    <p className="text-[11px] font-medium" style={{ color: 'var(--meta)' }}>{t("版本: ")}{mariadb ? mariadb.Version : t("未安裝")}</p>
                    <p className="text-[11px]" style={{ color: 'var(--muted)', fontFamily: 'var(--font-mono)' }}>{t("埠口: ")}{dbPort}</p>
                  </div>
                </div>

                <div className="mt-5 pt-3.5 flex gap-2" style={{ borderTop: '1px solid var(--border-soft)' }}>
                  {!isStatusReady ? (
                    <ServiceButtonSkeleton />
                  ) : !running && restoring ? (
                    <RestoringServiceButton />
                  ) : !running ? (
                    <button onClick={() => handleServiceAction(serviceKey, 'start', mariadb)} disabled={loadingStart || !mariadb} className="w-full py-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1 transition select-none" style={{ background: 'var(--status-ok)', color: '#fff', opacity: loadingStart || !mariadb ? 0.5 : 1 }}>
                      <Play size={12} /> {loadingStart ? t("啟動中...") : t("啟動服務")}
                    </button>
                  ) : (
                    <button onClick={() => handleServiceAction(serviceKey, 'stop', mariadb)} disabled={loadingStop} className="btn-danger-hover w-full py-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1 transition select-none" style={{ background: 'var(--status-error-bg)', border: '1px solid var(--status-error)', color: 'var(--status-error)' }}>
                      <Square size={12} /> {loadingStop ? t("停止中...") : t("停止服務")}
                    </button>
                  )}
                </div>
              </div>
            );
          })()}

          {/* Mailpit */}
          {(() => {
            const mailpit = scanResult?.MailpitList?.[0];
            const running = isRunning('mailpit');
            const restoring = isRestoring('mailpit', config?.global?.last_service_state?.mailpit);
            const loadingStart = loadingServices['mailpit-start'];
            const loadingStop = loadingServices['mailpit-stop'];
            const httpPort = config?.global?.mailpit_http_port || 8025;
            const smtpPort = config?.global?.mailpit_smtp_port || 1025;

            return (
              <div className="rounded-xl flex flex-col justify-between relative overflow-hidden transition-all duration-200" style={{ ...cardStyle, borderColor: running ? 'var(--border-strong)' : 'var(--border)' }}>
                <div>
                  <div className="flex justify-between items-center select-none mb-3">
                    <div className="flex items-center gap-2">
                      <div className="p-1.5 rounded-lg flex items-center justify-center shrink-0" style={{ background: running ? 'var(--accent-muted)' : 'var(--surface)', color: running ? 'var(--accent)' : 'var(--muted)' }}>
                        <Cpu size={16} />
                      </div>
                      <h4 className="font-bold text-sm tracking-tight" style={{ color: 'var(--fg)' }}>Mailpit</h4>
                    </div>
                    <ServiceStatusBadge ready={isStatusReady} running={running} restoring={restoring} />
                  </div>

                  <div className="space-y-1">
                    <p className="text-xs font-semibold" style={{ color: 'var(--fg-2)' }}>{t("測試郵件")}</p>
                    <p className="text-[11px] font-medium" style={{ color: 'var(--meta)' }}>{t("版本: ")}{mailpit ? mailpit.Version : t("未安裝")}</p>
                    <p className="text-[11px]" style={{ color: 'var(--muted)', fontFamily: 'var(--font-mono)' }}>SMTP: {smtpPort} | HTTP: {httpPort}</p>
                  </div>
                </div>

                <div className="mt-5 pt-3.5 flex gap-2" style={{ borderTop: '1px solid var(--border-soft)' }}>
                  {!isStatusReady ? (
                    <ServiceButtonSkeleton />
                  ) : !running && restoring ? (
                    <RestoringServiceButton />
                  ) : !running ? (
                    <button onClick={() => handleServiceAction('mailpit', 'start', mailpit)} disabled={loadingStart || !mailpit} className="w-full py-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1 transition select-none" style={{ background: 'var(--status-ok)', color: '#fff', opacity: loadingStart || !mailpit ? 0.5 : 1 }}>
                      <Play size={12} /> {loadingStart ? t("啟動中...") : t("啟動服務")}
                    </button>
                  ) : (
                    <button onClick={() => handleServiceAction('mailpit', 'stop', mailpit)} disabled={loadingStop} className="btn-danger-hover w-full py-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1 transition select-none" style={{ background: 'var(--status-error-bg)', border: '1px solid var(--status-error)', color: 'var(--status-error)' }}>
                      <Square size={12} /> {loadingStop ? t("停止中...") : t("停止服務")}
                    </button>
                  )}
                </div>
              </div>
            );
          })()}

          {/* Redis */}
          {(() => {
            const redis = scanResult?.RedisList?.[0];
            const running = isRunning('redis');
            const restoring = isRestoring('redis', config?.global?.last_service_state?.redis);
            const loadingStart = loadingServices['redis-start'];
            const loadingStop = loadingServices['redis-stop'];
            const loadingReload = loadingServices['redis-reload'];

            return (
              <div className="rounded-xl flex flex-col justify-between relative overflow-hidden transition-all duration-200" style={{ ...cardStyle, borderColor: running ? 'var(--border-strong)' : 'var(--border)' }}>
                <div>
                  <div className="flex justify-between items-center select-none mb-3">
                    <div className="flex items-center gap-2">
                      <div className="p-1.5 rounded-lg flex items-center justify-center shrink-0" style={{ background: running ? 'var(--status-warn-bg)' : 'var(--surface)', color: running ? 'var(--status-warn)' : 'var(--muted)' }}>
                        <Zap size={16} />
                      </div>
                      <h4 className="font-bold text-sm tracking-tight" style={{ color: 'var(--fg)' }}>Redis</h4>
                    </div>
                    <ServiceStatusBadge ready={isStatusReady} running={running} restoring={restoring} />
                  </div>

                  <div className="space-y-1">
                    <p className="text-xs font-semibold" style={{ color: 'var(--fg-2)' }}>{t("快取服務")}</p>
                    <p className="text-[11px] font-medium" style={{ color: 'var(--meta)' }}>{t("版本: ")}{redis ? redis.Version : t("未安裝")}</p>
                    <p className="text-[11px]" style={{ color: 'var(--muted)', fontFamily: 'var(--font-mono)' }}>{t("埠口: ")}{config?.global?.redis_port || 6379}</p>
                  </div>
                </div>

                <div className="mt-5 pt-3.5 flex gap-2" style={{ borderTop: '1px solid var(--border-soft)' }}>
                  {!isStatusReady ? (
                    <ServiceButtonSkeleton />
                  ) : !running && restoring ? (
                    <RestoringServiceButton />
                  ) : !running ? (
                    <button onClick={() => handleServiceAction('redis', 'start', redis)} disabled={loadingStart || !redis} className="w-full py-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1 transition select-none" style={{ background: 'var(--status-ok)', color: '#fff', opacity: loadingStart || !redis ? 0.5 : 1 }}>
                      <Play size={12} /> {loadingStart ? t("啟動中...") : t("啟動服務")}
                    </button>
                  ) : (
                    <>
                      <button onClick={() => handleServiceAction('redis', 'stop', redis)} disabled={loadingStop} className="btn-danger-hover flex-1 py-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1 transition select-none" style={{ background: 'var(--status-error-bg)', border: '1px solid var(--status-error)', color: 'var(--status-error)' }}>
                        <Square size={12} /> {loadingStop ? t("停止中...") : t("停止")}
                      </button>
                      <button onClick={() => handleServiceAction('redis', 'reload', redis)} disabled={loadingReload} className="btn-custom-hover flex-1 py-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1 transition select-none" style={{ background: 'var(--input-bg)', border: '1px solid var(--border)', color: 'var(--fg-2)' }}>
                        <RefreshCw size={12} className={loadingReload ? 'animate-spin' : ''} /> {loadingReload ? t("重載中...") : t("重載")}
                      </button>
                    </>
                  )}
                </div>
              </div>
            );
          })()}
        </div>
      </div>

      {/* ─── PHP FastCGI ────────────────────────────────────── */}
      <div className="space-y-4 pt-2">
        <div className="flex items-center justify-between gap-2 select-none border-b pb-2" style={{ borderColor: 'var(--border-soft)' }}>
          <div className="flex items-center gap-2">
            <Server size={15} style={{ color: 'var(--status-ok)' }} />
            <h3 className="font-bold text-sm" style={{ color: 'var(--fg)' }}>{t("PHP FastCGI 伺服器 (多端口負載平衡)")}</h3>
          </div>
          <button
            type="button"
            onClick={() => setShowCLIManager(true)}
            className="btn-compact btn-custom-hover px-3 py-2 rounded-lg text-xs font-semibold flex items-center gap-1.5 transition cursor-pointer"
            style={{ background: 'var(--card)', border: '1px solid var(--border)', color: 'var(--fg-2)' }}
            title={t("管理 PHP CLI 預設版本、別名與 IDE / 終端機一鍵整合")}
          >
            <Terminal size={13} style={{ color: 'var(--accent)' }} />
            <span>{t("PHP CLI 環境管理")}</span>
            {cliEnabled && cliDefaultPHP && (
              <span className="px-1.5 py-0.5 rounded text-[10px] font-mono font-bold" style={{ background: 'var(--accent-muted)', color: 'var(--accent)' }}>
                php {cliDefaultPHP}
              </span>
            )}
          </button>
        </div>

        {scanResult?.PHPList && scanResult.PHPList.length > 0 ? (
          <div className="grid grid-cols-1 md:grid-cols-3 gap-6">
            {scanResult.PHPList.map((php, idx) => {
              const serviceKey = `php-${php.Version}`;
              const running = isRunning(serviceKey);
              const restoring = isRestoring(serviceKey, config?.global?.last_service_state?.php?.[php.Version]);
              const loadingStart = loadingServices[`${serviceKey}-start`];
              const loadingStop = loadingServices[`${serviceKey}-stop`];
              const configuredCount = config?.global?.php?.processes?.[php.MajorMin] || config?.global?.php?.processes_per_version || 3;
              const startPort = php.PortBase || (30000 + parseInt(php.MajorMin.replace('.', '')) * 10);
              const endPort = startPort + configuredCount - 1;
              const portDisplay = configuredCount > 1 ? `${startPort} ~ ${endPort}` : `${startPort}`;
              const isCLIDefault = cliEnabled && cliDefaultPHP === php.MajorMin;
              const branchAlias = php.MajorMin ? `php${php.MajorMin.replace('.', '')}` : '';
              const isSwitchingCLI = switchingCLIBranch === php.MajorMin;

              return (
                <div key={`php-${idx}`} className="rounded-xl flex flex-col justify-between relative overflow-hidden transition-all duration-200" style={{ ...cardStyle, borderColor: running ? 'var(--border-strong)' : 'var(--border)' }}>
                  {/* 上方：純資訊顯示區（等高對齊，無操作按鈕干擾） */}
                  <div>
                    <div className="flex justify-between items-center select-none mb-3">
                      <div className="flex items-center gap-2 min-w-0">
                        <div className="p-1.5 rounded-lg flex items-center justify-center shrink-0" style={{ background: running ? 'var(--status-ok-bg)' : 'var(--surface)', color: running ? 'var(--status-ok)' : 'var(--muted)' }}>
                          <Server size={16} />
                        </div>
                        <h4 className="font-bold text-sm tracking-tight truncate" style={{ color: 'var(--fg)' }}>PHP {php.Version}</h4>
                        <PhpLifecycleBadge entry={phpLifecycle[php.MajorMin]} />
                      </div>
                      <ServiceStatusBadge ready={isStatusReady} running={running} restoring={restoring} />
                    </div>

                    <div className="space-y-1.5">
                      <p className="text-[11px]" style={{ color: 'var(--muted)', fontFamily: 'var(--font-mono)' }}>{t("埠口: ")}{portDisplay}</p>

                      {/* CLI 狀態與別名（純資訊展示，高度固定一致） */}
                      <div className="flex items-center gap-1.5 min-h-[20px] text-[11px] select-none">
                        <span style={{ color: 'var(--muted)' }}>CLI:</span>
                        {isCLIDefault && (
                          <span className="px-1.5 py-0.5 rounded text-[10px] font-bold" style={{ background: 'var(--accent-muted)', color: 'var(--accent)' }}>
                            {t("預設")}
                          </span>
                        )}
                        <span className="font-mono text-[11px]" style={{ color: isCLIDefault ? 'var(--fg-2)' : 'var(--meta)' }}>
                          {isCLIDefault
                            ? (branchAlias ? `php · ${branchAlias}` : 'php')
                            : (branchAlias || '-')}
                        </span>
                      </div>

                      {(php as any).RedisStatus === 'enabled' && (
                        <p className="text-[11px] font-medium" style={{ color: 'var(--status-ok)' }}>
                          {t("Redis 擴充: 已啟用")}
                        </p>
                      )}
                      {(php as any).RedisStatus === 'ini_disabled' && (
                        <button
                          type="button"
                          onClick={handleEnablePHPRedis}
                          className="btn-compact block text-left text-[11px] font-medium transition hover:opacity-80 cursor-pointer"
                          style={{ color: 'var(--status-warn)' }}
                          title={t("點擊一鍵於 php.ini 啟用 Redis 擴充")}
                        >
                          {t("Redis 擴充: 未在 php.ini 啟用 (點擊啟用)")}
                        </button>
                      )}
                      {(php as any).RedisStatus === 'missing_dll' && (
                        <button
                          type="button"
                          onClick={() => setShowDepManager(true)}
                          className="btn-compact block text-left text-[11px] font-medium transition hover:opacity-80 cursor-pointer"
                          style={{ color: 'var(--muted)' }}
                          title={t("點擊前往依賴管理器安裝 Redis 擴充 DLL")}
                        >
                          {t("Redis 擴充: 未安裝 DLL")}
                        </button>
                      )}
                    </div>
                  </div>

                  {/* 下方：統一操作控制區（進程數 + 服務啟停與設為 CLI 並排） */}
                  <div className="mt-4 space-y-3 pt-3" style={{ borderTop: '1px solid var(--border-soft)' }}>
                    <div className="flex items-center justify-between text-xs select-none">
                      <span className="font-semibold" style={{ color: 'var(--muted)' }}>{t("進程數量 (Processes)")}</span>
                      <select
                        disabled={running || restoring}
                        value={configuredCount}
                        onChange={(e) => handlePHPProcessChange(php.MajorMin, parseInt(e.target.value))}
                        className={`rounded-lg pl-2.5 pr-8 py-1 outline-none transition text-xs font-semibold ${running || restoring ? 'cursor-not-allowed opacity-60' : 'cursor-pointer'}`}
                        style={{ backgroundColor: 'var(--input-bg)', border: '1px solid var(--input-border)', color: 'var(--fg)' }}
                      >
                        {[1, 2, 3, 5, 10, 20, 50, 100].map(n => (
                          <option key={n} value={n}>{t("%s 個進程", n)}</option>
                        ))}
                      </select>
                    </div>

                    <div className="flex items-center gap-2">
                      <div className="flex-1 min-w-0">
                        {!isStatusReady ? (
                          <ServiceButtonSkeleton />
                        ) : !running && restoring ? (
                          <RestoringServiceButton />
                        ) : !running ? (
                          <button onClick={() => handleServiceAction(serviceKey, 'start', php)} disabled={loadingStart} className="w-full py-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1 transition select-none" style={{ background: 'var(--status-ok)', color: '#fff' }}>
                            <Play size={12} /> {loadingStart ? t("啟動中...") : t("啟動 PHP")}
                          </button>
                        ) : (
                          <button onClick={() => handleServiceAction(serviceKey, 'stop', php)} disabled={loadingStop} className="btn-danger-hover w-full py-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1 transition select-none" style={{ background: 'var(--status-error-bg)', border: '1px solid var(--status-error)', color: 'var(--status-error)' }}>
                            <Square size={12} /> {loadingStop ? t("停止中...") : t("停止 PHP")}
                          </button>
                        )}
                      </div>

                      {isCLIDefault ? (
                        <button
                          type="button"
                          disabled={isSwitchingCLI}
                          onClick={() => handleDisableCLI(php.MajorMin)}
                          className="btn-compact btn-danger-hover px-3 py-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1 shrink-0 transition select-none disabled:opacity-50"
                          style={{ background: 'var(--status-error-bg)', border: '1px solid var(--status-error)', color: 'var(--status-error)' }}
                          title={t("停用 WinCMP 預設 PHP CLI (清理 bin/cli Shim)")}
                        >
                          <Square size={12} />
                          <span>{isSwitchingCLI ? t("停止中...") : t("停止 CLI")}</span>
                        </button>
                      ) : (
                        <button
                          type="button"
                          disabled={isSwitchingCLI}
                          onClick={async () => {
                            setSwitchingCLIBranch(php.MajorMin);
                            try {
                              const nextSnap = await SetDefaultCLIPHP(php.MajorMin);
                              if (nextSnap) {
                                setCliDefaultPHP(nextSnap.sync?.default_php || php.MajorMin);
                                setCliEnabled(true);
                                window.dispatchEvent(new CustomEvent('wincmp_cli_updated', { detail: nextSnap }));
                              }
                            } catch (err) {
                              (window as any).customAlert(`${t("切換預設 PHP 失敗")}: ${err}`);
                            } finally {
                              setSwitchingCLIBranch(null);
                            }
                          }}
                          className="btn-compact btn-custom-hover px-3 py-2 rounded-lg text-xs font-semibold flex items-center justify-center gap-1 shrink-0 transition select-none disabled:opacity-50"
                          style={{ background: 'var(--input-bg)', border: '1px solid var(--border)', color: 'var(--fg-2)' }}
                          title={t("將終端機預設 php 指令切換為 PHP %s", php.MajorMin)}
                        >
                          <Terminal size={12} />
                          <span>{isSwitchingCLI ? t("切換中...") : t("設為 CLI")}</span>
                        </button>
                      )}
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        ) : (
          <div className="rounded-xl p-8 text-center text-xs select-none" style={{ ...cardStyle, color: 'var(--muted)' }}>
            {t("未偵測到任何已安裝的 PHP 版本。請將 PHP 解壓縮後放入 ./bin/php/ 目錄下。")}
          </div>
        )}
      </div>


      <DependencyManager isOpen={showDepManager} onClose={() => setShowDepManager(false)} onInstalled={() => handleScan(false)} />
      <CLIManagerModal
        isOpen={showCLIManager}
        onClose={() => setShowCLIManager(false)}
        onChanged={(snap) => {
          setCliDefaultPHP(snap.sync?.default_php || '');
          setCliEnabled(!!snap.settings?.enabled);
        }}
      />
    </div>
  );
}
