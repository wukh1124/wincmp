import React, { useState, useEffect } from 'react';
import {
  X, Terminal, RefreshCw, FolderOpen, Copy, Check, Plus, Trash2,
  AlertTriangle, CheckCircle2, Code2, Shield, Sparkles, ChevronDown, ChevronRight
} from 'lucide-react';
import {
  GetCLIStatus, SyncCLIShims, SetDefaultCLIPHP, SaveCLISettings,
  ApplyCLIIntegration, RemoveCLIIntegration, AddCustomIDESettings,
  RemoveCustomIDESettings, OpenCLIShimDir
} from '../../bindings/wincmp/app';
import * as wincmpMain from '../../bindings/wincmp/models';
import * as wincmpConfig from '../../bindings/wincmp/internal/config/models';
import * as cliModels from '../../bindings/wincmp/internal/cli/models';
import { Clipboard } from '@wailsio/runtime';
import { t, useLanguage } from '../i18n';

interface CLIManagerModalProps {
  isOpen: boolean;
  onClose: () => void;
  onChanged?: (snap: wincmpMain.CLIStatusSnapshot) => void;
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
  const [showNotFound, setShowNotFound] = useState(false);

  const loadStatus = async () => {
    setIsLoading(true);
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
      setIsLoading(false);
    }
  };

  useEffect(() => {
    if (isOpen) {
      loadStatus();
    }
  }, [isOpen]);

  if (!isOpen) return null;

  const settings = snapshot?.settings;
  const sync = snapshot?.sync;
  const branches = sync?.branches || [];
  const aliases = sync?.aliases || [];
  const integrations = snapshot?.integrations || [];
  const diagnosis = snapshot?.diagnosis;

  const applySnapshotUpdate = (snap: wincmpMain.CLIStatusSnapshot | null) => {
    if (!snap) return;
    setSnapshot(snap);
    if (onChanged) onChanged(snap);
    window.dispatchEvent(new CustomEvent('wincmp_cli_updated', { detail: snap }));
  };

  const handleCopy = async (key: string, text: string) => {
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
    try {
      const snap = await AddCustomIDESettings();
      applySnapshotUpdate(snap);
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

  const availableIntegrations = integrations.filter(i => i.status !== 'not_found');
  const notFoundIntegrations = integrations.filter(i => i.status === 'not_found');
  const autoAliases = aliases.filter(a => a.is_auto);
  const customAliases = aliases.filter(a => !a.is_auto);

  const renderStatusBadge = (status: string) => {
    if (status === 'integrated') {
      return (
        <span className="px-2 py-0.5 rounded-full text-[10px] font-bold flex items-center gap-1 shrink-0" style={{ background: 'var(--status-ok-bg)', color: 'var(--status-ok)' }}>
          <CheckCircle2 size={10} /> {t("已整合")}
        </span>
      );
    }
    if (status === 'outdated') {
      return (
        <span className="px-2 py-0.5 rounded-full text-[10px] font-bold flex items-center gap-1 shrink-0" style={{ background: 'var(--status-warn-bg)', color: 'var(--status-warn)' }}>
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
    if (cat === 'ide') return <Code2 size={14} style={{ color: 'var(--accent)' }} />;
    if (cat === 'shell') return <Terminal size={14} style={{ color: 'var(--status-ok)' }} />;
    return <Shield size={14} style={{ color: 'var(--status-warn)' }} />;
  };

  const sectionCardStyle: React.CSSProperties = {
    background: 'var(--surface)',
    border: '1px solid var(--border)',
    borderRadius: 'var(--radius-lg)',
    padding: 16,
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4">
      <div className="absolute inset-0" style={{ background: 'var(--overlay-bg)', backdropFilter: 'blur(4px)' }} onClick={onClose} />
      <div
        className="relative w-full max-w-3xl max-h-[90vh] rounded-2xl flex flex-col overflow-hidden animate-fade-in select-none"
        style={{ background: 'var(--card)', border: '1px solid var(--border)', boxShadow: 'var(--shadow-lg)', color: 'var(--fg)' }}
      >
        {/* Header */}
        <div className="px-6 py-4 flex items-center justify-between shrink-0" style={{ borderBottom: '1px solid var(--border)', background: 'var(--bg-deep)' }}>
          <div className="flex items-center gap-3">
            <div className="p-2 rounded-xl" style={{ background: 'var(--accent-muted)', color: 'var(--accent)' }}>
              <Terminal size={18} />
            </div>
            <div>
              <h2 className="text-base font-bold tracking-tight" style={{ color: 'var(--fg)' }}>{t("PHP CLI 與終端機整合")}</h2>
              <p className="text-[11px]" style={{ color: 'var(--muted)' }}>
                {t("統一透過 bin/cli Shim 管理 PHP 與 Composer 版本，升級補丁版免改環境變數")}
              </p>
            </div>
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={handleManualSync}
              disabled={isSyncing}
              className="btn-custom-hover px-3 py-1.5 rounded-lg text-xs font-semibold flex items-center gap-1.5 transition cursor-pointer"
              style={{ background: 'var(--card)', border: '1px solid var(--border)', color: 'var(--fg-2)' }}
              title={t("立即重新掃描已安裝 PHP/Composer 並同步所有 Shim 檔案")}
            >
              <RefreshCw size={12} className={isSyncing ? 'animate-spin' : ''} />
              {isSyncing ? t("同步中...") : t("同步 Shim")}
            </button>
            <button
              type="button"
              onClick={onClose}
              className="p-1.5 rounded-lg transition cursor-pointer hover:opacity-80"
              style={{ color: 'var(--muted)' }}
              title={t("關閉")}
            >
              <X size={18} />
            </button>
          </div>
        </div>

        {/* Body */}
        <div className="flex-1 overflow-y-auto p-6 space-y-5 text-xs">
          {isLoading && !snapshot ? (
            <div className="py-16 text-center" style={{ color: 'var(--muted)' }}>{t("載入 CLI 環境資訊中...")}</div>
          ) : (
            <>
              {/* 1. Shim 目錄與環境衝突診斷 */}
              <div style={sectionCardStyle} className="space-y-3">
                <div className="flex items-center justify-between gap-2 flex-wrap">
                  <span className="font-bold text-xs flex items-center gap-1.5" style={{ color: 'var(--fg)' }}>
                    <FolderOpen size={14} style={{ color: 'var(--status-info)' }} /> {t("WinCMP CLI Shim 固定目錄")}
                  </span>
                  <div className="flex items-center gap-1.5">
                    <button
                      type="button"
                      onClick={() => handleCopy('shim_dir', sync?.shim_dir || '')}
                      className="btn-custom-hover px-2.5 py-1 rounded-md text-[11px] font-semibold flex items-center gap-1 transition cursor-pointer"
                      style={{ background: 'var(--card)', border: '1px solid var(--border)', color: 'var(--fg-2)' }}
                    >
                      {copiedKey === 'shim_dir' ? <Check size={11} style={{ color: 'var(--status-ok)' }} /> : <Copy size={11} />}
                      {copiedKey === 'shim_dir' ? t("已複製") : t("複製路徑")}
                    </button>
                    <button
                      type="button"
                      onClick={handleOpenShimDir}
                      className="btn-custom-hover px-2.5 py-1 rounded-md text-[11px] font-semibold flex items-center gap-1 transition cursor-pointer"
                      style={{ background: 'var(--card)', border: '1px solid var(--border)', color: 'var(--fg-2)' }}
                    >
                      <FolderOpen size={11} /> {t("開啟目錄")}
                    </button>
                  </div>
                </div>

                <div
                  className="px-3 py-2 rounded-lg font-mono text-[11px] break-all select-text"
                  style={{ background: 'var(--input-bg)', border: '1px solid var(--border-soft)', color: 'var(--fg)' }}
                >
                  {sync?.shim_dir || '-'}
                </div>

                {/* 環境衝突診斷提示 */}
                {diagnosis?.has_system_php_conflict ? (
                  <div className="p-3 rounded-lg flex items-start gap-2.5" style={{ background: 'var(--status-warn-bg)', border: '1px solid var(--status-warn)' }}>
                    <AlertTriangle size={15} className="shrink-0 mt-0.5" style={{ color: 'var(--status-warn)' }} />
                    <div className="space-y-1 min-w-0">
                      <div className="font-bold text-[11px]" style={{ color: 'var(--status-warn)' }}>
                        {t("偵測到系統全域 PATH 存在其他 PHP，將優先於 Windows 使用者 PATH")}
                      </div>
                      <div className="text-[11px] font-mono break-all" style={{ color: 'var(--fg-2)' }}>
                        {diagnosis.system_php_paths.join(', ')}
                      </div>
                      <div className="text-[11px]" style={{ color: 'var(--muted)' }}>
                        {t("建議套用下方的「IDE settings.json」、「PowerShell Profile」與「Windows 命令提示字元 (CMD)」整合（免管理員權限即可前置覆蓋系統舊版 PHP）。")}
                      </div>
                    </div>
                  </div>
                ) : diagnosis?.active_is_wincmp ? (
                  <div className="px-3 py-2 rounded-lg flex items-center gap-2 text-[11px]" style={{ background: 'var(--status-ok-bg)', color: 'var(--status-ok)' }}>
                    <CheckCircle2 size={14} className="shrink-0" />
                    <span className="font-semibold">{t("目前環境已優先解析至 WinCMP CLI 目錄。")}</span>
                  </div>
                ) : null}
              </div>

              {/* 2. 預設版本與終端切換指令 */}
              <div style={sectionCardStyle} className="space-y-4">
                <div className="flex items-center justify-between">
                  <div className="font-bold text-xs flex items-center gap-1.5" style={{ color: 'var(--fg)' }}>
                    <Sparkles size={14} style={{ color: 'var(--accent)' }} /> {t("預設 CLI 版本與工具開關")}
                  </div>
                  <label className="flex items-center gap-2 cursor-pointer text-[11px] font-semibold" style={{ color: 'var(--fg-2)' }}>
                    <input
                      type="checkbox"
                      checked={!!settings?.enabled}
                      disabled={isSaving}
                      onChange={(e) => handleToggleField('enabled', e.target.checked)}
                      className="w-3.5 h-3.5 rounded cursor-pointer"
                      style={{ accentColor: 'var(--accent)' }}
                    />
                    {t("啟用 bin/cli 自動同步")}
                  </label>
                </div>

                <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                  <div className="space-y-1.5">
                    <label className="text-[10px] font-bold uppercase block" style={{ color: 'var(--meta)' }}>
                      {t("預設 php 指令版本")}
                    </label>
                    <select
                      value={sync?.default_php || ''}
                      disabled={isSaving || !settings?.enabled || branches.length === 0}
                      onChange={(e) => handleDefaultPHPChange(e.target.value)}
                      className="w-full rounded-lg px-3 py-2 outline-none text-xs font-semibold cursor-pointer disabled:opacity-50"
                      style={{ background: 'var(--input-bg)', border: '1px solid var(--input-border)', color: 'var(--fg)' }}
                    >
                      {branches.length === 0 ? (
                        <option value="">{t("尚未安裝任何 PHP 版本")}</option>
                      ) : (
                        branches.map(b => (
                          <option key={b.major_min} value={b.major_min}>
                            PHP {b.major_min} ({t("目前")} {b.version})
                          </option>
                        ))
                      )}
                    </select>
                  </div>

                  <div className="flex flex-col justify-end space-y-2 pb-1">
                    <label className="flex items-center justify-between gap-2 cursor-pointer">
                      <div>
                        <span className="font-semibold block" style={{ color: 'var(--fg-2)' }}>{t("同步提供 composer 指令")}</span>
                        <span className="text-[10px]" style={{ color: 'var(--meta)' }}>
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
                        className="w-3.5 h-3.5 rounded cursor-pointer shrink-0"
                        style={{ accentColor: 'var(--accent)' }}
                      />
                    </label>
                  </div>
                </div>

                {/* 終端快速切換指令小抄 */}
                <div className="p-3 rounded-lg space-y-1.5" style={{ background: 'var(--card)', border: '1px solid var(--border-soft)' }}>
                  <div className="text-[10px] font-bold uppercase" style={{ color: 'var(--meta)' }}>
                    {t("本機終端快速切換指令 (免重開終端立即生效)")}
                  </div>
                  <div className="flex flex-wrap gap-2">
                    {[
                      { cmd: 'wincmp-php list', desc: t("列出版本") },
                      { cmd: `wincmp-php use ${branches[0]?.major_min || '8.5'}`, desc: t("切換預設版本") },
                      { cmd: 'wincmp-php current', desc: t("檢視目前版本") },
                    ].map(item => (
                      <button
                        key={item.cmd}
                        type="button"
                        onClick={() => handleCopy(item.cmd, item.cmd)}
                        className="btn-custom-hover px-2.5 py-1 rounded-md text-[11px] font-mono flex items-center gap-1.5 transition cursor-pointer"
                        style={{ background: 'var(--surface)', border: '1px solid var(--border)', color: 'var(--fg)' }}
                        title={`${item.desc} - ${t("點擊複製")}`}
                      >
                        <span>{item.cmd}</span>
                        {copiedKey === item.cmd
                          ? <Check size={11} style={{ color: 'var(--status-ok)' }} />
                          : <Copy size={10} style={{ color: 'var(--muted)' }} />}
                      </button>
                    ))}
                  </div>
                </div>
              </div>

              {/* 3. 版本別名管理 (php82, php85 與自訂別名) */}
              <div style={sectionCardStyle} className="space-y-3.5">
                <div className="flex items-center justify-between gap-2 flex-wrap">
                  <span className="font-bold text-xs" style={{ color: 'var(--fg)' }}>{t("PHP 版本別名 (Aliases)")}</span>
                  <label className="flex items-center gap-2 cursor-pointer text-[11px] font-semibold" style={{ color: 'var(--fg-2)' }}>
                    <input
                      type="checkbox"
                      checked={!!settings?.auto_branch_alias}
                      disabled={isSaving || !settings?.enabled}
                      onChange={(e) => handleToggleField('auto_branch_alias', e.target.checked)}
                      className="w-3.5 h-3.5 rounded cursor-pointer"
                      style={{ accentColor: 'var(--accent)' }}
                    />
                    {t("自動產生各分支別名 (php82, php85...)")}
                  </label>
                </div>

                {/* 自動別名清單 */}
                {autoAliases.length > 0 && (
                  <div className="flex flex-wrap gap-2">
                    {autoAliases.map(a => (
                      <span
                        key={a.name}
                        className="px-2.5 py-1 rounded-lg font-mono text-[11px] flex items-center gap-1.5"
                        style={{ background: 'var(--card)', border: '1px solid var(--border)', color: 'var(--fg)' }}
                      >
                        <span className="font-bold" style={{ color: 'var(--accent)' }}>{a.name}</span>
                        <span style={{ color: 'var(--meta)' }}>→</span>
                        <span>{a.version}</span>
                      </span>
                    ))}
                  </div>
                )}

                {/* 自訂別名清單 */}
                <div className="space-y-2 pt-2" style={{ borderTop: '1px solid var(--border-soft)' }}>
                  <div className="text-[11px] font-semibold" style={{ color: 'var(--muted)' }}>{t("自訂別名")}</div>
                  {customAliases.length > 0 && (
                    <div className="flex flex-wrap gap-2">
                      {customAliases.map(a => (
                        <span
                          key={a.name}
                          className="pl-2.5 pr-1.5 py-1 rounded-lg font-mono text-[11px] flex items-center gap-1.5"
                          style={{ background: 'var(--card)', border: '1px solid var(--border)', color: 'var(--fg)' }}
                        >
                          <span className="font-bold">{a.name}</span>
                          <span style={{ color: 'var(--meta)' }}>→</span>
                          <span>{a.major_min} ({a.version})</span>
                          <button
                            type="button"
                            disabled={isSaving}
                            onClick={() => handleRemoveAlias(a.name)}
                            className="p-0.5 rounded hover:opacity-80 cursor-pointer"
                            style={{ color: 'var(--status-error)' }}
                            title={t("移除別名")}
                          >
                            <X size={12} />
                          </button>
                        </span>
                      ))}
                    </div>
                  )}

                  {/* 新增自訂別名列 */}
                  <div className="flex flex-col sm:flex-row gap-2">
                    <input
                      type="text"
                      value={newAliasName}
                      disabled={isSaving || !settings?.enabled || branches.length === 0}
                      onChange={(e) => setNewAliasName(e.target.value)}
                      onKeyDown={(e) => { if (e.key === 'Enter') handleAddAlias(); }}
                      placeholder={t("輸入別名名稱 (例如 php-legacy)")}
                      className="flex-1 rounded-lg px-3 py-1.5 text-xs font-mono outline-none"
                      style={{ background: 'var(--input-bg)', border: '1px solid var(--input-border)', color: 'var(--fg)' }}
                    />
                    <select
                      value={newAliasBranch || branches[0]?.major_min || ''}
                      disabled={isSaving || !settings?.enabled || branches.length === 0}
                      onChange={(e) => setNewAliasBranch(e.target.value)}
                      className="rounded-lg px-3 py-1.5 text-xs font-semibold outline-none cursor-pointer"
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
                      className="px-3 py-1.5 rounded-lg text-xs font-semibold flex items-center justify-center gap-1 transition cursor-pointer disabled:opacity-50"
                      style={{ background: 'var(--accent)', color: 'var(--accent-on)' }}
                    >
                      <Plus size={13} /> {t("新增別名")}
                    </button>
                  </div>
                </div>
              </div>

              {/* 4. IDE 與本機終端機一鍵整合 */}
              <div style={sectionCardStyle} className="space-y-3">
                <div className="flex items-center justify-between gap-2 flex-wrap">
                  <div>
                    <span className="font-bold text-xs block" style={{ color: 'var(--fg)' }}>{t("IDE 與本機終端機一鍵整合")}</span>
                    <span className="text-[10px]" style={{ color: 'var(--meta)' }}>
                      {t("免管理員權限，修改設定檔前自動備份為 .wincmp.bak，保留您原有的 JSONC 註解與設定")}
                    </span>
                  </div>
                  <button
                    type="button"
                    onClick={handleAddCustomIDE}
                    className="btn-custom-hover px-2.5 py-1.5 rounded-lg text-[11px] font-semibold flex items-center gap-1 transition cursor-pointer"
                    style={{ background: 'var(--card)', border: '1px solid var(--border)', color: 'var(--fg-2)' }}
                  >
                    <Plus size={12} /> {t("自訂 IDE settings.json")}
                  </button>
                </div>

                <div className="space-y-2">
                  {availableIntegrations.map(item => {
                    const isBusy = busyIntegrationId === item.id;
                    const isIntegrated = item.status === 'integrated';
                    const isOutdated = item.status === 'outdated';

                    return (
                      <div
                        key={item.id}
                        className="p-3 rounded-xl flex flex-col sm:flex-row sm:items-center justify-between gap-3"
                        style={{ background: 'var(--card)', border: '1px solid var(--border-soft)' }}
                      >
                        <div className="min-w-0 space-y-0.5">
                          <div className="flex items-center gap-2 flex-wrap">
                            {renderCategoryIcon(item.category)}
                            <span className="font-bold text-xs" style={{ color: 'var(--fg)' }}>{item.name}</span>
                            {renderStatusBadge(item.status)}
                          </div>
                          <div className="text-[10px] font-mono truncate" style={{ color: 'var(--meta)' }} title={item.target_path}>
                            {item.target_path}
                          </div>
                          {isOutdated && item.current_path && (
                            <div className="text-[10px]" style={{ color: 'var(--status-warn)' }}>
                              {t("原指向路徑: %s", item.current_path)}
                            </div>
                          )}
                          {item.note && (
                            <div className="text-[10px]" style={{ color: 'var(--muted)' }}>{item.note}</div>
                          )}
                        </div>

                        <div className="flex items-center gap-2 shrink-0">
                          {(!isIntegrated || isOutdated) && (
                            <button
                              type="button"
                              disabled={isBusy || !settings?.enabled}
                              onClick={() => handleApplyIntegration(item)}
                              className="px-3 py-1.5 rounded-lg text-[11px] font-semibold transition cursor-pointer disabled:opacity-50"
                              style={{
                                background: isOutdated ? 'var(--status-warn)' : 'var(--accent)',
                                color: isOutdated ? '#fff' : 'var(--accent-on)',
                              }}
                            >
                              {isBusy ? t("處理中...") : isOutdated ? t("更新路徑") : t("一鍵整合")}
                            </button>
                          )}
                          {(isIntegrated || isOutdated) && (
                            <button
                              type="button"
                              disabled={isBusy}
                              onClick={() => handleRemoveIntegration(item)}
                              className="btn-danger-hover px-2.5 py-1.5 rounded-lg text-[11px] font-semibold transition cursor-pointer disabled:opacity-50"
                              style={{ background: 'var(--status-error-bg)', border: '1px solid var(--status-error)', color: 'var(--status-error)' }}
                            >
                              {t("移除")}
                            </button>
                          )}
                          {item.is_custom && (
                            <button
                              type="button"
                              disabled={isBusy}
                              onClick={() => handleDeleteCustomIDE(item)}
                              className="p-1.5 rounded-lg transition cursor-pointer hover:opacity-80"
                              style={{ color: 'var(--muted)' }}
                              title={t("從自訂清單移除")}
                            >
                              <Trash2 size={13} />
                            </button>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>

                {/* 收折未偵測到的目標 */}
                {notFoundIntegrations.length > 0 && (
                  <div className="pt-1">
                    <button
                      type="button"
                      onClick={() => setShowNotFound(prev => !prev)}
                      className="text-[11px] font-semibold flex items-center gap-1 cursor-pointer hover:opacity-80"
                      style={{ color: 'var(--muted)' }}
                    >
                      {showNotFound ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
                      {t("未偵測到的 IDE / 終端機 (%s)", notFoundIntegrations.length)}
                    </button>
                    {showNotFound && (
                      <div className="mt-2 space-y-1.5">
                        {notFoundIntegrations.map(item => (
                          <div
                            key={item.id}
                            className="px-3 py-2 rounded-lg flex items-center justify-between gap-2 opacity-70"
                            style={{ background: 'var(--card)', border: '1px solid var(--border-soft)' }}
                          >
                            <div className="min-w-0">
                              <div className="flex items-center gap-2">
                                {renderCategoryIcon(item.category)}
                                <span className="font-semibold text-[11px]" style={{ color: 'var(--fg-2)' }}>{item.name}</span>
                                {renderStatusBadge(item.status)}
                              </div>
                              <div className="text-[10px] font-mono truncate" style={{ color: 'var(--meta)' }}>{item.target_path}</div>
                            </div>
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                )}
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  );
}
