<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { AlertCircle, AlertTriangle, ArrowLeft, ArrowRight, Check, CheckCircle2, Copy, ExternalLink, Lock, RefreshCw, Server, ShieldAlert } from 'lucide-vue-next';
import { get, post } from '../api/client';
import type {
  ApprovalReceipt,
  DiagnosticStep,
  Execution,
  ExecutionReviewHistory,
  ExecutionReviewReceipt,
  IncidentAction,
  IncidentDetail,
  IncidentStatus,
  IncidentSummary,
  NodeSummary,
  PlanDetail,
  RejectionReceipt,
  ResolutionReceipt,
} from '../api/models';
import {
  INCIDENT_STATUS_META,
  NODE_HEALTH_META,
  formatRelativeTime,
  formatTimeOnly,
  formatTimestamp,
  formatValue,
  parseApiError,
  shortId,
} from './IncidentHelpers';
import IncidentListPanel, { type QuickTab } from './IncidentListPanel.vue';
import IncidentMemorySection from './IncidentMemorySection.vue';
import IncidentPlanPanel from './IncidentPlanPanel.vue';
import IncidentExecutionPanel from './IncidentExecutionPanel.vue';
import IncidentReviewPanel from './IncidentReviewPanel.vue';
import IncidentTracePanel from './IncidentTracePanel.vue';
import IncidentResolveModal from './IncidentResolveModal.vue';

const POLL_INTERVAL_MS = 2000;
const VALID_STATUSES: ReadonlySet<string> = new Set<IncidentStatus>([
  'Open',
  'Diagnosing',
  'PendingApproval',
  'Executing',
  'Escalated',
  'Resolved',
]);

const route = useRoute();
const router = useRouter();

function queryStringParam(val: unknown): string {
  if (Array.isArray(val)) return typeof val[0] === 'string' ? val[0] : '';
  return typeof val === 'string' ? val : '';
}

const initialStatusParam = queryStringParam(route.query.status);
const initialNodeParam = queryStringParam(route.query.node_id);
const initialIncidentParam = queryStringParam(route.query.incident_id);

// Nodes & Incidents list state
const nodes = ref<NodeSummary[]>([]);
const incidents = ref<IncidentSummary[]>([]);
const listLoading = ref(false);
const listError = ref<string | null>(null);

// Filters (hydrated synchronously from route query to prevent double-fetch on mount)
const statusFilter = ref<IncidentStatus | ''>(
  VALID_STATUSES.has(initialStatusParam)
    ? (initialStatusParam as IncidentStatus)
    : '',
);
const nodeFilter = ref(initialNodeParam);
const searchQuery = ref('');
const quickTab = ref<QuickTab>('all');

// Selected incident & detail resources
const selectedIncidentId = ref<string | null>(initialIncidentParam || null);
const detail = ref<IncidentDetail | null>(null);
const detailLoading = ref(false);
const detailError = ref<string | null>(null);

const traceSteps = ref<DiagnosticStep[]>([]);
const traceLoading = ref(false);
const traceError = ref<string | null>(null);

const currentPlan = ref<PlanDetail | null>(null);
const planLoading = ref(false);
const planError = ref<string | null>(null);

const execution = ref<Execution | null>(null);
const executionPlan = ref<PlanDetail | null>(null);
const executionLoading = ref(false);
const executionError = ref<string | null>(null);
const isolatedIncidentId = ref<string | null>(null);
const isolatedExecIncidentCache = new Map<string, string>();

const reviewHistory = ref<ExecutionReviewHistory | null>(null);
const reviewLoading = ref(false);
const reviewError = ref<string | null>(null);
const reviewForbidden = ref(false);

// Incident lifecycle action states
const pendingConfirmAction = ref<'takeover' | 'rediagnose' | null>(null);
const actionSubmitting = ref(false);
const actionBanner = ref<{
  tone: 'success' | 'warn' | 'danger';
  title: string;
  message: string;
  isConflict?: boolean;
} | null>(null);
const resolveModalOpen = ref(false);
const copiedIdKey = ref<string | null>(null);

// Mobile panel switcher (list vs detail on narrow viewports)
const mobileShowList = ref(false);

// Auto-refresh & lifecycle guards
const autoRefresh = ref(true);
const lastSyncedAt = ref<number | null>(null);
const nowMs = ref(Date.now());
const manualRefreshing = ref(false);

let disposed = false;
let pollTimer: number | null = null;
let clockTimer: number | null = null;
let pollInFlight = false;
let pollCount = 0;
let detailRequestSeq = 0;
let listRequestSeq = 0;

const nodeMap = computed(() => {
  const map = new Map<string, NodeSummary>();
  for (const n of nodes.value) {
    map.set(n.node_id, n);
  }
  return map;
});

const selectedNode = computed(() =>
  detail.value ? nodeMap.value.get(detail.value.node_id) ?? null : null,
);

const selectedNodeName = computed(() => {
  if (!detail.value) return '';
  return (
    selectedNode.value?.name ?? `节点 ${shortId(detail.value.node_id)}`
  );
});

const hasBaseline = computed(() => Boolean(detail.value?.manifest_id));

const isNodeIsolated = computed(
  () => execution.value?.node_isolated === true,
);

const isIsolatedByThisExecution = computed(() => {
  if (!execution.value || !execution.value.node_isolated) return false;
  if (!execution.value.isolated_execution_id) {
    return (
      execution.value.phase === 'ManualReview' ||
      execution.value.phase === 'TimeoutUncertain'
    );
  }
  return execution.value.isolated_execution_id === execution.value.execution_id;
});

const shouldShowPlanPanel = computed(() =>
  Boolean(detail.value?.current_plan || currentPlan.value || planError.value),
);

const shouldShowExecutionPanel = computed(() =>
  Boolean(
    detail.value?.execution_id ||
      currentPlan.value?.execution_id ||
      execution.value ||
      executionError.value,
  ),
);

const shouldShowReviewPanel = computed(() => {
  if (!execution.value) return false;
  if (
    execution.value.phase === 'ManualReview' ||
    execution.value.phase === 'TimeoutUncertain' ||
    execution.value.phase === 'UncertainClosed'
  ) {
    return true;
  }
  if (isIsolatedByThisExecution.value) return true;
  if (reviewHistory.value && reviewHistory.value.items.length > 0) return true;
  return false;
});

const canTakeover = computed(() => {
  if (!detail.value) return false;
  return (
    detail.value.status === 'Open' ||
    detail.value.status === 'Diagnosing' ||
    detail.value.status === 'PendingApproval'
  );
});

const isEscalated = computed(() => detail.value?.status === 'Escalated');

const suggestedResolveProbeId = computed(
  () =>
    reviewHistory.value?.latest_probe_id ||
    execution.value?.verification?.probe_id ||
    detail.value?.latest_observation?.probe_id ||
    undefined,
);

