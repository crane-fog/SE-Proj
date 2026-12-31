<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { AlertCircle, AlertTriangle, Ban, Check, CheckCircle2, ChevronDown, ChevronRight, Copy, Info, Play, RefreshCw, ShieldAlert, ShieldCheck, Terminal, XCircle } from 'lucide-vue-next';
import { post } from '../api/client';
import type {
  ApprovalReceipt,
  ApprovePlanRequest,
  DiagnosticStep,
  IncidentDetailAllOfCurrentPlan,
  IncidentStatus,
  PlanDetail,
  RejectPlanRequest,
  RejectionReceipt,
} from '../api/models';
import {
  PLAN_STATUS_META,
  createIdempotencyKey,
  extractPlanReviewEvidence,
  extractReadonlyEvidence,
  formatTimestamp,
  parseApiError,
  shortId,
} from './IncidentHelpers';

const props = defineProps<{
  plan: PlanDetail | null;
  currentPlanRef?: IncidentDetailAllOfCurrentPlan;
  incidentStatus: IncidentStatus;
  nodeName: string;
  traceSteps: DiagnosticStep[];
  loading: boolean;
  error: string | null;
}>();

const emit = defineEmits<{
  (e: 'retry'): void;
  (e: 'refresh'): void;
  (e: 'approved', receipt: ApprovalReceipt): void;
  (e: 'rejected', receipt: RejectionReceipt): void;
}>();

// Local user input state — preserved across 2s polling updates for the same plan_id
const constraintText = ref('');
const constraintValidationError = ref<string | null>(null);
const confirmApproveOpen = ref(false);
const versionChangedNotice = ref<string | null>(null);

const submittingApprove = ref(false);
const submittingReject = ref(false);
const actionError = ref<{ message: string; isConflict: boolean } | null>(null);
const actionSuccess = ref<string | null>(null);

// Idempotency keys per logical submission payload
const approveIdem = ref<{ sig: string; requestId: string } | null>(null);
const rejectIdem = ref<{ sig: string; requestId: string } | null>(null);

// Evidence accordion toggles (preserved across polls)
const showStaticEvidence = ref(false);
const showReadonlyEvidence = ref(false);
const showHistoryProposals = ref(false);
const copiedActionKey = ref<string | null>(null);

// Only reset form when switching to a completely different plan_id
watch(
  () => props.plan?.plan_id,
  (newId, oldId) => {
    if (newId !== oldId) {
      constraintText.value = '';
      constraintValidationError.value = null;
      confirmApproveOpen.value = false;
      versionChangedNotice.value = null;
      actionError.value = null;
      actionSuccess.value = null;
      approveIdem.value = null;
      rejectIdem.value = null;
    }
  },
);

// If same plan_id gets a new version while user is interacting, warn without clobbering input
watch(
  () => props.plan?.version,
  (newVer, oldVer) => {
    if (oldVer !== undefined && newVer !== undefined && newVer !== oldVer) {
      confirmApproveOpen.value = false;
      approveIdem.value = null;
      rejectIdem.value = null;
      if (constraintText.value.trim().length > 0) {
        versionChangedNotice.value = `修复计划已更新到 v${newVer}，你填写的修改意见已保留，请查看新方案后再提交。`;
      }
    }
  },
);

const sortedActions = computed(() => {
  if (!props.plan) return [];
  return [...props.plan.actions].sort((a, b) => a.seq_no - b.seq_no);
});

const mutatingCount = computed(
  () => sortedActions.value.filter((a) => a.risk_level === 'MUTATING').length,
);

const isPending = computed(
  () =>
    props.plan?.status === 'Pending' &&
    props.incidentStatus === 'PendingApproval',
);

const planProposals = computed(() => extractPlanReviewEvidence(props.traceSteps));
const latestProposal = computed(() =>
  planProposals.value.length > 0
    ? planProposals.value[planProposals.value.length - 1]
    : null,
);
const priorProposals = computed(() =>
  planProposals.value.length > 1
    ? planProposals.value.slice(0, -1).reverse()
    : [],
);

const readonlyEvidence = computed(() => extractReadonlyEvidence(props.traceSteps));

const isBusy = computed(() => submittingApprove.value || submittingReject.value);

function getApproveRequestId(planId: string, version: number): string {
  const sig = `${planId}:${version}`;
  if (approveIdem.value && approveIdem.value.sig === sig) {
    return approveIdem.value.requestId;
  }
  const requestId = createIdempotencyKey();
  approveIdem.value = { sig, requestId };
  return requestId;
}

