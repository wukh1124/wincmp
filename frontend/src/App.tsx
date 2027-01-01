import React, { useState, useEffect, useRef } from 'react';
import { Home, Folder, Database, Settings as SettingsIcon, Terminal, Cpu, HardDrive, ChevronLeft, ChevronRight, ChevronUp, ChevronDown, Shield, ShieldAlert, Download, CloudDownload, Package, Palette, Languages, Type, BookOpen, ExternalLink } from 'lucide-react';
import Dashboard from './components/Dashboard';
import Projects from './components/Projects';
import DBExplorer from './components/DBExplorer';
import Settings from './components/Settings';
import ResourceMonitor from './components/ResourceMonitor';
import TerminalLogs from './components/TerminalLogs';
import VersionUpdate from './components/VersionUpdate';
import DependencyManager from './components/DependencyManager';
import { Events, Browser } from '@wailsio/runtime';
import { GetAppVersion, IsAdmin, GetConfig, SaveQuickSettings, ShowMainWindow, GetDependencyConfig, FetchRemoteDependencies, GetScanResult } from '../bindings/wincmp/app';
import logo from './assets/images/icon.svg';
import { t, setLanguage, useLanguage, getLanguage } from './i18n';
import { useTheme, THEMES } from './components/ThemeContext';
import { DOCS_URL } from './links';
import { getUpdatableDependencies, UpdatableDependency } from './dependencyUpdates';


// 防抖儲存主題、語言與字體大小設定的定時器
let quickSaveTimer: any = null;

const saveQuickSettingsDebounced = (theme: string, lang: string, fontSize: string) => {
  if (quickSaveTimer) {
    clearTimeout(quickSaveTimer);
  }
  quickSaveTimer = setTimeout(async () => {
    try {
      await SaveQuickSettings(theme, lang, fontSize);
      // 發送事件通知 Settings 頁面同步最新後端設定
      window.dispatchEvent(new CustomEvent('wincmp_config_synced'));
    } catch (err) {
      console.error("快速儲存設定失敗:", err);
    }
  }, 1500);
};

