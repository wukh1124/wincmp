export interface DependencyItem {
  version: string;
  url: string;
  sha256?: string;
  license?: string;
  homepage?: string;
  source_url?: string;
}

export type DependencyConfig = Record<string, DependencyItem | undefined>;

export interface UpdatableDependency {
  key: string;
  label: string;
  installedVersion: string;
  latestVersion: string;
}

const CORE_DISPLAY_LABELS: Record<string, string> = {
  caddy: 'Caddy',
  mariadb: 'MariaDB',
  redis: 'Redis',
  mailpit: 'Mailpit',
  node: 'Node.js',
  composer: 'Composer',
  heidisql: 'HeidiSQL',
};

export function compareVersions(v1: string, v2: string): number {
  if (!v1) return -1;
  if (!v2) return 1;
  const clean = (v: string) => v.replace(/^v/, '').split('-')[0];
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

export function getInstalledDependencyVersion(
  key: string,
  scanResult: any,
  depConfig?: DependencyConfig | null
): string {
  if (!scanResult) return '';
  if (key === 'caddy') return scanResult.CaddyList?.[0]?.Version || '';
  if (key === 'mariadb') return scanResult.MariaDBList?.[0]?.Version || '';
  if (key === 'redis') return scanResult.RedisList?.[0]?.Version || '';
  if (key === 'composer') return scanResult.ComposerList?.[0]?.Version || '';
  if (key === 'heidisql') return scanResult.HeidiSQLList?.[0]?.Version || '';
  if (key === 'node') return scanResult.NodeList?.[0]?.Version || '';
  if (key === 'mailpit') return scanResult.MailpitList?.[0]?.Version || '';
  if (key.startsWith('php_redis_')) {
    const verSuffix = key.replace('php_redis_', '');
    const majorMin = verSuffix.replace(/(\d)(\d)/, '$1.$2');
    const phpInfo = scanResult.PHPList?.find((p: any) => p.MajorMin === majorMin);
    if (!phpInfo) return 'PHP_NOT_INSTALLED';
    const hasRedis = phpInfo.Extensions?.some((ext: string) => ext.toLowerCase() === 'php_redis.dll');
    return hasRedis ? (depConfig?.[key]?.version || 'installed') : '';
  }
  if (key.startsWith('php_')) {
    const verSuffix = key.replace('php_', '');
    const majorMin = verSuffix.replace(/(\d)(\d)/, '$1.$2');
    return scanResult.PHPList?.find((p: any) => p.MajorMin === majorMin)?.Version || '';
  }
  if (key.startsWith('php') && !key.startsWith('php_redis')) {
    const majorMin = key.replace('php', '').replace(/(\d)(\d)/, '$1.$2');
    return scanResult.PHPList?.find((p: any) => p.MajorMin === majorMin)?.Version || '';
  }
  return '';
}

export function getDependencyDisplayLabel(key: string): string {
  if (CORE_DISPLAY_LABELS[key]) return CORE_DISPLAY_LABELS[key];
  if (key.startsWith('php') && !key.startsWith('php_redis')) {
    const majorMin = key.replace(/^php_?/, '').replace(/(\d)(\d)/, '$1.$2');
    return `PHP ${majorMin}`;
  }
  return key;
}

// 僅回傳本機已安裝且遠端目錄有較新版本的依賴，避免未安裝項目造成雜訊
export function getUpdatableDependencies(
  depConfig: DependencyConfig | null,
  scanResult: any
): UpdatableDependency[] {
  if (!depConfig || !scanResult) return [];

  const updatable: UpdatableDependency[] = [];
  for (const [key, item] of Object.entries(depConfig)) {
    if (!item?.version) continue;
    if (key === 'cacert' || key.startsWith('php_redis_')) continue;

    const installedVersion = getInstalledDependencyVersion(key, scanResult, depConfig);
    if (!installedVersion || installedVersion === 'PHP_NOT_INSTALLED') continue;

    if (compareVersions(installedVersion, item.version) < 0) {
      updatable.push({
        key,
        label: getDependencyDisplayLabel(key),
        installedVersion,
        latestVersion: item.version,
      });
    }
  }

  // PHP 分支置前並由新到舊排序，其餘維持固定易讀順序
  const coreOrder = ['caddy', 'mariadb', 'redis', 'mailpit', 'node', 'composer', 'heidisql'];
  updatable.sort((a, b) => {
    const aIsPhp = a.key.startsWith('php');
    const bIsPhp = b.key.startsWith('php');
    if (aIsPhp && bIsPhp) return compareVersions(b.latestVersion, a.latestVersion);
    if (aIsPhp !== bIsPhp) return aIsPhp ? -1 : 1;
    const ai = coreOrder.indexOf(a.key);
    const bi = coreOrder.indexOf(b.key);
    if (ai !== -1 && bi !== -1) return ai - bi;
    return a.label.localeCompare(b.label);
  });

  return updatable;
}