function getRejectRequestId(
  planId: string,
  version: number,
  constraint: string,
): string {
  const sig = `${planId}:${version}:${constraint}`;
  if (rejectIdem.value && rejectIdem.value.sig === sig) {
    return rejectIdem.value.requestId;
  }
  const requestId = createIdempotencyKey();
  rejectIdem.value = { sig, requestId };
  return requestId;
}

function openApproveConfirm() {
  actionError.value = null;
  actionSuccess.value = null;
  versionChangedNotice.value = null;
  confirmApproveOpen.value = true;
}

async function submitApprove() {
  if (!props.plan || isBusy.value) return;
  actionError.value = null;
  actionSuccess.value = null;
  submittingApprove.value = true;

  const payload: ApprovePlanRequest = {
    plan_id: props.plan.plan_id,
    version: props.plan.version,
    request_id: getApproveRequestId(props.plan.plan_id, props.plan.version),
  };

  try {
    const receipt = await post<ApprovalReceipt>('/plans/approve', payload);
    approveIdem.value = null;
    confirmApproveOpen.value = false;
    actionSuccess.value = `已批准方案 v${receipt.version}，任务 #${shortId(
      receipt.execution_id,
    )} 已开始排队执行。`;
    emit('approved', receipt);
  } catch (err) {
    const parsed = parseApiError(err);
    actionError.value = {
      message: parsed.message,
      isConflict: parsed.isConflict,
    };
    if (parsed.code === 400 || parsed.isConflict) {
      approveIdem.value = null;
      confirmApproveOpen.value = false;
      emit('refresh');
    }
  } finally {
    submittingApprove.value = false;
  }
}

async function submitReject() {
  if (!props.plan || isBusy.value) return;
  const trimmed = constraintText.value.trim();
  if (!trimmed) {
    constraintValidationError.value = '驳回时请说明原因或修改要求。';
    return;
  }

  constraintValidationError.value = null;
  actionError.value = null;
  actionSuccess.value = null;
  confirmApproveOpen.value = false;
  submittingReject.value = true;

  const payload: RejectPlanRequest = {
    plan_id: props.plan.plan_id,
    version: props.plan.version,
    request_id: getRejectRequestId(
      props.plan.plan_id,
      props.plan.version,
      trimmed,
    ),
    constraint: trimmed,
  };

  try {
    const receipt = await post<RejectionReceipt>('/plans/reject', payload);
    rejectIdem.value = null;
    constraintText.value = '';
    versionChangedNotice.value = null;
    actionSuccess.value = `已驳回方案 v${receipt.version}，AI 会按你的要求重新生成。`;
    emit('rejected', receipt);
  } catch (err) {
    const parsed = parseApiError(err);
    actionError.value = {
      message: parsed.message,
      isConflict: parsed.isConflict,
    };
    if (parsed.code === 400 || parsed.isConflict) {
      rejectIdem.value = null;
      emit('refresh');
    }
  } finally {
    submittingReject.value = false;
  }
}

async function copyCommand(key: string, cmd: string) {
  try {
    await navigator.clipboard.writeText(cmd);
    copiedActionKey.value = key;
    window.setTimeout(() => {
      if (copiedActionKey.value === key) copiedActionKey.value = null;
    }, 1500);
  } catch {
    // Clipboard unavailable
  }
}
</script>

