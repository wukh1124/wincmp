import { GetDetailedResources, RefreshDetailedResources } from '../../wailsjs/go/main/App';

export interface ProcessResource {
  cpu: number;
  ram: number;
}

export interface ServiceResource {
  name: string;
  cpu: number;
  ram: number;
  pids: number[];
}

export interface DetailedResources {
  systemCpu: number;
  core: ProcessResource;
  web: ProcessResource;
  services: Record<string, ServiceResource>;
}

export interface ResourceState {
  data: DetailedResources | null;
  loading: boolean;
  error: string | null;
  isRefreshing: boolean;
}

type ResourceListener = (state: ResourceState) => void;

// 手動「手動整理」前端冷卻防抖時間（ms）
const MANUAL_REFRESH_COOLDOWN_MS = 1500;

class ResourceStore {
  private state: ResourceState = {
    data: null,
    loading: true,
    error: null,
    isRefreshing: false,
  };

  private listeners: Set<ResourceListener> = new Set();
  private lastManualRefreshAt = 0;
  private inFlightSilent: Promise<void> | null = null;

  private setState(patch: Partial<ResourceState>) {
    this.state = { ...this.state, ...patch };
    this.listeners.forEach((fn) => fn(this.state));
  }

  public getState(): ResourceState {
    return this.state;
  }

  public subscribe(listener: ResourceListener): () => void {
    this.listeners.add(listener);
    listener(this.state);
    return () => {
      this.listeners.delete(listener);
    };
  }

  // 靜默取得資源（進入頁面與定時輪詢共用，不觸發按鈕動畫）
  public async fetchSilent(): Promise<void> {
    if (this.inFlightSilent) {
      return this.inFlightSilent;
    }

    if (this.state.data === null && !this.state.loading) {
      this.setState({ loading: true });
    }

    this.inFlightSilent = (async () => {
      try {
        const res = await GetDetailedResources();
        if (res) {
          this.setState({
            data: res as DetailedResources,
            error: null,
            loading: false,
          });
        } else {
          this.setState({ loading: false });
        }
      } catch (err: any) {
        console.error('獲取資源監控明細失敗:', err);
        this.setState({
          error: String(err),
          loading: false,
        });
      } finally {
        this.inFlightSilent = null;
      }
    })();

    return this.inFlightSilent;
  }

  // 手動強制穿透快取刷新（含冷卻防抖與按鈕動畫）
  public async manualRefresh(): Promise<void> {
    if (this.state.isRefreshing) {
      return;
    }

    const now = Date.now();
    if (now - this.lastManualRefreshAt < MANUAL_REFRESH_COOLDOWN_MS) {
      return;
    }

    this.lastManualRefreshAt = now;
    this.setState({ isRefreshing: true });
    const startTime = Date.now();

    try {
      const res = await RefreshDetailedResources();
      if (res) {
        this.setState({
          data: res as DetailedResources,
          error: null,
          loading: false,
        });
      }
    } catch (err: any) {
      console.error('手動刷新資源監控明細失敗:', err);
      this.setState({
        error: String(err),
        loading: false,
      });
    } finally {
      const elapsed = Date.now() - startTime;
      if (elapsed < 350) {
        await new Promise((resolve) => setTimeout(resolve, 350 - elapsed));
      }
      this.setState({ isRefreshing: false });
    }
  }
}

export const resourceStore = new ResourceStore();
