<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import {
  AlertCircle,
  AlertTriangle,
  CheckCircle2,
  Info,
  Plus,
  RefreshCw,
  Sparkles,
  Trash2,
  X,
} from 'lucide-vue-next';
import { post } from '../api/client';
import type {
  IncidentDetail,
  ResolutionReceipt,
  ResolveIncidentRequest,
} from '../api/models';
import {
  createIdempotencyKey,
  isValidUuid,
  parseApiError,
  shortId,
} from './IncidentHelpers';

const props = defineProps<{
  open: boolean;
  incident: IncidentDetail;
  nodeName: string;
  suggestedProbeId?: string;
}>();

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'refresh'): void;
  (e: 'resolved', receipt: ResolutionReceipt): void;
}>();

const evidence = ref('');
const repairSteps = ref<string[]>([]);
const newStepDraft = ref('');
const probeId = ref('');
const targetVersion = ref(props.incident.version);

const validationError = ref<string | null>(null);
const submitError = ref<{ message: string; isConflict: boolean } | null>(null);
const submitting = ref(false);
const idemCache = ref<{ sig: string; requestId: string } | null>(null);

const hasBaseline = computed(() => Boolean(props.incident.manifest_id));

const versionDrifted = computed(
  () => props.open && props.incident.version !== targetVersion.value,
);

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      // Initialize fresh form when opening modal
      evidence.value = '';
      repairSteps.value = [];
      newStepDraft.value = '';
      probeId.value = '';
      targetVersion.value = props.incident.version;
      validationError.value = null;
      submitError.value = null;
      idemCache.value = null;
    }
  },
);

function syncLatestVersion() {
  targetVersion.value = props.incident.version;
  submitError.value = null;
  idemCache.value = null;
}

function addStep() {
  const trimmed = newStepDraft.value.trim();
  if (!trimmed) return;
  repairSteps.value = [...repairSteps.value, trimmed];
  newStepDraft.value = '';
  idemCache.value = null;
}

function updateStep(index: number, value: string) {
  const next = [...repairSteps.value];
  next[index] = value;
  repairSteps.value = next;
  idemCache.value = null;
}

function removeStep(index: number) {
  repairSteps.value = repairSteps.value.filter((_, i) => i !== index);
  idemCache.value = null;
}

function useSuggestedProbe() {
  if (!props.suggestedProbeId) return;
  probeId.value = props.suggestedProbeId;
  validationError.value = null;
  idemCache.value = null;
}

function getRequestId(sig: string): string {
  if (idemCache.value && idemCache.value.sig === sig) {
    return idemCache.value.requestId;
  }
  const requestId = createIdempotencyKey();
  idemCache.value = { sig, requestId };
  return requestId;
}

function handleKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && props.open && !submitting.value) {
    emit('close');
  }
}

onMounted(() => {
  window.addEventListener('keydown', handleKeydown);
});

onUnmounted(() => {
  window.removeEventListener('keydown', handleKeydown);
});