<template>
  <section
    class="card flush inc-panel"
    :class="{ 'is-pending-highlight': isPending }"
  >
    <div
      class="card-header inc-panel-header"
      :class="{ 'is-pending-header': isPending }"
    >
      <div class="card-title inc-panel-title">
        <span>
          修复计划
          <template v-if="plan">修订 v{{ plan.version }}</template>
          <template v-else-if="currentPlanRef">修订 v{{ currentPlanRef.version }}</template>
        </span>

        <span
          v-if="plan"
          class="badge"
          :class="`inc-tag-${PLAN_STATUS_META[plan.status]?.tone ?? 'neutral'}`"
        >
          {{ PLAN_STATUS_META[plan.status]?.label ?? plan.status }}
        </span>
        <span
          v-else-if="currentPlanRef"
          class="badge"
          :class="`inc-tag-${PLAN_STATUS_META[currentPlanRef.status]?.tone ?? 'neutral'}`"
        >
          {{ PLAN_STATUS_META[currentPlanRef.status]?.label ?? currentPlanRef.status }}
        </span>

        <span v-if="plan && mutatingCount > 0" class="badge inc-tag-amber">
          含 {{ mutatingCount }} 项变更
        </span>
        <span v-else-if="plan" class="badge inc-tag-green">
          只读，无写入变更
        </span>
      </div>

      <div v-if="plan" class="inc-plan-meta-right">
        <code class="inc-mono muted" :title="plan.plan_id">
          plan #{{ shortId(plan.plan_id) }}
        </code>
        <span v-if="plan.execution_id" class="badge inc-tag-purple inc-mono">
          exec #{{ shortId(plan.execution_id) }}
        </span>
      </div>
    </div>

    <div class="inc-panel-body">
      <div v-if="error" class="inc-alert inc-alert-danger">
        <div class="inc-alert-main">
          <AlertCircle :size="15" />
          <span>加载修复计划详情失败：{{ error }}</span>
        </div>
        <button type="button" class="btn sm" @click="emit('retry')">
          <RefreshCw :size="12" />
          <span>重试</span>
        </button>
      </div>

      <div v-else-if="loading && !plan" class="inc-loading-row">
        <RefreshCw :size="15" class="spin" />
        <span>正在加载修复计划详情...</span>
      </div>

      <div v-else-if="!plan" class="inc-empty-plan muted">
        暂无修复计划。
      </div>

      <template v-else>
        <!-- Superseded Notice -->
        <div v-if="plan.replaced_by" class="inc-alert inc-alert-info">
          <Info :size="15" />
          <span>
            已有新方案（ID：<code class="inc-mono">{{ plan.replaced_by }}</code>），当前版本仅供历史查看。
          </span>
        </div>

        <!-- Version changed warning without clobbering input -->
        <div v-if="versionChangedNotice" class="inc-alert inc-alert-warn">
          <AlertTriangle :size="15" />
          <span>{{ versionChangedNotice }}</span>
        </div>

        <!-- Root Cause Summary inside Plan -->
        <details class="inc-plan-rc">
          <summary class="inc-sub-label">计划根因说明</summary>
          <div class="inc-plan-rc-text">{{ plan.root_cause }}</div>
        </details>

        <!-- Strategy Reminder -->
        <div class="inc-strategy-strip">
          <ShieldCheck :size="14" class="inc-ico-blue" />
          <span>
            执行前会检查节点状态。任一步失败即停止，不会自动回滚。结果未知时将隔离节点，等待人工核查。
          </span>
        </div>

        <!-- Ordered Actions Table -->
        <div class="inc-sub-block">
          <div class="inc-sub-head">
            <span class="inc-sub-label">执行步骤（{{ sortedActions.length }}）</span>
            <span class="muted inc-tiny">请逐条核对命令</span>
          </div>

          <div class="inc-table-scroll">
            <table class="inc-plan-table">
              <thead>
                <tr>
                  <th style="width: 52px">序号</th>
                  <th style="width: 160px">动作说明</th>
                  <th style="width: 112px">风险级别</th>
                  <th>实际执行命令</th>
                  <th style="width: 64px; text-align: right">复制</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="act in sortedActions"
                  :key="act.seq_no"
                  :class="{ 'row-mutating': act.risk_level === 'MUTATING' }"
                >
                  <td data-label="序号">
                    <strong class="inc-seq-pill">#{{ act.seq_no }}</strong>
                  </td>
                  <td data-label="动作说明" class="inc-act-desc">{{ act.description }}</td>
                  <td data-label="风险级别">
                    <span
                      class="badge"
                      :class="act.risk_level === 'MUTATING' ? 'inc-tag-amber' : 'inc-tag-green'"
                    >
                      {{ act.risk_level }}
                    </span>
                  </td>
                  <td data-label="执行命令">
                    <code class="inc-cmd-code">{{ act.command }}</code>
                  </td>
                  <td data-label="复制命令" style="text-align: right">
                    <button
                      type="button"
                      class="inc-icon-btn"
                      :title="copiedActionKey === `${plan.plan_id}-${act.seq_no}` ? '已复制' : '复制命令'"
                      @click="copyCommand(`${plan.plan_id}-${act.seq_no}`, act.command)"
                    >
                      <Check
                        v-if="copiedActionKey === `${plan.plan_id}-${act.seq_no}`"
                        :size="13"
                      />
                      <Copy v-else :size="13" />
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>

        <!-- Security Gate Review Evidence & Readonly Evidence -->
        <div class="inc-evidence-box">
          <button
            type="button"
            class="inc-ev-toggle"
            @click="showStaticEvidence = !showStaticEvidence"
          >
            <ChevronDown v-if="showStaticEvidence" :size="14" />
            <ChevronRight v-else :size="14" />
            <ShieldCheck :size="14" class="inc-ico-green" />
            <span>候选命令静态审查</span>
            <span v-if="latestProposal" class="badge inc-tag-green">
              {{ latestProposal.reviews.length }} 条判定 第 {{ latestProposal.step_no }} 轮
            </span>
            <span v-else class="badge">等待轨迹同步</span>
          </button>

          <div v-if="showStaticEvidence" class="inc-ev-content">
            <div v-if="!latestProposal" class="muted inc-tiny">
              暂无该方案的安全检查记录。
            </div>
            <template v-else>
              <div class="inc-table-scroll">
                <table class="inc-plan-table inc-compact-table">
                  <thead>
                    <tr>
                      <th>候选命令（脱敏）</th>
                      <th style="width: 130px">审查层</th>
                      <th style="width: 105px">分级</th>
                      <th style="width: 78px">判定</th>
                      <th style="width: 210px">说明 / 拒绝原因</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr
                      v-for="(rv, idx) in latestProposal.reviews"
                      :key="idx"
                      :class="{ 'row-blocked': !rv.allowed }"
                    >
                      <td data-label="候选命令"><code class="inc-cmd-code">{{ rv.command }}</code></td>
                      <td data-label="审查层">
                        <span class="badge inc-tag-blue">
                          {{ rv.review_layer === 'Static' ? 'AST 静态门' : '独立模型审查' }}
                        </span>
                      </td>
                      <td data-label="安全分级">
                        <span
                          v-if="rv.security_level"
                          class="badge"
                          :class="
                            rv.security_level === 'DESTRUCTIVE'
                              ? 'inc-tag-red'
                              : rv.security_level === 'MUTATING'
                                ? 'inc-tag-amber'
                                : 'inc-tag-green'
                          "
                        >
                          {{ rv.security_level }}
                        </span>
                        <span v-else class="muted">—</span>
                      </td>
                      <td data-label="判定">
                        <span
                          class="inc-verdict"
                          :class="rv.allowed ? 'is-pass' : 'is-block'"
                        >
                          <CheckCircle2 v-if="rv.allowed" :size="13" />
                          <XCircle v-else :size="13" />
                          {{ rv.allowed ? '通过' : '拦截' }}
                        </span>
                      </td>
                      <td data-label="说明">
                        <span v-if="!rv.allowed" class="inc-reject-text">
                          {{ rv.rejection_reason || '命中高危命令拦截规则' }}
                        </span>
                        <span v-else class="muted">静态审查通过，仍须人工审批</span>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>

              <div v-if="priorProposals.length > 0" class="inc-prior-wrap">
                <button
                  type="button"
                  class="inc-link-btn"
                  @click="showHistoryProposals = !showHistoryProposals"
                >
                  <ShieldAlert :size="12" />
                  <span>
                    {{ showHistoryProposals ? '收起' : '查看' }}历史计划提案与驳回/拦截记录 ({{ priorProposals.length }})
                  </span>
                </button>

                <div v-if="showHistoryProposals" class="inc-prior-list">
                  <div
                    v-for="entry in priorProposals"
                    :key="`${entry.session_id}-${entry.step_no}-${entry.tool_call_id}`"
                    class="inc-prior-card"
                  >
                    <div class="inc-prior-head">
                      <strong>第 {{ entry.step_no }} 轮提案</strong>
                      <span class="muted">{{ formatTimestamp(entry.created_at) }}</span>
                    </div>
                    <div v-if="entry.redacted_output" class="inc-prior-fb">
                      反馈/约束：{{ entry.redacted_output }}
                    </div>
                    <ul class="inc-prior-cmds">
                      <li v-for="(rv, rIdx) in entry.reviews" :key="rIdx">
                        <span
                          class="badge"
                          :class="rv.allowed ? 'inc-tag-green' : 'inc-tag-red'"
                        >
                          {{ rv.allowed ? '通过' : '拦截' }}
                        </span>
                        <code class="inc-cmd-code">{{ rv.command }}</code>
                        <span v-if="!rv.allowed && rv.rejection_reason" class="inc-reject-text">
                          — {{ rv.rejection_reason }}
                        </span>
                      </li>
                    </ul>
                  </div>
                </div>
              </div>
            </template>
          </div>
        </div>

        <!-- Readonly Diagnostic Evidence Quick Review -->
        <div v-if="readonlyEvidence.length > 0" class="inc-evidence-box">
          <button
            type="button"
            class="inc-ev-toggle"
            @click="showReadonlyEvidence = !showReadonlyEvidence"
          >
            <ChevronDown v-if="showReadonlyEvidence" :size="14" />
            <ChevronRight v-else :size="14" />
            <Terminal :size="14" class="inc-ico-blue" />
            <span>只读诊断记录</span>
            <span class="badge inc-tag-blue">{{ readonlyEvidence.length }} 条只读命令</span>
          </button>

          <div v-if="showReadonlyEvidence" class="inc-ev-content">
            <div class="inc-table-scroll">
              <table class="inc-plan-table inc-compact-table">
                <thead>
                  <tr>
                    <th style="width: 52px">轮次</th>
                    <th style="width: 280px">只读检查命令</th>
                    <th style="width: 82px">审查</th>
                    <th>脱敏证据输出</th>
                  </tr>
                </thead>
                <tbody>
                  <tr
                    v-for="ev in readonlyEvidence"
                    :key="`${ev.session_id}-${ev.step_no}-${ev.tool_call_id}`"
                    :class="{ 'row-blocked': !ev.review.allowed }"
                  >
                    <td data-label="轮次">#{{ ev.step_no }}</td>
                    <td data-label="只读命令"><code class="inc-cmd-code">{{ ev.command }}</code></td>
                    <td data-label="审查">
                      <span
                        class="badge"
                        :class="ev.review.allowed ? 'inc-tag-green' : 'inc-tag-red'"
                      >
                        {{ ev.review.allowed ? '通过' : '拦截' }}
                      </span>
                    </td>
                    <td data-label="脱敏输出">
                      <div class="inc-ev-output-preview">
                        {{ ev.redacted_output || ev.review.rejection_reason || '—' }}
                      </div>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </div>

        <!-- Feedback Banners -->
        <div
          v-if="actionError"
          class="inc-alert"
          :class="actionError.isConflict ? 'inc-alert-warn' : 'inc-alert-danger'"
        >
          <div class="inc-alert-main">
            <AlertTriangle v-if="actionError.isConflict" :size="15" />
            <AlertCircle v-else :size="15" />
            <div>
              <strong>{{ actionError.isConflict ? '版本或状态冲突' : '审批操作失败' }}：</strong>
              <span>{{ actionError.message }}</span>
            </div>
          </div>
          <button
            type="button"
            class="btn sm"
            @click="emit('refresh')"
          >
            <RefreshCw :size="12" />
            <span>刷新最新状态</span>
          </button>
        </div>

        <div v-if="actionSuccess" class="inc-alert inc-alert-success">
          <CheckCircle2 :size="15" />
          <span>{{ actionSuccess }}</span>
        </div>

        <!-- Approval / Rejection Controls (Pending Only — NO Revise!) -->
        <div v-if="isPending" class="inc-decision-area">
          <div class="inc-reject-field field">
            <label for="inc-reject-constraint" class="inc-field-label">
              驳回原因 / 修改要求（驳回时必填）
            </label>
            <textarea
              id="inc-reject-constraint"
              v-model="constraintText"
              rows="2"
              placeholder="例如：禁止重启数据库主进程，仅重载配置并保留现有连接；或请补充只读检查步骤..."
              :disabled="isBusy"
              @input="constraintValidationError = null"
            />
            <div v-if="constraintValidationError" class="inc-inline-err">
              {{ constraintValidationError }}
            </div>
          </div>

          <div v-if="confirmApproveOpen" class="inc-confirm-strip">
            <div class="inc-confirm-text">
              <AlertTriangle :size="16" class="inc-ico-amber" />
              <div>
                <strong>请核对执行计划。</strong>
                即将在节点 <strong>{{ nodeName }}</strong> 上按序执行计划
                <strong>v{{ plan.version }}</strong>（共 {{ sortedActions.length }} 步，含
                <strong>{{ mutatingCount }}</strong> 项变更命令）。
                <code v-for="step in sortedActions" :key="step.seq_no" class="inc-cmd-code">{{ step.command }}</code>
              </div>
            </div>
            <div class="inc-confirm-btns">
              <button
                type="button"
                class="btn"
                :disabled="isBusy"
                @click="confirmApproveOpen = false"
              >
                取消
              </button>
              <button
                type="button"
                class="btn inc-btn-success"
                :disabled="isBusy"
                @click="submitApprove"
              >
                <RefreshCw v-if="submittingApprove" :size="13" class="spin" />
                <Play v-else :size="13" />
                <span>{{ submittingApprove ? '提交批准中...' : '确认执行' }}</span>
              </button>
            </div>
          </div>

          <div v-else class="inc-decision-bar">
            <div class="inc-decision-hint muted">
              本次审批仅对 <code>v{{ plan.version }}</code> 有效。
            </div>
            <div class="inc-decision-btns">
              <button
                type="button"
                class="btn inc-btn-danger-soft"
                :disabled="isBusy"
                @click="submitReject"
              >
                <RefreshCw v-if="submittingReject" :size="13" class="spin" />
                <Ban v-else :size="13" />
                <span>{{ submittingReject ? '正在驳回…' : '驳回并重新规划' }}</span>
              </button>
              <button
                type="button"
                class="btn inc-btn-success"
                :disabled="isBusy"
                @click="openApproveConfirm"
              >
                <CheckCircle2 :size="14" />
                <span>批准执行 {{ nodeName }} / v{{ plan.version }}</span>
              </button>
            </div>
          </div>
        </div>
      </template>
    </div>
  </section>
