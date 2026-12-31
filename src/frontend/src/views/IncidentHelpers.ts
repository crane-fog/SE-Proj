import type {
  CommandReview,
  DiagnosticStep,
  ExecutionPhase,
  ExecutionStepStatusEnum,
  IncidentStatus,
  NodeHealthStatus,
  PlanStatus,
} from '../api/models';

export type BadgeTone = 'neutral' | 'blue' | 'green' | 'amber' | 'red' | 'purple';

export interface StatusMeta {
  label: string;
  shortLabel: string;
  tone: BadgeTone;
  description: string;
}

export const INCIDENT_STATUS_META: Record<IncidentStatus, StatusMeta> = {
  Open: {
    label: '待诊断',
    shortLabel: '待诊断',
    tone: 'blue',
    description: '已发现故障，等待开始诊断。',
  },
  Diagnosing: {
    label: '诊断中',
    shortLabel: '诊断中',
    tone: 'blue',
    description: 'AI 正在只读排查原因。',
  },
  PendingApproval: {
    label: '待审批',
    shortLabel: '待审批',
    tone: 'amber',
    description: '已给出修复方案，等你批准或提出修改意见。',
  },
  Executing: {
    label: '执行中',
    shortLabel: '执行中',
    tone: 'purple',
    description: '方案已批准，正在后台依次检查、执行和复核。',
  },
  Escalated: {
    label: '已升级',
    shortLabel: '已升级',
    tone: 'red',
    description: '需要人工处理：可以重新诊断、人工接手，或确认后结案。',
  },
  Resolved: {
    label: '已解决',
    shortLabel: '已解决',
    tone: 'green',
    description: '故障已恢复或已人工结案。',
  },
};

export const INCIDENT_STATUS_ORDER: IncidentStatus[] = [
  'PendingApproval',
  'Escalated',
  'Executing',
  'Diagnosing',
  'Open',
  'Resolved',
];

export const PLAN_STATUS_META: Record<PlanStatus, StatusMeta> = {
  Pending: {
    label: '待审批',
    shortLabel: '待审批',
    tone: 'amber',
    description: '待审批，请核对所有命令和安全检查结果后再决定。',
  },
  Approved: {
    label: '已批准',
    shortLabel: '已批准',
    tone: 'green',
    description: '方案已批准，等待执行。',
  },
  Rejected: {
    label: '已驳回',
    shortLabel: '已驳回',
    tone: 'red',
    description: '方案已驳回，正在按你的要求重新生成。',
  },
  Superseded: {
    label: '已替代',
    shortLabel: '已替代',
    tone: 'neutral',
    description: '已有新版本，本方案仅供历史查看。',
  },
};

export interface ExecutionPhaseMeta {
  label: string;
  tone: BadgeTone;
  inProgress: boolean;
  isIsolatedPhase: boolean;
  stageIndex: number; // 0: Queued, 1: PreChecking, 2: Running, 3: Verifying, 4: Finished
  summary: string;
}

