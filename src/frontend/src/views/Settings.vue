<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue';
import { AlertCircle, CheckCircle, Eye, EyeOff, RefreshCw } from 'lucide-vue-next';
import { get, isApiError, put } from '../api/client';
import type {
  ConfiguredSettings,
  ModelSettingsState,
  SaveModelSettings,
} from '../api/models';
import { authState } from '../stores/auth';
import { formatBytes, formatTime } from '../utils/format';

const FIRST_RUN_DEFAULTS = {
  endpoint_url: 'https://api.deepseek.com',
  diagnosis_model: 'deepseek-flash',
  reviewer_model: 'deepseek-flash',
  max_turns: 8,
  max_concurrent_diag: 3,
  ssh_timeout_sec: 30,
  max_output_bytes: 65536,
};

interface SettingsForm {
  endpoint_url: string;
  api_key: string;
  diagnosis_model: string;
  reviewer_model: string;
  max_turns: number;
  max_concurrent_diag: number;
  ssh_timeout_sec: number;
  max_output_bytes: number;
  redaction_rules: string[];
}

function isConfiguredSettings(
  state: ModelSettingsState,
): state is ConfiguredSettings {
  return Boolean(state.configured) && 'endpoint_url' in state;
}

const loading = ref(true);
const saving = ref(false);
const configured = ref(false);
const currentVersion = ref<number | null>(null);
const lastSavedAt = ref<number | null>(null);
const showApiKey = ref(false);
const newRuleInput = ref('');

const errorMessage = ref('');
const versionConflict = ref(false);
const successMessage = ref('');

const form = reactive<SettingsForm>({
  endpoint_url: FIRST_RUN_DEFAULTS.endpoint_url,
  api_key: '',
  diagnosis_model: FIRST_RUN_DEFAULTS.diagnosis_model,
  reviewer_model: FIRST_RUN_DEFAULTS.reviewer_model,
  max_turns: FIRST_RUN_DEFAULTS.max_turns,
  max_concurrent_diag: FIRST_RUN_DEFAULTS.max_concurrent_diag,
  ssh_timeout_sec: FIRST_RUN_DEFAULTS.ssh_timeout_sec,
  max_output_bytes: FIRST_RUN_DEFAULTS.max_output_bytes,
  redaction_rules: [],
});

const baselineSnapshot = ref('');

function captureSnapshot(): string {
  return JSON.stringify({
    endpoint_url: form.endpoint_url.trim(),
    api_key: form.api_key,
    diagnosis_model: form.diagnosis_model.trim(),
    reviewer_model: form.reviewer_model.trim(),
    max_turns: Number(form.max_turns),
    max_concurrent_diag: Number(form.max_concurrent_diag),
    ssh_timeout_sec: Number(form.ssh_timeout_sec),
    max_output_bytes: Number(form.max_output_bytes),
    redaction_rules: form.redaction_rules.map((r) => r.trim()).filter(Boolean),
  });
}

const isDirty = computed(() => {
  if (loading.value) return false;
  if (!configured.value) return true;
  return Boolean(newRuleInput.value.trim()) || captureSnapshot() !== baselineSnapshot.value;
});

const outputSizeHint = computed(() => {
  const bytes = Number(form.max_output_bytes);
  if (!Number.isFinite(bytes) || bytes < 1) return '需为正整数';
  return `约 ${formatBytes(bytes)}`;
});