</template>

<style scoped>
.inc-panel.is-pending-highlight {
  border-color: var(--warning-border);
}

.inc-panel-header.is-pending-header {
  background: var(--warning-soft);
  border-bottom-color: var(--warning-border);
}

.inc-panel-header.is-pending-header .inc-panel-title {
  color: var(--warning-text);
}

.inc-plan-meta-right {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: var(--font-small);
}

.inc-panel-body {
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.inc-ico-blue {
  color: var(--accent);
  flex-shrink: 0;
}

.inc-ico-amber {
  color: var(--warning);
  flex-shrink: 0;
}

.inc-ico-green {
  color: var(--success);
  flex-shrink: 0;
}

.inc-loading-row {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  color: var(--text-muted);
  font-size: var(--font-small);
  padding: 12px 0;
}

.inc-empty-plan {
  font-size: var(--font-small);
  padding: 8px 0;
}

.inc-plan-rc {
  font-size: var(--font-small);
  color: var(--text-secondary);
}

.inc-sub-label {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-secondary);
}

.inc-plan-rc-text {
  font-size: var(--font-small);
  color: var(--text-primary);
  line-height: 1.55;
  white-space: pre-wrap;
}

.inc-strategy-strip {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  color: var(--text-secondary);
  font-size: var(--font-small);
  line-height: 1.5;
}