// Header KPIs computed from live incident list
const kpis = computed(() => {
  let pending = 0;
  let executing = 0;
  let escalated = 0;
  let active = 0;
  for (const item of incidents.value) {
    if (item.status === 'PendingApproval') pending += 1;
    if (item.status === 'Executing') executing += 1;
    if (item.status === 'Escalated') escalated += 1;
    if (item.status !== 'Resolved') active += 1;
  }
  return {
    total: incidents.value.length,
    pending,
    executing,
    escalated,
    active,
  };
});

async function loadNodes() {
  try {
    const res = await get<{ items: NodeSummary[] }>('/nodes');
    if (disposed) return;
    nodes.value = Array.isArray(res?.items) ? res.items : [];
  } catch {
    // Non-fatal: incidents view degrades gracefully to short node UUIDs
  }
}

async function loadIncidents(background = false) {
  const seq = ++listRequestSeq;
  if (!background) {
    listLoading.value = true;
    listError.value = null;
  }

  const query: Record<string, unknown> = {};
  if (nodeFilter.value) query.node_id = nodeFilter.value;
  if (statusFilter.value) query.status = statusFilter.value;

  try {
    const res = await get<{ items: IncidentSummary[] }>(
      '/incidents',
      Object.keys(query).length > 0 ? query : undefined,
    );
    if (disposed || seq !== listRequestSeq) return;
    incidents.value = Array.isArray(res?.items) ? res.items : [];
    listError.value = null;

    // Auto-select highest-priority incident if none selected yet
    if (!selectedIncidentId.value && incidents.value.length > 0) {
      const priorityPick =
        incidents.value.find((i) => i.status === 'PendingApproval') ??
        incidents.value.find((i) => i.status === 'Escalated') ??
        incidents.value.find((i) => i.status !== 'Resolved') ??
        incidents.value[0];
      if (priorityPick) {
        selectIncident(priorityPick.incident_id, true);
      }
    }
  } catch (err) {
    if (disposed || seq !== listRequestSeq) return;
    if (!background || incidents.value.length === 0) {
      listError.value = parseApiError(err).message;
    }
  } finally {
    if (!disposed && seq === listRequestSeq && !background) {
      listLoading.value = false;
    }
  }
}

function resetDetailResources() {
  detail.value = null;
  detailError.value = null;
  traceSteps.value = [];
  traceError.value = null;
  currentPlan.value = null;
  planError.value = null;
  execution.value = null;
  executionPlan.value = null;
  executionError.value = null;
  isolatedIncidentId.value = null;
  reviewHistory.value = null;
  reviewError.value = null;
  reviewForbidden.value = false;
  pendingConfirmAction.value = null;
  actionBanner.value = null;
  resolveModalOpen.value = false;
}

async function loadTraceOnly(incidentId: string, seq: number, background: boolean) {
  if (!background) {
    traceLoading.value = true;
    traceError.value = null;
  }
  try {
    const res = await get<{ items: DiagnosticStep[] }>('/incidents/trace', {
      incident_id: incidentId,
    });
    if (disposed || seq !== detailRequestSeq) return;
    traceSteps.value = Array.isArray(res?.items) ? res.items : [];
    traceError.value = null;
  } catch (err) {
    if (disposed || seq !== detailRequestSeq) return;
    if (!background || traceSteps.value.length === 0) {
      traceError.value = parseApiError(err).message;
    }
  } finally {
    if (!disposed && seq === detailRequestSeq && !background) {
      traceLoading.value = false;
    }
  }
}

async function loadPlanOnly(
  planId: string,
  seq: number,
  background: boolean,
): Promise<PlanDetail | null> {
  if (!background) {
    planLoading.value = true;
    planError.value = null;
  }
  try {
    const data = await get<PlanDetail>('/plans/detail', { plan_id: planId });
    if (disposed || seq !== detailRequestSeq) return null;
    currentPlan.value = data;
    planError.value = null;
    return data;
  } catch (err) {
    if (disposed || seq !== detailRequestSeq) return null;
    if (!background || !currentPlan.value) {
      planError.value = parseApiError(err).message;
    }
    return null;
  } finally {
    if (!disposed && seq === detailRequestSeq && !background) {
      planLoading.value = false;
    }
  }
}

async function loadReviewOnly(
  executionId: string,
  seq: number,
  background: boolean,
) {
  if (!background) {
    reviewLoading.value = true;
    reviewError.value = null;
  }
  try {
    const data = await get<ExecutionReviewHistory>('/executions/review', {
      execution_id: executionId,
    });
    if (disposed || seq !== detailRequestSeq) return;
    reviewHistory.value = data;
    reviewError.value = null;
    reviewForbidden.value = false;
  } catch (err) {
    if (disposed || seq !== detailRequestSeq) return;
    const parsed = parseApiError(err);
    if (parsed.isForbidden) {
      reviewForbidden.value = true;
      reviewError.value = null;
    } else if (!background || !reviewHistory.value) {
      reviewError.value = parsed.message;
    }
  } finally {
    if (!disposed && seq === detailRequestSeq && !background) {
      reviewLoading.value = false;
    }
  }
}

async function resolveIsolatedExecutionIncident(
  isolatedExecId: string,
  seq: number,
) {
  const cached = isolatedExecIncidentCache.get(isolatedExecId);
  if (cached) {
    if (!disposed && seq === detailRequestSeq) {
      isolatedIncidentId.value = cached;
    }
    return;
  }
  try {
    const isoExec = await get<Execution>('/executions/detail', {
      execution_id: isolatedExecId,
    });
    if (isoExec?.incident_id) {
      isolatedExecIncidentCache.set(isolatedExecId, isoExec.incident_id);
      if (!disposed && seq === detailRequestSeq) {
        isolatedIncidentId.value = isoExec.incident_id;
      }
    }
  } catch {
    // Non-fatal helper lookup
  }
}

