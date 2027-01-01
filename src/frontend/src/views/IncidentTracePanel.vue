<script setup lang="ts">
import { computed, ref } from 'vue';
import { AlertCircle, BookOpen, Check, CheckCircle2, ChevronDown, ChevronRight, Clock, Copy, FileText, RefreshCw, ShieldAlert, ShieldCheck, Terminal, Wrench, XCircle } from 'lucide-vue-next';
import type {
  CommandReview,
  DiagnosticStep,
  DiagnosticToolCall,
  IncidentStatus,
} from '../api/models';
import {
  TOOL_NAME_META,
  formatTimestamp,
  shortId,
} from './IncidentHelpers';

type TraceFilter = 'all' | 'tools' | 'blocked';

const props = defineProps<{
  steps: DiagnosticStep[];
  incidentStatus: IncidentStatus;
  loading: boolean;
  error: string | null;
}>();

const emit = defineEmits<{
  (e: 'retry'): void;
}>();

const filterMode = ref<TraceFilter>('all');
// Preserve expand/collapse state across 2s polling updates
const expandedOutputs = ref<Set<string>>(new Set());
const collapsedOutputs = ref<Set<string>>(new Set());
const copiedKey = ref<string | null>(null);

function outputKey(step: DiagnosticStep, tc: DiagnosticToolCall): string {
  return `${step.session_id}:${step.step_no}:${tc.tool_call_id}`;
}

function isOutputExpanded(step: DiagnosticStep, tc: DiagnosticToolCall): boolean {
  const key = outputKey(step, tc);
  if (expandedOutputs.value.has(key)) return true;
  if (collapsedOutputs.value.has(key)) return false;
  const text = tc.redacted_output ?? '';
  const lineCount = text.split('\n').length;
  return text.length <= 280 && lineCount <= 5;
}

function toggleOutput(step: DiagnosticStep, tc: DiagnosticToolCall) {
  const key = outputKey(step, tc);
  const currentlyOpen = isOutputExpanded(step, tc);
  const nextExp = new Set(expandedOutputs.value);
  const nextCol = new Set(collapsedOutputs.value);
  if (currentlyOpen) {
    nextExp.delete(key);
    nextCol.add(key);
  } else {
    nextCol.delete(key);
    nextExp.add(key);
  }
  expandedOutputs.value = nextExp;
  collapsedOutputs.value = nextCol;
}

function expandAllOutputs() {
  const nextExp = new Set<string>();
  for (const step of props.steps) {
    for (const tc of step.tool_calls ?? []) {
      if (tc.redacted_output !== undefined) {
        nextExp.add(outputKey(step, tc));
      }
    }
  }
  expandedOutputs.value = nextExp;
  collapsedOutputs.value = new Set();
}

function collapseAllOutputs() {
  const nextCol = new Set<string>();
  for (const step of props.steps) {
    for (const tc of step.tool_calls ?? []) {
      if (tc.redacted_output !== undefined) {
        nextCol.add(outputKey(step, tc));
      }
    }
  }
  collapsedOutputs.value = nextCol;
  expandedOutputs.value = new Set();
}

async function copyOutput(key: string, text: string) {
  try {
    await navigator.clipboard.writeText(text);
    copiedKey.value = key;
    window.setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = null;
    }, 1500);
  } catch {
    // Clipboard unavailable in restricted context
  }
}

const sessionCount = computed(() => {
  const set = new Set<string>();
  for (const s of props.steps) set.add(s.session_id);
  return set.size;
});

const blockedReviewCount = computed(() => {
  let count = 0;
  for (const s of props.steps) {
    for (const tc of s.tool_calls ?? []) {
      for (const rv of tc.command_reviews ?? []) {
        if (!rv.allowed) count += 1;
      }
    }
  }
  return count;
});

const filteredSteps = computed(() => {
  if (filterMode.value === 'all') return props.steps;
  if (filterMode.value === 'tools') {
    return props.steps.filter((s) => (s.tool_calls?.length ?? 0) > 0);
  }
  return props.steps.filter((s) =>
    (s.tool_calls ?? []).some((tc) =>
      (tc.command_reviews ?? []).some((rv) => !rv.allowed),
    ),
  );
});

const isLive = computed(
  () => props.incidentStatus === 'Open' || props.incidentStatus === 'Diagnosing',
);

function isNewSession(idx: number): boolean {
  if (idx === 0) return true;
  return (
    filteredSteps.value[idx].session_id !==
    filteredSteps.value[idx - 1].session_id
  );
}

function securityLevelTone(level?: CommandReview['security_level']): string {
  if (level === 'READ_ONLY') return 'inc-tag-green';
  if (level === 'MUTATING') return 'inc-tag-amber';
  if (level === 'DESTRUCTIVE') return 'inc-tag-red';
  return '';
}

