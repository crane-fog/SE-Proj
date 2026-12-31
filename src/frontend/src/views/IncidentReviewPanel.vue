<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { AlertCircle, AlertTriangle, Check, CheckCircle2, Clock, Copy, History, Info, Lock, Plus, RefreshCw, ShieldAlert, ShieldCheck, Trash2 } from 'lucide-vue-next';
import { post } from '../api/client';
import type {
  Execution,
  ExecutionReviewHistory,
  ExecutionReviewReceipt,
  SubmitExecutionReview,
} from '../api/models';
import {
  INCIDENT_STATUS_META,
  createIdempotencyKey,
  formatTimestamp,
  isValidUuid,
  parseApiError,
  shortId,
} from './IncidentHelpers';

const props = defineProps<{
  execution: Execution;
  incidentVersion: number;
  hasBaseline: boolean;
  reviewHistory: ExecutionReviewHistory | null;
  loading: boolean;
  error: string | null;
  isForbidden: boolean;
}>();

const emit = defineEmits<{
  (e: 'retry'): void;
  (e: 'refresh'): void;
  (e: 'submitted', receipt: ExecutionReviewReceipt): void;
}>();

// Local form state — decoupled from 2s polling so typing is never clobbered
const remoteEnded = ref(false);
const evidence = ref('');
const probeId = ref('');
const probeIdTouched = ref(false);
const repairSteps = ref<string[]>([]);
const newStepDraft = ref('');

const validationError = ref<string | null>(null);
const submitting = ref(false);
const submitError = ref<{ message: string; isConflict: boolean } | null>(null);
const submitFeedback = ref<{
  tone: 'success' | 'warn';
  message: string;
} | null>(null);
const copiedProbe = ref(false);

// Idempotency key cache for exact-parameter retries
const idemCache = ref<{ sig: string; requestId: string } | null>(null);

// Reset form ONLY when switching to another execution_id
watch(
  () => props.execution.execution_id,
  (newId, oldId) => {
    if (newId !== oldId) {
      remoteEnded.value = false;
      evidence.value = '';
      probeId.value = '';
      probeIdTouched.value = false;
      repairSteps.value = [];
      newStepDraft.value = '';
      validationError.value = null;
      submitError.value = null;
      submitFeedback.value = null;
      idemCache.value = null;
    }
  },
);

// Gently prefill latest_probe_id ONLY if user has never touched probe_id and field is blank
watch(
  () => props.reviewHistory?.latest_probe_id,
  (latestId) => {
    if (latestId && !probeIdTouched.value && !probeId.value.trim()) {
      probeId.value = latestId;
    }
  },
  { immediate: true },
);

const effectiveIncidentVersion = computed(() =>
  Math.max(props.incidentVersion, props.reviewHistory?.incident_version ?? 0),
);

const isIsolated = computed(
  () => props.reviewHistory?.isolated ?? props.execution.node_isolated,
);

const canSubmit = computed(
  () =>
    !props.isForbidden &&
    props.execution.phase === 'ManualReview' &&
    isIsolated.value,
);

const isWaitingManualReview = computed(
  () => props.execution.phase === 'TimeoutUncertain',
);

const records = computed(() => props.reviewHistory?.items ?? []);

const willRemainIsolatedHint = computed(() => {
  if (!canSubmit.value) return null;
  if (!remoteEnded.value) {
    return '尚未勾选确认远端命令已结束，现在提交只会保存记录，节点仍保持隔离。';
  }
  if (props.hasBaseline && !probeId.value.trim()) {
    return '未填写探测快照 ID，现在提交只会保存记录、暂不解除隔离；等新的探测结果出来后再补填提交即可。';
  }
  return null;
});

function addRepairStep() {
  const trimmed = newStepDraft.value.trim();
  if (!trimmed) return;
  repairSteps.value = [...repairSteps.value, trimmed];
  newStepDraft.value = '';
  idemCache.value = null;
}