async function loadExecutionBundle(
  executionId: string,
  seq: number,
  background: boolean,
) {
  if (!background) {
    executionLoading.value = true;
    executionError.value = null;
  }
  try {
    const execData = await get<Execution>('/executions/detail', {
      execution_id: executionId,
    });
    if (disposed || seq !== detailRequestSeq) return;
    execution.value = execData;
    executionError.value = null;

    // Resolve plan associated with this execution so steps display exact commands
    if (execData.plan_id) {
      if (currentPlan.value?.plan_id === execData.plan_id) {
        executionPlan.value = currentPlan.value;
      } else if (executionPlan.value?.plan_id !== execData.plan_id) {
        try {
          const pData = await get<PlanDetail>('/plans/detail', {
            plan_id: execData.plan_id,
          });
          if (!disposed && seq === detailRequestSeq) {
            executionPlan.value = pData;
          }
        } catch {
          // Non-fatal: execution steps still render without command text
        }
      }
    }

    // Cross-execution isolation lookup
    if (
      execData.node_isolated &&
      execData.isolated_execution_id &&
      execData.isolated_execution_id !== execData.execution_id
    ) {
      void resolveIsolatedExecutionIncident(
        execData.isolated_execution_id,
        seq,
      );
    } else {
      isolatedIncidentId.value = null;
    }

    // Load review history when relevant
    const needsReview =
      execData.phase === 'ManualReview' ||
      execData.phase === 'TimeoutUncertain' ||
      execData.phase === 'UncertainClosed' ||
      (execData.node_isolated &&
        (!execData.isolated_execution_id ||
          execData.isolated_execution_id === execData.execution_id));

    if (needsReview) {
      await loadReviewOnly(execData.execution_id, seq, background);
    } else {
      reviewHistory.value = null;
      reviewError.value = null;
      reviewForbidden.value = false;
    }
  } catch (err) {
    if (disposed || seq !== detailRequestSeq) return;
    if (!background || !execution.value) {
      executionError.value = parseApiError(err).message;
    }
  } finally {
    if (!disposed && seq === detailRequestSeq && !background) {
      executionLoading.value = false;
    }
  }
}

async function loadSelectedIncident(
  incidentId: string,
  background = false,
) {
  const seq = background ? detailRequestSeq : ++detailRequestSeq;
  if (!background) {
    detailLoading.value = true;
    detailError.value = null;
  }

  // Fetch incident detail + trace concurrently
  const detailPromise = get<IncidentDetail>('/incidents/detail', {
    incident_id: incidentId,
  });
  const tracePromise = loadTraceOnly(incidentId, seq, background);

  let fetchedDetail: IncidentDetail | null = null;
  try {
    fetchedDetail = await detailPromise;
    if (disposed || seq !== detailRequestSeq) return;
    detail.value = fetchedDetail;
    detailError.value = null;
  } catch (err) {
    if (disposed || seq !== detailRequestSeq) return;
    if (!background || !detail.value) {
      detailError.value = parseApiError(err).message;
    }
  } finally {
    if (!disposed && seq === detailRequestSeq && !background) {
      detailLoading.value = false;
    }
  }

  if (!fetchedDetail || disposed || seq !== detailRequestSeq) {
    await tracePromise;
    return;
  }

  const planId = fetchedDetail.current_plan?.plan_id;
  const planPromise: Promise<PlanDetail | null> = planId
    ? loadPlanOnly(planId, seq, background)
    : Promise.resolve(null);

  if (!planId) {
    currentPlan.value = null;
    planError.value = null;
  }

  const execPromise = fetchedDetail.execution_id
    ? loadExecutionBundle(fetchedDetail.execution_id, seq, background)
    : Promise.resolve();

  const [loadedPlan] = await Promise.all([
    planPromise,
    tracePromise,
    execPromise,
  ]);
  if (disposed || seq !== detailRequestSeq) return;

  // Fallback: if execution_id is only on PlanDetail and not yet on IncidentDetail
  const fallbackExecId =
    !fetchedDetail.execution_id && loadedPlan?.execution_id
      ? loadedPlan.execution_id
      : undefined;
  if (fallbackExecId) {
    await loadExecutionBundle(fallbackExecId, seq, background);
  } else if (!fetchedDetail.execution_id) {
    execution.value = null;
    executionPlan.value = null;
    executionError.value = null;
    reviewHistory.value = null;
    reviewError.value = null;
    reviewForbidden.value = false;
    isolatedIncidentId.value = null;
  } else if (
    execution.value &&
    currentPlan.value &&
    execution.value.plan_id === currentPlan.value.plan_id
  ) {
    executionPlan.value = currentPlan.value;
  }
}

function syncRouteQuery(incidentId: string | null) {
  const nextQuery: Record<string, string> = {};
  if (incidentId) nextQuery.incident_id = incidentId;
  if (nodeFilter.value) nextQuery.node_id = nodeFilter.value;
  if (statusFilter.value) nextQuery.status = statusFilter.value;

  const currInc = queryStringParam(route.query.incident_id);
  const currNode = queryStringParam(route.query.node_id);
  const currStatus = queryStringParam(route.query.status);

  if (
    currInc === (nextQuery.incident_id ?? '') &&
    currNode === (nextQuery.node_id ?? '') &&
    currStatus === (nextQuery.status ?? '')
  ) {
    return;
  }
  void router.replace({ path: '/incidents', query: nextQuery });
}

function selectIncident(incidentId: string, skipMobileSwitch = false) {
  if (selectedIncidentId.value === incidentId && detail.value?.incident_id === incidentId) {
    if (!skipMobileSwitch) mobileShowList.value = false;
    return;
  }
  selectedIncidentId.value = incidentId;
  if (!skipMobileSwitch) mobileShowList.value = false;
  resetDetailResources();
  syncRouteQuery(incidentId);
  void loadSelectedIncident(incidentId, false);
}

// Polling scheduler — chained setTimeout prevents request pileup
function clearPollTimer() {
  if (pollTimer !== null) {
    window.clearTimeout(pollTimer);
    pollTimer = null;
  }
}

function scheduleNextPoll() {
  clearPollTimer();
  if (disposed || !autoRefresh.value) return;
  pollTimer = window.setTimeout(() => {
    void runPollCycle();
  }, POLL_INTERVAL_MS);
}

async function runPollCycle(isManual = false) {
  if (disposed) return;
  if (pollInFlight && !isManual) {
    scheduleNextPoll();
    return;
  }
  pollInFlight = true;
  if (isManual) manualRefreshing.value = true;

  try {
    pollCount += 1;
    const tasks: Promise<unknown>[] = [loadIncidents(true)];
    if (isManual || pollCount % 5 === 0) {
      tasks.push(loadNodes());
    }
    if (selectedIncidentId.value) {
      tasks.push(loadSelectedIncident(selectedIncidentId.value, true));
    }
    await Promise.all(tasks);
    if (!disposed) {
      const now = Date.now();
      lastSyncedAt.value = now;
      nowMs.value = now;
    }
  } finally {
    pollInFlight = false;
    if (isManual) manualRefreshing.value = false;
    if (!disposed) scheduleNextPoll();
  }
}

function toggleAutoRefresh() {
  autoRefresh.value = !autoRefresh.value;
  if (autoRefresh.value) {
    void runPollCycle(false);
  } else {
    clearPollTimer();
  }
}

function refreshAllNow() {
  clearPollTimer();
  void runPollCycle(true);
}

function clearFilters() {
  statusFilter.value = '';
  nodeFilter.value = '';
  searchQuery.value = '';
  quickTab.value = 'all';
}

function notifyNavRefresh() {
  window.dispatchEvent(new Event('nav:refresh'));
}