.inc-sub-block {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.inc-sub-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.inc-tiny {
  font-size: var(--font-small);
}

.inc-plan-table tr.row-mutating {
  background: #fffdf5;
}

.inc-plan-table tr.row-blocked {
  background: var(--danger-soft);
}

.inc-seq-pill {
  font-family: Consolas, 'JetBrains Mono', monospace;
  color: var(--text-primary);
}

.inc-act-desc {
  color: var(--text-primary);
  font-weight: 500;
  line-height: 1.45;
}

.inc-cmd-code {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  max-width: 100%;
  font-family: Consolas, 'JetBrains Mono', monospace;
  font-size: var(--font-small);
  color: var(--text-primary);
  background: var(--bg-muted);
  border: 1px solid var(--border-default);
  padding: 2px 6px;
  display: inline-block;
  word-break: break-all;
}

.inc-icon-btn {
  border: 1px solid var(--border-strong);
  background: #ffffff;
  color: var(--text-secondary);
  width: 26px;
  height: 26px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}

.inc-icon-btn:hover {
  border-color: var(--accent);
  color: var(--accent);
}

.inc-evidence-box {
  border: 1px solid var(--border-default);
  overflow: hidden;
  background: #ffffff;
}

.inc-ev-toggle {
  width: 100%;
  border: none;
  background: var(--bg-subtle);
  padding: 8px 10px;
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-secondary);
  cursor: pointer;
  text-align: left;
}

