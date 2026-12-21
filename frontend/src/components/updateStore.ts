import { CheckNewVersion, GetAppVersion, GetReleaseNotesByTag, StartAutoUpdate } from '../../bindings/wincmp/app';
import { Events } from '@wailsio/runtime';
import { t } from '../i18n';

export interface ReleaseHistoryItem {
  version: string;
  published_at: string;
  release_notes: string;
  release_notes_zh: string;
  release_notes_en: string;
  html_url: string;
}

export interface ReleaseInfo {
  has_update: boolean;
  latest_version: string;
  release_notes: string;
  release_notes_zh: string;
  release_notes_en: string;
  published_at: string;
  download_url: string;
  asset_type: string;
  recent_releases?: ReleaseHistoryItem[];
}

export interface DownloadProgress {
  percent: number;
  currentMB: number;
  totalMB: number;
}

export type UpdateStatus = 'idle' | 'downloading' | 'completed' | 'error';

export interface UpdateState {
  currentVersion: string;
  releaseInfo: ReleaseInfo | null;
  selectedVersion: string;
  loadingNotesVersion: string | null;
  isLoading: boolean;
  isManualChecking: boolean;
  updateStatus: UpdateStatus;
  downloadProgress: DownloadProgress;
  errorMessage: string;
}

type UpdateListener = (state: UpdateState) => void;

// 手動「檢查更新」前端冷卻防抖時間（避免連續點擊觸發 GitHub API 速率限制）
const MANUAL_CHECK_COOLDOWN_MS = 5000;

class UpdateStore {
  private state: UpdateState = {
    currentVersion: '',
    releaseInfo: null,
    selectedVersion: '',
    loadingNotesVersion: null,
    isLoading: true,
    isManualChecking: false,
    updateStatus: 'idle',
    downloadProgress: { percent: 0, currentMB: 0, totalMB: 0 },
    errorMessage: '',
  };

  private listeners: Set<UpdateListener> = new Set();
  private initialized = false;
  private lastManualCheckAt = 0;

  constructor() {
    // 單例常駐監聽下載進度，切換分頁不中斷進度顯示
    Events.On('update_progress', (ev: Events.WailsEvent) => {
      const data = ev?.data;
      if (!data) return;
      if (data.status === 'downloading') {
        this.setState({
          updateStatus: 'downloading',
          downloadProgress: {
            percent: data.percent || 0,
            currentMB: data.currentMB || 0,
            totalMB: data.totalMB || 0,
          },
        });
      } else if (data.status === 'completed') {
        this.setState({ updateStatus: 'completed' });
      } else if (data.status === 'error') {
        this.setState({
          updateStatus: 'error',
          errorMessage: data.error || 'Unknown error',
        });
      }
    });
  }

  private setState(patch: Partial<UpdateState>) {
    this.state = { ...this.state, ...patch };
    this.listeners.forEach((fn) => fn(this.state));
  }

  public getState(): UpdateState {
    return this.state;
  }

  public subscribe(listener: UpdateListener): () => void {
    this.listeners.add(listener);
    listener(this.state);
    return () => {
      this.listeners.delete(listener);
    };
  }

  public async ensureInitialized(): Promise<void> {
    if (!this.initialized) {
      this.initialized = true;
      if (!this.state.releaseInfo) {
        this.setState({ isLoading: true });
      }
      try {
        const [ver, info] = await Promise.all([
          this.state.currentVersion ? Promise.resolve(this.state.currentVersion) : GetAppVersion(),
          CheckNewVersion(false),
        ]);
        const releaseInfo = info as ReleaseInfo;
        this.setState({
          currentVersion: ver,
          releaseInfo,
          selectedVersion: this.state.selectedVersion || releaseInfo?.latest_version || '',
          isLoading: false,
        });
        window.dispatchEvent(new CustomEvent('wincmp_has_update', { detail: !!releaseInfo?.has_update }));
      } catch (err) {
        console.error('初始化版本更新資訊失敗:', err);
        this.setState({ isLoading: false });
      }
      return;
    }

    // 切回頁面時已有快取：直接秒開，背景靜默同步一次快取狀態（不強制穿透、不轉按鈕）
    try {
      const info = await CheckNewVersion(false);
      const releaseInfo = info as ReleaseInfo;
      const keepSelected =
        this.state.selectedVersion &&
        releaseInfo?.recent_releases?.some((r) => r.version === this.state.selectedVersion);
      this.setState({
        releaseInfo,
        selectedVersion: keepSelected ? this.state.selectedVersion : (releaseInfo?.latest_version || ''),
        isLoading: false,
      });
      window.dispatchEvent(new CustomEvent('wincmp_has_update', { detail: !!releaseInfo?.has_update }));
    } catch (err) {
      console.error('靜默同步版本資訊失敗:', err);
    }
  }