export default function App() {
  useLanguage();
  const { theme, setTheme, fontSize, setFontSize, fontSizes } = useTheme();

  const [activeTab, setActiveTab] = useState<'dashboard' | 'projects' | 'db_explorer' | 'resources' | 'settings' | 'logs' | 'update'>('dashboard');
  const [showLogs, setShowLogs] = useState(false);
  const [systemResources, setSystemResources] = useState({ cpu: 0, memory: 0 });
  const [isCollapsed, setIsCollapsed] = useState(() => {
    return localStorage.getItem('wincmp_sidebar_collapsed') === 'true';
  });
  const [customAlertChecked, setCustomAlertChecked] = useState(false);
  const [customAlert, setCustomAlert] = useState<{
    isOpen: boolean;
    message: string;
    title?: string;
    showCheckbox?: boolean;
    checkboxLabel?: string;
    resolve?: (dontShowAgain: boolean) => void;
  }>({ isOpen: false, message: '' });
  const [customConfirm, setCustomConfirm] = useState<{ isOpen: boolean; message: string; resolve?: (value: boolean) => void }>({ isOpen: false, message: '' });
  const [unsavedConfirm, setUnsavedConfirm] = useState<{
    isOpen: boolean;
    resolve?: (value: 'save' | 'discard' | 'cancel') => void;
  }>({ isOpen: false });

  const askUnsavedSettings = () => {
    return new Promise<'save' | 'discard' | 'cancel'>((resolve) => {
      setUnsavedConfirm({
        isOpen: true,
        resolve: (val) => {
          setUnsavedConfirm({ isOpen: false, resolve: undefined });
          resolve(val);
        }
      });
    });
  };

  const [isAdmin, setIsAdmin] = useState(false);
  const [appVersion, setAppVersion] = useState('v2.0.0');
  const [searchQuery, setSearchQuery] = useState('');
  const [isSearchFocused, setIsSearchFocused] = useState(false);
  const [config, setConfig] = useState<any>(null);
  const [highlightedProjectName, setHighlightedProjectName] = useState<string | null>(null);
  const [hasUpdate, setHasUpdate] = useState(false);
  const [latestVersion, setLatestVersion] = useState('');
  const [showDepManager, setShowDepManager] = useState(false);
  const [updatableDeps, setUpdatableDeps] = useState<UpdatableDependency[]>([]);

  const searchInputRef = useRef<HTMLInputElement>(null);

  // 1. 初始化讀取版本與管理員權限及語系、主題，並掛載全域防抖儲存函式
  useEffect(() => {
    (window as any).saveQuickSettingsDebounced = saveQuickSettingsDebounced;

    GetAppVersion().then(setAppVersion).catch((err: any) => console.error("獲取版本失敗:", err));
    IsAdmin().then(setIsAdmin).catch((err: any) => console.error("獲取管理員權限失敗:", err));
    GetConfig().then((cfg: any) => {
      if (cfg && cfg.global) {
        // 語言回退：若無此值，則預設為系統語言
        const lang = cfg.global.language;
        if (lang) {
          setLanguage(lang);
        } else {
          setLanguage(getLanguage());
        }

        // 主題回退：若無此值或格式有誤，則預設回退至 'sketch'
        const validThemes = ['carbon', 'cream', 'sketch'];
        const savedTheme = cfg.global.theme;
        if (savedTheme && validThemes.includes(savedTheme)) {
          setTheme(savedTheme);
        } else if (savedTheme === 'xai') {
          setTheme('sketch');
        } else {
          setTheme('sketch');
        }

        // 字型大小回退：若無此值或格式有誤，則預設為 'large'
        const validFontSizes = ['small', 'medium', 'large'];
        const savedFontSize = cfg.global.font_size;
        if (savedFontSize && validFontSizes.includes(savedFontSize)) {
          setFontSize(savedFontSize);
        } else {
          setFontSize('large');
        }

        // 啟動時先讀取後端已校驗的更新快取，立即顯示可更新狀態（避免等待背景檢查延遲）
        // 後續定期背景檢查或手動於「版本更新」頁面檢查時，再由 update_status / update_available 事件即時更新
        if (cfg.global.has_update_available) {
          setHasUpdate(true);
          if (cfg.global.latest_update_version) {
            setLatestVersion(cfg.global.latest_update_version);
          }
        }
      }
    }).catch((err: any) => {
      console.error("獲取語系、主題與字型大小失敗:", err);
    }).finally(() => {
      ShowMainWindow().catch((err: any) => console.error("顯示主視窗失敗:", err));
    });
  }, []);

  // 2. 監聽 Ctrl+K 快速鍵聚焦搜尋框
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key === 'k') {
        e.preventDefault();
        searchInputRef.current?.focus();
      }
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, []);

  // 3. 獲取專案清單 (搜尋使用)
  const refreshProjectsList = async () => {
    try {
      const cfg = await GetConfig();
      setConfig(cfg);
    } catch (err) {
      console.error("搜尋讀取設定失敗:", err);
    }
  };

  // 4. Tab 切換阻斷 (設定頁未儲存防禦機制)
  const handleTabChange = async (tabId: typeof activeTab) => {
    if (activeTab === 'settings' && tabId !== 'settings') {
      if ((window as any).isSettingsDirty) {
        const choice = await askUnsavedSettings();
        if (choice === 'cancel') {
          return;
        }
        if (choice === 'save') {
          try {
            if ((window as any).saveSettings) {
              await (window as any).saveSettings(true);
            }
          } catch (err) {
            console.error("離開前自動儲存設定失敗:", err);
            return;
          }
        }
      }
    }
    (window as any).isSettingsDirty = false;
    setActiveTab(tabId);

  };

  // 覆寫與註冊漂亮的自訂彈窗
  useEffect(() => {
    (window as any).customAlert = (message: any) => {
      return new Promise<void>((resolve) => {
        setCustomAlert({
          isOpen: true,
          message: String(message),
          title: t("系統提示"),
          showCheckbox: false,
          resolve: () => {
            setCustomAlert({ isOpen: false, message: '', resolve: undefined });
            resolve();
          }
        });
      });
    };

    (window as any).customAlertWithCheckbox = (message: any, title?: string, checkboxLabel?: string) => {
      return new Promise<boolean>((resolve) => {
        setCustomAlert({
          isOpen: true,
          message: String(message),
          title: title || t("系統提示"),
          showCheckbox: true,
          checkboxLabel: checkboxLabel || t("不再提醒"),
          resolve: (dontShowAgain: boolean) => {
            setCustomAlert({ isOpen: false, message: '', resolve: undefined });
            resolve(dontShowAgain);
          }
        });
      });
    };

    (window as any).customConfirm = (message: any) => {
      return new Promise<boolean>((resolve) => {
        setCustomConfirm({
          isOpen: true,
          message: String(message),
          resolve: (val: boolean) => {
            setCustomConfirm({ isOpen: false, message: '', resolve: undefined });
            resolve(val);
          }
        });
      });
    };

    window.alert = (message: any) => {
      (window as any).customAlert(message);
    };
  }, []);

  const toggleSidebar = () => {
    setIsCollapsed(prev => {
      const next = !prev;
      localStorage.setItem('wincmp_sidebar_collapsed', String(next));
      return next;
    });
  };
  const handleToggleLogs = () => setShowLogs(prev => !prev);

  // 訂閱 Go 端推送的 CPU / RAM 資源佔用
  useEffect(() => {
    const handleResourceUpdate = (ev: Events.WailsEvent) => {
      const data = ev?.data;
      if (data) {
        setSystemResources({ cpu: data.cpu || 0, memory: data.memory || 0 });
      }
    };
    const unsubscribe = Events.On('resource_usage', handleResourceUpdate);
    return () => { unsubscribe(); };
  }, []);

  // 訂閱版本更新通知
  useEffect(() => {
    const handleUpdateAvailable = (ev: Events.WailsEvent) => {
      const data = ev?.data;
      setHasUpdate(true);
      if (data && typeof data.latest_version === 'string' && data.latest_version) {
        setLatestVersion(data.latest_version);
      }
    };
    const handleUpdateStatus = (ev: Events.WailsEvent) => {
      const data = ev?.data;
      if (data && typeof data.has_update === 'boolean') {
        setHasUpdate(data.has_update);
        if (!data.has_update) {
          setLatestVersion('');
        }
      }
    };
    const unsubscribe = Events.On('update_available', handleUpdateAvailable);
    const unsubscribeStatus = Events.On('update_status', handleUpdateStatus);
    const handleHasUpdateSync = (e: Event) => {
      const detail = (e as CustomEvent).detail;
      setHasUpdate(detail === true);
    };
    window.addEventListener('wincmp_has_update', handleHasUpdateSync);
    return () => {
      unsubscribe();
      unsubscribeStatus();
      window.removeEventListener('wincmp_has_update', handleHasUpdateSync);
    };
  }, []);

  // 訂閱 Hosts 更新失敗通知，彈出自訂 Alert (含本次啟動不再提醒選項)
  useEffect(() => {
    const handleHostsUpdateFailed = async (ev: Events.WailsEvent) => {
      const errStr = ev?.data;
      if (sessionStorage.getItem('wincmp_skip_hosts_alert') === 'true') {
        return;
      }
      const message = t("無法寫入 Hosts 檔案。這通常是因為權限不足。\n請嘗試以「系統管理員身分」執行 WinCMP，或者手動將網域新增至 Hosts 檔案中。") + "\n\nError: " + errStr;
      const dontShowAgain = await (window as any).customAlertWithCheckbox(
        message,
        t("Hosts 更新失敗"),
        t("本次啟動不再提醒")
      );
      if (dontShowAgain) {
        sessionStorage.setItem('wincmp_skip_hosts_alert', 'true');
      }
    };
    const unsubscribe = Events.On('hosts_update_failed', handleHostsUpdateFailed);
    return () => { unsubscribe(); };
  }, []);

  // 監聽自動展開日誌事件
  useEffect(() => {
    const handleAutoExpand = () => setShowLogs(true);
    window.addEventListener('wincmp_auto_expand_logs', handleAutoExpand);
    return () => window.removeEventListener('wincmp_auto_expand_logs', handleAutoExpand);
  }, []);

  // 背景靜默比對已安裝依賴是否有新版本（僅比對本機已安裝項，離線失敗靜默略過）
  const refreshDepUpdates = async (fetchRemote = false) => {
    try {
      const [depCfg, scanRes] = await Promise.all([
        fetchRemote ? FetchRemoteDependencies() : GetDependencyConfig(),
        GetScanResult(),
      ]);
      setUpdatableDeps(getUpdatableDependencies(depCfg, scanRes));
    } catch {
      // 靜默略過網路或掃描暫時錯誤，不打擾使用者
    }
  };

  useEffect(() => {
    refreshDepUpdates(false);
    const timer = setTimeout(() => {
      refreshDepUpdates(true);
    }, 3000);
    const handleDepsUpdated = () => {
      refreshDepUpdates(false);
    };
    window.addEventListener('wincmp_deps_updated', handleDepsUpdated);
    return () => {
      clearTimeout(timer);
      window.removeEventListener('wincmp_deps_updated', handleDepsUpdated);
    };
  }, []);

  const renderActiveComponent = () => {
    switch (activeTab) {
      case 'dashboard': return <Dashboard />;
      case 'projects': return <Projects highlightedProjectName={highlightedProjectName} clearHighlight={() => setHighlightedProjectName(null)} />;
      case 'db_explorer': return <DBExplorer />;
      case 'resources': return <ResourceMonitor />;
      case 'settings': return <Settings />;
      case 'logs': return <TerminalLogs />;
      case 'update': return <VersionUpdate />;
      default: return <Dashboard />;
    }
  };

  const menuItems = [
    { id: 'dashboard', label: t('儀表板'), icon: <Home size={15} /> },
    { id: 'projects', label: t('專案管理'), icon: <Folder size={15} /> },
    { id: 'db_explorer', label: t('資料庫瀏覽'), icon: <Database size={15} /> },
    { id: 'resources', label: t('資源監控'), icon: <Cpu size={15} /> },
    { id: 'settings', label: t('系統設定'), icon: <SettingsIcon size={15} /> },
    { id: 'update', label: t('版本更新'), icon: <Download size={15} /> },
    { id: 'logs', label: t('終端日誌'), icon: <Terminal size={15} /> }
  ] as const;

  const cycleTheme = () => {
    const idx = THEMES.findIndex(th => th.id === theme);
    const next = THEMES[(idx + 1) % THEMES.length];
    setTheme(next.id);
    if ((window as any).saveQuickSettingsDebounced) {
      (window as any).saveQuickSettingsDebounced(next.id, getLanguage(), fontSize);
    }
  };

  const cycleFontSize = () => {
    const idx = fontSizes.findIndex(fs => fs.id === fontSize);
    const next = fontSizes[(idx + 1) % fontSizes.length];
    setFontSize(next.id);
    if ((window as any).saveQuickSettingsDebounced) {
      (window as any).saveQuickSettingsDebounced(theme, getLanguage(), next.id);
    }
  };

  const LANGS = ['zh-TW', 'en-US'] as const;
  const cycleLanguage = () => {
    const idx = LANGS.indexOf(getLanguage() as typeof LANGS[number]);
    const next = LANGS[(idx + 1) % LANGS.length];
    setLanguage(next);
    if ((window as any).saveQuickSettingsDebounced) {
      (window as any).saveQuickSettingsDebounced(theme, next, fontSize);
    }
  };

  return (
    <div className="theme-transition flex h-screen w-screen overflow-hidden select-none" style={{ backgroundColor: 'var(--bg)', color: 'var(--fg)' }}>

      {/* ─── Sidebar ──────────────────────────────────────────── */}
      <aside
        className="flex flex-col justify-between select-none sidebar-transition border-r"
        style={{
          width: isCollapsed ? 64 : 256,
          background: 'var(--sidebar-bg)',
          borderColor: 'var(--border)',
        }}
      >
        <div>
          {/* Logo & Title */}
          <div
            className="py-5 border-b flex items-center transition-all duration-300"
            style={{
              borderColor: 'var(--border)',
              padding: isCollapsed ? '20px 12px 10px 12px' : '20px 20px',
              flexDirection: isCollapsed ? 'column' : 'row',
              gap: isCollapsed ? 12 : 12,
              justifyContent: isCollapsed ? 'center' : 'space-between',
            }}
          >
            <div className="flex items-center gap-3 overflow-hidden">
              <img src={logo} alt="WinCMP Logo" className="w-8 h-8 rounded-lg object-contain flex-shrink-0" style={{ boxShadow: 'var(--shadow-sm)' }} />
              {!isCollapsed && (
                <div className="transition-opacity duration-300 opacity-100 whitespace-nowrap">
                  <span className="font-bold tracking-wide block" style={{ color: 'var(--fg)', fontFamily: 'var(--font-display)' }}>WinCMP</span>
                  <span className="text-[10px] block font-semibold uppercase tracking-wider" style={{ color: 'var(--muted)' }}>Local Dev Panel</span>
                </div>
              )}
            </div>
            <div className="flex flex-col gap-1 items-center flex-shrink-0">
              <button
                id="btn-toggle-sidebar"
                onClick={toggleSidebar}
                className="p-1 rounded transition-colors hover:bg-[var(--border-soft)] hover:text-[var(--fg)]"
                style={{ color: 'var(--muted)' }}
                title={isCollapsed ? t('展開側邊欄') : t('收起側邊欄')}
              >
                {isCollapsed ? <ChevronRight size={14} /> : <ChevronLeft size={14} />}
              </button>
            </div>
          </div>

          {/* Menu */}
          <nav className="pt-4 space-y-1 transition-all duration-300" style={{ padding: isCollapsed ? '16px 8px' : '16px 12px' }}>
            {menuItems.map(item => {
              const isActive = activeTab === item.id;
              return (
                <button
                  key={item.id}
                  id={`nav-btn-${item.id}`}
                  onClick={() => handleTabChange(item.id)}
                  title={isCollapsed ? item.label : undefined}
                  className={`nav-item w-full text-left py-2.5 text-sm font-semibold flex items-center transition-all duration-150 relative ${isActive ? 'active' : ''}`}
                  style={{
                    justifyContent: isCollapsed ? 'center' : 'flex-start',
                    padding: isCollapsed ? '14px 0' : '14px 16px',
                    gap: isCollapsed ? 0 : 12,
                    color: isActive ? 'var(--sidebar-active-fg)' : 'var(--fg-2)',
                    background: isActive ? 'var(--sidebar-active-bg)' : 'transparent',
                    borderLeft: isActive ? `3px solid var(--sidebar-active-border)` : '3px solid transparent',
                    borderRadius: '0 8px 8px 0',
                    fontFamily: 'var(--font-body)',
                  }}
                >
                  <span className="flex-shrink-0" style={{ color: isActive ? 'var(--sidebar-active-fg)' : 'var(--muted)' }}>
                    {item.icon}
                  </span>
                  {!isCollapsed && <span className="whitespace-nowrap transition-opacity duration-300">{item.label}</span>}
                  {item.id === 'update' && hasUpdate && (
                    <span
                      className="relative flex"
                      style={{
                        position: 'absolute',
                        top: isCollapsed ? 6 : '50%',
                        right: isCollapsed ? 6 : 16,
                        transform: isCollapsed ? 'none' : 'translateY(-50%)',
                        width: '8px',
                        height: '8px',
                      }}
                    >
                      <span className="animate-ping absolute top-0 left-0 inline-flex h-full w-full rounded-full opacity-75" style={{ background: 'var(--status-error)' }}></span>
                      <span className="absolute top-0 left-0 inline-flex rounded-full h-full w-full" style={{ background: 'var(--status-error)' }}></span>
                    </span>
                  )}
                </button>
              );
            })}
          </nav>
        </div>

        {/* Bottom: System Monitor + Theme Switcher */}
        <div
          className="border-t transition-all duration-300"
          style={{
            borderColor: 'var(--border)',
            background: 'var(--surface)',
            padding: isCollapsed ? '8px' : '16px',
          }}
        >
          {/* 快速設定按鈕組：展開時橫向排列以節省垂直空間，收合時垂直排列 */}
          <div className={isCollapsed ? "flex flex-col gap-2 mb-3 relative" : "flex flex-row gap-1.5 mb-3 relative"}>
            {/* Language Quick Switch */}
            <button
              onClick={cycleLanguage}
              className={`quick-setting-btn flex items-center gap-1.5 py-2 px-2.5 rounded-lg text-[10px] font-semibold transition-all duration-200 ${isCollapsed ? 'w-full justify-center' : 'flex-1 justify-center'}`}
              style={{
                color: 'var(--fg-2)',
                background: 'var(--surface-warm)',
                border: '1px solid var(--border-soft)',
              }}
              title={`Language: ${getLanguage() === 'zh-TW' ? '繁體中文' : 'English'}`}
            >
              <Languages size={13} style={{ color: 'var(--accent)' }} />
              {!isCollapsed && <span style={{ fontFamily: 'var(--font-mono)' }}>{getLanguage() === 'zh-TW' ? 'EN' : '繁'}</span>}
            </button>

            {/* Theme Quick Switch */}
            <button
              onClick={cycleTheme}
              className={`quick-setting-btn flex items-center gap-1.5 py-2 px-2 rounded-lg text-[10px] font-semibold transition-all duration-200 ${isCollapsed ? 'w-full justify-center' : 'flex-1 justify-center'}`}
              style={{
                color: 'var(--fg-2)',
                background: 'var(--surface-warm)',
                border: '1px solid var(--border-soft)',
              }}
              title={`Theme: ${theme}`}
            >
              <Palette size={13} style={{ color: 'var(--accent)' }} />
              {!isCollapsed && <span className="truncate" style={{ fontFamily: 'var(--font-mono)' }}>{theme.toUpperCase()}</span>}
            </button>

            {/* Font Size Quick Switch */}
            <button
              onClick={cycleFontSize}
              className={`quick-setting-btn flex items-center gap-1.5 py-2 px-2.5 rounded-lg text-[10px] font-semibold transition-all duration-200 ${isCollapsed ? 'w-full justify-center' : 'flex-1 justify-center'}`}
              style={{
                color: 'var(--fg-2)',
                background: 'var(--surface-warm)',
                border: '1px solid var(--border-soft)',
              }}
              title={`${t('字型大小')}: ${t(fontSize === 'small' ? '小' : fontSize === 'medium' ? '中' : '大')}`}
            >
              <Type size={13} style={{ color: 'var(--accent)' }} />
              {!isCollapsed && (
                <span style={{ fontFamily: 'var(--font-mono)' }}>
                  {fontSize === 'small' ? 'S' : fontSize === 'medium' ? 'M' : 'L'}
                </span>
              )}
            </button>
          </div>

          {!isCollapsed ? (
            <>
              <div className="font-semibold text-[10px] select-none uppercase tracking-wider" style={{ color: 'var(--meta)' }}>
                {t("系統監控 (WinCMP Core)")}
              </div>
              <div className="space-y-2.5 text-xs mt-2">
                {/* CPU */}
                <div className="space-y-1">
                  <div className="flex items-center justify-between">
                    <span className="flex items-center gap-1.5" style={{ color: 'var(--fg-2)' }}>
                      <Cpu size={12} style={{ color: 'var(--status-info)' }} /> {t("CPU 佔用")}
                    </span>
                    <span className="font-semibold" style={{ color: 'var(--fg)', fontFamily: 'var(--font-mono)' }}>{systemResources.cpu.toFixed(1)}%</span>
                  </div>
                  <div className="w-full h-1 rounded-full overflow-hidden" style={{ background: 'var(--input-bg)' }}>
                    <div
                      style={{ width: `${Math.min(systemResources.cpu * 5, 100)}%`, background: 'var(--status-info)' }}
                      className="h-full rounded-full transition-all duration-500"
                    />
                  </div>
                </div>

                {/* RAM */}
                <div className="space-y-1 pt-0.5">
                  <div className="flex items-center justify-between">
                    <span className="flex items-center gap-1.5" style={{ color: 'var(--fg-2)' }}>
                      <HardDrive size={12} style={{ color: 'var(--status-ok)' }} /> {t("記憶體 (RAM)")}
                    </span>
                    <span className="font-semibold" style={{ color: 'var(--fg)', fontFamily: 'var(--font-mono)' }}>{systemResources.memory} MB</span>
                  </div>
                  <div className="w-full h-1 rounded-full overflow-hidden" style={{ background: 'var(--input-bg)' }}>
                    <div
                      style={{ width: `${Math.min(systemResources.memory / 2, 100)}%`, background: 'var(--status-ok)' }}
                      className="h-full rounded-full transition-all duration-500"
                    />
                  </div>
                </div>
              </div>
            </>
          ) : (
            <div className="space-y-3 text-center w-full">
              <div className="flex flex-col items-center gap-1 cursor-help" title={`${t("CPU 佔用")}: ${systemResources.cpu.toFixed(1)}%`}>
                <Cpu size={14} className="animate-pulse" style={{ color: 'var(--status-info)', animationDuration: '3s' }} />
                <span className="text-[9px] font-semibold" style={{ color: 'var(--fg-2)', fontFamily: 'var(--font-mono)' }}>{systemResources.cpu.toFixed(0)}%</span>
              </div>
              <div className="flex flex-col items-center gap-1 cursor-help" title={`${t("記憶體 (RAM)")}: ${systemResources.memory} MB`}>
                <HardDrive size={14} style={{ color: 'var(--status-ok)' }} />
                <span className="text-[9px] font-semibold" style={{ color: 'var(--fg-2)', fontFamily: 'var(--font-mono)' }}>{systemResources.memory}M</span>
              </div>
            </div>
          )}
        </div>
      </aside>

      {/* ─── Main Content ─────────────────────────────────────── */}
      <main className="flex-1 flex flex-col overflow-hidden theme-transition">

        {/* Topbar */}
        <header
          className="relative z-30 h-14 border-b px-6 flex items-center justify-between select-none theme-transition"
          style={{
            borderColor: 'var(--border)',
            background: 'var(--card)',
            backdropFilter: 'blur(12px)',
          }}
        >
          <div className="flex items-center gap-3 w-64">
            <div className="relative w-full">
              <input
                ref={searchInputRef}
                type="text"
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                onFocus={() => { setIsSearchFocused(true); refreshProjectsList(); }}
                onBlur={() => { setTimeout(() => setIsSearchFocused(false), 200); }}
                placeholder={t("搜尋專案名稱、網域或路徑... (Ctrl+K)")}
                className="w-full rounded-lg pl-8 pr-3 py-1.5 text-xs outline-none transition duration-150"
                style={{
                  background: 'var(--input-bg)',
                  border: '1px solid var(--input-border)',
                  color: 'var(--fg)',
                  fontFamily: 'var(--font-body)',
                }}
              />
              <div className="absolute left-2.5 top-1/2 -translate-y-1/2" style={{ color: 'var(--muted)' }}>
                <svg className="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor">
                  <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M21 21l-6-6m2-5a7 7 0 11-14 0 7 7 0 0114 0z" />
                </svg>
              </div>

              {/* Search Results Dropdown */}
              {isSearchFocused && searchQuery && (
                <div
                  className="absolute z-[9999] left-0 right-0 mt-1 rounded-lg max-h-60 overflow-y-auto divide-y divide-[var(--border-soft)]"
                  style={{
                    background: 'var(--sidebar-bg)',
                    border: '1px solid var(--border)',
                    boxShadow: 'var(--shadow-lg)',
                  }}
                >
                  {(() => {
                    const q = searchQuery.toLowerCase();
                    const filtered = config?.projects?.filter((proj: any) => {
                      return (
                        proj.name?.toLowerCase().includes(q) ||
                        proj.root_path?.toLowerCase().includes(q) ||
                        proj.domains?.some((d: string) => d.toLowerCase().includes(q))
                      );
                    }) || [];

                    if (filtered.length > 0) {
                      return filtered.map((proj: any) => (
                        <div
                          key={proj.name}
                          onMouseDown={() => {
                            handleTabChange('projects');
                            setHighlightedProjectName(proj.name);
                            setSearchQuery('');
                          }}
                          className="p-2.5 cursor-pointer flex flex-col gap-0.5 text-left"
                          style={{ '--hover-bg': 'var(--status-info-bg)' } as any}
                        >
                          <div className="text-xs font-bold" style={{ color: 'var(--fg)' }}>{proj.name}</div>
                          <div className="text-[10px] truncate" style={{ color: 'var(--muted)', fontFamily: 'var(--font-mono)' }}>{proj.root_path}</div>
                          <div className="text-[10px] truncate" style={{ color: 'var(--status-info)', fontFamily: 'var(--font-mono)' }}>{proj.domains?.join(', ')}</div>
                        </div>
                      ));
                    } else {
                      return (
                        <div className="p-3 text-[11px] text-center" style={{ color: 'var(--muted)' }}>{t("找不到匹配的專案")}</div>
                      );
                    }
                  })()}
                </div>
              )}
            </div>
          </div>

          <div className="flex items-center gap-4">
            {/* Admin Badge */}
            <div
              className="flex items-center gap-1.5 text-xs font-semibold leading-none cursor-help select-none"
              style={{ color: isAdmin ? 'var(--status-info)' : 'var(--status-warn)' }}
              title={isAdmin ? t('已取得系統管理員權限，可自動配置 Hosts 網域別名') : t('無管理員權限：可能無法自動修改 Hosts 檔，需手動管理網域別名')}
            >
              {isAdmin ? <Shield size="1em" className="shrink-0" /> : <ShieldAlert size="1em" className="shrink-0" />}
              <span>{isAdmin ? t('管理員權限') : t('一般權限')}</span>
            </div>
            <div className="h-3 w-[1px]" style={{ background: 'var(--border)' }} />
            {/* Version & Update Quick Access */}
            <div className="relative group flex items-center">
              <button
                type="button"
                onClick={() => handleTabChange('update')}
                className="inline-flex items-center gap-1.5 text-xs font-semibold tabular-nums leading-none rounded-sm outline-none transition-opacity hover:opacity-70 focus-visible:ring-1 focus-visible:ring-[var(--status-info)] focus-visible:ring-offset-2 focus-visible:ring-offset-[var(--bg)]"
                style={{ color: 'var(--muted)' }}
              >
                <CloudDownload size="1.05em" className="shrink-0" />
                <span>{appVersion}{hasUpdate ? ` (${t("有新版本")})` : ''}</span>
              </button>

              <div
                role="tooltip"
                className="pointer-events-none opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 transition-opacity duration-150 absolute left-1/2 -translate-x-1/2 top-full mt-2.5 px-2.5 py-1.5 rounded-md text-[11px] font-medium whitespace-nowrap z-[9999]"
                style={{
                  background: 'var(--fg)',
                  color: 'var(--bg)',
                  boxShadow: '0 6px 16px rgba(0, 0, 0, 0.2)',
                }}
              >
                <span
                  className="absolute left-1/2 -translate-x-1/2 -top-1 w-2 h-2 rotate-45"
                  style={{ background: 'var(--fg)' }}
                />
                <span className="relative">
                  {hasUpdate
                    ? (latestVersion ? t("新版本 %s 可用，點擊前往更新", latestVersion) : t("有新版本可用，點擊前往更新"))
                    : t("查看版本與更新")}
                </span>
              </div>
            </div>
            <div className="h-3 w-[1px]" style={{ background: 'var(--border)' }} />

            {/* Dependencies Quick Access */}
            <div className="relative group flex items-center">
              <button
                id="btn-open-dep-manager"
                type="button"
                onClick={() => setShowDepManager(true)}
                className="inline-flex items-center gap-1.5 text-xs font-semibold leading-none rounded-sm outline-none transition-opacity hover:opacity-70 focus-visible:ring-1 focus-visible:ring-[var(--status-info)] focus-visible:ring-offset-2 focus-visible:ring-offset-[var(--bg)]"
                style={{ color: 'var(--fg-2)' }}
              >
                <Package
                  size="1em"
                  className="shrink-0"
                  style={{ color: updatableDeps.length > 0 ? 'var(--status-warn)' : 'var(--status-info)' }}
                />
                <span>{updatableDeps.length > 0 ? t("依賴可更新") : t("依賴庫管理")}</span>
              </button>

              {updatableDeps.length > 0 && (
                <div
                  className="pointer-events-none opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 transition-opacity duration-150 absolute right-0 top-full mt-2.5 w-60 rounded-lg p-2.5 z-[9999]"
                  style={{
                    background: 'var(--sidebar-bg)',
                    border: '1px solid var(--border)',
                    boxShadow: 'var(--shadow-lg)',
                  }}
                >
                  <div className="text-[11px] font-semibold mb-1.5" style={{ color: 'var(--fg)' }}>
                    {t("可更新依賴")} ({updatableDeps.length})
                  </div>
                  <div className="space-y-1">
                    {updatableDeps.map(dep => (
                      <div key={dep.key} className="flex items-center justify-between gap-2 text-[11px]">
                        <span className="font-medium truncate" style={{ color: 'var(--fg-2)' }}>{dep.label}</span>
                        <span className="shrink-0" style={{ color: 'var(--muted)', fontFamily: 'var(--font-mono)' }}>
                          {dep.installedVersion} → <span style={{ color: 'var(--status-warn)' }}>{dep.latestVersion}</span>
                        </span>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>

            <div className="h-3 w-[1px]" style={{ background: 'var(--border)' }} />
            <button
              type="button"
              onClick={() => Browser.OpenURL(DOCS_URL)}
              className="inline-flex items-center gap-1.5 text-xs font-semibold leading-none rounded-sm outline-none transition-opacity hover:opacity-70 focus-visible:ring-1 focus-visible:ring-[var(--status-info)] focus-visible:ring-offset-2 focus-visible:ring-offset-[var(--bg)]"
              style={{ color: 'var(--status-info)' }}
              title={t("開啟 WinCMP 使用文檔")}
            >
              <BookOpen size="1em" className="shrink-0" />
              <span>{t("使用文檔")}</span>
              <ExternalLink size="0.85em" className="shrink-0 opacity-70" />
            </button>
          </div>
        </header>

        {/* Main Tab Content */}
        <div className="flex-1 overflow-hidden relative">
          {renderActiveComponent()}
        </div>

        {/* Inline Logs Panel (當展開時，由 TerminalLogs 自帶單行標題列整合控制) */}
        {activeTab !== 'logs' && showLogs && (
          <div className="h-[35%] min-h-[150px] border-t overflow-hidden theme-transition" style={{ borderColor: 'var(--border)', background: 'var(--bg)' }}>
            <TerminalLogs onCollapse={handleToggleLogs} />
          </div>
        )}

        {/* Compact Log Toggle Bar (僅在收起時顯示為底部極簡條) */}
        {activeTab !== 'logs' && !showLogs && (
          <div
            onClick={handleToggleLogs}
            className="h-7 border-t px-4 flex justify-between items-center select-none text-[11px] cursor-pointer hover:bg-[var(--card-hover)] transition group"
            style={{ borderColor: 'var(--border)', background: 'var(--bg-deep)' }}
          >
            <div className="flex items-center gap-1.5 font-medium text-[var(--muted)] group-hover:text-[var(--fg-2)] transition">
              <Terminal size={11} style={{ color: 'var(--status-info)' }} />
              <span>{t('展開日誌')}</span>
            </div>
            <button
              type="button"
              className="p-0.5 rounded text-[var(--muted)] group-hover:text-[var(--fg-2)] transition flex items-center justify-center"
              title={t('展開日誌')}
            >
              <ChevronUp size={13} />
            </button>
          </div>
        )}
      </main>

      {/* ─── Alert Modal ──────────────────────────────────────── */}
      {customAlert.isOpen && (
        <div className="fixed inset-0 z-[9999] flex items-center justify-center p-4 animate-fade-in" style={{ background: 'var(--overlay-bg)' }}>
          <div className="w-full max-w-sm rounded-xl overflow-hidden p-5 flex flex-col space-y-4 animate-slide-in" style={{ background: 'var(--modal-bg, var(--card))', border: '1px solid var(--border-strong, var(--border))', boxShadow: 'var(--modal-shadow, var(--shadow-lg))' }}>
            <div className="flex items-center gap-2.5 font-bold text-sm" style={{ color: 'var(--status-info)' }}>
              <span className="text-base">🔔</span>
              <span>{customAlert.title || t("系統提示")}</span>
            </div>
            <p className="text-xs leading-relaxed break-all whitespace-pre-line" style={{ color: 'var(--fg-2)' }}>{customAlert.message}</p>

            {customAlert.showCheckbox && (
              <label className="flex items-center gap-2 text-xs select-none cursor-pointer" style={{ color: 'var(--fg-2)' }}>
                <input
                  type="checkbox"
                  checked={customAlertChecked}
                  onChange={(e) => setCustomAlertChecked(e.target.checked)}
                  className="rounded transition duration-150"
                  style={{
                    accentColor: 'var(--accent)',
                    borderColor: 'var(--border)',
                    width: '14px',
                    height: '14px'
                  }}
                />
                <span>{customAlert.checkboxLabel || t("不再提醒")}</span>
              </label>
            )}

            <div className="flex justify-end pt-1">
              <button
                onClick={() => {
                  const checkedVal = customAlertChecked;
                  setCustomAlertChecked(false);
                  if (customAlert.resolve) customAlert.resolve(checkedVal);
                  else setCustomAlert({ isOpen: false, message: '' });
                }}
                className="px-4 py-1.5 rounded-lg text-xs font-semibold active:scale-[0.98] transition duration-150"
                style={{ background: 'var(--status-info)', color: '#fff' }}
              >
                {t("確定")}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* ─── Confirm Modal ────────────────────────────────────── */}
      {customConfirm.isOpen && (
        <div className="fixed inset-0 z-[9999] flex items-center justify-center p-4 animate-fade-in" style={{ background: 'var(--overlay-bg)' }}>
          <div className="w-full max-w-sm rounded-xl overflow-hidden p-5 flex flex-col space-y-4 animate-slide-in" style={{ background: 'var(--modal-bg, var(--card))', border: '1px solid var(--border-strong, var(--border))', boxShadow: 'var(--modal-shadow, var(--shadow-lg))' }}>
            <div className="flex items-center gap-2.5 font-bold text-sm" style={{ color: 'var(--status-info)' }}>
              <span className="text-base">❓</span>
              <span>{t("系統確認")}</span>
            </div>
            <p className="text-xs leading-relaxed break-all whitespace-pre-line" style={{ color: 'var(--fg-2)' }}>{customConfirm.message}</p>
            <div className="flex justify-end gap-2.5 pt-1">
              <button
                onClick={() => {
                  if (customConfirm.resolve) customConfirm.resolve(false);
                  else setCustomConfirm({ isOpen: false, message: '' });
                }}
                className="px-4 py-1.5 rounded-lg text-xs font-semibold active:scale-[0.98] transition duration-150"
                style={{ background: 'var(--input-bg)', border: '1px solid var(--border)', color: 'var(--fg-2)' }}
              >
                {t("取消")}
              </button>
              <button
                onClick={() => {
                  if (customConfirm.resolve) customConfirm.resolve(true);
                  else setCustomConfirm({ isOpen: false, message: '' });
                }}
                className="px-4 py-1.5 rounded-lg text-xs font-semibold active:scale-[0.98] transition duration-150"
                style={{ background: 'var(--status-info)', color: '#fff' }}
              >
                {t("確定")}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* ─── Unsaved Settings Confirm Modal ────────────────────── */}
      {unsavedConfirm.isOpen && (
        <div className="fixed inset-0 z-[9999] flex items-center justify-center p-4 animate-fade-in" style={{ background: 'var(--overlay-bg)' }}>
          <div className="w-full max-w-md rounded-xl overflow-hidden p-5 flex flex-col space-y-4 animate-slide-in" style={{ background: 'var(--modal-bg, var(--card))', border: '1px solid var(--border-strong, var(--border))', boxShadow: 'var(--modal-shadow, var(--shadow-lg))' }}>
            <div className="flex items-center gap-2.5 font-bold text-sm" style={{ color: 'var(--status-warn || #e6a23c)' }}>
              <span className="text-base">⚠️</span>
              <span>{t("系統提示")}</span>
            </div>
            <p className="text-xs leading-relaxed break-all whitespace-pre-line" style={{ color: 'var(--fg-2)' }}>
              {t("您有尚未儲存的設定變更，在離開前是否要先保存？")}
            </p>
            <div className="flex justify-end gap-2.5 pt-1">
              <button
                onClick={() => unsavedConfirm.resolve?.('cancel')}
                className="px-3.5 py-1.5 rounded-lg text-xs font-semibold active:scale-[0.98] transition duration-150"
                style={{ background: 'var(--input-bg)', border: '1px solid var(--border)', color: 'var(--fg-2)' }}
              >
                {t("取消")}
              </button>
              <button
                onClick={() => unsavedConfirm.resolve?.('discard')}
                className="px-3.5 py-1.5 rounded-lg text-xs font-semibold active:scale-[0.98] transition duration-150"
                style={{ background: 'var(--status-error-bg)', border: '1px solid var(--status-error)', color: 'var(--status-error)' }}
              >
                {t("否，不保存立即離開")}
              </button>
              <button
                onClick={() => unsavedConfirm.resolve?.('save')}
                className="px-3.5 py-1.5 rounded-lg text-xs font-semibold active:scale-[0.98] transition duration-150"
                style={{ background: 'var(--accent)', color: 'var(--accent-on)' }}
              >
                {t("是，保存後離開")}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* ─── Global Dependency Manager Modal ─────────────────── */}
      <DependencyManager
        isOpen={showDepManager}
        onClose={() => setShowDepManager(false)}
        onInstalled={() => {
          refreshDepUpdates(false);
        }}
      />

    </div>
  );
}
