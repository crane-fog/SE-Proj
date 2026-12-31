import type {
  DryRunReportStatusEnum,
  IncidentStatus,
  ManifestSummaryScheduleStatusEnum,
  ManifestSummaryStatusEnum,
  NodeHealthStatus,
} from '../api/models';

export function formatTime(ms?: number): string {
  if (ms === undefined || ms === null || !Number.isFinite(ms)) {
    return '—';
  }
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

export function formatShortTime(ms?: number): string {
  if (ms === undefined || ms === null || !Number.isFinite(ms)) {
    return '—';
  }
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

export function formatRelativeTime(ms?: number, now = Date.now()): string {
  if (ms === undefined || ms === null || !Number.isFinite(ms)) {
    return '尚未探测';
  }
  const diffSec = Math.max(0, Math.floor((now - ms) / 1000));
  if (diffSec < 5) return '刚刚';
  if (diffSec < 60) return `${diffSec} 秒前`;
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `${diffMin} 分钟前`;
  const diffHour = Math.floor(diffMin / 60);
  if (diffHour < 24) return `${diffHour} 小时前`;
  const diffDay = Math.floor(diffHour / 24);
  return `${diffDay} 天前`;
}

export function shortId(id?: string): string {
  if (!id) return '—';
  return id.length > 8 ? id.slice(0, 8) : id;
}

export function formatJsonValue(value: unknown): string {
  if (value === null) return 'null';
  if (value === undefined) return '—';
  if (typeof value === 'string') return value;
  if (typeof value === 'number' || typeof value === 'boolean') {
    return String(value);
  }
  try {
    return JSON.stringify(value);
  } catch {
    return String(value);
  }
}

export function toStringList(
  value: Iterable<string> | Array<string> | Set<string> | undefined | null,
): string[] {
  if (!value) return [];
  if (Array.isArray(value)) return value;
  return Array.from(value);
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '0 B';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

export function nodeHealthMeta(
  status: NodeHealthStatus,
  mismatch: boolean,
): { label: string; badgeClass: string; dotClass: string } {
  if (mismatch) {
    return {
      label: '指纹变化 已阻断',
      badgeClass: 'danger',
      dotClass: 'red',
    };
  }
  switch (status) {
    case 'Online':
      return { label: '在线', badgeClass: 'success', dotClass: 'green' };
    case 'Offline':
      return { label: '离线', badgeClass: 'danger', dotClass: 'red' };
    default:
      return { label: '待探测', badgeClass: 'neutral', dotClass: 'slate' };
  }
}

export function incidentStatusMeta(status: IncidentStatus): {
  label: string;
  badgeClass: string;
} {
  switch (status) {
    case 'Open':
      return { label: '已发现', badgeClass: 'info' };
    case 'Diagnosing':
      return { label: '诊断中', badgeClass: 'purple' };
    case 'PendingApproval':
      return { label: '待审批', badgeClass: 'warning' };
    case 'Executing':
      return { label: '执行中', badgeClass: 'info' };
    case 'Escalated':
      return { label: '已升级', badgeClass: 'danger' };
    case 'Resolved':
      return { label: '已解决', badgeClass: 'success' };
  }
}

export function manifestStatusMeta(status: ManifestSummaryStatusEnum): {
  label: string;
  badgeClass: string;
} {
  switch (status) {
    case 'Active':
      return { label: '已激活', badgeClass: 'success' };
    case 'Draft':
      return { label: '草稿', badgeClass: 'warning' };
    case 'Suspended':
      return { label: '已暂停', badgeClass: 'neutral' };
    case 'Deleted':
      return { label: '已删除', badgeClass: 'danger' };
  }
}

export function scheduleStatusMeta(
  status: ManifestSummaryScheduleStatusEnum,
): { label: string; badgeClass: string } {
  switch (status) {
    case 'Ready':
      return { label: '调度就绪', badgeClass: 'success' };
    case 'Pending':
      return { label: '调度注册中', badgeClass: 'info' };
    case 'Failed':
      return { label: '调度失败', badgeClass: 'danger' };
    case 'Stopped':
      return { label: '已停止', badgeClass: 'neutral' };
  }
}

export function dryRunStatusMeta(status: DryRunReportStatusEnum): {
  label: string;
  badgeClass: string;
} {
  switch (status) {
    case 'Succeeded':
      return { label: '采集成功', badgeClass: 'success' };
    case 'Timeout':
      return { label: '探测超时', badgeClass: 'warning' };
    case 'Failed':
      return { label: '采集失败', badgeClass: 'danger' };
  }
}