function reviewLayerLabel(layer: CommandReview['review_layer']): string {
  return layer === 'Static' ? 'Layer 1 AST 静态门' : 'Layer 2 独立模型审查';
}
</script>

<template>
  <section class="card flush inc-panel">
    <div class="card-header inc-panel-header">
      <div class="card-title inc-panel-title">
        <span>诊断轨迹与命令审查</span>
        <span class="badge">{{ steps.length }} 轮</span>
        <span v-if="sessionCount > 1" class="badge inc-tag-blue">
          {{ sessionCount }} 个会话
        </span>
        <span v-if="blockedReviewCount > 0" class="badge inc-tag-red">
          <ShieldAlert :size="11" />
          已拦截 {{ blockedReviewCount }} 条命令
        </span>
        <span v-if="isLive" class="badge inc-tag-blue">
          <span class="inc-live-dot" />
          实时同步中
        </span>
      </div>

      <div class="inc-trace-controls">
        <div class="inc-seg" role="group" aria-label="轨迹筛选">
          <button
            type="button"
            class="inc-seg-btn"
            :class="{ active: filterMode === 'all' }"
            @click="filterMode = 'all'"
          >
            全部
          </button>
          <button
            type="button"
            class="inc-seg-btn"
            :class="{ active: filterMode === 'tools' }"
            @click="filterMode = 'tools'"
          >
            工具调用
          </button>
          <button
            type="button"
            class="inc-seg-btn"
            :class="{ active: filterMode === 'blocked' }"
            @click="filterMode = 'blocked'"
          >
            安全拦截 ({{ blockedReviewCount }})
          </button>
        </div>

        <button
          v-if="steps.length > 0"
          type="button"
          class="btn sm"
          @click="expandAllOutputs"
        >
          全部展开
        </button>
        <button
          v-if="steps.length > 0"
          type="button"
          class="btn sm"
          @click="collapseAllOutputs"
        >
          全部收起
        </button>
      </div>
    </div>

    <div class="inc-panel-body">
      <div v-if="error" class="inc-alert inc-alert-danger">
        <div class="inc-alert-main">
          <AlertCircle :size="15" />
          <span>读取诊断轨迹失败：{{ error }}</span>
        </div>
        <button type="button" class="btn sm" @click="emit('retry')">
          <RefreshCw :size="12" />
          <span>重试</span>
        </button>
      </div>

      <div v-else-if="loading && steps.length === 0" class="inc-state-box">
        <RefreshCw :size="16" class="spin" />
        <span>正在加载诊断记录…</span>
      </div>

      <div v-else-if="steps.length === 0" class="inc-state-box">
        {{
          incidentStatus === 'Open'
            ? '等待诊断'
            : incidentStatus === 'Diagnosing'
              ? '诊断中，等待首轮结果'
              : '暂无诊断轨迹'
        }}
      </div>

      <div v-else-if="filteredSteps.length === 0" class="inc-state-box">
        <div class="inc-state-title">无匹配步骤</div>
        <button type="button" class="btn sm" @click="filterMode = 'all'">
          查看全部 {{ steps.length }} 轮
        </button>
      </div>

      <div v-else class="inc-trace-timeline">
        <template
          v-for="(step, idx) in filteredSteps"
          :key="`${step.session_id}-${step.step_no}`"
        >
          <div v-if="isNewSession(idx)" class="inc-session-divider">
            <span>
              会话 <code class="inc-mono">#{{ shortId(step.session_id) }}</code>
            </span>
          </div>

          <article class="inc-step-card">
            <div class="inc-step-head">
              <div class="inc-step-left">
                <span class="inc-step-no">第 {{ step.step_no }} 轮</span>
                <span
                  v-if="!step.tool_calls || step.tool_calls.length === 0"
                  class="badge"
                >
                  <FileText :size="11" />
                  纯文本摘要
                </span>
                <span v-else class="badge inc-tag-blue">
                  {{ step.tool_calls.length }} 次工具调用
                </span>
              </div>
              <span class="inc-step-time">
                <Clock :size="12" />
                {{ formatTimestamp(step.created_at) }}
              </span>
            </div>

            <div v-if="step.summary" class="inc-step-summary">
              {{ step.summary }}
            </div>

            <div v-if="step.tool_calls && step.tool_calls.length > 0" class="inc-tc-list">
              <div
                v-for="tc in step.tool_calls"
                :key="tc.tool_call_id"
                class="inc-tc-box"
              >
                <div class="inc-tc-head">
                  <div class="inc-tc-title">
                    <BookOpen
                      v-if="tc.tool_name === 'search_memory'"
                      :size="13"
                      class="inc-ico-purple"
                    />
                    <Terminal
                      v-else-if="tc.tool_name === 'exec_readonly_shell'"
                      :size="13"
                      class="inc-ico-blue"
                    />
                    <Wrench v-else :size="13" class="inc-ico-amber" />

                    <span
                      class="badge"
                      :class="`inc-tag-${TOOL_NAME_META[tc.tool_name]?.tone ?? 'neutral'}`"
                    >
                      {{ TOOL_NAME_META[tc.tool_name]?.label ?? tc.tool_name }}
                    </span>
                    <code class="inc-tc-name">{{ tc.tool_name }}</code>
                  </div>
                  <code class="inc-tc-id muted" :title="tc.tool_call_id">
                    call: {{ shortId(tc.tool_call_id, 12) }}
                  </code>
                </div>

                <!-- Command Security Reviews Table -->
                <div
                  v-if="tc.command_reviews && tc.command_reviews.length > 0"
                  class="inc-table-scroll"
                >
                  <table class="inc-review-table">
                    <thead>
                      <tr>
                        <th>候选命令</th>
                        <th style="width: 148px">审查层</th>
                        <th style="width: 112px">安全分级</th>
                        <th style="width: 84px">判定</th>
                        <th style="width: 220px">说明 / 拒绝原因</th>
                      </tr>
                    </thead>
                    <tbody>
                      <tr
                        v-for="(rv, rIdx) in tc.command_reviews"
                        :key="rIdx"
                        :class="{ 'row-blocked': !rv.allowed }"
                      >
                        <td data-label="候选命令">
                          <code class="inc-cmd-inline">{{ rv.command }}</code>
                        </td>
                        <td data-label="审查层">
                          <span
                            class="badge"
                            :class="rv.review_layer === 'Static' ? 'inc-tag-blue' : 'inc-tag-purple'"
                          >
                            {{ reviewLayerLabel(rv.review_layer) }}
                          </span>
                        </td>
                        <td data-label="安全分级">
                          <span
                            v-if="rv.security_level"
                            class="badge"
                            :class="securityLevelTone(rv.security_level)"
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
                            <ShieldCheck v-if="rv.allowed" :size="13" />
                            <XCircle v-else :size="13" />
                            {{ rv.allowed ? '通过' : '拦截' }}
                          </span>
                        </td>
                        <td data-label="说明">
                          <span v-if="!rv.allowed" class="inc-reject-text">
                            {{ rv.rejection_reason || '触发安全拦截（无法确认安全，默认拒绝）' }}
                          </span>
                          <span
                            v-else-if="tc.tool_name === 'propose_remediation_plan'"
                            class="muted"
                          >
                            静态检查通过（仍须人工审批）
                          </span>
                          <span v-else class="inc-pass-hint">
                            <CheckCircle2 :size="12" />
                            允许只读执行
                          </span>
                        </td>
                      </tr>
                    </tbody>
                  </table>
                </div>

                <!-- Tool Redacted Output -->
                <div v-if="tc.redacted_output !== undefined" class="inc-output-wrap">
                  <div class="inc-output-bar">
                    <button
                      type="button"
                      class="inc-output-toggle"
                      @click="toggleOutput(step, tc)"
                    >
                      <ChevronDown v-if="isOutputExpanded(step, tc)" :size="13" />
                      <ChevronRight v-else :size="13" />
                      <span>
                        {{
                          tc.tool_name === 'propose_remediation_plan'
                            ? '计划提交反馈 / 驳回要求'
                            : '返回结果（已脱敏）'
                        }}
                      </span>
                      <span class="muted">
                        ({{ tc.redacted_output.length }} 字符)
                      </span>
                    </button>

                    <button
                      type="button"
                      class="inc-copy-btn"
                      @click="copyOutput(outputKey(step, tc), tc.redacted_output)"
                    >
                      <Check
                        v-if="copiedKey === outputKey(step, tc)"
                        :size="12"
                      />
                      <Copy v-else :size="12" />
                      <span>{{ copiedKey === outputKey(step, tc) ? '已复制' : '复制' }}</span>
                    </button>
                  </div>

                  <pre
                    v-if="isOutputExpanded(step, tc)"
                    class="inc-code-block"
                  ><code>{{ tc.redacted_output || '(空输出)' }}</code></pre>
                </div>

                <div
                  v-else-if="tc.tool_name === 'propose_remediation_plan'"
                  class="inc-tc-note muted"
                >
                  已提交修复方案，等待审批（如被驳回，下一轮会在这里显示驳回要求）。
                </div>
              </div>
            </div>
          </article>
        </template>
      </div>
    </div>
  </section>