function applyServerState(state: ModelSettingsState): void {
  if (isConfiguredSettings(state)) {
    configured.value = true;
    currentVersion.value = state.version;
    form.endpoint_url = state.endpoint_url;
    form.diagnosis_model = state.diagnosis_model;
    form.reviewer_model = state.reviewer_model;
    form.max_turns = state.max_turns;
    form.max_concurrent_diag = state.max_concurrent_diag;
    form.ssh_timeout_sec = state.ssh_timeout_sec;
    form.max_output_bytes = state.max_output_bytes;
    form.redaction_rules = [...(state.redaction_rules ?? [])];
    form.api_key = '';
  } else {
    configured.value = false;
    currentVersion.value = null;
    form.endpoint_url = FIRST_RUN_DEFAULTS.endpoint_url;
    form.diagnosis_model = FIRST_RUN_DEFAULTS.diagnosis_model;
    form.reviewer_model = FIRST_RUN_DEFAULTS.reviewer_model;
    form.max_turns = FIRST_RUN_DEFAULTS.max_turns;
    form.max_concurrent_diag = FIRST_RUN_DEFAULTS.max_concurrent_diag;
    form.ssh_timeout_sec = FIRST_RUN_DEFAULTS.ssh_timeout_sec;
    form.max_output_bytes = FIRST_RUN_DEFAULTS.max_output_bytes;
    form.redaction_rules = [];
    form.api_key = '';
  }
  newRuleInput.value = '';
  baselineSnapshot.value = captureSnapshot();
}

async function loadSettings(): Promise<void> {
  loading.value = true;
  errorMessage.value = '';
  versionConflict.value = false;
  successMessage.value = '';
  try {
    const state = await get<ModelSettingsState>('/settings/model');
    applyServerState(state);
  } catch (err) {
    errorMessage.value =
      err instanceof Error ? err.message : '读取模型与安全策略失败';
  } finally {
    loading.value = false;
  }
}

function addRedactionRule(): void {
  const value = newRuleInput.value.trim();
  if (!value) return;
  if (!form.redaction_rules.includes(value)) {
    form.redaction_rules.push(value);
  }
  newRuleInput.value = '';
}

function removeRedactionRule(index: number): void {
  form.redaction_rules.splice(index, 1);
}

function validateForm(): string | null {
  const endpoint = form.endpoint_url.trim();
  if (!endpoint) return '请填写 OpenAI 兼容接口地址';
  try {
    const parsed = new URL(endpoint);
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
      return '接口地址必须以 http:// 或 https:// 开头';
    }
  } catch {
    return '接口地址格式不对，请填写完整的 http:// 或 https:// 地址（如 https://api.deepseek.com）';
  }

  if (!form.diagnosis_model.trim()) return '请填写诊断模型名称';
  if (!form.reviewer_model.trim()) return '请填写独立审查模型名称';

  if (!configured.value && !form.api_key.trim()) {
    return '首次配置必须填写 API 密钥，保存后服务端会加密存储';
  }

  const intFields: Array<[string, number]> = [
    ['单次诊断轮数上限', form.max_turns],
    ['并发诊断上限', form.max_concurrent_diag],
    ['SSH 命令超时（秒）', form.ssh_timeout_sec],
    ['命令输出最大字节数', form.max_output_bytes],
  ];
  for (const [label, val] of intFields) {
    if (!Number.isInteger(Number(val)) || Number(val) < 1) {
      return `${label} 必须为大于等于 1 的整数`;
    }
  }

  for (let i = 0; i < form.redaction_rules.length; i += 1) {
    if (!form.redaction_rules[i].trim()) {
      return `第 ${i + 1} 条自定义脱敏规则不能为空，请填写内容或删除该项`;
    }
  }

  return null;
}