// Lifecycle actions: takeover, rediagnose, resolve, chat
async function confirmIncidentAction(kind: 'takeover' | 'rediagnose') {
  if (!detail.value || actionSubmitting.value) return;
  actionSubmitting.value = true;
  actionBanner.value = null;

  const payload: IncidentAction = {
    incident_id: detail.value.incident_id,
    version: detail.value.version,
  };

  const endpoint =
    kind === 'takeover' ? '/incidents/takeover' : '/incidents/rediagnose';

  try {
    const updated = await post<IncidentSummary>(endpoint, payload);
    pendingConfirmAction.value = null;
    actionBanner.value = {
      tone: 'success',
      title: kind === 'takeover' ? '已人工接手' : '已重新排队诊断',
      message:
        kind === 'takeover'
          ? `已人工接手故障 #${shortId(updated.incident_id)}（v${updated.version}），待执行的自动诊断已取消。`
          : `故障 #${shortId(updated.incident_id)}（v${updated.version}）已重新排队，等待诊断。`,
    };
    notifyNavRefresh();
    await runPollCycle(true);
  } catch (err) {
    const parsed = parseApiError(err);
    pendingConfirmAction.value = null;
    actionBanner.value = {
      tone: parsed.isConflict ? 'warn' : 'danger',
      title: parsed.isConflict
        ? '版本或状态冲突'
        : kind === 'takeover'
          ? '人工接手失败'
          : '重新诊断失败',
      message: parsed.message,
      isConflict: parsed.isConflict,
    };
    if (parsed.isConflict || parsed.code === 400) {
      void runPollCycle(false);
    }
  } finally {
    actionSubmitting.value = false;
  }
}

function handlePlanApproved(receipt: ApprovalReceipt) {
  actionBanner.value = {
    tone: 'success',
    title: '计划已批准并进入执行',
    message: `修复任务 #${shortId(receipt.execution_id)} 已进入队列，等待执行。`,
  };
  notifyNavRefresh();
  void runPollCycle(true);
}

function handlePlanRejected(receipt: RejectionReceipt) {
  actionBanner.value = {
    tone: 'warn',
    title: '计划已驳回',
    message: `已驳回方案 v${receipt.version}，AI 正按你的要求重新生成。`,
  };
  notifyNavRefresh();
  void runPollCycle(true);
}

function handleReviewSubmitted(receipt: ExecutionReviewReceipt) {
  actionBanner.value = {
    tone: receipt.isolated ? 'warn' : 'success',
    title: receipt.isolated ? '核查记录已保存（仍隔离）' : '节点隔离已解除',
    message: receipt.isolated
      ? `核查记录 #${shortId(receipt.review_id)} 已保存，请补充解除隔离所需信息后再提交。`
      : `节点隔离已解除，故障当前状态为「${
          INCIDENT_STATUS_META[receipt.incident_status]?.label ??
          receipt.incident_status
        }」。`,
  };
  notifyNavRefresh();
  void runPollCycle(true);
}

function handleIncidentResolved(receipt: ResolutionReceipt) {
  resolveModalOpen.value = false;
  actionBanner.value = {
    tone: 'success',
    title: '人工结案成功',
    message: `故障 #${shortId(receipt.incident_id)} 已结案（v${receipt.version}）。如果你填写了修复步骤，系统会在后台整理成待审核的记忆草案。`,
  };
  notifyNavRefresh();
  void runPollCycle(true);
}

function openChatForIncident() {
  if (!detail.value) return;
  void router.push({
    path: '/chat',
    query: { incident_id: detail.value.incident_id },
  });
}

function openChatGlobalOrNode() {
  const query = nodeFilter.value ? { node_id: nodeFilter.value } : undefined;
  void router.push({ path: '/chat', query });
}

function openManifestsPage() {
  const id = detail.value?.manifest_id;
  void router.push({ path: '/manifests', query: id ? { manifest_id: id, node_id: detail.value?.node_id } : undefined });
}

function scrollToReviewPanel() {
  const el = document.getElementById('incident-review-panel');
  if (el) {
    el.scrollIntoView({ behavior: 'smooth', block: 'start' });
  }
}

async function copyId(key: string, value: string) {
  try {
    await navigator.clipboard.writeText(value);
    copiedIdKey.value = key;
    window.setTimeout(() => {
      if (copiedIdKey.value === key) copiedIdKey.value = null;
    }, 1500);
  } catch {
    // Clipboard unavailable
  }
}

// React to server-side filter changes
watch([nodeFilter, statusFilter], () => {
  syncRouteQuery(selectedIncidentId.value);
  void loadIncidents(false);
});

// React to external route deep link changes (e.g. from /overview or /chat)
watch(
  () => route.query.incident_id,
  (rawId) => {
    const id = queryStringParam(rawId);
    if (id && id !== selectedIncidentId.value) {
      selectIncident(id);
    }
  },
);

function handleVisibilityChange() {
  if (!disposed && document.visibilityState === 'visible' && autoRefresh.value) {
    clearPollTimer();
    void runPollCycle(false);
  }
}

onMounted(async () => {
  const initTasks: Promise<unknown>[] = [loadNodes(), loadIncidents(false)];
  if (selectedIncidentId.value) {
    initTasks.push(loadSelectedIncident(selectedIncidentId.value, false));
  }

  await Promise.all(initTasks);
  if (!disposed) {
    lastSyncedAt.value = Date.now();
    nowMs.value = Date.now();
    scheduleNextPoll();
  }

  clockTimer = window.setInterval(() => {
    nowMs.value = Date.now();
  }, 5000);

  document.addEventListener('visibilitychange', handleVisibilityChange);
});

onUnmounted(() => {
  disposed = true;
  clearPollTimer();
  if (clockTimer !== null) {
    window.clearInterval(clockTimer);
    clockTimer = null;
  }
  document.removeEventListener('visibilitychange', handleVisibilityChange);
});
</script>

