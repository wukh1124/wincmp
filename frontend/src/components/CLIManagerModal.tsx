import React, { useState, useEffect, useMemo } from 'react';
import {
  X, Terminal, RefreshCw, FolderOpen, Copy, Check, Plus, Trash2,
  AlertTriangle, CheckCircle2, Code2, Shield, Info, ChevronDown, ChevronUp, Command, SlidersHorizontal, Wrench
} from 'lucide-react';
import {
  GetCLIStatus, SyncCLIShims, SetDefaultCLIPHP, SaveCLISettings,
  ApplyCLIIntegration, RemoveCLIIntegration, AddCustomIDESettings,
  RemoveCustomIDESettings, OpenCLIShimDir
} from '../../bindings/wincmp/app';
import * as wincmpMain from '../../bindings/wincmp/models';
import * as wincmpConfig from '../../bindings/wincmp/internal/config/models';
import * as cliModels from '../../bindings/wincmp/internal/cli/models';
import { Clipboard, Events } from '@wailsio/runtime';
import { t, useLanguage } from '../i18n';

interface CLIManagerModalProps {
  isOpen: boolean;
  onClose: () => void;
  onChanged?: (snap: wincmpMain.CLIStatusSnapshot) => void;
}

type ModalTab = 'integrations' | 'settings';
type IntegrationFilter = 'all' | 'system' | 'ide' | 'custom' | 'not_found';

// 縮短冗長本機路徑供單行列表閱讀，完整路徑仍保留於 title Tooltip
function compactPath(fullPath: string): string {
  if (!fullPath) return '';
  if (fullPath.length <= 58) return fullPath;
  const parts = fullPath.split(/([\\/])/);
  if (parts.length <= 6) return fullPath;
  const head = parts.slice(0, 4).join('');
  const tail = parts.slice(-5).join('');
  return `${head}...${tail}`;
}