  public async selectVersion(version: string): Promise<void> {
    const { releaseInfo } = this.state;
    if (!releaseInfo || !version) return;

    this.setState({ selectedVersion: version });

    // 最新版或已載入雙語說明的歷史版本直接顯示
    if (version === releaseInfo.latest_version) {
      if (this.state.loadingNotesVersion) {
        this.setState({ loadingNotesVersion: null });
      }
      return;
    }

    const target = releaseInfo.recent_releases?.find((r) => r.version === version);
    if (!target || target.release_notes_zh || target.release_notes_en) {
      if (this.state.loadingNotesVersion) {
        this.setState({ loadingNotesVersion: null });
      }
      return;
    }

    this.setState({ loadingNotesVersion: version });
    try {
      const detailed = (await GetReleaseNotesByTag(version)) as ReleaseHistoryItem;
      const latestInfo = this.state.releaseInfo;
      if (latestInfo && latestInfo.recent_releases) {
        const updatedList = latestInfo.recent_releases.map((item) =>
          item.version === version
            ? {
                ...item,
                release_notes: detailed.release_notes || item.release_notes,
                release_notes_zh: detailed.release_notes_zh || item.release_notes_zh,
                release_notes_en: detailed.release_notes_en || item.release_notes_en,
                published_at: detailed.published_at || item.published_at,
                html_url: detailed.html_url || item.html_url,
              }
            : item
        );
        this.setState({
          releaseInfo: { ...latestInfo, recent_releases: updatedList },
          loadingNotesVersion: this.state.loadingNotesVersion === version ? null : this.state.loadingNotesVersion,
        });
      }
    } catch (err) {
      console.error(`讀取歷史版本 ${version} 更新說明失敗:`, err);
      if (this.state.loadingNotesVersion === version) {
        this.setState({ loadingNotesVersion: null });
      }
    }
  }

  public async manualCheck(): Promise<void> {
    if (this.state.isManualChecking || this.state.updateStatus === 'downloading') {
      return;
    }

    const now = Date.now();
    if (now - this.lastManualCheckAt < MANUAL_CHECK_COOLDOWN_MS) {
      return;
    }

    this.lastManualCheckAt = now;
    this.setState({ isManualChecking: true });
    const startTime = Date.now();

    try {
      const ver = this.state.currentVersion || (await GetAppVersion());
      const info = (await CheckNewVersion(true)) as ReleaseInfo;
      this.setState({
        currentVersion: ver,
        releaseInfo: info,
        selectedVersion: info?.latest_version || '',
        loadingNotesVersion: null,
        isLoading: false,
      });
      window.dispatchEvent(new CustomEvent('wincmp_has_update', { detail: !!info?.has_update }));
    } catch (err) {
      console.error('檢查最新版本失敗:', err);
      (window as any).customAlert(`${t('檢查更新失敗')}: ${err}`);
    } finally {
      const elapsed = Date.now() - startTime;
      if (elapsed < 500) {
        await new Promise((resolve) => setTimeout(resolve, 500 - elapsed));
      }
      this.setState({ isManualChecking: false });
    }
  }

  public async startUpdate(): Promise<void> {
    const { releaseInfo, updateStatus } = this.state;
    if (!releaseInfo?.download_url || updateStatus === 'downloading') return;

    this.setState({
      updateStatus: 'downloading',
      downloadProgress: { percent: 0, currentMB: 0, totalMB: 0 },
      errorMessage: '',
    });

    try {
      await StartAutoUpdate(releaseInfo.download_url, releaseInfo.asset_type);
    } catch (err) {
      this.setState({
        updateStatus: 'error',
        errorMessage: String(err),
      });
    }
  }
}

export const updateStore = new UpdateStore();