<template>
  <div class="page inc-page">
    <!-- Top Page Header -->
    <header class="page-header">
      <div class="page-header-left">
        <h1>故障与审批</h1>
        <div class="inc-counts">
          <span>全部 {{ kpis.total }}</span>
          <span :class="{ 'inc-ico-amber': kpis.pending }">待审批 {{ kpis.pending }}</span>
          <span>执行中 {{ kpis.executing }}</span>
          <span :class="{ 'inc-ico-red': kpis.escalated }">已升级 {{ kpis.escalated }}</span>
        </div>
      </div>

      <div class="page-actions">
        <span
          class="muted"
          :title="
            lastSyncedAt
              ? `上次同步：${formatTimestamp(lastSyncedAt)}`
              : '等待首次同步'
          "
        >
          <span v-if="autoRefresh">
            自动刷新 {{ lastSyncedAt ? formatTimeOnly(lastSyncedAt) : '同步中' }}
          </span>
          <span v-else>已暂停自动刷新</span>
        </span>

        <button
          type="button"
          class="btn"
          @click="toggleAutoRefresh"
        >
          <span>{{ autoRefresh ? '暂停' : '恢复' }}</span>
        </button>

        <button
          type="button"
          class="btn"
          :disabled="manualRefreshing"
          @click="refreshAllNow"
        >
          <RefreshCw v-if="manualRefreshing" :size="13" class="spin" />
          <span>刷新</span>
        </button>

        <button v-if="!selectedIncidentId" type="button" class="btn" @click="openManifestsPage">
          基线管理
        </button>
        <button
          type="button"
          class="btn primary"
          @click="openChatGlobalOrNode"
        >
          <span>{{ nodeFilter ? '节点排障' : '集群诊断' }}</span>
        </button>
      </div>
    </header>

    <!-- Mobile Switcher Bar -->
    <div v-if="selectedIncidentId" class="inc-mobile-bar">
      <button
        type="button"
        class="btn sm"
        @click="mobileShowList = !mobileShowList"
      >
        <ArrowLeft v-if="!mobileShowList && selectedIncidentId" :size="13" />
        <span>
          {{
            mobileShowList
              ? '收起故障列表'
              : `故障列表 (${incidents.length})`
          }}
        </span>
      </button>
      <span v-if="detail" class="inc-mobile-cur muted">
        当前：{{ selectedNodeName }} #{{ shortId(detail.incident_id) }}
      </span>
    </div>

    <!-- Main Master-Detail Split Layout -->
    <div class="inc-workspace" :class="{ 'list-only': !selectedIncidentId }">
      <!-- Left: Filterable Incident List -->
      <div
        class="inc-master-col"
        :class="{ 'mobile-hidden': !mobileShowList && Boolean(selectedIncidentId) }"
      >
        <IncidentListPanel
          :incidents="incidents"
          :nodes="nodes"
          :selected-incident-id="selectedIncidentId"
          :status-filter="statusFilter"
          :node-filter="nodeFilter"
          :search-query="searchQuery"
          :quick-tab="quickTab"
          :loading="listLoading"
          :error="listError"
          :now-ms="nowMs"
          @select="selectIncident($event)"
          @update:status-filter="statusFilter = $event"
          @update:node-filter="nodeFilter = $event"
          @update:search-query="searchQuery = $event"
          @update:quick-tab="quickTab = $event"
          @retry="loadIncidents(false)"
          @clear-filters="clearFilters"
        />
      </div>

      <!-- Right: Selected Incident Detail Workspace -->
      <div v-if="selectedIncidentId" class="inc-detail-col">
        <div
          v-if="detailLoading && !detail"
          class="card inc-loading-workspace"
        >
          <RefreshCw :size="20" class="spin inc-ico-blue" />
          <span>正在加载故障单 #{{ shortId(selectedIncidentId) }} 详情...</span>
        </div>

        <!-- Detail Error State -->
        <div
          v-else-if="detailError && !detail"
          class="card inc-error-workspace"
        >
          <AlertCircle :size="24" class="inc-ico-red" />
          <h3>无法加载故障详情</h3>
          <p class="error">{{ detailError }}</p>
          <div class="inc-empty-actions">
            <button
              type="button"
              class="btn primary"
              @click="loadSelectedIncident(selectedIncidentId, false)"
            >
              <RefreshCw :size="14" />
              <span>重试加载</span>
            </button>
            <button
              type="button"
              class="btn"
              @click="
                selectedIncidentId = null;
                syncRouteQuery(null);
              "
            >
              返回列表
            </button>
          </div>
        </div>

        <!-- Full Incident Detail Stack -->
        <template v-else-if="detail">
          <!-- Incident Summary Header & Action Bar -->
          <section class="card inc-detail-header">
            <div class="inc-dh-top">
              <div class="inc-dh-crumb">
                <strong class="inc-dh-title">故障 #{{ shortId(detail.incident_id) }}</strong>
                <span
                  class="badge"
                  :class="`inc-tag-${INCIDENT_STATUS_META[detail.status]?.tone ?? 'neutral'}`"
                >
                  {{ INCIDENT_STATUS_META[detail.status]?.label ?? detail.status }}
                </span>
                <span class="badge inc-mono">v{{ detail.version }}</span>
                <span
                  v-if="detail.manifest_id"
                  class="badge inc-tag-blue"
                >
                  基线异常
                </span>
                <span v-else class="badge inc-tag-purple">
                  主动排障
                </span>
                <span v-if="isNodeIsolated" class="badge inc-tag-red">
                  <Lock :size="11" />
                  节点隔离中
                </span>
              </div>

              <!-- Action Buttons -->
              <div class="inc-dh-actions">
                <button
                  type="button"
                  class="btn sm"
                  :title="
                    detail.status === 'PendingApproval'
                      ? '待审批期间排障对话暂停普通追问，仍可查阅历史消息'
                      : '围绕当前故障进入交互式排障对话'
                  "
                  @click="openChatForIncident"
                >
                  <span>排障对话</span>
                </button>

                <button
                  v-if="canTakeover"
                  type="button"
                  class="btn sm"
                  :disabled="actionSubmitting"
                  @click="pendingConfirmAction = 'takeover'"
                >
                  <span>人工接手</span>
                </button>

                <button
                  v-if="isEscalated"
                  type="button"
                  class="btn sm"
                  :disabled="actionSubmitting || isNodeIsolated"
                  :title="
                    isNodeIsolated
                      ? '节点处于隔离状态，请先完成下方隔离核查解除隔离'
                      : '重新排队并启动新一轮只读诊断'
                  "
                  @click="pendingConfirmAction = 'rediagnose'"
                >
                  <span>重新诊断</span>
                </button>

                <button
                  v-if="isEscalated"
                  type="button"
                  class="btn inc-btn-success sm"
                  :disabled="actionSubmitting || isNodeIsolated"
                  :title="
                    isNodeIsolated
                      ? '节点处于隔离状态，须先经管理员隔离核查解除隔离后方可结案'
                      : '提交人工核查结论与修复步骤并结案'
                  "
                  @click="resolveModalOpen = true"
                >
                  <span>人工结案</span>
                </button>
              </div>
            </div>

            <!-- Inline confirmation bar for Takeover / Rediagnose -->
            <div
              v-if="pendingConfirmAction"
              class="inc-confirm-bar"
            >
              <div class="inc-confirm-msg">
                <AlertTriangle :size="15" class="inc-ico-amber" />
                <span v-if="pendingConfirmAction === 'takeover'">
                  确认人工接手故障
                  <strong>#{{ shortId(detail.incident_id) }} (v{{ detail.version }})</strong>？
                  接手后会取消待执行的自动诊断；如果节点处于隔离状态，仍需先核查解除隔离。
                </span>
                <span v-else>
                  确认重新诊断故障
                  <strong>#{{ shortId(detail.incident_id) }} (v{{ detail.version }})</strong>？
                  系统将重新排队分析。
                </span>
              </div>
              <div class="inc-confirm-btns">
                <button
                  type="button"
                  class="btn sm"
                  :disabled="actionSubmitting"
                  @click="pendingConfirmAction = null"
                >
                  取消
                </button>
                <button
                  type="button"
                  class="btn primary sm"
                  :disabled="actionSubmitting"
                  @click="confirmIncidentAction(pendingConfirmAction)"
                >
                  <RefreshCw v-if="actionSubmitting" :size="12" class="spin" />
                  <span>
                    {{
                      actionSubmitting
                        ? '提交中...'
                        : pendingConfirmAction === 'takeover'
                          ? '确认接手'
                          : '确认重新诊断'
                    }}
                  </span>
                </button>
              </div>
            </div>

            <!-- Action feedback banner -->
            <div
              v-if="actionBanner"
              class="inc-alert"
              :class="`inc-alert-${actionBanner.tone}`"
            >
              <div class="inc-alert-main">
                <CheckCircle2 v-if="actionBanner.tone === 'success'" :size="15" />
                <AlertTriangle v-else-if="actionBanner.tone === 'warn'" :size="15" />
                <AlertCircle v-else :size="15" />
                <div>
                  <strong>{{ actionBanner.title }}：</strong>
                  <span>{{ actionBanner.message }}</span>
                </div>
              </div>
              <div class="inc-banner-right">
                <button
                  v-if="actionBanner.isConflict"
                  type="button"
                  class="btn sm"
                  @click="refreshAllNow"
                >
                  <RefreshCw :size="12" />
                  <span>刷新最新状态</span>
                </button>
                <button
                  type="button"
                  class="inc-dismiss-btn"
                  @click="actionBanner = null"
                >
                  关闭
                </button>
              </div>
            </div>

            <!-- Host Key Mismatch Urgent Alert -->
            <div
              v-if="selectedNode?.host_key_mismatch"
              class="inc-alert inc-alert-danger"
            >
              <div class="inc-alert-main">
                <ShieldAlert :size="15" />
                <span>
                  <strong>SSH 主机指纹变化阻断：</strong>
                  节点 <strong>{{ selectedNode.name }}</strong> 已因 SSH 主机指纹变化被标记离线并停止全部远程操作。请前往节点管理核实主机安全性后移除旧记录并重新添加。
                </span>
              </div>
            </div>

            <!-- Node Isolation Top Shortcut Alert -->
            <div v-if="isNodeIsolated" class="inc-alert inc-alert-danger">
              <div class="inc-alert-main">
                <Lock :size="15" />
                <span>
                  <strong>目标节点处于隔离状态：</strong>
                  {{
                    execution?.isolation_reason ||
                    '已下发变更命令结果未知，隔离解除前禁止重新诊断、人工结案及自动变更。'
                  }}
                </span>
              </div>
              <button
                v-if="isIsolatedByThisExecution"
                type="button"
                class="btn danger sm"
                @click="scrollToReviewPanel"
              >
                <span>前往隔离核查</span>
                <ArrowRight :size="12" />
              </button>
              <button
                v-else-if="isolatedIncidentId"
                type="button"
                class="btn danger sm"
                @click="selectIncident(isolatedIncidentId)"
              >
                <span>跳转至隔离故障单</span>
                <ArrowRight :size="12" />
              </button>
            </div>

            <!-- Dense Metadata Strip -->
            <div class="inc-meta-grid">
              <div class="inc-meta-item">
                <span class="inc-meta-label">受管节点</span>
                <div class="inc-meta-val">
                  <Server :size="13" class="muted" />
                  <strong>{{ selectedNodeName }}</strong>
                  <span
                    v-if="selectedNode"
                    class="badge"
                    :class="`inc-tag-${NODE_HEALTH_META[selectedNode.health_status]?.tone ?? 'neutral'}`"
                  >
                    {{ NODE_HEALTH_META[selectedNode.health_status]?.label }}
                  </span>
                </div>
              </div>

              <div class="inc-meta-item">
                <span class="inc-meta-label">故障标识 / 基线</span>
                <div class="inc-meta-val">
                  <button
                    type="button"
                    class="inc-copy-chip"
                    :title="`点击复制完整故障 ID：${detail.incident_id}`"
                    @click="copyId('inc', detail.incident_id)"
                  >
                    <code class="inc-mono">{{ shortId(detail.incident_id, 12) }}</code>
                    <Check v-if="copiedIdKey === 'inc'" :size="11" />
                    <Copy v-else :size="11" />
                  </button>
                  <button
                    v-if="detail.manifest_id"
                    type="button"
                    class="inc-link-inline"
                    :title="`基线 ID：${detail.manifest_id}`"
                    @click="openManifestsPage"
                  >
                    <span>基线 #{{ shortId(detail.manifest_id) }}</span>
                    <ExternalLink :size="11" />
                  </button>
                </div>
              </div>

              <div class="inc-meta-item">
                <span class="inc-meta-label">首次发现 / 最近观测</span>
                <div class="inc-meta-val inc-meta-times">
                  <span>{{ formatTimestamp(detail.opened_at) }}</span>
                  <span v-if="detail.last_seen_at" class="muted">
                    最近 {{ formatRelativeTime(detail.last_seen_at, nowMs) }}
                  </span>
                  <span
                    v-if="detail.drift_count"
                    class="badge inc-tag-amber"
                  >
                    连续异常 ×{{ detail.drift_count }}
                  </span>
                </div>
              </div>

              <div class="inc-meta-item">
                <span class="inc-meta-label">状态说明</span>
                <div class="inc-meta-val muted">
                  {{ INCIDENT_STATUS_META[detail.status]?.description }}
                </div>
              </div>
            </div>

            <!-- Resolution Receipt Strip when Resolved -->
            <div
              v-if="detail.status === 'Resolved' || detail.close_reason || detail.resolved_at"
              class="inc-resolved-strip"
            >
              <CheckCircle2 :size="15" class="inc-ico-green" />
              <div class="inc-resolved-text">
                <strong>结案记录</strong>
                <span v-if="detail.resolved_at" class="muted">
                  （{{ formatTimestamp(detail.resolved_at) }}）
                </span>
                <span v-if="detail.close_reason">：{{ detail.close_reason }}</span>
                <span v-else>：故障已恢复。</span>
              </div>
            </div>
          </section>

          <!-- Section 1: Root Cause, Latest Observation & Linked Memories -->
          <section class="card flush inc-panel">
            <div class="card-header inc-panel-header">
              <div class="card-title inc-panel-title">
                <span>故障分析</span>
              </div>
              <div class="inc-panel-tags">
                <span
                  v-if="detail.matched_memories.length > 0"
                  class="badge inc-tag-purple"
                >
                  命中记忆 {{ detail.matched_memories.length }} 条
                </span>
                <span class="badge inc-tag-green">只读 已脱敏</span>
              </div>
            </div>

            <div class="inc-panel-body">
              <div class="inc-rc-grid">
                <div class="inc-rc-box">
                  <div class="inc-sub-label">触发规则</div>
                  <div v-if="detail.rule_key" class="inc-rc-rule">
                    <code class="inc-code-pill">{{ detail.rule_key }}</code>
                    <span v-if="detail.drift_count" class="muted">
                      连续异常 {{ detail.drift_count }} 次
                    </span>
                  </div>
                  <div v-else class="inc-rc-rule">
                    <span class="badge inc-tag-purple">主动排障</span>
                  </div>
                </div>

                <div class="inc-rc-box">
                  <div class="inc-sub-label">根因摘要</div>
                  <div v-if="detail.root_cause" class="inc-rc-text">
                    {{ detail.root_cause }}
                  </div>
                  <div v-else class="muted inc-rc-placeholder">
                    {{
                      detail.status === 'Open' || detail.status === 'Diagnosing'
                        ? '正在采集证据并分析根因…'
                        : '暂无根因结论，可查看诊断轨迹。'
                    }}
                  </div>
                </div>
              </div>

              <!-- Latest Observation Snapshot -->
              <div class="inc-obs-block">
                <div class="inc-obs-head">
                  <span class="inc-sub-label">最近观测</span>
                  <div v-if="detail.latest_observation" class="inc-obs-meta">
                    <code
                      class="inc-mono muted"
                      :title="detail.latest_observation.probe_id"
                    >
                      probe #{{ shortId(detail.latest_observation.probe_id) }}
                    </code>
                    <span class="muted">
                      {{ formatTimestamp(detail.latest_observation.observed_at) }}
                    </span>
                  </div>
                </div>

                <div
                  v-if="!detail.latest_observation"
                  class="inc-empty-obs muted"
                >
                  暂无探测快照。
                </div>

                <div
                  v-else-if="detail.latest_observation.differences.length === 0"
                  class="inc-obs-ok"
                >
                  <CheckCircle2 :size="14" />
                  <span>全部规则符合基线。</span>
                </div>

                <div v-else class="inc-table-scroll">
                  <table class="inc-diff-table">
                    <thead>
                      <tr>
                        <th style="width: 240px">规则</th>
                        <th>期望值</th>
                        <th>实际值 / 采集错误</th>
                        <th style="width: 90px">判定</th>
                      </tr>
                    </thead>
                    <tbody>
                      <tr
                        v-for="(diff, idx) in detail.latest_observation.differences"
                        :key="idx"
                        class="row-drift"
                      >
                        <td data-label="规则"><code class="inc-mono">{{ diff.rule_key }}</code></td>
                        <td data-label="期望值"><code class="inc-mono">{{ formatValue(diff.expected) }}</code></td>
                        <td data-label="实际值">
                          <span v-if="diff.error" class="inc-diff-err">
                            {{ diff.error }}
                          </span>
                          <code v-else class="inc-diff-actual">
                            {{ formatValue(diff.actual) }}
                          </code>
                        </td>
                        <td data-label="判定">
                          <span
                            class="badge"
                            :class="diff.error ? 'inc-tag-amber' : 'inc-tag-red'"
                          >
                            {{ diff.error ? '采集失败' : '不符合基线' }}
                          </span>
                        </td>
                      </tr>
                    </tbody>
                  </table>
                </div>
              </div>

              <!-- Linked Memories with On-demand Detail Expansion -->
              <IncidentMemorySection
                :matched-memories="detail.matched_memories"
                :current-incident-id="detail.incident_id"
                @select-incident="selectIncident($event)"
              />
            </div>
          </section>

          <!-- Section 2: Remediation Plan Review & Approval (NO Revise) -->
          <IncidentPlanPanel
            v-if="shouldShowPlanPanel"
            :plan="currentPlan"
            :current-plan-ref="detail.current_plan"
            :incident-status="detail.status"
            :node-name="selectedNodeName"
            :trace-steps="traceSteps"
            :loading="planLoading"
            :error="planError"
            @retry="
              detail.current_plan &&
                loadPlanOnly(detail.current_plan.plan_id, detailRequestSeq, false)
            "
            @refresh="refreshAllNow"
            @approved="handlePlanApproved"
            @rejected="handlePlanRejected"
          />

          <!-- Section 3: Background Execution Details (All 13 Phases) -->
          <IncidentExecutionPanel
            v-if="shouldShowExecutionPanel"
            :execution="execution"
            :execution-plan="executionPlan"
            :has-baseline="hasBaseline"
            :isolated-incident-id="isolatedIncidentId"
            :loading="executionLoading"
            :error="executionError"
            :now-ms="nowMs"
            @retry="
              (detail.execution_id || currentPlan?.execution_id) &&
                loadExecutionBundle(
                  (detail.execution_id || currentPlan?.execution_id)!,
                  detailRequestSeq,
                  false,
                )
            "
            @select-incident="selectIncident($event)"
            @scroll-to-review="scrollToReviewPanel"
          />

          <!-- Section 4: Node Isolation Manual Review & Audit History -->
          <IncidentReviewPanel
            v-if="shouldShowReviewPanel && execution"
            :execution="execution"
            :incident-version="detail.version"
            :has-baseline="hasBaseline"
            :review-history="reviewHistory"
            :loading="reviewLoading"
            :error="reviewError"
            :is-forbidden="reviewForbidden"
            @retry="loadReviewOnly(execution.execution_id, detailRequestSeq, false)"
            @refresh="refreshAllNow"
            @submitted="handleReviewSubmitted"
          />

          <!-- Section 5: Dynamic ReAct Diagnostic Trace -->
          <IncidentTracePanel
            :steps="traceSteps"
            :incident-status="detail.status"
            :loading="traceLoading"
            :error="traceError"
            @retry="loadTraceOnly(detail.incident_id, detailRequestSeq, false)"
          />

          <!-- Manual Resolve Modal -->
          <IncidentResolveModal
            :open="resolveModalOpen"
            :incident="detail"
            :node-name="selectedNodeName"
            :suggested-probe-id="suggestedResolveProbeId"
            @close="resolveModalOpen = false"
            @refresh="refreshAllNow"
            @resolved="handleIncidentResolved"
          />
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.inc-counts {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 16px;
  color: var(--text-muted);
  font-size: var(--font-small);
  font-variant-numeric: tabular-nums;
}