</template>

<style scoped>
.inc-blue-ico {
  color: var(--accent);
}

.inc-trace-controls {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.inc-seg {
  display: inline-flex;
  border: 1px solid var(--border-strong);
  overflow: hidden;
  background: #ffffff;
}

.inc-seg-btn {
  border: none;
  border-right: 1px solid var(--border-default);
  background: #ffffff;
  color: var(--text-secondary);
  font-size: var(--font-small);
  font-weight: 500;
  padding: 4px 8px;
  cursor: pointer;
}

.inc-seg-btn:last-child {
  border-right: none;
}

.inc-seg-btn.active {
  background: var(--bg-code);
  color: #ffffff;
  font-weight: 600;
}

.inc-panel-body {
  padding: 12px 14px;
}

.inc-alert {
  padding: 9px 12px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  font-size: var(--font-small);
}

.inc-alert-danger {
  background: var(--danger-soft);
  border: 1px solid var(--danger-border);
  border-left: 3px solid var(--danger);
  color: var(--danger-text);
}

.inc-alert-main {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.inc-state-box {
  padding: 10px 0;
  display: flex;
  justify-content: center;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  color: var(--text-muted);
  font-size: var(--font-small);
}

.inc-state-title {
  font-weight: 600;
  color: var(--text-primary);
}

.inc-trace-timeline {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.inc-session-divider {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-secondary);
}

.inc-session-divider code {
  background: transparent;
  color: inherit;
  padding: 0;
  font-size: inherit;
}

.inc-step-card {
  border: 1px solid var(--border-default);
  background: #ffffff;
  overflow: hidden;
}

.inc-step-head {
  padding: 7px 11px;
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--bg-muted);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.inc-step-left {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.inc-step-no {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-primary);
}

.inc-step-time {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: var(--font-small);
  color: var(--text-muted);
  font-variant-numeric: tabular-nums;
}

.inc-step-summary {
  padding: 9px 11px;
  font-size: var(--font-small);
  color: var(--text-primary);
  line-height: 1.55;
  white-space: pre-wrap;
  word-break: break-word;
  border-bottom: 1px solid var(--bg-muted);
}

.inc-tc-list {
  padding: 9px 11px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.inc-tc-box {
  border: 1px solid var(--border-default);
  background: var(--bg-surface);
  overflow: hidden;
}

.inc-tc-head {
  padding: 7px 10px;
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-default);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.inc-tc-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.inc-ico-purple {
  color: var(--text-secondary);
}

.inc-ico-blue {
  color: var(--accent);
}

.inc-ico-amber {
  color: var(--warning);
}

.inc-tc-name {
  font-family: Consolas, 'JetBrains Mono', monospace;
  font-size: var(--font-small);
  color: var(--text-secondary);
}

.inc-tc-id {
  font-family: Consolas, 'JetBrains Mono', monospace;
  font-size: var(--font-small);
}

.inc-review-table tr.row-blocked {
  background: var(--danger-soft);
}

.inc-cmd-inline {
  font-family: Consolas, 'JetBrains Mono', monospace;
  font-size: var(--font-small);
  color: var(--text-primary);
  background: var(--bg-muted);
  border: 1px solid var(--border-default);
  padding: 2px 5px;
  display: inline-block;
  word-break: break-all;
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
  line-height: 1.45;
}

.inc-pass-hint {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--success-text);
}

.inc-output-wrap {
  border-top: 1px solid var(--border-default);
}

.inc-output-bar {
  padding: 6px 10px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  background: var(--bg-subtle);
}

.inc-output-toggle {
  border: none;
  background: transparent;
  padding: 0;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-secondary);
  cursor: pointer;
}

.inc-copy-btn {
  border: 1px solid var(--border-strong);
  background: #ffffff;
  color: var(--text-secondary);
  padding: 2px 7px;
  font-size: var(--font-small);
  display: inline-flex;
  align-items: center;
  gap: 4px;
  cursor: pointer;
}

.inc-copy-btn:hover {
  border-color: var(--accent);
  color: var(--accent);
}

.inc-code-block {
  margin: 0;
  padding: 9px 11px;
  background: var(--bg-code);
  color: #e2e8f0;
  font-family: Consolas, 'JetBrains Mono', monospace;
  font-size: var(--font-small);
  line-height: 1.5;
  overflow-x: auto;
  max-height: 280px;
  overflow-y: auto;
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

.inc-tc-note {
  padding: 7px 10px;
  font-size: var(--font-small);
  border-top: 1px solid var(--bg-muted);
}

.inc-live-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--success);
}

.inc-mono {
  font-family: Consolas, 'JetBrains Mono', monospace;
}

</style>