async function handleSave(): Promise<void> {
  errorMessage.value = '';
  successMessage.value = '';
  versionConflict.value = false;

  if (newRuleInput.value.trim()) {
    addRedactionRule();
  }

  const validationError = validateForm();
  if (validationError) {
    errorMessage.value = validationError;
    return;
  }

  const payload: SaveModelSettings = {
    endpoint_url: form.endpoint_url.trim(),
    diagnosis_model: form.diagnosis_model.trim(),
    reviewer_model: form.reviewer_model.trim(),
    max_turns: Math.floor(Number(form.max_turns)),
    max_concurrent_diag: Math.floor(Number(form.max_concurrent_diag)),
    ssh_timeout_sec: Math.floor(Number(form.ssh_timeout_sec)),
    max_output_bytes: Math.floor(Number(form.max_output_bytes)),
    redaction_rules: form.redaction_rules.map((r) => r.trim()).filter(Boolean),
  };

  if (configured.value && currentVersion.value !== null) {
    payload.version = currentVersion.value;
  }

  const trimmedKey = form.api_key.trim();
  if (trimmedKey) {
    payload.api_key = trimmedKey;
  }

  saving.value = true;
  try {
    const saved = await put<ConfiguredSettings>('/settings/model', payload);
    applyServerState(saved);
    lastSavedAt.value = Date.now();
    successMessage.value = `设置已保存（v${saved.version}），新配置立即生效。`;
  } catch (err) {
    if (
      isApiError(err) &&
      err.code === 400 &&
      (err.reason?.toLowerCase().includes('version') ||
        err.message.includes('版本'))
    ) {
      versionConflict.value = true;
    }
    errorMessage.value =
      err instanceof Error ? err.message : '保存模型与安全策略失败';
  } finally {
    saving.value = false;
  }
}

onMounted(() => {
  void loadSettings();
});
</script>