function removeRepairStep(index: number) {
  repairSteps.value = repairSteps.value.filter((_, i) => i !== index);
  idemCache.value = null;
}

function updateRepairStep(index: number, value: string) {
  const next = [...repairSteps.value];
  next[index] = value;
  repairSteps.value = next;
  idemCache.value = null;
}

function applyLatestProbeId() {
  if (!props.reviewHistory?.latest_probe_id) return;
  probeId.value = props.reviewHistory.latest_probe_id;
  probeIdTouched.value = true;
  validationError.value = null;
  idemCache.value = null;
}

async function copyLatestProbe() {
  if (!props.reviewHistory?.latest_probe_id) return;
  try {
    await navigator.clipboard.writeText(props.reviewHistory.latest_probe_id);
    copiedProbe.value = true;
    window.setTimeout(() => {
      copiedProbe.value = false;
    }, 1500);
  } catch {
    // Clipboard unavailable
  }
}

function buildSanitizedSteps(): string[] {
  const steps = repairSteps.value.map((s) => s.trim()).filter(Boolean);
  const draft = newStepDraft.value.trim();
  if (draft) steps.push(draft);
  return steps;
}

function getRequestId(sig: string): string {
  if (idemCache.value && idemCache.value.sig === sig) {
    return idemCache.value.requestId;
  }
  const requestId = createIdempotencyKey();
  idemCache.value = { sig, requestId };
  return requestId;
}

async function submitReview() {
  if (!canSubmit.value || submitting.value) return;

  const trimmedEvidence = evidence.value.trim();
  if (!trimmedEvidence) {
    validationError.value = '请填写核查说明（写清楚怎么确认远端命令已结束，请勿包含密码或密钥）。';
    return;
  }

  const trimmedProbe = probeId.value.trim();
  if (trimmedProbe && !isValidUuid(trimmedProbe)) {
    validationError.value = '快照 ID 格式不对，请输入完整的 UUID 或留空。';
    return;
  }

  const steps = buildSanitizedSteps();
  validationError.value = null;
  submitError.value = null;
  submitFeedback.value = null;

  const sig = JSON.stringify({
    execution_id: props.execution.execution_id,
    incident_id: props.execution.incident_id,
    incident_version: effectiveIncidentVersion.value,
    remote_ended: remoteEnded.value,
    evidence: trimmedEvidence,
    probe_id: trimmedProbe || undefined,
    repair_steps: steps,
  });

  const payload: SubmitExecutionReview = {
    execution_id: props.execution.execution_id,
    incident_id: props.execution.incident_id,
    incident_version: effectiveIncidentVersion.value,
    request_id: getRequestId(sig),
    remote_ended: remoteEnded.value,
    evidence: trimmedEvidence,
    repair_steps: steps,
    ...(trimmedProbe ? { probe_id: trimmedProbe } : {}),
  };

  submitting.value = true;
  try {
    const receipt = await post<ExecutionReviewReceipt>(
      '/executions/review',
      payload,
    );
    idemCache.value = null;
    // Clear submitted draft text since record is persisted
    evidence.value = '';
    repairSteps.value = [];
    newStepDraft.value = '';

    if (!receipt.isolated) {
      remoteEnded.value = false;
      const stLabel =
        INCIDENT_STATUS_META[receipt.incident_status]?.label ??
        receipt.incident_status;
      submitFeedback.value = {
        tone: 'success',
        message: `核查通过（记录 #${shortId(
          receipt.review_id,
        )}）：节点隔离已解除，故障当前状态为「${stLabel}」。`,
      };
    } else {
      submitFeedback.value = {
        tone: 'warn',
        message: `核查记录已保存（#${shortId(
          receipt.review_id,
        )}），但条件还不满足，节点仍处于隔离状态。请确认远端命令已结束并补充最新基线快照后再提交。`,
      };
    }

    emit('submitted', receipt);
  } catch (err) {
    const parsed = parseApiError(err);
    submitError.value = {
      message: parsed.message,
      isConflict: parsed.isConflict,
    };
    if (parsed.code === 400 || parsed.isConflict) {
      idemCache.value = null;
      emit('refresh');
    }
  } finally {
    submitting.value = false;
  }
}
</script>

