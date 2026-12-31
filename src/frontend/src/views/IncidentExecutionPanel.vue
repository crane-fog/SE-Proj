<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { AlertCircle, AlertTriangle, ArrowRight, Check, CheckCircle2, ChevronDown, ChevronRight, Clock, Copy, Info, Lock, RefreshCw, ShieldAlert, Terminal, XCircle } from 'lucide-vue-next';
import type {
  Execution,
  ExecutionPhase,
  ExecutionStep,
  Observation,
  PlanAction,
  PlanDetail,
} from '../api/models';
import {
  EXECUTION_PHASE_META,
  EXECUTION_STEP_STATUS_META,
  INCIDENT_STATUS_META,
  formatDuration,
  formatTimestamp,
  formatValue,
  shortId,
} from './IncidentHelpers';

const props = defineProps<{
  execution: Execution | null;
  executionPlan: PlanDetail | null;
  hasBaseline: boolean;
  isolatedIncidentId: string | null;
  loading: boolean;
  error: string | null;
  nowMs: number;
}>();

const emit = defineEmits<{
  (e: 'retry'): void;
  (e: 'selectIncident', incidentId: string): void;
  (e: 'scrollToReview'): void;
}>();

// Preserve expanded step output state across 2s polls; reset only when execution_id changes
const expandedStepSeqs = ref<Set<number>>(new Set());
const collapsedStepSeqs = ref<Set<number>>(new Set());
const copiedKey = ref<string | null>(null);

watch(
  () => props.execution?.execution_id,
  (newId, oldId) => {
    if (newId !== oldId) {
      expandedStepSeqs.value = new Set();
      collapsedStepSeqs.value = new Set();
    }
  },
);

const phaseMeta = computed(() =>
  props.execution ? EXECUTION_PHASE_META[props.execution.phase] : null,
);

const actionMap = computed(() => {
  const map = new Map<number, PlanAction>();
  if (props.executionPlan) {
    for (const act of props.executionPlan.actions) {
      map.set(act.seq_no, act);
    }
  }
  return map;
});

const sortedSteps = computed(() => {
  if (!props.execution) return [];
  return [...props.execution.steps].sort((a, b) => a.seq_no - b.seq_no);
});

const isIsolatedByThisExecution = computed(() => {
  if (!props.execution || !props.execution.node_isolated) return false;
  if (!props.execution.isolated_execution_id) {
    return (
      props.execution.phase === 'ManualReview' ||
      props.execution.phase === 'TimeoutUncertain'
    );
  }
  return props.execution.isolated_execution_id === props.execution.execution_id;
});

const isIsolatedByOtherExecution = computed(() => {
  if (!props.execution || !props.execution.node_isolated) return false;
  return (
    Boolean(props.execution.isolated_execution_id) &&
    props.execution.isolated_execution_id !== props.execution.execution_id
  );
});

const isNoBaselineCompletedEscalated = computed(
  () =>
    !props.hasBaseline &&
    props.execution?.phase === 'Completed' &&
    props.execution?.incident_status === 'Escalated',
);

interface PipelineStage {
  key: string;
  label: string;
  state: 'done' | 'active' | 'error' | 'warn' | 'skipped' | 'pending';
  note?: string;
}