async function submitResolve() {
  if (submitting.value) return;

  const trimmedEvidence = evidence.value.trim();
  if (!trimmedEvidence) {
    validationError.value = '请填写人工核查结论和恢复说明。';
    return;
  }

  const trimmedProbe = probeId.value.trim();
  if (trimmedProbe && !isValidUuid(trimmedProbe)) {
    validationError.value = '快照 ID 格式不对，请输入完整的 UUID 或留空。';
    return;
  }

  const steps = repairSteps.value.map((s) => s.trim()).filter(Boolean);
  const draft = newStepDraft.value.trim();
  if (draft) steps.push(draft);

  validationError.value = null;
  submitError.value = null;

  const sig = JSON.stringify({
    incident_id: props.incident.incident_id,
    version: targetVersion.value,
    evidence: trimmedEvidence,
    repair_steps: steps,
    probe_id: trimmedProbe || undefined,
  });

  const payload: ResolveIncidentRequest = {
    incident_id: props.incident.incident_id,
    version: targetVersion.value,
    request_id: getRequestId(sig),
    evidence: trimmedEvidence,
    repair_steps: steps,
    ...(trimmedProbe ? { probe_id: trimmedProbe } : {}),
  };

  submitting.value = true;
  try {
    const receipt = await post<ResolutionReceipt>('/incidents/resolve', payload);
    idemCache.value = null;
    emit('resolved', receipt);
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
  <Teleport to="body">
    <div
      v-if="open"
      class="inc-modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-labelledby="inc-resolve-modal-title"
      @click.self="!submitting && emit('close')"
    >
      <div class="inc-modal-card">
        <header class="inc-modal-head">
          <div class="inc-modal-title-wrap">
            <CheckCircle2 :size="17" class="inc-ico-green" />
            <div>
              <h3 id="inc-resolve-modal-title">人工结案确认</h3>
              <div class="inc-modal-sub">
                <span>{{ nodeName }}</span>
                <code class="inc-mono">#{{ shortId(incident.incident_id) }}</code>
                <span>目标版本 v{{ targetVersion }}</span>
                <span v-if="incident.rule_key"><code>{{ incident.rule_key }}</code></span>
              </div>
            </div>
          </div>
          <button
            type="button"
            class="inc-close-btn"
            aria-label="关闭弹窗"
            :disabled="submitting"
            @click="emit('close')"
          >
            <X :size="16" />
          </button>
        </header>

        <form class="inc-modal-body" @submit.prevent="submitResolve">
          <!-- Mode info banner -->
          <div class="inc-alert inc-alert-info">
            <Info :size="15" />
            <div>
              <template v-if="hasBaseline">
                <strong>有基线结案校验：</strong>
                提交后会依据所填快照验证是否恢复；如果快照 ID 留空，系统会自动做一次实时基线复查。
              </template>
              <template v-else>
                <strong>无基线排障结案：</strong>
                填写确认说明即可直接结案（请勿包含密码或密钥）。
              </template>
            </div>
          </div>

          <!-- Background version change warning -->
          <div v-if="versionDrifted" class="inc-alert inc-alert-warn">
            <div class="inc-alert-main">
              <AlertTriangle :size="15" />
              <span>
                事件版本已从 <strong>v{{ targetVersion }}</strong> 更新至
                <strong>v{{ incident.version }}</strong>，点击右侧按钮同步版本号（保留当前输入）。
              </span>
            </div>
            <button
              type="button"
              class="btn sm"
              @click="syncLatestVersion"
            >
              同步至 v{{ incident.version }}
            </button>
          </div>

          <!-- Submit Error / Conflict -->
          <div
            v-if="submitError"
            class="inc-alert"
            :class="submitError.isConflict ? 'inc-alert-warn' : 'inc-alert-danger'"
          >
            <div class="inc-alert-main">
              <AlertTriangle v-if="submitError.isConflict" :size="15" />
              <AlertCircle v-else :size="15" />
              <div>
                <strong>{{ submitError.isConflict ? '版本或状态冲突' : '人工结案失败' }}：</strong>
                <span>{{ submitError.message }}</span>
              </div>
            </div>
            <button
              type="button"
              class="btn sm"
              @click="
                emit('refresh');
                syncLatestVersion();
              "
            >
              <RefreshCw :size="12" />
              <span>刷新版本</span>
            </button>
          </div>

          <!-- Evidence -->
          <div class="field inc-field">
            <label for="inc-resolve-evidence" class="inc-field-label">
              核查结论与恢复说明 <span class="inc-req">*</span>
            </label>
            <textarea
              id="inc-resolve-evidence"
              v-model="evidence"
              rows="3"
              placeholder="例如：已手动修复配置并确认服务正常运行，日志无报错（请勿包含密码、密钥或 Token）"
              :disabled="submitting"
              @input="
                validationError = null;
                idemCache = null;
              "
            />
          </div>

          <!-- Repair steps -->
          <div class="field inc-field">
            <div class="inc-label-row">
              <label class="inc-field-label">
                实际执行的人工修复步骤（可选，没有可留空）
              </label>
              <span class="inc-distill-tag">
                <Sparkles :size="11" />
                填写后会生成待审记忆草案
              </span>
            </div>

            <div v-if="repairSteps.length > 0" class="inc-steps-list">
              <div
                v-for="(stepText, idx) in repairSteps"
                :key="idx"
                class="inc-step-row"
              >
                <span class="inc-step-num">{{ idx + 1 }}.</span>
                <input
                  type="text"
                  :value="stepText"
                  :disabled="submitting"
                  @input="
                    updateStep(idx, ($event.target as HTMLInputElement).value)
                  "
                />
                <button
                  type="button"
                  class="inc-del-btn"
                  title="删除步骤"
                  :disabled="submitting"
                  @click="removeStep(idx)"
                >
                  <Trash2 :size="13" />
                </button>
              </div>
            </div>

            <div class="inc-step-add-row">
              <input
                v-model="newStepDraft"
                type="text"
                placeholder="输入一条修复步骤后回车或点击添加"
                :disabled="submitting"
                @keydown.enter.prevent="addStep"
              />
              <button
                type="button"
                class="btn sm"
                :disabled="submitting || !newStepDraft.trim()"
                @click="addStep"
              >
                <Plus :size="13" />
                <span>添加</span>
              </button>
            </div>
            <p class="inc-help muted">
              填写修复步骤后，系统会自动整理成一条待审核的记忆草案。
            </p>
          </div>

          <!-- Optional Probe ID for baseline incidents -->
          <div v-if="hasBaseline" class="field inc-field">
            <div class="inc-label-row">
              <label for="inc-resolve-probe" class="inc-field-label">
                恢复验证快照 ID（可选）
              </label>
              <button
                v-if="suggestedProbeId"
                type="button"
                class="inc-link-btn"
                @click="useSuggestedProbe"
              >
                填入最近快照 #{{ shortId(suggestedProbeId) }}
              </button>
            </div>
            <input
              id="inc-resolve-probe"
              v-model="probeId"
              type="text"
              placeholder="留空则由服务端即时执行只读复检确认恢复"
              :disabled="submitting"
              @input="
                validationError = null;
                idemCache = null;
              "
            />
          </div>

          <div v-if="validationError" class="inc-inline-err">
            {{ validationError }}
          </div>

          <footer class="inc-modal-footer">
            <span class="muted inc-tiny">
              网络异常时可放心重试，不会重复生成草案
            </span>
            <div class="inc-modal-actions">
              <button
                type="button"
                class="btn"
                :disabled="submitting"
                @click="emit('close')"
              >
                取消
              </button>
              <button
                type="submit"
                class="btn inc-btn-success"
                :disabled="submitting"
              >
                <RefreshCw v-if="submitting" :size="13" class="spin" />
                <CheckCircle2 v-else :size="14" />
                <span>{{ submitting ? '正在核验并结案...' : '确认人工结案' }}</span>
              </button>
            </div>
          </footer>
        </form>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.inc-modal-backdrop {
  position: fixed;
  inset: 0;
  z-index: 1000;
  background: rgba(15, 23, 42, 0.52);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
  backdrop-filter: blur(2px);
}

.inc-modal-card {
  width: 100%;
  max-width: 600px;
  max-height: 92vh;
  background: #ffffff;
  border: 1px solid var(--border-strong);
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.inc-modal-head {
  padding: 12px 16px;
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-default);
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
}

.inc-modal-title-wrap {
  display: flex;
  align-items: flex-start;
  gap: 9px;
}

.inc-modal-title-wrap h3 {
  margin: 0;
  font-size: var(--font-section);
  font-weight: 600;
  color: var(--text-primary);
}

.inc-modal-sub {
  margin-top: 2px;
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: wrap;
  font-size: var(--font-small);
  color: var(--text-muted);
}

.inc-ico-green {
  color: var(--success);
  margin-top: 2px;
  flex-shrink: 0;
}

.inc-close-btn {
  border: none;
  background: transparent;
  color: var(--text-muted);
  width: 28px;
  height: 28px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}

.inc-close-btn:hover:not(:disabled) {
  background: var(--border-default);
  color: var(--text-primary);
}

.inc-modal-body {
  padding: 14px 16px 16px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.inc-alert {
  padding: 9px 11px;
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
  font-size: var(--font-small);
  line-height: 1.5;
}

.inc-alert-main {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  flex: 1;
  min-width: 180px;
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

.inc-field {
  display: flex;
  flex-direction: column;
  gap: 5px;
  margin: 0;
}

.inc-label-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.inc-field-label {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-secondary);
}

.inc-req {
  color: var(--danger);
}

.inc-distill-tag {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-secondary);
  background: var(--bg-subtle);
  border: 1px solid var(--border-default);
  padding: 1px 6px;
}

.inc-field input[type='text'] {
  width: 100%;
  height: 32px;
  padding: 0 10px;
  border: 1px solid var(--border-strong);
  font-size: var(--font-small);
  font-family: inherit;
  color: var(--text-primary);
  background: #ffffff;
}

.inc-field textarea {
  width: 100%;
  padding: 8px 10px;
  border: 1px solid var(--border-strong);
  font-size: var(--font-small);
  font-family: inherit;
  color: var(--text-primary);
  background: #ffffff;
}

.inc-field input[type='text']:focus,
.inc-field textarea:focus {
  outline: none;
  border-color: var(--accent);
  box-shadow: 0 0 0 2px rgba(0, 100, 217, 0.12);
}

.inc-steps-list {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.inc-step-row {
  display: flex;
  align-items: center;
  gap: 6px;
}

.inc-step-num {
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

.inc-help {
  margin: 0;
  font-size: var(--font-small);
  line-height: 1.45;
}

.inc-link-btn {
  border: none;
  background: transparent;
  color: var(--accent);
  font-size: var(--font-small);
  font-weight: 500;
  cursor: pointer;
  padding: 1px 4px;
}

.inc-link-btn:hover {
  background: var(--accent-soft);
}

.inc-inline-err {
  color: var(--danger);
  font-size: var(--font-small);
  font-weight: 500;
}

.inc-modal-footer {
  padding-top: 10px;
  border-top: 1px solid var(--border-default);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.inc-tiny {
  font-size: var(--font-small);
}

.inc-modal-actions {
  display: flex;
  align-items: center;
  gap: 8px;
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

.inc-mono {
  font-family: Consolas, 'JetBrains Mono', monospace;
}

</style>