export const EXECUTION_PHASE_META: Record<ExecutionPhase, ExecutionPhaseMeta> = {
  Queued: {
    label: '排队待执行',
    tone: 'blue',
    inProgress: true,
    isIsolatedPhase: false,
    stageIndex: 0,
    summary: '任务已排队，等待节点空闲后开始执行。',
  },
  PreChecking: {
    label: '执行前预检中',
    tone: 'blue',
    inProgress: true,
    isIsolatedPhase: false,
    stageIndex: 1,
    summary: '正在执行前检查：确认 SSH 可连且基线异常仍在。',
  },
  Running: {
    label: '命令执行中',
    tone: 'purple',
    inProgress: true,
    isIsolatedPhase: false,
    stageIndex: 2,
    summary: '正在逐步执行已批准的修复命令（出错即停，不会自动回滚）。',
  },
  Verifying: {
    label: '基线复查中',
    tone: 'blue',
    inProgress: true,
    isIsolatedPhase: false,
    stageIndex: 3,
    summary: '修复命令已执行完，正在按基线复查是否恢复正常。',
  },
  Completed: {
    label: '执行完成',
    tone: 'green',
    inProgress: false,
    isIsolatedPhase: false,
    stageIndex: 4,
    summary: '所有命令已执行成功。关联基线的已复查正常；未关联基线的请人工确认后结案。',
  },
  PreCheckAborted: {
    label: '预检中止',
    tone: 'amber',
    inProgress: false,
    isIsolatedPhase: false,
    stageIndex: 1,
    summary: '执行前检查未通过（可能已自行恢复或节点连不上），未执行任何命令。',
  },
  ExecutionAborted: {
    label: '执行中止',
    tone: 'amber',
    inProgress: false,
    isIsolatedPhase: false,
    stageIndex: 2,
    summary: '执行因前置条件不满足或任务状态变化而中止。',
  },
  PartialFailed: {
    label: '部分失败（已中止）',
    tone: 'red',
    inProgress: false,
    isIsolatedPhase: false,
    stageIndex: 2,
    summary: '某一步命令执行失败，已停止后续步骤（未自动回滚，节点未隔离），你可以重新诊断或人工结案。',
  },
  TimeoutUncertain: {
    label: '超时结果未知（隔离中）',
    tone: 'red',
    inProgress: true,
    isIsolatedPhase: true,
    stageIndex: 2,
    summary: '命令超时或断连，无法确认远端结果。为防重复执行已隔离节点，正在转入人工核查。',
  },
  ManualReview: {
    label: '待人工隔离核查',
    tone: 'red',
    inProgress: false,
    isIsolatedPhase: true,
    stageIndex: 2,
    summary: '有命令结果未知，节点处于隔离状态。请先到机器上确认命令已结束或未运行，再在下方提交核查结果解除隔离。',
  },
  UncertainClosed: {
    label: '隔离核查已关闭',
    tone: 'green',
    inProgress: false,
    isIsolatedPhase: false,
    stageIndex: 4,
    summary: '已完成核查并解除节点隔离，原任务不再继续执行。',
  },
  VerificationFailed: {
    label: '复查仍异常',
    tone: 'red',
    inProgress: false,
    isIsolatedPhase: false,
    stageIndex: 3,
    summary: '修复命令已执行完，但基线复查发现问题还没解决，已转人工处理。',
  },
  VerificationUncertain: {
    label: '复查失败',
    tone: 'amber',
    inProgress: false,
    isIsolatedPhase: false,
    stageIndex: 3,
    summary: '修复命令已执行完，但基线复查失败，无法确认是否恢复，请人工检查或重新诊断。',
  },
};

export const EXECUTION_STEP_STATUS_META: Record<
  ExecutionStepStatusEnum,
  { label: string; tone: BadgeTone }
> = {
  DispatchIntent: { label: '已记录，执行中', tone: 'blue' },
  Succeeded: { label: '执行成功', tone: 'green' },
  Failed: { label: '执行失败', tone: 'red' },
  Skipped: { label: '已跳过', tone: 'neutral' },
  Uncertain: { label: '结果未知', tone: 'red' },
};

export const NODE_HEALTH_META: Record<NodeHealthStatus, { label: string; tone: BadgeTone }> = {
  Online: { label: '在线', tone: 'green' },
  Offline: { label: '离线', tone: 'red' },
  Unknown: { label: '未知', tone: 'neutral' },
};

export const TOOL_NAME_META: Record<
  'search_memory' | 'exec_readonly_shell' | 'propose_remediation_plan',
  { label: string; tone: BadgeTone }
> = {
  search_memory: { label: '检索长期记忆', tone: 'purple' },
  exec_readonly_shell: { label: '只读 SSH 诊断', tone: 'blue' },
  propose_remediation_plan: { label: '提交修复计划', tone: 'amber' },
};

export function createIdempotencyKey(): string {
  return globalThis.crypto.randomUUID();
}

export function shortId(id?: string | null, length = 8): string {
  if (!id) return '—';
  return id.length > length ? id.slice(0, length) : id;
}

export function formatTimestamp(ms?: number | null): string {
  if (ms === undefined || ms === null || !Number.isFinite(ms)) return '—';
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(
    d.getHours(),
  )}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