.inc-ev-toggle:hover {
  background: var(--bg-muted);
}

.inc-ev-content {
  padding: 10px;
  border-top: 1px solid var(--border-default);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.inc-ev-output-preview {
  font-family: Consolas, 'JetBrains Mono', monospace;
  font-size: var(--font-small);
  color: var(--text-secondary);
  white-space: pre-wrap;
  word-break: break-word;
  max-height: 96px;
  overflow-y: auto;
}

.inc-verdict {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-weight: 600;
  white-space: nowrap;
}

.inc-verdict.is-pass {
  color: var(--success-text);
}

.inc-verdict.is-block {
  color: var(--danger);
}

.inc-reject-text {
  color: var(--danger-text);
  font-weight: 500;
}

.inc-prior-wrap {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.inc-link-btn {
  align-self: flex-start;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: none;
  background: transparent;
  color: var(--accent);
  font-size: var(--font-small);
  font-weight: 500;
  cursor: pointer;
  padding: 2px 4px;
}

.inc-link-btn:hover {
  background: var(--accent-soft);
}

.inc-prior-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.inc-prior-card {
  padding: 8px 10px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-default);
  font-size: var(--font-small);
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.inc-prior-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
}

.inc-prior-fb {
  color: var(--warning-text);
  background: var(--warning-soft);
  border: 1px solid var(--warning-border);
  padding: 5px 8px;
  white-space: pre-wrap;
}

.inc-prior-cmds {
  margin: 0;
  padding-left: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.inc-prior-cmds li {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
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

.inc-alert-info {
  background: var(--accent-soft);
  border: 1px solid var(--accent-border);
  border-left: 3px solid var(--accent);
  color: var(--text-secondary);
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

.inc-alert-success {
  background: var(--success-soft);
  border: 1px solid var(--success-border);
  border-left: 3px solid var(--success);
  color: var(--success-text);
}

.inc-decision-area {
  padding-top: 10px;
  border-top: 1px solid var(--border-default);
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.inc-reject-field {
  display: flex;
  flex-direction: column;
  gap: 5px;
  margin: 0;
}

.inc-field-label {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-secondary);
}

.inc-reject-field textarea {
  width: 100%;
  min-height: 58px;
  padding: 8px 10px;
  border: 1px solid var(--border-strong);
  font-size: var(--font-small);
  font-family: inherit;
  color: var(--text-primary);
  resize: vertical;
}

.inc-reject-field textarea:focus {
  outline: none;
  border-color: var(--accent);
  box-shadow: 0 0 0 2px rgba(0, 100, 217, 0.12);
}

.inc-inline-err {
  font-size: var(--font-small);
  color: var(--danger);
  font-weight: 500;
}

.inc-confirm-strip {
  padding: 10px 12px;
  background: var(--warning-soft);
  border: 1px solid var(--warning-border);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.inc-confirm-text code {
  display: block;
  margin-top: 6px;
}

.inc-confirm-text {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  color: var(--warning-text);
  font-size: var(--font-small);
  flex: 1 1 320px;
  min-width: 0;
  overflow-wrap: anywhere;
}

.inc-confirm-text > svg,
.inc-decision-btns .btn > svg {
  flex-shrink: 0;
}

.inc-confirm-btns,
.inc-decision-btns {
  min-width: 0;
  max-width: 100%;
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.inc-decision-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.inc-decision-hint {
  font-size: var(--font-small);
}

.inc-decision-btns .btn {
  min-width: 0;
  max-width: 100%;
  height: auto;
  min-height: 32px;
  padding-block: 6px;
  white-space: normal;
  line-height: 1.4;
  overflow-wrap: anywhere;
}

.btn.inc-btn-success {
  background: var(--success);
  border-color: var(--success);
  color: #ffffff;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-weight: 600;
}

.btn.inc-btn-success:hover:not(:disabled) {
  background: var(--success-text);
  border-color: var(--success-text);
  color: #ffffff;
}

.btn.inc-btn-danger-soft {
  background: var(--danger-soft);
  border-color: var(--danger-border);
  color: var(--danger);
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-weight: 600;
}

.btn.inc-btn-danger-soft:hover:not(:disabled) {
  background: #fee2e2;
  border-color: #fca5a5;
  color: var(--danger-hover);
}

.inc-mono {
  font-family: Consolas, 'JetBrains Mono', monospace;
}

</style>