const pipelineStages = computed<PipelineStage[]>(() => {
  if (!props.execution) return [];
  const p: ExecutionPhase = props.execution.phase;

  const sQueued: PipelineStage = {
    key: 'queued',
    label: '1. 排队调度',
    state: p === 'Queued' ? 'active' : 'done',
  };

  let preState: PipelineStage['state'] = 'pending';
  if (p === 'PreChecking') preState = 'active';
  else if (p === 'PreCheckAborted') preState = 'warn';
  else if (p !== 'Queued') preState = 'done';

  const sPrecheck: PipelineStage = {
    key: 'precheck',
    label: '2. 只读预检',
    state: preState,
    note: p === 'PreCheckAborted' ? '预检中止' : undefined,
  };

  let runState: PipelineStage['state'] = 'pending';
  let runNote: string | undefined;
  if (p === 'Running') {
    runState = 'active';
    if (props.execution.current_seq_no) {
      runNote = `第 #${props.execution.current_seq_no} 步`;
    }
  } else if (p === 'PreCheckAborted') {
    runState = 'skipped';
    runNote = '未执行';
  } else if (p === 'ExecutionAborted') {
    runState = 'warn';
    runNote = '执行中止';
  } else if (p === 'PartialFailed') {
    runState = 'error';
    runNote = '遇错中止';
  } else if (p === 'TimeoutUncertain' || p === 'ManualReview') {
    runState = 'error';
    runNote = '结果未知/已隔离';
  } else if (p === 'UncertainClosed') {
    runState = 'warn';
    runNote = '核查已关闭';
  } else if (
    p === 'Verifying' ||
    p === 'Completed' ||
    p === 'VerificationFailed' ||
    p === 'VerificationUncertain'
  ) {
    runState = 'done';
  }

  const sRun: PipelineStage = {
    key: 'running',
    label: '3. 顺序执行',
    state: runState,
    note: runNote,
  };

  let verifyState: PipelineStage['state'] = 'pending';
  let verifyNote: string | undefined;
  if (p === 'Verifying') {
    verifyState = 'active';
  } else if (p === 'Completed') {
    if (!props.hasBaseline && !props.execution.verification) {
      verifyState = 'skipped';
      verifyNote = '无基线跳过';
    } else {
      verifyState = 'done';
      verifyNote = '复查正常';
    }
  } else if (p === 'VerificationFailed') {
    verifyState = 'error';
    verifyNote = '仍存在异常';
  } else if (p === 'VerificationUncertain') {
    verifyState = 'warn';
    verifyNote = '采集异常';
  } else if (
    p === 'PreCheckAborted' ||
    p === 'ExecutionAborted' ||
    p === 'PartialFailed' ||
    p === 'TimeoutUncertain' ||
    p === 'ManualReview' ||
    p === 'UncertainClosed'
  ) {
    verifyState = 'skipped';
    verifyNote = '未进入复检';
  }

  const sVerify: PipelineStage = {
    key: 'verify',
    label: '4. 基线复检',
    state: verifyState,
    note: verifyNote,
  };

  return [sQueued, sPrecheck, sRun, sVerify];
});

function isStepOutputOpen(step: ExecutionStep): boolean {
  if (expandedStepSeqs.value.has(step.seq_no)) return true;
  if (collapsedStepSeqs.value.has(step.seq_no)) return false;
  if (step.status === 'Failed' || step.status === 'Uncertain') return true;
  const text = step.redacted_output ?? '';
  return text.length > 0 && text.length <= 200 && text.split('\n').length <= 3;
}

function toggleStepOutput(seqNo: number, currentlyOpen: boolean) {
  const nextExp = new Set(expandedStepSeqs.value);
  const nextCol = new Set(collapsedStepSeqs.value);
  if (currentlyOpen) {
    nextExp.delete(seqNo);
    nextCol.add(seqNo);
  } else {
    nextCol.delete(seqNo);
    nextExp.add(seqNo);
  }
  expandedStepSeqs.value = nextExp;
  collapsedStepSeqs.value = nextCol;
}

async function copyText(key: string, text: string) {
  try {
    await navigator.clipboard.writeText(text);
    copiedKey.value = key;
    window.setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = null;
    }, 1500);
  } catch {
    // Clipboard unavailable
  }
}

function countDiffErrors(obs: Observation): number {
  return obs.differences.filter((d) => Boolean(d.error)).length;
}
</script>