.inc-mobile-bar {
  display: none;
}

.inc-workspace {
  display: grid;
  grid-template-columns: minmax(320px, 26%) minmax(0, 1fr);
  gap: 14px;
  align-items: start;
}

.inc-workspace.list-only {
  grid-template-columns: minmax(0, 1fr);
}

.inc-master-col {
  min-width: 0;
  position: sticky;
  top: 12px;
}

.inc-detail-col {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
}

.inc-loading-workspace,
.inc-error-workspace {
  background: #ffffff;
  border: 1px solid var(--border-default);
  padding: 18px 16px;
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: 10px;
}

.inc-error-workspace h3 {
  margin: 0;
  font-size: var(--font-section);
  color: var(--text-primary);
}

.inc-error-workspace p {
  margin: 0;
  font-size: var(--font-small);
  max-width: 480px;
  line-height: 1.55;
}

.inc-empty-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 6px;
  flex-wrap: wrap;
}

.inc-detail-header {
  background: var(--bg-panel);
  border: 1px solid var(--border-default);
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.inc-dh-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.inc-dh-crumb {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
  font-size: var(--font-small);
}

.inc-dh-title {
  font-size: var(--font-section);
  color: var(--text-primary);
}

.inc-dh-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.inc-confirm-bar {
  padding: 9px 12px;
  background: var(--warning-soft);
  border: 1px solid var(--warning-border);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  font-size: var(--font-small);
  color: #78350f;
}

.inc-confirm-msg {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  flex: 1;
  min-width: 220px;
}

.inc-confirm-btns {
  display: flex;
  align-items: center;
  gap: 6px;
}

.inc-alert {
  padding: 9px 12px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  font-size: var(--font-small);
  line-height: 1.5;
}

.inc-alert-main {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  flex: 1;
  min-width: 200px;
}

.inc-alert-success {
  background: var(--success-soft);
  border: 1px solid var(--success-border);
  border-left: 3px solid var(--success);
  color: var(--success-text);
}

.inc-alert-warn {
  background: var(--warning-soft);
  border: 1px solid var(--warning-border);
  border-left: 3px solid var(--warning);
  color: var(--warning-text);
}

.inc-alert-danger {
  background: var(--danger-soft);
  border: 1px solid var(--danger-border);
  border-left: 3px solid var(--danger);
  color: var(--danger-text);
}

.inc-banner-right {
  display: flex;
  align-items: center;
  gap: 6px;
}

.inc-dismiss-btn {
  border: none;
  background: transparent;
  color: inherit;
  opacity: 0.75;
  font-size: var(--font-small);
  cursor: pointer;
  padding: 2px 5px;
}

.inc-dismiss-btn:hover {
  opacity: 1;
  text-decoration: underline;
}

.inc-meta-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px 16px;
  padding-top: 8px;
  border-top: 1px solid var(--bg-muted);
}