<template>
  <section
    id="incident-review-panel"
    class="card flush inc-panel"
    :class="{ 'is-isolated-card': isIsolated }"
  >
    <div
      class="card-header inc-panel-header"
      :class="{ 'is-isolated-head': isIsolated }"
    >
      <div class="card-title inc-panel-title">
        <Lock v-if="isIsolated" :size="15" class="inc-ico-red" />
        <span>节点隔离核查</span>
        <span
          class="badge"
          :class="isIsolated ? 'inc-tag-red' : 'inc-tag-green'"
        >
          {{ isIsolated ? '隔离中 需核查解除' : '隔离已解除' }}
        </span>
        <span class="badge">历史记录 {{ records.length }} 条</span>
      </div>

      <div class="inc-rev-meta">
        <span class="badge">事件版本 v{{ effectiveIncidentVersion }}</span>
        <code class="inc-mono muted">exec #{{ shortId(execution.execution_id) }}</code>
      </div>
    </div>

    <div class="inc-panel-body">
      <div v-if="isForbidden" class="inc-alert inc-alert-warn">
        <div class="inc-alert-main">
          <ShieldAlert :size="15" />
          <span>权限不足，仅管理员可查看或提交隔离核查记录。</span>
        </div>
      </div>

      <div v-else-if="error" class="inc-alert inc-alert-danger">
        <div class="inc-alert-main">
          <AlertCircle :size="15" />
          <span>读取隔离核查历史失败：{{ error }}</span>
        </div>
        <button type="button" class="btn sm" @click="emit('retry')">
          <RefreshCw :size="12" />
          <span>重试</span>
        </button>
      </div>

      <template v-else>
        <!-- Guidance Banner based on phase & baseline -->
        <div v-if="isWaitingManualReview" class="inc-alert inc-alert-warn">
          <div class="inc-alert-main">
            <RefreshCw :size="15" class="spin" />
            <span>
              正在整理异常状态，请稍等片刻，页面刷新后即可提交核查。
            </span>
          </div>
        </div>

        <div
          v-else-if="!isIsolated || execution.phase === 'UncertainClosed'"
          class="inc-alert inc-alert-success"
        >
          <div class="inc-alert-main">
            <ShieldCheck :size="15" />
            <span>
              <strong>节点隔离已解除：</strong>
              原任务已终止，下方保留历史核查记录。
            </span>
          </div>
        </div>

        <div v-else class="inc-alert inc-alert-info">
          <div class="inc-alert-main">
            <Info :size="15" />
            <div>
              <strong>解除隔离条件：</strong>
              <span v-if="hasBaseline">
                本故障关联了基线。确认远端命令已结束并填上最新探测快照 ID 即可解除隔离；如果快照显示已恢复会自动结案，否则转人工继续处理。暂时没有快照也可以先保存记录。
              </span>
              <span v-else>
                本故障未关联基线，不用填快照 ID。确认远端命令已结束并说明情况即可解除隔离，之后在顶部点「人工结案」即可。
              </span>
            </div>
          </div>
        </div>

        <!-- Latest Probe Shortcut -->
        <div
          v-if="reviewHistory?.latest_probe_id"
          class="inc-probe-shortcut"
        >
          <div class="inc-probe-info">
            <span class="muted">同节点同基线最新有效快照：</span>
            <code class="inc-mono">{{ reviewHistory.latest_probe_id }}</code>
          </div>
          <div class="inc-probe-btns">
            <button
              type="button"
              class="btn sm"
              @click="copyLatestProbe"
            >
              <Check v-if="copiedProbe" :size="12" />
              <Copy v-else :size="12" />
              <span>{{ copiedProbe ? '已复制' : '复制' }}</span>
            </button>
            <button
              v-if="canSubmit"
              type="button"
              class="btn primary sm"
              @click="applyLatestProbeId"
            >
              一键填入核查表单
            </button>
          </div>
        </div>

        <!-- Feedback banners -->
        <div
          v-if="submitFeedback"
          class="inc-alert"
          :class="
            submitFeedback.tone === 'success'
              ? 'inc-alert-success'
              : 'inc-alert-warn'
          "
        >
          <div class="inc-alert-main">
            <CheckCircle2 v-if="submitFeedback.tone === 'success'" :size="15" />
            <AlertTriangle v-else :size="15" />
            <span>{{ submitFeedback.message }}</span>
          </div>
        </div>

        <div
          v-if="submitError"
          class="inc-alert"
          :class="submitError.isConflict ? 'inc-alert-warn' : 'inc-alert-danger'"
        >
          <div class="inc-alert-main">
            <AlertTriangle v-if="submitError.isConflict" :size="15" />
            <AlertCircle v-else :size="15" />
            <div>
              <strong>{{ submitError.isConflict ? '事件版本或状态冲突' : '提交核查失败' }}：</strong>
              <span>{{ submitError.message }}</span>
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

        <!-- Evidence Submission Form (ManualReview + Isolated) -->
        <form
          v-if="canSubmit"
          class="inc-rev-form"
          @submit.prevent="submitReview"
        >
          <div class="inc-form-title">提交隔离核查证据</div>

          <label class="inc-check-card" :class="{ checked: remoteEnded }">
            <input
              v-model="remoteEnded"
              type="checkbox"
              :disabled="submitting"
              @change="idemCache = null"
            />
            <div>
              <strong>我已确认远端命令已完全结束或从未启动</strong>
              <p class="muted">
                例如已直接登录服务器检查进程、服务状态和日志，确认之前发出的命令没有在后台继续运行。
              </p>
            </div>
          </label>

          <div class="field inc-field">
            <label for="inc-rev-evidence" class="inc-field-label">
              核查说明 <span class="inc-req">*</span>
            </label>
            <textarea
              id="inc-rev-evidence"
              v-model="evidence"
              rows="3"
              placeholder="写清楚现场核实过程，以及如何确认远端命令已结束或未启动（请勿包含密码或密钥）"
              :disabled="submitting"
              @input="
                validationError = null;
                idemCache = null;
              "
            />
          </div>

          <div class="field inc-field">
            <label for="inc-rev-probe" class="inc-field-label">
              现场探测快照 ID（{{ hasBaseline ? '有基线解除隔离时必填' : '无基线可留空' }}）
            </label>
            <input
              id="inc-rev-probe"
              v-model="probeId"
              type="text"
              placeholder="可选：输入同节点同基线有效探测快照 UUID"
              :disabled="submitting"
              @input="
                probeIdTouched = true;
                validationError = null;
                idemCache = null;
              "
            />
          </div>

          <!-- Dynamic Repair Steps -->
          <div class="field inc-field">
            <label class="inc-field-label">
              实际执行的人工修复步骤（可选，没有可留空）
            </label>
            <div v-if="repairSteps.length > 0" class="inc-steps-editor">
              <div
                v-for="(st, idx) in repairSteps"
                :key="idx"
                class="inc-step-row"
              >
                <span class="inc-step-idx">{{ idx + 1 }}.</span>
                <input
                  type="text"
                  :value="st"
                  :disabled="submitting"
                  @input="
                    updateRepairStep(
                      idx,
                      ($event.target as HTMLInputElement).value,
                    )
                  "
                />
                <button
                  type="button"
                  class="inc-del-btn"
                  title="删除此步骤"
                  :disabled="submitting"
                  @click="removeRepairStep(idx)"
                >
                  <Trash2 :size="13" />
                </button>
              </div>
            </div>
            <div class="inc-step-add-row">
              <input
                v-model="newStepDraft"
                type="text"
                placeholder="输入一条修复步骤后点击添加（没有可留空）"
                :disabled="submitting"
                @keydown.enter.prevent="addRepairStep"
              />
              <button
                type="button"
                class="btn sm"
                :disabled="submitting || !newStepDraft.trim()"
                @click="addRepairStep"
              >
                <Plus :size="13" />
                <span>添加步骤</span>
              </button>
            </div>
          </div>

          <div v-if="willRemainIsolatedHint" class="inc-soft-warn">
            <AlertTriangle :size="14" />
            <span>{{ willRemainIsolatedHint }}</span>
          </div>

          <div v-if="validationError" class="inc-inline-err">
            {{ validationError }}
          </div>

          <div class="inc-form-footer">
            <span class="muted inc-tiny">
              基于当前版本 <code>v{{ effectiveIncidentVersion }}</code> 提交
            </span>
            <button
              type="submit"
              class="btn primary"
              :disabled="submitting"
            >
              <RefreshCw v-if="submitting" :size="13" class="spin" />
              <ShieldCheck v-else :size="14" />
              <span>
                {{
                  submitting
                    ? '提交核查中...'
                    : willRemainIsolatedHint
                      ? '保存阶段性核查证据'
                      : '提交核查证据并解除隔离'
                }}
              </span>
            </button>
          </div>
        </form>

        <!-- Review History Timeline -->
        <div class="inc-history-block">
          <div class="inc-history-head">
            <History :size="14" />
            <span>核查审计历史（按提交时间排列）</span>
            <RefreshCw v-if="loading" :size="12" class="spin muted" />
          </div>

          <div v-if="records.length === 0" class="inc-empty-box muted">
            暂无核查记录。
          </div>

          <div v-else class="inc-history-list">
            <article
              v-for="(rec, idx) in records"
              :key="rec.review_id"
              class="inc-rec-card"
            >
              <div class="inc-rec-top">
                <div class="inc-rec-left">
                  <strong>#{{ idx + 1 }}</strong>
                  <span
                    class="badge"
                    :class="rec.remote_ended ? 'inc-tag-green' : 'inc-tag-amber'"
                  >
                    {{ rec.remote_ended ? '确认远端已结束/未启动' : '尚未确认远端结束' }}
                  </span>
                  <code class="inc-mono muted" :title="rec.review_id">
                    review #{{ shortId(rec.review_id) }}
                  </code>
                  <code class="inc-mono muted" :title="rec.reviewer_id">
                    核查人 #{{ shortId(rec.reviewer_id) }}
                  </code>
                </div>
                <span class="inc-rec-time">
                  <Clock :size="12" />
                  {{ formatTimestamp(rec.created_at) }}
                </span>
              </div>

              <div class="inc-rec-body">
                <div class="inc-rec-evidence">{{ rec.evidence }}</div>

                <div v-if="rec.probe_id" class="inc-rec-probe">
                  <span class="muted">关联快照：</span>
                  <code class="inc-mono">{{ rec.probe_id }}</code>
                </div>

                <div v-if="rec.repair_steps.length > 0" class="inc-rec-steps">
                  <div class="inc-rec-steps-label">人工修复步骤：</div>
                  <ol>
                    <li v-for="(s, sIdx) in rec.repair_steps" :key="sIdx">
                      {{ s }}
                    </li>
                  </ol>
                </div>
              </div>
            </article>
          </div>
        </div>
      </template>
    </div>
  </section>
