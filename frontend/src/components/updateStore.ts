import { CheckNewVersion, GetAppVersion, StartAutoUpdate } from '../../wailsjs/go/main/App';
import { EventsOn } from '../../wailsjs/runtime/runtime';
import { t } from '../i18n';

export interface ReleaseInfo {
  has_update: boolean;
  latest_version: string;
  release_notes: string;
  release_notes_zh: string;
  release_notes_en: string;
  published_at: string;
  download_url: string;
  asset_type: string;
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
    EventsOn('update_progress', (data: any) => {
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
      this.setState({ releaseInfo, isLoading: false });
      window.dispatchEvent(new CustomEvent('wincmp_has_update', { detail: !!releaseInfo?.has_update }));
    } catch (err) {
      console.error('靜默同步版本資訊失敗:', err);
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