.inc-meta-item {
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.inc-meta-label {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-muted);
}

.inc-meta-val {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  font-size: var(--font-small);
  color: var(--text-primary);
}

.inc-meta-times {
  font-variant-numeric: tabular-nums;
}

.inc-copy-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 1px 6px;
  border: 1px solid var(--border-default);
  background: var(--bg-subtle);
  color: var(--text-secondary);
  font-size: var(--font-small);
  cursor: pointer;
}

.inc-copy-chip code {
  background: transparent;
  color: inherit;
  padding: 0;
  font-size: inherit;
}

.inc-copy-chip:hover {
  border-color: var(--accent);
  color: var(--accent);
}

.inc-link-inline {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  border: none;
  background: transparent;
  color: var(--accent);
  font-size: var(--font-small);
  font-weight: 500;
  cursor: pointer;
  padding: 1px 4px;
}

.inc-link-inline:hover {
  background: var(--accent-soft);
}

.inc-resolved-strip {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 9px 11px;
  background: var(--success-soft);
  border: 1px solid var(--success-border);
  color: var(--success-text);
  font-size: var(--font-small);
  line-height: 1.5;
}

.inc-resolved-text {
  white-space: pre-wrap;
  word-break: break-word;
}

.inc-panel-tags {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.inc-panel-body {
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.inc-rc-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 10px;
}

.inc-rc-box:first-child {
  flex-direction: row;
  flex-wrap: wrap;
  align-items: center;
  gap: 14px;
}
.inc-rc-box {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.inc-sub-label {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-secondary);
}

.inc-rc-rule {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  font-size: var(--font-small);
}

.inc-code-pill {
  font-family: Consolas, 'JetBrains Mono', monospace;
  font-size: var(--font-small);
  background: #ffffff;
  border: 1px solid var(--border-strong);
  padding: 2px 6px;
  color: var(--text-primary);
  word-break: break-all;
}

.inc-rc-text {
  overflow-wrap: anywhere;
  font-size: var(--font-small);
  color: var(--text-primary);
  line-height: 1.55;
  white-space: pre-wrap;
  word-break: break-word;
}

.inc-rc-placeholder {
  font-size: var(--font-small);
  line-height: 1.5;
}

.inc-obs-block {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.inc-obs-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.inc-obs-meta {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: var(--font-small);
}

.inc-empty-obs {
  padding: 9px 11px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-subtle);
  font-size: var(--font-small);
}

.inc-obs-ok {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 8px 10px;
  background: var(--success-soft);
  border: 1px solid var(--success-border);
  color: var(--success-text);
  font-size: var(--font-small);
  font-weight: 500;
}

.inc-diff-table tr.row-drift {
  background: #fffdf5;
}

.inc-diff-actual {
  font-family: Consolas, 'JetBrains Mono', monospace;
  background: var(--danger-soft);
  color: var(--danger);
  font-weight: 600;
  word-break: break-all;
}

.inc-diff-err {
  color: var(--warning-text);
  font-weight: 500;
}

.inc-ico-blue {
  color: var(--accent);
}

.inc-ico-green {
  color: var(--success);
}

.inc-ico-amber {
  color: var(--warning);
  flex-shrink: 0;
}

.inc-ico-red {
  color: var(--danger);
}

.btn.inc-btn-success {
  background: var(--success);
  border-color: var(--success);
  color: #ffffff;
  font-weight: 600;
}

.btn.inc-btn-success:hover:not(:disabled) {
  background: var(--success-text);
  border-color: var(--success-text);
  color: #ffffff;
}

.inc-mono {
  font-family: Consolas, 'JetBrains Mono', monospace;
}

@media (max-width: 1099px) {
  .inc-mobile-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .inc-mobile-cur {
    font-size: var(--font-small);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .inc-workspace {
    grid-template-columns: 1fr;
  }

  .inc-master-col {
    position: static;
  }

  .inc-master-col.mobile-hidden {
    display: none;
  }
}

@media (max-width: 720px) {
  .inc-meta-grid,
  .inc-rc-grid {
    grid-template-columns: 1fr;
  }
}
</style>