<template>
  <section class="card flush inc-panel">
    <div class="card-header inc-panel-header">
      <div class="card-title inc-panel-title">
        <span>执行与复检</span>
        <span
          v-if="execution && phaseMeta"
          class="badge"
          :class="`inc-tag-${phaseMeta.tone}`"
        >
          <RefreshCw v-if="phaseMeta.inProgress" :size="11" class="spin" />
          {{ phaseMeta.label }}
        </span>
        <span
          v-if="execution?.node_isolated"
          class="badge inc-tag-red"
        >
          <Lock :size="11" />
          节点隔离中
        </span>
      </div>

      <div v-if="execution" class="inc-exec-head-right">
        <code class="inc-mono muted" :title="execution.execution_id">
          exec #{{ shortId(execution.execution_id) }}
        </code>
        <span class="badge">
          事件状态：{{
            INCIDENT_STATUS_META[execution.incident_status]?.label ??
            execution.incident_status
          }}
        </span>
      </div>
    </div>

    <div class="inc-panel-body">
      <div v-if="error" class="inc-alert inc-alert-danger">
        <div class="inc-alert-main">
          <AlertCircle :size="15" />
          <span>读取执行详情失败：{{ error }}</span>
        </div>
        <button type="button" class="btn sm" @click="emit('retry')">
          <RefreshCw :size="12" />
          <span>重试</span>
        </button>
      </div>

      <div v-else-if="loading && !execution" class="inc-loading-row">
        <RefreshCw :size="15" class="spin" />
        <span>正在加载后台执行进展...</span>
      </div>

      <div v-else-if="!execution" class="muted inc-empty-msg">
        暂无执行记录。
      </div>

      <template v-else>
        <!-- 4-Stage Pipeline Indicator -->
        <div class="inc-pipeline" aria-label="执行阶段进度">
          <div
            v-for="stage in pipelineStages"
            :key="stage.key"
            class="inc-stage"
            :class="`state-${stage.state}`"
          >
            <div class="inc-stage-top">
              <CheckCircle2 v-if="stage.state === 'done'" :size="14" />
              <RefreshCw
                v-else-if="stage.state === 'active'"
                :size="14"
                class="spin"
              />
              <XCircle v-else-if="stage.state === 'error'" :size="14" />
              <AlertTriangle v-else-if="stage.state === 'warn'" :size="14" />
              <Clock v-else :size="14" />
              <span class="inc-stage-label">{{ stage.label }}</span>
            </div>
            <div v-if="stage.note" class="inc-stage-note">{{ stage.note }}</div>
          </div>
        </div>

        <!-- Phase Explanation & Timing Metadata -->
        <div class="inc-exec-meta-card">
          <div class="inc-exec-summary">
            {{ phaseMeta?.summary }}
          </div>
          <div class="inc-exec-kv-row">
            <div class="inc-kv">
              <span class="muted">执行 ID</span>
              <code class="inc-mono" :title="execution.execution_id">
                {{ shortId(execution.execution_id, 12) }}
              </code>
            </div>
            <div class="inc-kv">
              <span class="muted">关联计划</span>
              <code class="inc-mono" :title="execution.plan_id">
                {{ shortId(execution.plan_id, 12) }}
              </code>
            </div>
            <div v-if="execution.current_seq_no" class="inc-kv">
              <span class="muted">当前步骤号</span>
              <strong>#{{ execution.current_seq_no }}</strong>
            </div>
            <div class="inc-kv">
              <span class="muted">开始时间</span>
              <span>{{ formatTimestamp(execution.created_at) }}</span>
            </div>
            <div class="inc-kv">
              <span class="muted">结束时间</span>
              <span>{{ formatTimestamp(execution.finished_at) }}</span>
            </div>
            <div class="inc-kv">
              <span class="muted">耗时</span>
              <span>
                {{
                  formatDuration(
                    execution.created_at,
                    execution.finished_at ?? (phaseMeta?.inProgress ? nowMs : undefined),
                  )
                }}
              </span>
            </div>
          </div>
        </div>

        <!-- Special Banner: No-baseline Completed awaiting manual resolve -->
        <div v-if="isNoBaselineCompletedEscalated" class="inc-alert inc-alert-info">
          <div class="inc-alert-main">
            <Info :size="15" />
            <span>
              <strong>无基线排障执行完成：</strong>所有修复命令均已成功执行。由于未配置基线，跳过自动复查；请确认业务恢复后点击顶部「人工结案」。
            </span>
          </div>
        </div>

        <!-- Abort Reason -->
        <div v-if="execution.abort_reason" class="inc-alert inc-alert-warn">
          <div class="inc-alert-main">
            <AlertTriangle :size="15" />
            <div>
              <strong>中止原因：</strong>
              <span>{{ execution.abort_reason }}</span>
            </div>
          </div>
        </div>

        <!-- Node Isolation Alert: Caused by THIS execution -->
        <div v-if="isIsolatedByThisExecution" class="inc-alert inc-alert-danger">
          <div class="inc-alert-main">
            <ShieldAlert :size="16" />
            <div>
              <strong>本次执行已触发节点隔离（暂停自动重发与后续变更）：</strong>
              <span>
                {{
                  execution.isolation_reason ||
                  '刚才的命令结果未知，请先确认远端是否已结束，再提交核查记录解除隔离。'
                }}
              </span>
            </div>
          </div>
          <button
            type="button"
            class="btn danger sm"
            @click="emit('scrollToReview')"
          >
            <span>前往隔离核查</span>
            <ArrowRight :size="13" />
          </button>
        </div>

        <!-- Node Isolation Alert: Caused by ANOTHER execution on the same node -->
        <div v-else-if="isIsolatedByOtherExecution" class="inc-alert inc-alert-danger">
          <div class="inc-alert-main">
            <Lock :size="16" />
            <div>
              <strong>该节点当前因另一执行任务处于隔离状态：</strong>
              <span>
                隔离来源为任务
                <code class="inc-mono">#{{ shortId(execution.isolated_execution_id) }}</code>
                <template v-if="execution.isolation_reason">
                  （{{ execution.isolation_reason }}）
                </template>
                。请先处理该任务的核查并解除隔离，才能继续操作此节点。
              </span>
            </div>
          </div>
          <button
            v-if="isolatedIncidentId"
            type="button"
            class="btn danger sm"
            @click="emit('selectIncident', isolatedIncidentId)"
          >
            <span>跳转至隔离故障单</span>
            <ArrowRight :size="13" />
          </button>
        </div>

        <!-- Execution Steps Table -->
        <div class="inc-sub-block">
          <div class="inc-sub-head">
            <span class="inc-sub-label">
              <Terminal :size="13" />
              逐步执行记录（{{ sortedSteps.length }} 步）
            </span>
            <span class="muted inc-tiny">
              每条命令发送前都会先记录，断连或重启后也能查到发过什么
            </span>
          </div>

          <div v-if="sortedSteps.length === 0" class="inc-empty-box muted">
            {{
              execution.phase === 'Queued' || execution.phase === 'PreChecking'
                ? '尚未进入命令下发阶段，等待预检完成后逐步展示。'
                : '本次执行未产生命令下发步骤记录。'
            }}
          </div>

          <div v-else class="inc-table-scroll">
            <table class="inc-exec-table">
              <thead>
                <tr>
                  <th style="width: 190px">步骤 / 动作说明</th>
                  <th>命令模板</th>
                  <th style="width: 122px">执行状态</th>
                  <th style="width: 72px">退出码</th>
                  <th style="width: 142px">完成时间</th>
                  <th style="width: 96px; text-align: right">脱敏输出</th>
                </tr>
              </thead>
              <tbody>
                <template v-for="step in sortedSteps" :key="step.seq_no">
                  <tr
                    :class="{
                      'row-failed':
                        step.status === 'Failed' || step.status === 'Uncertain',
                      'row-running':
                        step.status === 'DispatchIntent' &&
                        execution.phase === 'Running',
                    }"
                  >
                    <td data-label="执行步骤">
                      <div class="inc-step-title-cell">
                        <strong class="inc-mono">#{{ step.seq_no }}</strong>
                        <span v-if="actionMap.get(step.seq_no)">
                          {{ actionMap.get(step.seq_no)?.description }}
                        </span>
                        <span v-else class="muted">执行步骤 {{ step.seq_no }}</span>
                      </div>
                      <div v-if="actionMap.get(step.seq_no)" class="inc-step-risk">
                        <span
                          class="badge"
                          :class="
                            actionMap.get(step.seq_no)?.risk_level === 'MUTATING'
                              ? 'inc-tag-amber'
                              : 'inc-tag-green'
                          "
                        >
                          {{ actionMap.get(step.seq_no)?.risk_level }}
                        </span>
                      </div>
                    </td>
                    <td data-label="命令模板">
                      <code
                        v-if="actionMap.get(step.seq_no)"
                        class="inc-cmd-code"
                      >
                        {{ actionMap.get(step.seq_no)?.command }}
                      </code>
                      <span v-else class="muted">—</span>
                    </td>
                    <td data-label="执行状态">
                      <span
                        class="badge"
                        :class="`inc-tag-${EXECUTION_STEP_STATUS_META[step.status]?.tone ?? 'neutral'}`"
                      >
                        <RefreshCw
                          v-if="
                            step.status === 'DispatchIntent' &&
                            execution.phase === 'Running'
                          "
                          :size="10"
                          class="spin"
                        />
                        {{ EXECUTION_STEP_STATUS_META[step.status]?.label ?? step.status }}
                      </span>
                    </td>
                    <td data-label="退出码">
                      <span
                        v-if="step.exit_code !== undefined"
                        class="inc-exit-code"
                        :class="step.exit_code === 0 ? 'is-zero' : 'is-nonzero'"
                      >
                        {{ step.exit_code }}
                      </span>
                      <span v-else class="muted">—</span>
                    </td>
                    <td data-label="完成时间" class="inc-time-cell">
                      {{ formatTimestamp(step.finished_at) }}
                    </td>
                    <td data-label="脱敏输出" style="text-align: right">
                      <button
                        v-if="step.redacted_output !== undefined"
                        type="button"
                        class="inc-toggle-btn"
                        @click="toggleStepOutput(step.seq_no, isStepOutputOpen(step))"
                      >
                        <ChevronDown v-if="isStepOutputOpen(step)" :size="13" />
                        <ChevronRight v-else :size="13" />
                        <span>{{ isStepOutputOpen(step) ? '收起' : '查看' }}</span>
                      </button>
                      <span v-else class="muted">无输出</span>
                    </td>
                  </tr>

                  <tr
                    v-if="
                      step.redacted_output !== undefined && isStepOutputOpen(step)
                    "
                    class="row-output-detail"
                  >
                    <td colspan="6">
                      <div class="inc-step-output-wrap">
                        <div class="inc-step-output-bar">
                          <span>步骤 #{{ step.seq_no }} 脱敏标准输出 / 错误摘要</span>
                          <button
                            type="button"
                            class="inc-copy-mini"
                            @click="
                              copyText(`step-${step.seq_no}`, step.redacted_output || '')
                            "
                          >
                            <Check
                              v-if="copiedKey === `step-${step.seq_no}`"
                              :size="11"
                            />
                            <Copy v-else :size="11" />
                            <span>
                              {{ copiedKey === `step-${step.seq_no}` ? '已复制' : '复制' }}
                            </span>
                          </button>
                        </div>
                        <pre class="inc-code-block"><code>{{ step.redacted_output || '(空输出)' }}</code></pre>
                      </div>
                    </td>
                  </tr>
                </template>
              </tbody>
            </table>
          </div>
        </div>

        <!-- Precheck & Verification Snapshots -->
        <div
          v-if="execution.precheck || execution.verification"
          class="inc-obs-grid"
          :class="{ 'is-single': !(execution.precheck && execution.verification) }"
        >
          <!-- Precheck Snapshot -->
          <div v-if="execution.precheck" class="inc-obs-card">
            <div class="inc-obs-head">
              <div class="inc-obs-title">
                <strong>执行前检查</strong>
                <span
                  class="badge"
                  :class="
                    execution.precheck.differences.length > 0
                      ? 'inc-tag-amber'
                      : 'inc-tag-green'
                  "
                >
                  {{
                    execution.precheck.differences.length > 0
                      ? `${execution.precheck.differences.length} 项异常`
                      : '正常'
                  }}
                </span>
              </div>
              <div class="inc-obs-meta">
                <code class="inc-mono" :title="execution.precheck.probe_id">
                  probe #{{ shortId(execution.precheck.probe_id) }}
                </code>
                <span>{{ formatTimestamp(execution.precheck.observed_at) }}</span>
              </div>
            </div>

            <div class="inc-obs-body">
              <div
                v-if="execution.precheck.differences.length === 0"
                class="inc-obs-clean"
              >
                <CheckCircle2 :size="14" />
                <span>预检快照显示全部基线规则已符合期望状态。</span>
              </div>
              <div v-else class="inc-table-scroll">
                <table class="inc-diff-table">
                  <thead>
                    <tr>
                      <th>规则键</th>
                      <th>期望值</th>
                      <th>实测值 / 采集错误</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr
                      v-for="(diff, dIdx) in execution.precheck.differences"
                      :key="dIdx"
                    >
                      <td data-label="规则"><code class="inc-mono">{{ diff.rule_key }}</code></td>
                      <td data-label="期望值"><code class="inc-mono">{{ formatValue(diff.expected) }}</code></td>
                      <td data-label="实测值">
                        <span v-if="diff.error" class="inc-diff-err">
                          采集失败：{{ diff.error }}
                        </span>
                        <code v-else class="inc-diff-actual">
                          {{ formatValue(diff.actual) }}
                        </code>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </div>
          </div>

          <!-- Verification Snapshot -->
          <div
            v-if="execution.verification"
            class="inc-obs-card"
            :class="{
              'is-verify-failed':
                execution.phase === 'VerificationFailed' ||
                execution.phase === 'VerificationUncertain',
            }"
          >
            <div class="inc-obs-head">
              <div class="inc-obs-title">
                <strong>修复后基线复查</strong>
                <span
                  class="badge"
                  :class="
                    execution.verification.differences.length === 0
                      ? 'inc-tag-green'
                      : countDiffErrors(execution.verification) > 0
                        ? 'inc-tag-amber'
                        : 'inc-tag-red'
                  "
                >
                  {{
                    execution.verification.differences.length === 0
                      ? '复查通过，全部正常'
                      : `仍有 ${execution.verification.differences.length} 项异常`
                  }}
                </span>
              </div>
              <div class="inc-obs-meta">
                <button
                  type="button"
                  class="inc-copy-mini"
                  :title="`复制完整快照 ID：${execution.verification.probe_id}`"
                  @click="
                    copyText(
                      'verify-probe',
                      execution.verification.probe_id,
                    )
                  "
                >
                  <code class="inc-mono">
                    probe #{{ shortId(execution.verification.probe_id) }}
                  </code>
                  <Check v-if="copiedKey === 'verify-probe'" :size="11" />
                  <Copy v-else :size="11" />
                </button>
                <span>{{ formatTimestamp(execution.verification.observed_at) }}</span>
              </div>
            </div>

            <div class="inc-obs-body">
              <div
                v-if="execution.verification.differences.length === 0"
                class="inc-obs-clean"
              >
                <CheckCircle2 :size="14" />
                <span>复查通过，所有检查项都已符合基线。</span>
              </div>
              <div v-else class="inc-table-scroll">
                <table class="inc-diff-table">
                  <thead>
                    <tr>
                      <th>规则键</th>
                      <th>期望值</th>
                      <th>复检实测 / 错误</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr
                      v-for="(diff, dIdx) in execution.verification.differences"
                      :key="dIdx"
                    >
                      <td data-label="规则"><code class="inc-mono">{{ diff.rule_key }}</code></td>
                      <td data-label="期望值"><code class="inc-mono">{{ formatValue(diff.expected) }}</code></td>
                      <td data-label="复检实测">
                        <span v-if="diff.error" class="inc-diff-err">
                          采集失败：{{ diff.error }}
                        </span>
                        <code v-else class="inc-diff-actual">
                          {{ formatValue(diff.actual) }}
                        </code>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </div>
          </div>
        </div>
      </template>
    </div>
  </section>