export default function CLIManagerModal({ isOpen, onClose, onChanged }: CLIManagerModalProps) {
  useLanguage();
  const [snapshot, setSnapshot] = useState<wincmpMain.CLIStatusSnapshot | null>(null);
  const [isLoading, setIsLoading] = useState(false);
  const [isSyncing, setIsSyncing] = useState(false);
  const [isSaving, setIsSaving] = useState(false);
  const [busyIntegrationId, setBusyIntegrationId] = useState<string | null>(null);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const [newAliasName, setNewAliasName] = useState('');
  const [newAliasBranch, setNewAliasBranch] = useState('');

  // 分頁、分類篩選與可折疊資訊區狀態
  const [activeTab, setActiveTab] = useState<ModalTab>('integrations');
  const [activeFilter, setActiveFilter] = useState<IntegrationFilter>('all');
  const [showCommandsBar, setShowCommandsBar] = useState(false);
  const [showConflictDetail, setShowConflictDetail] = useState(false);
  const [expandedNoteId, setExpandedNoteId] = useState<string | null>(null);

  const loadStatus = async (silent = false) => {
    if (!silent) setIsLoading(true);
    try {
      const snap = await GetCLIStatus();
      if (snap) {
        setSnapshot(snap);
        if (!newAliasBranch && snap.sync?.branches?.length > 0) {
          setNewAliasBranch(snap.sync.branches[0].major_min);
        }
      }
    } catch (err) {
      console.error('載入 PHP CLI 狀態失敗:', err);
    } finally {
      if (!silent) setIsLoading(false);
    }
  };

  useEffect(() => {
    if (!isOpen) return;
    loadStatus();

    // 監聽後端背景自動同步事件，即時刷新畫面（不觸發手動按鈕動效）
    const unsubscribeCLI = Events.On('cli_status_changed', () => {
      loadStatus(true);
    });

    const handleKeyDown = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', handleKeyDown);

    return () => {
      unsubscribeCLI();
      window.removeEventListener('keydown', handleKeyDown);
    };
  }, [isOpen]);

  const integrations = snapshot?.integrations || [];

  // 依分類切分整合項目：系統終端、IDE、用戶自訂、未偵測，以及預設「全部」（排除未偵測）
  const categorized = useMemo(() => {
    const systemItems: cliModels.IntegrationItem[] = [];
    const ideItems: cliModels.IntegrationItem[] = [];
    const customItems: cliModels.IntegrationItem[] = [];
    const notFoundItems: cliModels.IntegrationItem[] = [];

    for (const item of integrations) {
      if (item.is_custom) {
        customItems.push(item);
      } else if (item.status === 'not_found') {
        notFoundItems.push(item);
      } else if (item.category === 'ide') {
        ideItems.push(item);
      } else {
        systemItems.push(item);
      }
    }

    const availableAll = [...systemItems, ...ideItems, ...customItems];
    const integratedCount = availableAll.filter(i => i.status === 'integrated').length;

    return {
      systemItems,
      ideItems,
      customItems,
      notFoundItems,
      availableAll,
      integratedCount,
    };
  }, [integrations]);

  if (!isOpen) return null;

  const settings = snapshot?.settings;
  const sync = snapshot?.sync;
  const branches = sync?.branches || [];
  const aliases = sync?.aliases || [];
  const diagnosis = snapshot?.diagnosis;
  const autoAliases = aliases.filter(a => a.is_auto);
  const customAliases = aliases.filter(a => !a.is_auto);

  const applySnapshotUpdate = (snap: wincmpMain.CLIStatusSnapshot | null) => {
    if (!snap) return;
    setSnapshot(snap);
    if (onChanged) onChanged(snap);
    window.dispatchEvent(new CustomEvent('wincmp_cli_updated', { detail: snap }));
  };

  const handleCopy = async (key: string, text: string) => {
    if (!text) return;
    try {
      await Clipboard.SetText(text);
      setCopiedKey(key);
      setTimeout(() => setCopiedKey(prev => (prev === key ? null : prev)), 1800);
    } catch (err) {
      console.error('複製失敗:', err);
    }
  };

  const handleManualSync = async () => {
    setIsSyncing(true);
    try {
      const snap = await SyncCLIShims();
      applySnapshotUpdate(snap);
    } catch (err) {
      await (window as any).customAlert(`${t("同步失敗")}: ${err}`);
    } finally {
      setIsSyncing(false);
    }
  };

  const handleOpenShimDir = async () => {
    try {
      await OpenCLIShimDir();
    } catch (err) {
      await (window as any).customAlert(`${t("開啟目錄失敗")}: ${err}`);
    }
  };

  const persistSettings = async (next: wincmpConfig.CLISettings) => {
    setIsSaving(true);
    try {
      const snap = await SaveCLISettings(next);
      applySnapshotUpdate(snap);
    } catch (err) {
      await (window as any).customAlert(`${t("儲存 CLI 設定失敗")}: ${err}`);
    } finally {
      setIsSaving(false);
    }
  };

  const handleDefaultPHPChange = async (branch: string) => {
    setIsSaving(true);
    try {
      const snap = await SetDefaultCLIPHP(branch);
      applySnapshotUpdate(snap);
    } catch (err) {
      await (window as any).customAlert(`${t("切換預設 PHP 失敗")}: ${err}`);
    } finally {
      setIsSaving(false);
    }
  };

  const handleToggleField = async (field: 'enabled' | 'include_composer' | 'auto_branch_alias', checked: boolean) => {
    if (!settings) return;
    const next = new wincmpConfig.CLISettings({
      ...settings,
      custom_aliases: { ...(settings.custom_aliases || {}) },
      custom_ide_settings: [...(settings.custom_ide_settings || [])],
      [field]: checked,
    });
    await persistSettings(next);
  };

  const handleAddAlias = async () => {
    if (!settings) return;
    const name = newAliasName.trim();
    const targetBranch = newAliasBranch || branches[0]?.major_min || '';
    if (!name) {
      await (window as any).customAlert(t("請輸入別名名稱，例如 php-legacy"));
      return;
    }
    if (!targetBranch) {
      await (window as any).customAlert(t("請先安裝至少一個 PHP 版本"));
      return;
    }
    const nextAliases = { ...(settings.custom_aliases || {}), [name]: targetBranch };
    const next = new wincmpConfig.CLISettings({
      ...settings,
      custom_aliases: nextAliases,
      custom_ide_settings: [...(settings.custom_ide_settings || [])],
    });
    setIsSaving(true);
    try {
      const snap = await SaveCLISettings(next);
      applySnapshotUpdate(snap);
      setNewAliasName('');
    } catch (err) {
      await (window as any).customAlert(`${err}`);
    } finally {
      setIsSaving(false);
    }
  };

  const handleRemoveAlias = async (name: string) => {
    if (!settings) return;
    const nextAliases = { ...(settings.custom_aliases || {}) };
    delete nextAliases[name];
    const next = new wincmpConfig.CLISettings({
      ...settings,
      custom_aliases: nextAliases,
      custom_ide_settings: [...(settings.custom_ide_settings || [])],
    });
    await persistSettings(next);
  };

  const handleApplyIntegration = async (item: cliModels.IntegrationItem) => {
    setBusyIntegrationId(item.id);
    try {
      const snap = await ApplyCLIIntegration(item.id);
      applySnapshotUpdate(snap);
      await (window as any).customAlert(
        t("已套用至 %s！請重新開啟該終端機或 IDE 內建終端機使設定生效。", item.name)
      );
    } catch (err) {
      await (window as any).customAlert(`${t("套用整合失敗")}: ${err}`);
    } finally {
      setBusyIntegrationId(null);
    }
  };

  const handleRemoveIntegration = async (item: cliModels.IntegrationItem) => {
    const ok = await (window as any).customConfirm(
      t("確定要從 %s 移除 WinCMP CLI 路徑嗎？\n\n目標: %s\n原檔已於初次修改前保留 .wincmp.bak 備份。", item.name, item.target_path)
    );
    if (!ok) return;
    setBusyIntegrationId(item.id);
    try {
      const snap = await RemoveCLIIntegration(item.id);
      applySnapshotUpdate(snap);
    } catch (err) {
      await (window as any).customAlert(`${t("移除整合失敗")}: ${err}`);
    } finally {
      setBusyIntegrationId(null);
    }
  };

  const handleAddCustomIDE = async () => {
    const prevCustomCount = categorized.customItems.length;
    try {
      const snap = await AddCustomIDESettings();
      applySnapshotUpdate(snap);
      const nextCustomCount = (snap?.integrations || []).filter(i => i.is_custom).length;
      if (snap && nextCustomCount > prevCustomCount && activeFilter !== 'all' && activeFilter !== 'custom') {
        setActiveFilter('custom');
      }
    } catch (err) {
      await (window as any).customAlert(`${t("新增自訂 IDE 設定檔失敗")}: ${err}`);
    }
  };

  const handleDeleteCustomIDE = async (item: cliModels.IntegrationItem) => {
    if (item.status === 'integrated' || item.status === 'outdated') {
      const ok = await (window as any).customConfirm(
        t("此自訂設定檔目前仍包含 WinCMP CLI 路徑，是否先移除設定再從清單移除？")
      );
      if (!ok) return;
      try {
        await RemoveCLIIntegration(item.id);
      } catch (err) {
        await (window as any).customAlert(`${t("移除整合失敗")}: ${err}`);
        return;
      }
    }
    try {
      const snap = await RemoveCustomIDESettings(item.target_path);
      applySnapshotUpdate(snap);
    } catch (err) {
      await (window as any).customAlert(`${t("移除自訂項目失敗")}: ${err}`);
    }
  };

  // 與 DependencyManager 對齊的單層分組卡片樣式
  const groupCardStyle: React.CSSProperties = {
    background: 'var(--modal-surface, var(--card))',
    border: '1px solid var(--border)',
    borderRadius: 'var(--radius-lg)',
    padding: 16,
  };

  const renderStatusBadge = (status: string) => {
    if (status === 'integrated') {
      return (
        <span className="px-2 py-0.5 rounded-full text-[10px] font-bold inline-flex items-center gap-1 shrink-0" style={{ background: 'var(--status-ok-bg)', color: 'var(--status-ok)' }}>
          <CheckCircle2 size={10} /> {t("已整合")}
        </span>
      );
    }
    if (status === 'outdated') {
      return (
        <span className="px-2 py-0.5 rounded-full text-[10px] font-bold inline-flex items-center gap-1 shrink-0" style={{ background: 'var(--status-warn-bg)', color: 'var(--status-warn)' }}>
          <AlertTriangle size={10} /> {t("路徑過期")}
        </span>
      );
    }
    if (status === 'not_found') {
      return (
        <span className="px-2 py-0.5 rounded-full text-[10px] font-semibold shrink-0" style={{ background: 'var(--surface)', color: 'var(--meta)' }}>
          {t("未偵測到")}
        </span>
      );
    }
    return (
      <span className="px-2 py-0.5 rounded-full text-[10px] font-semibold shrink-0" style={{ background: 'var(--surface)', color: 'var(--muted)' }}>
        {t("未整合")}
      </span>
    );
  };

  const renderCategoryIcon = (cat: string) => {
    if (cat === 'ide') return <Code2 size={16} className="shrink-0" style={{ color: 'var(--muted)' }} />;
    if (cat === 'shell') return <Terminal size={16} className="shrink-0" style={{ color: 'var(--muted)' }} />;
    return <Shield size={16} className="shrink-0" style={{ color: 'var(--muted)' }} />;
  };

  const renderIntegrationRow = (item: cliModels.IntegrationItem, readOnly = false) => {
    const isBusy = busyIntegrationId === item.id;
    const isIntegrated = item.status === 'integrated';
    const isOutdated = item.status === 'outdated';
    const isNoteExpanded = expandedNoteId === item.id;

    return (
      <div
        key={item.id}
        className={`py-2.5 px-1 transition-colors ${readOnly ? 'opacity-75' : ''}`}
      >
        <div className="flex items-center justify-between gap-3">
          <div className="flex items-center gap-3 min-w-0 flex-1">
            {renderCategoryIcon(item.category)}
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-2 flex-wrap">
                <span className="text-sm font-semibold truncate" style={{ color: 'var(--fg)' }}>{item.name}</span>
                {renderStatusBadge(item.status)}
                {item.note && (
                  <button
                    type="button"
                    onClick={() => setExpandedNoteId(prev => (prev === item.id ? null : item.id))}
                    className="btn-compact p-1 rounded transition hover:opacity-80 inline-flex items-center"
                    style={{ color: isNoteExpanded ? 'var(--status-info)' : 'var(--meta)' }}
                    title={item.note}
                    aria-label={t("查看說明")}
                  >
                    <Info size={13} />
                  </button>
                )}
              </div>
              <div className="text-[11px] font-mono truncate mt-0.5" style={{ color: 'var(--muted)' }} title={item.target_path}>
                {compactPath(item.target_path)}
              </div>
              {isOutdated && item.current_path && (
                <div className="text-[11px] truncate mt-0.5" style={{ color: 'var(--status-warn)' }} title={item.current_path}>
                  {t("原指向路徑: %s", compactPath(item.current_path))}
                </div>
              )}
            </div>
          </div>

          {!readOnly && (
            <div className="flex items-center gap-2 shrink-0">
              {(!isIntegrated || isOutdated) && (() => {
                const needEnablePHP = !settings?.enabled || !sync?.default_php;
                const disabledReason = needEnablePHP
                  ? t("請先於上方啟用並選擇預設 PHP 版本後才可整合")
                  : undefined;
                return (
                  <span title={disabledReason} className={needEnablePHP ? 'inline-flex cursor-not-allowed' : 'inline-flex'}>
                    <button
                      type="button"
                      disabled={isBusy || needEnablePHP}
                      onClick={() => handleApplyIntegration(item)}
                      className="btn-compact px-3.5 py-2 rounded-lg text-xs font-semibold transition disabled:opacity-50"
                      style={{
                        background: isOutdated ? 'var(--status-warn)' : 'var(--status-info)',
                        color: '#fff',
                      }}
                    >
                      {isBusy ? t("處理中...") : isOutdated ? t("更新路徑") : t("一鍵整合")}
                    </button>
                  </span>
                );
              })()}
              {(isIntegrated || isOutdated) && (
                <button
                  type="button"
                  disabled={isBusy}
                  onClick={() => handleRemoveIntegration(item)}
                  className="btn-compact btn-danger-hover px-3.5 py-2 rounded-lg text-xs font-semibold transition disabled:opacity-50"
                  style={{ background: 'var(--status-error-bg)', border: '1px solid var(--status-error)', color: 'var(--status-error)' }}
                >
                  {t("取消整合")}
                </button>
              )}
              {item.is_custom && (
                <button
                  type="button"
                  disabled={isBusy}
                  onClick={() => handleDeleteCustomIDE(item)}
                  className="btn-compact p-2 rounded-lg transition hover:opacity-80"
                  style={{ color: 'var(--muted)' }}
                  title={t("從自訂清單移除")}
                >
                  <Trash2 size={14} />
                </button>
              )}
            </div>
          )}
        </div>

        {/* 點擊 i 圖示時才展開詳細說明，避免清單冗長 */}
        {item.note && isNoteExpanded && (
          <div
            className="mt-2 ml-7 px-3 py-2 rounded-lg text-xs leading-relaxed"
            style={{ background: 'var(--surface)', color: 'var(--fg-2)', border: '1px solid var(--border-soft)' }}
          >
            {item.note}
          </div>
        )}
      </div>
    );
  };

  const renderGroupCard = (
    title: string,
    icon: React.ReactNode,
    toneColor: string,
    items: cliModels.IntegrationItem[],
    readOnly = false
  ) => {
    if (items.length === 0) return null;
    const doneCount = items.filter(i => i.status === 'integrated').length;
    return (
      <div style={groupCardStyle}>
        <div
          className="text-xs font-bold uppercase tracking-wider flex items-center justify-between select-none pb-2 mb-1"
          style={{ color: toneColor, borderBottom: '1px solid var(--border-soft)' }}
        >
          <span className="flex items-center gap-1.5">
            {icon}
            {title}
          </span>
          {!readOnly && (
            <span className="text-[11px] font-mono font-semibold" style={{ color: 'var(--muted)' }}>
              {doneCount}/{items.length}
            </span>
          )}
        </div>
        <div className="divide-y divide-[var(--border-soft)]">
          {items.map(item => renderIntegrationRow(item, readOnly))}
        </div>
      </div>
    );
  };

  const filterPills: { id: IntegrationFilter; label: string; count: string }[] = [
    {
      id: 'all',
      label: t("全部"),
      count: `${categorized.availableAll.length}`,
    },
    {
      id: 'system',
      label: t("系統終端"),
      count: `${categorized.systemItems.filter(i => i.status === 'integrated').length}/${categorized.systemItems.length}`,
    },
    {
      id: 'ide',
      label: t("IDE"),
      count: `${categorized.ideItems.filter(i => i.status === 'integrated').length}/${categorized.ideItems.length}`,
    },
    {
      id: 'custom',
      label: t("用戶自訂"),
      count: `${categorized.customItems.length}`,
    },
    {
      id: 'not_found',
      label: t("未偵測"),
      count: `${categorized.notFoundItems.length}`,
    },
  ];

  const quickCommands = [
    { cmd: 'wincmp-php list', desc: t("列出版本") },
    { cmd: `wincmp-php use ${branches[0]?.major_min || '8.5'}`, desc: t("切換預設版本") },
    { cmd: 'wincmp-php current', desc: t("檢視目前版本") },
  ];

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4">
      <div className="absolute inset-0" style={{ background: 'var(--overlay-bg)' }} onClick={onClose} />
      <div
        className="relative w-full max-w-2xl h-[85vh] max-h-[90vh] rounded-2xl flex flex-col overflow-hidden animate-fade-in select-none"
        style={{
          background: 'var(--modal-bg, var(--bg))',
          border: '1px solid var(--border-strong, var(--border))',
          boxShadow: 'var(--modal-shadow, var(--shadow-lg))',
          color: 'var(--fg)',
        }}
      >
        {/* ─── Header（與 DependencyManager 標題階層與內距對齊） ── */}
        <div
          className="px-6 py-4 flex items-center justify-between gap-3 shrink-0"
          style={{ borderBottom: '1px solid var(--border)', background: 'var(--bg-deep)' }}
        >
          <div className="min-w-0">
            <h2 className="text-lg font-bold tracking-wide truncate" style={{ color: 'var(--fg)' }}>
              {t("PHP CLI 環境管理")}
            </h2>
            <p className="text-xs mt-0.5 truncate" style={{ color: 'var(--muted)' }}>
              {t("統一透過 bin/cli Shim 管理 PHP 與 Composer 版本，升級補丁版免改環境變數")}
            </p>
          </div>

          <div className="flex items-center gap-3 shrink-0">
            <span
              className="px-2.5 py-1 rounded-full text-[11px] font-semibold inline-flex items-center gap-1.5"
              style={{
                background: settings?.enabled ? 'var(--status-ok-bg)' : 'var(--surface)',
                color: settings?.enabled ? 'var(--status-ok)' : 'var(--muted)',
              }}
              title={
                settings?.enabled
                  ? (diagnosis?.active_is_wincmp
                    ? t("已啟用自動同步，且目前環境優先解析至 WinCMP CLI 目錄。")
                    : t("已啟用自動同步：PHP/Composer 變動、php.ini 修改與終端切換均會自動更新 Shim"))
                  : t("目前未啟用 bin/cli 自動同步，可於「工具與別名設定」重新開啟")
              }
            >
              <span
                className="w-1.5 h-1.5 rounded-full"
                style={{ background: settings?.enabled ? 'var(--status-ok)' : 'var(--meta)' }}
              />
              {settings?.enabled ? t("自動同步") : t("已停用")}
            </span>

            <button
              type="button"
              onClick={onClose}
              className="p-1.5 rounded-lg transition hover:opacity-80"
              style={{ color: 'var(--muted)' }}
              title={t("關閉")}
            >
              <X size={18} />
            </button>
          </div>
        </div>

        {/* ─── Top Control Bar (預設 PHP 快切 + 等高標準操作按鈕) ── */}
        {snapshot && (
          <div
            className="px-6 py-3 space-y-2.5 shrink-0"
            style={{ borderBottom: '1px solid var(--border-soft)', background: 'var(--modal-bg, var(--bg))' }}
          >
            <div className="flex items-center justify-between gap-2.5 flex-wrap">
              {/* 預設版本快切 */}
              <div className="flex items-center gap-2 min-w-0">
                <span className="text-xs font-semibold shrink-0" style={{ color: 'var(--muted)' }}>
                  {t("預設版本")}
                </span>
                <select
                  value={settings?.enabled ? (sync?.default_php || '') : ''}
                  disabled={isSaving || branches.length === 0}
                  onChange={(e) => { if (e.target.value) handleDefaultPHPChange(e.target.value); }}
                  className="rounded-lg pl-3 pr-8 py-2 outline-none text-xs font-semibold cursor-pointer disabled:opacity-50"
                  style={{ background: 'var(--input-bg)', border: '1px solid var(--input-border)', color: 'var(--fg)' }}
                >
                  {branches.length === 0 ? (
                    <option value="">{t("尚未安裝任何 PHP 版本")}</option>
                  ) : (
                    <>
                      {!settings?.enabled && (
                        <option value="">{t("已停用 (選擇版本以啟用)")}</option>
                      )}
                      {branches.map(b => (
                        <option key={b.major_min} value={b.major_min}>
                          PHP {b.major_min} ({b.version})
                        </option>
                      ))}
                    </>
                  )}
                </select>
              </div>

              {/* 統一全站標準高度的輔助動作按鈕 */}
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={handleOpenShimDir}
                  className="btn-compact btn-custom-hover px-3 py-2 rounded-lg text-xs font-semibold inline-flex items-center justify-center gap-1.5 transition"
                  style={{ background: 'var(--modal-surface, var(--card))', border: '1px solid var(--border)', color: 'var(--fg-2)' }}
                  title={`${t("開啟目錄")}: ${sync?.shim_dir || ''}`}
                >
                  <FolderOpen size={13} />
                  <span>{t("開啟目錄")}</span>
                </button>

                <button
                  type="button"
                  onClick={() => handleCopy('shim_dir', sync?.shim_dir || '')}
                  className="btn-compact btn-custom-hover px-3 py-2 rounded-lg text-xs font-semibold inline-flex items-center justify-center gap-1.5 transition"
                  style={{ background: 'var(--modal-surface, var(--card))', border: '1px solid var(--border)', color: 'var(--fg-2)' }}
                  title={sync?.shim_dir || ''}
                >
                  {copiedKey === 'shim_dir'
                    ? <Check size={13} style={{ color: 'var(--status-ok)' }} />
                    : <Copy size={13} />}
                  <span>{copiedKey === 'shim_dir' ? t("已複製") : t("複製路徑")}</span>
                </button>

                <button
                  type="button"
                  onClick={() => setShowCommandsBar(prev => !prev)}
                  className="btn-compact btn-custom-hover px-3 py-2 rounded-lg text-xs font-semibold inline-flex items-center justify-center gap-1.5 transition"
                  style={{
                    background: showCommandsBar ? 'var(--accent-muted)' : 'var(--modal-surface, var(--card))',
                    border: `1px solid ${showCommandsBar ? 'var(--border-strong)' : 'var(--border)'}`,
                    color: showCommandsBar ? 'var(--accent)' : 'var(--fg-2)',
                  }}
                  title={t("展開本機終端快速切換指令小抄")}
                >
                  <Command size={13} />
                  <span>{t("終端指令")}</span>
                  {showCommandsBar ? <ChevronUp size={12} /> : <ChevronDown size={12} />}
                </button>
              </div>
            </div>

            {/* 可展開的終端切換指令小抄 */}
            {showCommandsBar && (
              <div
                className="px-3.5 py-2.5 rounded-xl flex items-center justify-between gap-2 flex-wrap"
                style={{ background: 'var(--modal-surface, var(--card))', border: '1px solid var(--border)' }}
              >
                <span className="text-[11px] font-semibold" style={{ color: 'var(--muted)' }}>
                  {t("免重開終端立即生效，點擊複製：")}
                </span>
                <div className="flex items-center gap-2 flex-wrap">
                  {quickCommands.map(item => (
                    <button
                      key={item.cmd}
                      type="button"
                      onClick={() => handleCopy(item.cmd, item.cmd)}
                      className="btn-compact btn-custom-hover px-2.5 py-1.5 rounded-lg font-mono text-xs inline-flex items-center gap-1.5 transition"
                      style={{ background: 'var(--input-bg)', border: '1px solid var(--border)', color: 'var(--fg)' }}
                      title={`${item.desc} - ${t("點擊複製")}`}
                    >
                      <span>{item.cmd}</span>
                      {copiedKey === item.cmd
                        ? <Check size={11} style={{ color: 'var(--status-ok)' }} />
                        : <Copy size={11} style={{ color: 'var(--muted)' }} />}
                    </button>
                  ))}
                </div>
              </div>
            )}

            {/* 僅在系統全域 PATH 存在外部 PHP 衝突時才顯示精簡提醒 */}
            {diagnosis?.has_system_php_conflict && (
              <div
                className="px-3.5 py-2.5 rounded-xl text-xs"
                style={{ background: 'var(--status-warn-bg)', border: '1px solid var(--status-warn)' }}
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2 min-w-0">
                    <AlertTriangle size={14} className="shrink-0" style={{ color: 'var(--status-warn)' }} />
                    <span className="font-semibold truncate" style={{ color: 'var(--status-warn)' }}>
                      {t("偵測到系統全域 PATH 存在其他 PHP，建議套用 IDE / PowerShell / CMD 整合前置覆蓋")}
                    </span>
                  </div>
                  <button
                    type="button"
                    onClick={() => setShowConflictDetail(prev => !prev)}
                    className="btn-compact px-2 py-1 rounded text-[11px] font-semibold shrink-0 hover:opacity-80"
                    style={{ color: 'var(--status-warn)' }}
                  >
                    {showConflictDetail ? t("收起") : t("詳情")}
                  </button>
                </div>
                {showConflictDetail && (
                  <div className="mt-2 pl-6 space-y-1">
                    <div className="font-mono text-[11px] break-all select-text" style={{ color: 'var(--fg-2)' }}>
                      {diagnosis.system_php_paths.join(', ')}
                    </div>
                    <div className="text-[11px]" style={{ color: 'var(--muted)' }}>
                      {t("建議套用下方的「IDE settings.json」、「PowerShell Profile」與「Windows 命令提示字元 (CMD)」整合（免管理員權限即可前置覆蓋系統舊版 PHP）。")}
                    </div>
                  </div>
                )}
              </div>
            )}
          </div>
        )}

        {/* ─── Primary Modal Tabs ───────────────────────────── */}
        <div
          className="px-6 flex items-center gap-6 shrink-0"
          style={{ borderBottom: '1px solid var(--border)', background: 'var(--modal-bg, var(--bg))' }}
        >
          <button
            type="button"
            onClick={() => setActiveTab('integrations')}
            className={`modal-tab-btn ${activeTab === 'integrations' ? 'active' : ''}`}
          >
            <span>{t("IDE 與終端機整合")}</span>
            <span
              className="px-1.5 py-0.5 rounded-full text-[10px] font-mono"
              style={{
                background: categorized.integratedCount > 0 ? 'var(--status-ok-bg)' : 'var(--surface)',
                color: categorized.integratedCount > 0 ? 'var(--status-ok)' : 'var(--meta)',
              }}
            >
              {categorized.integratedCount}
            </span>
          </button>

          <button
            type="button"
            onClick={() => setActiveTab('settings')}
            className={`modal-tab-btn ${activeTab === 'settings' ? 'active' : ''}`}
          >
            <span>{t("工具與別名設定")}</span>
            {customAliases.length > 0 && (
              <span
                className="px-1.5 py-0.5 rounded-full text-[10px] font-mono"
                style={{ background: 'var(--surface)', color: 'var(--muted)' }}
              >
                {customAliases.length}
              </span>
            )}
          </button>
        </div>

        {/* ─── Body ─────────────────────────────────────────── */}
        <div className="flex-1 overflow-y-auto px-6 py-5 text-xs">
          {isLoading && !snapshot ? (
            <div className="py-20 text-center text-sm font-semibold" style={{ color: 'var(--muted)' }}>{t("載入 CLI 環境資訊中...")}</div>
          ) : activeTab === 'integrations' ? (
            <div className="space-y-5">
              {/* 分類篩選列 + 統一尺寸的新增自訂按鈕 */}
              <div className="flex items-center justify-between gap-2 flex-wrap">
                <div className="flex items-center gap-1.5 flex-wrap">
                  {filterPills.map(pill => (
                    <button
                      key={pill.id}
                      type="button"
                      onClick={() => setActiveFilter(pill.id)}
                      className={`filter-pill-btn ${activeFilter === pill.id ? 'active' : ''}`}
                    >
                      <span>{pill.label}</span>
                      <span className="font-mono text-[10px] opacity-80">{pill.count}</span>
                    </button>
                  ))}
                </div>

                <button
                  type="button"
                  onClick={handleAddCustomIDE}
                  className="btn-compact btn-custom-hover px-3 py-2 rounded-lg text-xs font-semibold inline-flex items-center justify-center gap-1.5 transition shrink-0"
                  style={{ background: 'var(--modal-surface, var(--card))', border: '1px solid var(--border)', color: 'var(--fg-2)' }}
                  title={t("手動選擇免安裝版或其他 VS Code 系 IDE 的 settings.json")}
                >
                  <Plus size={13} />
                  <span>{t("新增自訂 IDE")}</span>
                </button>
              </div>

              {/* 依分類顯示與 DependencyManager 同風格的分組卡片 */}
              {activeFilter === 'all' && (
                <div className="space-y-5">
                  {renderGroupCard(t("系統終端"), <Terminal size={13} />, 'var(--status-ok)', categorized.systemItems)}
                  {renderGroupCard(t("IDE 編輯器"), <Code2 size={13} />, 'var(--status-info)', categorized.ideItems)}
                  {renderGroupCard(t("用戶自訂"), <SlidersHorizontal size={13} />, 'var(--accent)', categorized.customItems)}
                  {categorized.availableAll.length === 0 && (
                    <div style={groupCardStyle} className="py-10 text-center">
                      <p style={{ color: 'var(--muted)' }}>{t("目前未偵測到可用的 IDE 或終端機設定檔")}</p>
                    </div>
                  )}
                </div>
              )}

              {activeFilter === 'system' && (
                categorized.systemItems.length > 0
                  ? renderGroupCard(t("系統終端"), <Terminal size={13} />, 'var(--status-ok)', categorized.systemItems)
                  : (
                    <div style={groupCardStyle} className="py-10 text-center">
                      <p style={{ color: 'var(--muted)' }}>{t("未偵測到可用的系統終端目標")}</p>
                    </div>
                  )
              )}

              {activeFilter === 'ide' && (
                categorized.ideItems.length > 0
                  ? renderGroupCard(t("IDE 編輯器"), <Code2 size={13} />, 'var(--status-info)', categorized.ideItems)
                  : (
                    <div style={groupCardStyle} className="py-10 text-center space-y-2">
                      <p style={{ color: 'var(--muted)' }}>{t("未自動偵測到已安裝的支援 IDE")}</p>
                      <p className="text-[11px]" style={{ color: 'var(--meta)' }}>
                        {t("若您使用免安裝版 IDE，可點選右上角「新增自訂 IDE」手動指定 settings.json。")}
                      </p>
                    </div>
                  )
              )}

              {activeFilter === 'custom' && (
                categorized.customItems.length > 0
                  ? renderGroupCard(t("用戶自訂"), <SlidersHorizontal size={13} />, 'var(--accent)', categorized.customItems)
                  : (
                    <div style={groupCardStyle} className="py-10 px-6 text-center space-y-3">
                      <p className="text-sm font-semibold" style={{ color: 'var(--fg-2)' }}>{t("尚未加入自訂 IDE 設定檔")}</p>
                      <p className="text-xs" style={{ color: 'var(--muted)' }}>
                        {t("支援手動選擇任何 VS Code 系或免安裝版編輯器的 settings.json 進行一鍵整合。")}
                      </p>
                      <button
                        type="button"
                        onClick={handleAddCustomIDE}
                        className="btn-compact px-3.5 py-2 rounded-lg text-xs font-semibold inline-flex items-center gap-1.5 transition"
                        style={{ background: 'var(--status-info)', color: '#fff' }}
                      >
                        <Plus size={13} /> {t("選擇 settings.json")}
                      </button>
                    </div>
                  )
              )}

              {activeFilter === 'not_found' && (
                <div className="space-y-3">
                  <p className="text-xs px-1" style={{ color: 'var(--muted)' }}>
                    {t("以下為系統尚未偵測到安裝路徑的項目；若您使用免安裝版，可切換至「用戶自訂」手動加入 settings.json。")}
                  </p>
                  {categorized.notFoundItems.length > 0
                    ? renderGroupCard(t("未偵測到的目標"), <Info size={13} />, 'var(--muted)', categorized.notFoundItems, true)
                    : (
                      <div style={groupCardStyle} className="py-10 text-center">
                        <p style={{ color: 'var(--muted)' }}>{t("所有支援的 IDE 與終端機皆已偵測到")}</p>
                      </div>
                    )}
                </div>
              )}
            </div>
          ) : (
            /* ─── Tab 2: 工具與別名設定 ─────────────────────── */
            <div className="space-y-5">
              {/* CLI 工具與自動別名選項 */}
              <div style={groupCardStyle}>
                <h3
                  className="text-xs font-bold uppercase tracking-wider flex items-center gap-1.5 select-none pb-2 mb-1"
                  style={{ color: 'var(--status-info)', borderBottom: '1px solid var(--border-soft)' }}
                >
                  <Wrench size={13} /> {t("CLI 工具選項")}
                </h3>
                <div className="divide-y divide-[var(--border-soft)]">
                  <label className="py-3 px-1 flex items-center justify-between gap-3 cursor-pointer">
                    <div className="min-w-0">
                      <span className="text-sm font-semibold block" style={{ color: 'var(--fg)' }}>{t("同步提供 composer 指令")}</span>
                      <span className="text-xs block mt-0.5" style={{ color: 'var(--muted)' }}>
                        {sync?.composer_ready
                          ? t("已就緒 (Composer %s，自動跟隨預設 PHP)", sync.composer_version)
                          : t("安裝 Composer 依賴後自動生效")}
                      </span>
                    </div>
                    <input
                      type="checkbox"
                      checked={!!settings?.include_composer}
                      disabled={isSaving || !settings?.enabled}
                      onChange={(e) => handleToggleField('include_composer', e.target.checked)}
                      className="w-4 h-4 rounded cursor-pointer shrink-0"
                      style={{ accentColor: 'var(--status-info)' }}
                    />
                  </label>

                  <label className="py-3 px-1 flex items-center justify-between gap-3 cursor-pointer">
                    <div className="min-w-0">
                      <span className="text-sm font-semibold block" style={{ color: 'var(--fg)' }}>{t("自動產生各分支別名 (php82, php85...)")}</span>
                      <span className="text-xs font-mono block mt-0.5 truncate" style={{ color: 'var(--muted)' }}>
                        {autoAliases.length > 0
                          ? autoAliases.map(a => `${a.name} → ${a.version}`).join(' · ')
                          : t("尚未產生任何自動別名")}
                      </span>
                    </div>
                    <input
                      type="checkbox"
                      checked={!!settings?.auto_branch_alias}
                      disabled={isSaving || !settings?.enabled}
                      onChange={(e) => handleToggleField('auto_branch_alias', e.target.checked)}
                      className="w-4 h-4 rounded cursor-pointer shrink-0"
                      style={{ accentColor: 'var(--status-info)' }}
                    />
                  </label>
                </div>
              </div>

              {/* 自訂別名管理 */}
              <div style={groupCardStyle} className="space-y-3">
                <h3
                  className="text-xs font-bold uppercase tracking-wider flex items-center gap-1.5 select-none pb-2"
                  style={{ color: 'var(--status-ok)', borderBottom: '1px solid var(--border-soft)' }}
                >
                  <Terminal size={13} /> {t("自訂別名")}
                </h3>

                {customAliases.length > 0 ? (
                  <div className="flex flex-wrap gap-2">
                    {customAliases.map(a => (
                      <span
                        key={a.name}
                        className="pl-3 pr-2 py-1.5 rounded-lg font-mono text-xs inline-flex items-center gap-1.5"
                        style={{ background: 'var(--input-bg)', border: '1px solid var(--border)', color: 'var(--fg)' }}
                      >
                        <span className="font-bold">{a.name}</span>
                        <span style={{ color: 'var(--meta)' }}>→</span>
                        <span>{a.major_min} ({a.version})</span>
                        <button
                          type="button"
                          disabled={isSaving}
                          onClick={() => handleRemoveAlias(a.name)}
                          className="btn-compact p-0.5 rounded hover:opacity-80"
                          style={{ color: 'var(--status-error)' }}
                          title={t("移除別名")}
                        >
                          <X size={13} />
                        </button>
                      </span>
                    ))}
                  </div>
                ) : (
                  <p className="text-xs" style={{ color: 'var(--muted)' }}>
                    {t("尚未建立自訂別名，可為特定 PHP 分支建立易記指令（例如 php-legacy）。")}
                  </p>
                )}

                <div className="flex flex-col sm:flex-row gap-2">
                  <input
                    type="text"
                    value={newAliasName}
                    disabled={isSaving || !settings?.enabled || branches.length === 0}
                    onChange={(e) => setNewAliasName(e.target.value)}
                    onKeyDown={(e) => { if (e.key === 'Enter') handleAddAlias(); }}
                    placeholder={t("輸入別名名稱 (例如 php-legacy)")}
                    className="flex-1 rounded-lg px-3 py-2 text-xs font-mono outline-none"
                    style={{ background: 'var(--input-bg)', border: '1px solid var(--input-border)', color: 'var(--fg)' }}
                  />
                  <select
                    value={newAliasBranch || branches[0]?.major_min || ''}
                    disabled={isSaving || !settings?.enabled || branches.length === 0}
                    onChange={(e) => setNewAliasBranch(e.target.value)}
                    className="rounded-lg pl-3 pr-8 py-2 text-xs font-semibold outline-none cursor-pointer"
                    style={{ background: 'var(--input-bg)', border: '1px solid var(--input-border)', color: 'var(--fg)' }}
                  >
                    {branches.map(b => (
                      <option key={b.major_min} value={b.major_min}>PHP {b.major_min} ({b.version})</option>
                    ))}
                  </select>
                  <button
                    type="button"
                    disabled={isSaving || !settings?.enabled || branches.length === 0}
                    onClick={handleAddAlias}
                    className="btn-compact px-3.5 py-2 rounded-lg text-xs font-semibold inline-flex items-center justify-center gap-1.5 transition disabled:opacity-50 shrink-0"
                    style={{ background: 'var(--status-info)', color: '#fff' }}
                  >
                    <Plus size={13} /> {t("新增別名")}
                  </button>
                </div>
              </div>

              {/* 進階維護列 */}
              <div
                style={groupCardStyle}
                className="flex items-center justify-between gap-3 flex-wrap"
              >
                <label className="flex items-center gap-2.5 cursor-pointer text-xs font-semibold" style={{ color: 'var(--fg-2)' }}>
                  <input
                    type="checkbox"
                    checked={!!settings?.enabled}
                    disabled={isSaving}
                    onChange={(e) => handleToggleField('enabled', e.target.checked)}
                    className="w-4 h-4 rounded cursor-pointer"
                    style={{ accentColor: 'var(--status-info)' }}
                  />
                  <span>{t("啟用 bin/cli 自動同步")}</span>
                </label>

                <button
                  type="button"
                  onClick={handleManualSync}
                  disabled={isSyncing}
                  className="btn-compact btn-custom-hover px-3 py-2 rounded-lg text-xs font-semibold inline-flex items-center justify-center gap-1.5 transition disabled:opacity-50"
                  style={{ background: 'var(--input-bg)', border: '1px solid var(--border)', color: 'var(--fg-2)' }}
                  title={t("系統已自動監測並同步 Shim；僅於手動疑難排解時強制重建")}
                >
                  <RefreshCw size={12} className={isSyncing ? 'animate-spin' : ''} />
                  <span>{isSyncing ? t("同步中...") : t("強制重建 Shim")}</span>
                </button>
              </div>
            </div>
          )}
        </div>

        {/* ─── Footer（與 DependencyManager 底部風格完全對齊） ──── */}
        <div
          className="px-6 py-3.5 text-[11px] flex justify-between items-center gap-3 select-none shrink-0"
          style={{ borderTop: '1px solid var(--border)', background: 'var(--bg-deep)', color: 'var(--meta)' }}
        >
          <span className="truncate">
            {t("提示：修改設定檔前會自動備份為 .wincmp.bak，保留原有 JSONC 註解。")}
          </span>
          <span className="shrink-0" style={{ fontFamily: 'var(--font-mono)' }}>CLI Shim Manager</span>
        </div>
      </div>
    </div>
  );
}