</template>

<style scoped>
.inc-panel.is-isolated-card {
  border: 2px solid var(--danger);
}

.inc-panel-header.is-isolated-head {
  background: var(--danger-soft);
  border-bottom-color: var(--danger-border);
}

.inc-panel-header.is-isolated-head .inc-panel-title {
  color: var(--danger-text);
}

.inc-rev-meta {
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

.inc-ico-red {
  color: var(--danger);
}

.inc-ico-green {
  color: var(--success);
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

.inc-probe-shortcut {
  padding: 8px 11px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-strong);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  font-size: var(--font-small);
}

.inc-probe-info {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  word-break: break-all;
}

.inc-probe-btns {
  display: flex;
  align-items: center;
  gap: 6px;
}

.inc-rev-form {
  padding: 12px;
  border: 1px solid var(--border-default);
  background: var(--bg-subtle);
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.inc-form-title {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-primary);
}

.inc-check-card {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  padding: 9px 11px;
  border: 1px solid var(--border-strong);
  background: #ffffff;
  cursor: pointer;
  font-size: var(--font-small);
}

.inc-check-card.checked {
  border-color: var(--success);
  background: var(--success-soft);
}

.inc-check-card input[type='checkbox'] {
  margin-top: 2px;
  width: 15px;
  height: 15px;
  flex-shrink: 0;
}

.inc-check-card p {
  margin: 3px 0 0;
  font-size: var(--font-small);
  line-height: 1.45;
}

.inc-field {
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

.inc-req {
  color: var(--danger);
}

.inc-field input[type='text'] {
  width: 100%;
  height: 32px;
  padding: 0 10px;
  border: 1px solid var(--border-strong);
  background: #ffffff;
  color: var(--text-primary);
  font-size: var(--font-small);
  font-family: inherit;
}

.inc-field textarea {
  width: 100%;
  padding: 7px 10px;
  border: 1px solid var(--border-strong);
  background: #ffffff;
  color: var(--text-primary);
  font-size: var(--font-small);
  font-family: inherit;
}

.inc-field input[type='text']:focus,
.inc-field textarea:focus {
  outline: none;
  border-color: var(--accent);
  box-shadow: 0 0 0 2px rgba(0, 100, 217, 0.12);
}

.inc-steps-editor {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.inc-step-row {
  display: flex;
  align-items: center;
  gap: 6px;
}

.inc-step-idx {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-secondary);
  min-width: 18px;
}

.inc-del-btn {
  border: 1px solid var(--danger-border);
  background: var(--danger-soft);
  color: var(--danger);
  width: 30px;
  height: 30px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
}

.inc-step-add-row {
  display: flex;
  align-items: center;
  gap: 6px;
}

.inc-soft-warn {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  padding: 7px 10px;
  background: var(--warning-soft);
  border: 1px solid var(--warning-border);
  color: var(--warning-text);
  font-size: var(--font-small);
  line-height: 1.45;
}

.inc-inline-err {
  color: var(--danger);
  font-size: var(--font-small);
  font-weight: 500;
}

.inc-form-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  padding-top: 6px;
  border-top: 1px solid var(--border-default);
}

.inc-tiny {
  font-size: var(--font-small);
}

.inc-history-block {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.inc-history-head {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-secondary);
}

.inc-empty-box {
  padding: 12px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-subtle);
  font-size: var(--font-small);
}

.inc-history-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.inc-rec-card {
  border: 1px solid var(--border-default);
  overflow: hidden;
  background: #ffffff;
}

.inc-rec-top {
  padding: 7px 10px;
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--bg-muted);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
  font-size: var(--font-small);
}

.inc-rec-left {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.inc-rec-time {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--text-muted);
  font-variant-numeric: tabular-nums;
}

.inc-rec-body {
  padding: 9px 11px;
  display: flex;
  flex-direction: column;
  gap: 7px;
  font-size: var(--font-small);
}

.inc-rec-evidence {
  color: var(--text-primary);
  line-height: 1.55;
  white-space: pre-wrap;
  word-break: break-word;
}

.inc-rec-probe {
  font-size: var(--font-small);
  word-break: break-all;
}

.inc-rec-steps {
  padding: 7px 10px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-default);
}

.inc-rec-steps-label {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-secondary);
  margin-bottom: 4px;
}

.inc-rec-steps ol {
  margin: 0;
  padding-left: 18px;
  display: flex;
  flex-direction: column;
  gap: 3px;
  color: var(--text-primary);
}

.inc-mono {
  font-family: Consolas, 'JetBrains Mono', monospace;
}

</style>