</template>

<style scoped>
.inc-exec-head-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  font-size: var(--font-small);
}

.inc-panel-body {
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.inc-loading-row {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  color: var(--text-muted);
  font-size: var(--font-small);
  padding: 10px 0;
}

.inc-empty-msg {
  font-size: var(--font-small);
}

.inc-pipeline {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 8px;
}

.inc-stage {
  padding: 8px 10px;
  border: 1px solid var(--border-default);
  background: var(--bg-subtle);
  color: var(--text-muted);
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.inc-stage-top {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: var(--font-small);
  font-weight: 600;
}

.inc-stage-note {
  font-size: var(--font-small);
  padding-left: 19px;
}

.inc-stage.state-done {
  background: var(--success-soft);
  border-color: var(--success-border);
  color: var(--success-text);
}

.inc-stage.state-active {
  background: var(--accent-soft);
  border-color: var(--accent-border);
  color: var(--accent-hover);
  box-shadow: 0 0 0 1px rgba(0, 100, 217, 0.15);
}

.inc-stage.state-error {
  background: var(--danger-soft);
  border-color: var(--danger-border);
  color: var(--danger);
}

.inc-stage.state-warn {
  background: var(--warning-soft);
  border-color: var(--warning-border);
  color: var(--warning-text);
}

.inc-stage.state-skipped {
  background: var(--bg-subtle);
  border-style: dashed;
  color: #94a3b8;
}

.inc-exec-meta-card {
  padding: 10px 12px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-default);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.inc-exec-summary {
  font-size: var(--font-small);
  color: var(--text-primary);
  line-height: 1.5;
}

.inc-exec-kv-row {
  display: flex;
  flex-wrap: wrap;
  gap: 10px 18px;
  padding-top: 8px;
  border-top: 1px solid var(--border-default);
  font-size: var(--font-small);
}

.inc-kv {
  display: inline-flex;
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

.inc-sub-label {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-secondary);
}

.inc-tiny {
  font-size: var(--font-small);
}

.inc-empty-box {
  padding: 12px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-subtle);
  font-size: var(--font-small);
}

.inc-exec-table tr.row-failed {
  background: var(--danger-soft);
}

.inc-exec-table tr.row-running {
  background: var(--accent-soft);
}

.inc-exec-table tr.row-output-detail td,
.inc-exec-table tr.row-output-detail:hover td {
  padding: 0;
  background: var(--bg-subtle);
}

.inc-step-title-cell {
  display: flex;
  align-items: baseline;
  gap: 5px;
  color: var(--text-primary);
  font-weight: 500;
}

.inc-step-risk {
  margin-top: 4px;
}

.inc-cmd-code {
  font-family: Consolas, 'JetBrains Mono', monospace;
  font-size: var(--font-small);
  color: var(--text-primary);
  background: var(--bg-muted);
  border: 1px solid var(--border-default);
  padding: 2px 5px;
  display: inline-block;
  word-break: break-all;
}

.inc-exit-code {
  font-family: Consolas, 'JetBrains Mono', monospace;
  font-weight: 600;
  padding: 1px 6px;
  display: inline-block;
}

.inc-exit-code.is-zero {
  background: var(--success-soft);
  color: var(--success-text);
}

.inc-exit-code.is-nonzero {
  background: var(--danger-soft);
  color: var(--danger);
}

.inc-time-cell {
  font-variant-numeric: tabular-nums;
  color: var(--text-secondary);
  white-space: nowrap;
}

.inc-toggle-btn {
  border: 1px solid var(--border-strong);
  background: #ffffff;
  color: var(--text-secondary);
  padding: 2px 7px;
  font-size: var(--font-small);
  display: inline-flex;
  align-items: center;
  gap: 3px;
  cursor: pointer;
}

.inc-toggle-btn:hover {
  border-color: var(--accent);
  color: var(--accent);
}

.inc-step-output-wrap {
  margin: 6px 10px 10px;
  overflow: hidden;
  border: 1px solid var(--text-secondary);
}

.inc-step-output-bar {
  padding: 5px 10px;
  background: #1e293b;
  color: #cbd5e1;
  font-size: var(--font-small);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.inc-copy-mini {
  border: 1px solid var(--border-strong);
  background: #ffffff;
  color: var(--text-secondary);
  padding: 1px 6px;
  font-size: var(--font-small);
  display: inline-flex;
  align-items: center;
  gap: 4px;
  cursor: pointer;
}

.inc-copy-mini code {
  background: transparent;
  color: inherit;
  padding: 0;
  font-size: inherit;
}

.inc-step-output-bar .inc-copy-mini {
  border-color: #475569;
  background: var(--bg-code);
  color: #e2e8f0;
}

.inc-code-block {
  margin: 0;
  padding: 9px 11px;
  background: var(--bg-code);
  color: #e2e8f0;
  font-family: Consolas, 'JetBrains Mono', monospace;
  font-size: var(--font-small);
  line-height: 1.5;
  max-height: 240px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-word;
}

.inc-code-block code {
  background: transparent;
  color: inherit;
  padding: 0;
  border-radius: 0;
  font-size: inherit;
}

.inc-obs-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}

.inc-obs-grid.is-single {
  grid-template-columns: 1fr;
}

.inc-obs-card {
  border: 1px solid var(--border-default);
  overflow: hidden;
  background: #ffffff;
}

.inc-obs-card.is-verify-failed {
  border-color: #fca5a5;
}

.inc-obs-head {
  padding: 8px 10px;
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-default);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.inc-obs-title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  flex-wrap: wrap;
  font-size: var(--font-small);
  color: var(--text-primary);
}

.inc-obs-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: var(--font-small);
  color: var(--text-muted);
  flex-wrap: wrap;
}

.inc-obs-body {
  padding: 9px 10px;
}

.inc-obs-clean {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: var(--font-small);
  color: var(--success-text);
  font-weight: 500;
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

.inc-mono {
  font-family: Consolas, 'JetBrains Mono', monospace;
}

@media (max-width: 820px) {
  .inc-pipeline {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .inc-obs-grid {
    grid-template-columns: 1fr;
  }
}
</style>