export function formatTimeOnly(ms?: number | null): string {
  if (ms === undefined || ms === null || !Number.isFinite(ms)) return '—';
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

export function formatRelativeTime(ms?: number | null, nowMs = Date.now()): string {
  if (ms === undefined || ms === null || !Number.isFinite(ms)) return '—';
  const diffSec = Math.max(0, Math.floor((nowMs - ms) / 1000));
  if (diffSec < 5) return '刚刚';
  if (diffSec < 60) return `${diffSec} 秒前`;
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `${diffMin} 分钟前`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return `${diffHr} 小时前`;
  const diffDay = Math.floor(diffHr / 24);
  return `${diffDay} 天前`;
}

export function formatDuration(startMs?: number | null, endMs?: number | null): string {
  if (!startMs) return '—';
  const targetEnd = endMs ?? Date.now();
  const diffMs = Math.max(0, targetEnd - startMs);
  if (diffMs < 1000) return `${diffMs} ms`;
  const totalSec = Math.floor(diffMs / 1000);
  if (totalSec < 60) return `${totalSec} 秒`;
  const mins = Math.floor(totalSec / 60);
  const secs = totalSec % 60;
  return `${mins} 分 ${secs} 秒`;
}

export function formatValue(val: unknown): string {
  if (val === undefined) return '—';
  if (val === null) return 'null';
  if (typeof val === 'string') return val;
  if (typeof val === 'number' || typeof val === 'boolean') return String(val);
  try {
    return JSON.stringify(val);
  } catch {
    return String(val);
  }
}

const UUID_REGEX =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export function isValidUuid(value: string): boolean {
  return UUID_REGEX.test(value.trim());
}

export interface ParsedApiError {
  message: string;
  code?: number;
  reason?: string;
  isConflict: boolean;
  isForbidden: boolean;
  isNotFound: boolean;
}

export function parseApiError(err: unknown): ParsedApiError {
  const errObj = err as {
    message?: unknown;
    code?: unknown;
    status?: unknown;
    reason?: unknown;
    data?: { message?: unknown; reason?: unknown };
  } | null;

  const message =
    (typeof errObj?.data?.message === 'string' && errObj.data.message) ||
    (typeof errObj?.message === 'string' && errObj.message) ||
    (err instanceof Error ? err.message : String(err || '请求失败'));

  const code =
    typeof errObj?.code === 'number'
      ? errObj.code
      : typeof errObj?.status === 'number'
        ? errObj.status
        : undefined;

  const reason =
    (typeof errObj?.data?.reason === 'string' && errObj.data.reason) ||
    (typeof errObj?.reason === 'string' && errObj.reason) ||
    undefined;

  const conflictRegex =
    /版本|冲突|过时|过期|已变更|已失效|状态不匹配|version|conflict|stale|outdated|optimistic|mismatch/i;
  const forbiddenRegex = /权限不足|无权|未登录|仅.*可|forbidden|unauthorized|403/i;
  const notFoundRegex = /不存在|未找到|not found|404/i;

  const isConflict =
    code === 409 ||
    (reason !== undefined && conflictRegex.test(reason)) ||
    conflictRegex.test(message);

  const isForbidden = code === 403 || forbiddenRegex.test(message);
  const isNotFound = code === 404 || notFoundRegex.test(message);

  return {
    message,
    code,
    reason,
    isConflict,
    isForbidden,
    isNotFound,
  };
}

export interface PlanReviewEvidenceEntry {
  session_id: string;
  step_no: number;
  created_at: number;
  tool_call_id: string;
  redacted_output?: string;
  reviews: CommandReview[];
}

export function extractPlanReviewEvidence(
  steps: DiagnosticStep[],
): PlanReviewEvidenceEntry[] {
  const entries: PlanReviewEvidenceEntry[] = [];
  for (const step of steps) {
    if (!step.tool_calls || step.tool_calls.length === 0) continue;
    for (const tc of step.tool_calls) {
      if (tc.tool_name !== 'propose_remediation_plan') continue;
      if (!tc.command_reviews || tc.command_reviews.length === 0) continue;
      entries.push({
        session_id: step.session_id,
        step_no: step.step_no,
        created_at: step.created_at,
        tool_call_id: tc.tool_call_id,
        redacted_output: tc.redacted_output,
        reviews: tc.command_reviews,
      });
    }
  }
  return entries;
}

export function extractReadonlyEvidence(
  steps: DiagnosticStep[],
): Array<{
  session_id: string;
  step_no: number;
  tool_call_id: string;
  command: string;
  review: CommandReview;
  redacted_output?: string;
}> {
  const result: Array<{
    session_id: string;
    step_no: number;
    tool_call_id: string;
    command: string;
    review: CommandReview;
    redacted_output?: string;
  }> = [];
  for (const step of steps) {
    if (!step.tool_calls) continue;
    for (const tc of step.tool_calls) {
      if (tc.tool_name !== 'exec_readonly_shell') continue;
      const review = tc.command_reviews?.[0];
      if (!review) continue;
      result.push({
        session_id: step.session_id,
        step_no: step.step_no,
        tool_call_id: tc.tool_call_id,
        command: review.command,
        review,
        redacted_output: tc.redacted_output,
      });
    }
  }
  return result;
}