<template>
  <div class="page">
    <header class="page-header">
      <div class="page-header-left">
        <h1>系统设置</h1>
        <span v-if="configured" class="muted">策略版本 v{{ currentVersion }}</span>
        <span v-if="lastSavedAt" class="muted">保存于 {{ formatTime(lastSavedAt) }}</span>
        <span v-if="isDirty && configured" class="badge warning">未保存更改</span>
      </div>

      <div class="page-actions">
        <button
          type="button"
          class="btn"
          :disabled="loading || saving"
          @click="loadSettings"
        >
          <RefreshCw v-if="loading" :size="14" class="spin" />
          <span>重新加载</span>
        </button>
      </div>
    </header>

    <div v-if="errorMessage" class="alert error" role="alert">
      <AlertCircle :size="16" class="alert-icon" />
      <div class="alert-body row-between">
        <div>
          <strong>操作未完成：</strong>{{ errorMessage }}
        </div>
        <button
          v-if="versionConflict"
          type="button"
          class="btn sm"
          @click="loadSettings"
        >
          <span>加载最新配置</span>
        </button>
      </div>
    </div>

    <div v-if="successMessage" class="alert success" role="status">
      <CheckCircle :size="16" class="alert-icon" />
      <div class="alert-body">{{ successMessage }}</div>
    </div>

    <div v-if="!loading && !configured && !errorMessage" class="alert warn">
      <div class="alert-body">
        尚未配置模型。请核对接口地址和模型，填写 API 密钥后保存，以启用诊断、排障对话和命令审查。
      </div>
    </div>

    <div v-if="loading" class="card loading-state">
      <RefreshCw :size="16" class="spin" />
      <span>正在加载设置…</span>
    </div>

    <form v-else class="card flush settings-form" @submit.prevent="handleSave">
      <div class="grid-2">
        <section class="stack settings-section">
          <div class="card-header">
            <div class="card-title">
              <span>模型连接</span>
            </div>
            <span class="badge" :class="configured ? 'success' : 'warning'">
              {{ configured ? '已配置' : '待配置' }}
            </span>
          </div>

          <div class="field">
            <label for="settings-endpoint">
              OpenAI 兼容接口地址
              <span class="required-mark">*</span>
            </label>
            <input
              id="settings-endpoint"
              v-model="form.endpoint_url"
              type="url"
              placeholder="https://api.deepseek.com"
              :disabled="saving"
              required
            />
            <span class="hint">
              诊断和审查模型共用此地址。更换地址需重新输入密钥。
            </span>
          </div>

          <div class="field">
            <label for="settings-api-key">
              API 密钥
              <span v-if="!configured" class="required-mark">*</span>
              <span v-else class="hint">留空保留原密钥</span>
            </label>
            <div class="password-input-wrap">
              <input
                id="settings-api-key"
                v-model="form.api_key"
                :type="showApiKey ? 'text' : 'password'"
                autocomplete="new-password"
                :placeholder="
                  configured
                    ? '输入新密钥可替换原密钥'
                    : '输入 API 密钥'
                "
                :disabled="saving"
              />
              <button
                type="button"
                class="toggle-key-btn"
                :aria-label="showApiKey ? '隐藏密钥' : '显示密钥'"
                @click="showApiKey = !showApiKey"
              >
                <EyeOff v-if="showApiKey" :size="15" />
                <Eye v-else :size="15" />
              </button>
            </div>
            <span class="hint">
              密钥在服务端加密保存，提交后无法查看明文。
            </span>
          </div>

          <div class="grid-2 compact-grid">
            <div class="field">
              <label for="settings-diag-model">
                诊断模型
                <span class="required-mark">*</span>
              </label>
              <input
                id="settings-diag-model"
                v-model="form.diagnosis_model"
                type="text"
                placeholder="deepseek-flash"
                :disabled="saving"
                required
              />
              <span class="hint">分析故障、生成修复计划和记忆草案。</span>
            </div>

            <div class="field">
              <label for="settings-reviewer-model">
                独立审查模型
                <span class="required-mark">*</span>
              </label>
              <input
                id="settings-reviewer-model"
                v-model="form.reviewer_model"
                type="text"
                placeholder="deepseek-flash"
                :disabled="saving"
                required
              />
              <span class="hint">独立审查诊断命令是否只读。</span>
            </div>
          </div>
        </section>

        <section class="stack settings-section">
          <div class="card-header">
            <div class="card-title">
              <span>权限与限额</span>
            </div>
          </div>

          <dl class="policy-summary">
            <dt>只读命令</dt>
            <dd>通过语法和语义审查后自动执行</dd>
            <dt>变更命令</dt>
            <dd>纳入修复计划，由人工审批后执行</dd>
            <dt>破坏性命令</dt>
            <dd>禁止执行，无法解析的命令同样拦截</dd>
          </dl>

          <div class="grid-2 compact-grid">
            <div class="field">
              <label for="settings-max-turns">单次诊断轮数上限</label>
              <input
                id="settings-max-turns"
                v-model.number="form.max_turns"
                type="number"
                min="1"
                step="1"
                :disabled="saving"
                required
              />
            </div>

            <div class="field">
              <label for="settings-max-concurrent">并发诊断上限</label>
              <input
                id="settings-max-concurrent"
                v-model.number="form.max_concurrent_diag"
                type="number"
                min="1"
                step="1"
                :disabled="saving"
                required
              />
            </div>

            <div class="field">
              <label for="settings-ssh-timeout">SSH 命令超时（秒）</label>
              <input
                id="settings-ssh-timeout"
                v-model.number="form.ssh_timeout_sec"
                type="number"
                min="1"
                step="1"
                :disabled="saving"
                required
              />
            </div>

            <div class="field">
              <label for="settings-max-output">单次输出上限（字节）</label>
              <input
                id="settings-max-output"
                v-model.number="form.max_output_bytes"
                type="number"
                min="1"
                step="1"
                :disabled="saving"
                required
              />
              <span class="hint">超出 {{ outputSizeHint }} 的部分会被截断。</span>
            </div>
          </div>
        </section>
      </div>

      <section class="stack settings-section">
        <div class="card-header">
          <div class="card-title">
            <span>脱敏规则</span>
          </div>
          <span class="badge neutral">自定义 {{ form.redaction_rules.length }} 条</span>
        </div>

        <p class="muted">
          内置规则覆盖常见密钥、令牌和密码。自定义规则匹配的内容在日志、诊断轨迹和记忆中替换为
          <code>[REDACTED_SECRET]</code>。
        </p>

        <div class="rule-add-bar">
          <input
            v-model="newRuleInput"
            type="text"
            class="mono"
            aria-label="新增脱敏规则"
            placeholder="输入 RE2 正则表达式"
            :disabled="saving"
            @keydown.enter.prevent="addRedactionRule"
          />
          <button
            type="button"
            class="btn"
            :disabled="saving || !newRuleInput.trim()"
            @click="addRedactionRule"
          >
            <span>添加规则</span>
          </button>
        </div>

        <div v-if="form.redaction_rules.length === 0" class="rules-empty">
          当前仅使用内置规则。
        </div>

        <div v-else class="rules-list">
          <div
            v-for="(_, index) in form.redaction_rules"
            :key="index"
            class="rule-item"
          >
            <span class="rule-index">#{{ index + 1 }}</span>
            <input
              v-model="form.redaction_rules[index]"
              type="text"
              class="mono"
              :disabled="saving"
              aria-label="自定义脱敏规则"
            />
            <button
              type="button"
              class="btn sm danger-ghost"
              :disabled="saving"
              @click="removeRedactionRule(index)"
            >
              <span>删除</span>
            </button>
          </div>
        </div>

        <div class="card-footer">
          <span class="muted">
            当前账号 {{ authState.user?.username ?? '—' }} 模型与 SSH 凭据均加密保存。
          </span>

          <div class="row">
            <button
              type="button"
              class="btn"
              :disabled="saving || !isDirty"
              @click="loadSettings"
            >
              <span>放弃更改</span>
            </button>
            <button
              type="submit"
              class="btn primary"
              :disabled="saving"
            >
              <RefreshCw v-if="saving" :size="14" class="spin" />
              <span>{{ saving ? '保存中…' : '保存设置' }}</span>
            </button>
          </div>
        </div>
      </section>
    </form>
  </div>
</template>

<style scoped>
.settings-section {
  padding: 18px 20px;
}

.settings-form > .settings-section {
  border-top: 1px solid var(--border-default);
}

.settings-section > .card-header {
  border: none;
  padding-bottom: 4px;
  margin-bottom: 0;
}

.settings-form > .grid-2 {
  align-items: stretch;
  gap: 0;
}

.settings-section + .settings-section {
  border-left: 1px solid var(--border-default);
}

@media (max-width: 1120px) {
  .settings-section + .settings-section {
    border-left: 0;
    border-top: 1px solid var(--border-default);
  }
}

@media (max-width: 720px) {
  .settings-section {
    padding: 14px;
  }
}

.compact-grid {
  gap: 12px;
}

.password-input-wrap {
  position: relative;
  display: flex;
  align-items: center;
}

.password-input-wrap input {
  padding-right: 38px;
}

.toggle-key-btn {
  position: absolute;
  right: 5px;
  width: 28px;
  height: 28px;
  border: none;
  background: transparent;
  color: var(--text-muted);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}

.toggle-key-btn:hover {
  background: var(--bg-muted);
  color: var(--text-primary);
}

.policy-summary {
  margin: 0;
  display: grid;
  grid-template-columns: auto 1fr;
  gap: 10px 18px;
  color: var(--text-secondary);
}

.policy-summary dd {
  margin: 0;
  font-size: var(--font-small);
  color: var(--text-muted);
}

.rule-add-bar {
  display: flex;
  gap: 8px;
  align-items: center;
}

.rule-add-bar input {
  flex: 1;
}

.rules-empty {
  color: var(--text-muted);
  font-size: var(--font-small);
}

.rules-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.rule-item {
  display: flex;
  align-items: center;
  gap: 8px;
}

.rule-index {
  width: 30px;
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-muted);
  font-variant-numeric: tabular-nums;
  text-align: right;
  flex-shrink: 0;
}

.rule-item input {
  flex: 1;
}
</style>
