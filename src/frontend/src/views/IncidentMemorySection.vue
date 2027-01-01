<script setup lang="ts">
import { reactive, ref } from 'vue';
import { useRouter } from 'vue-router';
import { AlertCircle, ChevronDown, ChevronRight, Clock, ExternalLink, Info, RefreshCw } from 'lucide-vue-next';
import { get } from '../api/client';
import type {
  ActiveMemory,
  IncidentDetailAllOfMatchedMemories,
} from '../api/models';
import { formatTimestamp, parseApiError, shortId } from './IncidentHelpers';

const props = defineProps<{
  matchedMemories: IncidentDetailAllOfMatchedMemories[];
  currentIncidentId: string;
}>();

const emit = defineEmits<{
  (e: 'selectIncident', incidentId: string): void;
}>();

const router = useRouter();

const expandedIds = ref<Set<string>>(new Set());
const memoryCache = reactive<Record<string, ActiveMemory>>({});
const loadingIds = reactive<Record<string, boolean>>({});
const errorMap = reactive<
  Record<string, { message: string; isNotFound: boolean } | undefined>
>({});

async function fetchMemoryDetail(memoryId: string, force = false) {
  if (!force && memoryCache[memoryId]) return;
  if (loadingIds[memoryId]) return;

  loadingIds[memoryId] = true;
  errorMap[memoryId] = undefined;
  try {
    const data = await get<ActiveMemory>('/memories/detail', {
      memory_id: memoryId,
    });
    memoryCache[memoryId] = data;
  } catch (err) {
    const parsed = parseApiError(err);
    errorMap[memoryId] = {
      message: parsed.message,
      isNotFound: parsed.isNotFound,
    };
  } finally {
    loadingIds[memoryId] = false;
  }
}

function toggleMemory(memoryId: string) {
  const next = new Set(expandedIds.value);
  if (next.has(memoryId)) {
    next.delete(memoryId);
    expandedIds.value = next;
    return;
  }
  next.add(memoryId);
  expandedIds.value = next;
  if (!memoryCache[memoryId] && !loadingIds[memoryId]) {
    void fetchMemoryDetail(memoryId);
  }
}

function isExpanded(memoryId: string): boolean {
  return expandedIds.value.has(memoryId);
}

function openMemoriesCenter() {
  void router.push({ path: '/memories' });
}

function jumpToSourceIncident(incidentId: string) {
  if (incidentId === props.currentIncidentId) return;
  emit('selectIncident', incidentId);
}
</script>

<template>
  <div class="inc-mem-section">
    <div class="inc-mem-head">
      <div class="inc-mem-title">
        <span>关联记忆</span>
        <span class="badge inc-tag-purple">{{ matchedMemories.length }} 条</span>
      </div>
      <button
        type="button"
        class="inc-link-btn"
        @click="openMemoriesCenter"
      >
        <span>记忆管理</span>
        <ExternalLink :size="12" />
      </button>
    </div>

    <div v-if="matchedMemories.length === 0" class="inc-mem-empty muted">
      本次诊断未匹配到记忆。
    </div>

    <div v-else class="inc-mem-list">
      <div
        v-for="item in matchedMemories"
        :key="item.memory_id"
        class="inc-mem-card"
        :class="{ expanded: isExpanded(item.memory_id) }"
      >
        <button
          type="button"
          class="inc-mem-trigger"
          :aria-expanded="isExpanded(item.memory_id)"
          @click="toggleMemory(item.memory_id)"
        >
          <span class="inc-mem-chevron">
            <ChevronDown v-if="isExpanded(item.memory_id)" :size="14" />
            <ChevronRight v-else :size="14" />
          </span>
          <span class="badge inc-tag-purple inc-mono">#{{ shortId(item.memory_id) }}</span>
          <span class="inc-mem-summary">{{ item.root_cause }}</span>
          <span class="inc-mem-action-hint">
            {{ isExpanded(item.memory_id) ? '收起' : '展开' }}
          </span>
        </button>

        <div v-if="isExpanded(item.memory_id)" class="inc-mem-body">
          <div v-if="loadingIds[item.memory_id]" class="inc-mem-loading">
            <RefreshCw :size="14" class="spin" />
            <span>正在加载记忆详情…</span>
          </div>

          <div
            v-else-if="errorMap[item.memory_id]?.isNotFound"
            class="inc-mem-notice"
          >
            <Info :size="14" />
            <div>
              <strong>这条记忆已失效</strong>
              <p>
                可能已被新版本替代或归档，这里只保留当时命中的根因摘要：{{
                  item.root_cause
                }}
              </p>
            </div>
          </div>

          <div v-else-if="errorMap[item.memory_id]" class="inc-mem-err">
            <div class="inc-mem-err-row">
              <AlertCircle :size="14" />
              <span>读取记忆详情失败：{{ errorMap[item.memory_id]?.message }}</span>
            </div>
            <button
              type="button"
              class="btn sm"
              @click="fetchMemoryDetail(item.memory_id, true)"
            >
              <RefreshCw :size="12" />
              <span>重试</span>
            </button>
          </div>

          <div v-else-if="memoryCache[item.memory_id]" class="inc-mem-detail">
            <div class="inc-mem-meta-bar">
              <span class="badge inc-tag-green">
                {{ memoryCache[item.memory_id].status }} v{{ memoryCache[item.memory_id].version }}
              </span>
              <span class="badge">
                已确认复用 {{ memoryCache[item.memory_id].hit_count }} 次
              </span>
              <span
                v-if="memoryCache[item.memory_id].last_verified_at"
                class="inc-mem-meta-item"
              >
                <Clock :size="12" />
                最近验证：{{ formatTimestamp(memoryCache[item.memory_id].last_verified_at) }}
              </span>
              <button
                v-if="
                  memoryCache[item.memory_id].source_incident_id &&
                  memoryCache[item.memory_id].source_incident_id !== currentIncidentId
                "
                type="button"
                class="inc-link-btn"
                @click="jumpToSourceIncident(memoryCache[item.memory_id].source_incident_id)"
              >
                <span>来源事件 #{{ shortId(memoryCache[item.memory_id].source_incident_id) }}</span>
                <ExternalLink :size="11" />
              </button>
            </div>

            <div class="inc-mem-grid">
              <div class="inc-mem-block">
                <div class="inc-mem-label">症状关键词</div>
                <div class="inc-chip-list">
                  <span
                    v-for="kw in memoryCache[item.memory_id].symptom_keywords"
                    :key="kw"
                    class="inc-chip"
                  >
                    {{ kw }}
                  </span>
                  <span
                    v-if="memoryCache[item.memory_id].symptom_keywords.length === 0"
                    class="muted"
                  >
                    —
                  </span>
                </div>
              </div>

              <div class="inc-mem-block">
                <div class="inc-mem-label">适用范围标签</div>
                <div class="inc-chip-list">
                  <span
                    v-for="tag in memoryCache[item.memory_id].scope_tags"
                    :key="tag"
                    class="inc-chip inc-chip-blue"
                  >
                    {{ tag }}
                  </span>
                  <span
                    v-if="memoryCache[item.memory_id].scope_tags.length === 0"
                    class="muted"
                  >
                    —
                  </span>
                </div>
              </div>
            </div>

            <div class="inc-mem-block">
              <div class="inc-mem-label">有效记忆根因结论</div>
              <div class="inc-mem-text">{{ memoryCache[item.memory_id].root_cause }}</div>
            </div>

            <div class="inc-mem-block">
              <div class="inc-mem-label">已验证修复模板步骤</div>
              <ol class="inc-mem-steps">
                <li
                  v-for="(stepText, idx) in memoryCache[item.memory_id].remediation_steps"
                  :key="idx"
                >
                  {{ stepText }}
                </li>
              </ol>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.inc-mem-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.inc-mem-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.inc-mem-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-secondary);
}

.inc-link-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: none;
  background: transparent;
  color: var(--accent);
  font-size: var(--font-small);
  font-weight: 500;
  cursor: pointer;
  padding: 2px 5px;
}

.inc-link-btn:hover {
  background: var(--accent-soft);
}

.inc-mem-empty {
  color: var(--text-muted);
  font-size: var(--font-small);
}

.inc-mem-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.inc-mem-card {
  border: 1px solid var(--border-default);
  background: var(--bg-surface);
  overflow: hidden;
}

.inc-mem-card.expanded {
  border-color: var(--border-strong);
}

.inc-mem-trigger {
  width: 100%;
  border: none;
  background: transparent;
  padding: 8px 10px;
  display: flex;
  align-items: center;
  gap: 7px;
  text-align: left;
  cursor: pointer;
  color: var(--text-primary);
  font-size: var(--font-small);
}

.inc-mem-trigger:hover {
  background: var(--bg-subtle);
}

.inc-mem-chevron {
  display: inline-flex;
  color: var(--text-muted);
  flex-shrink: 0;
}

.inc-mem-summary {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-weight: 500;
}

.inc-mem-action-hint {
  font-size: var(--font-small);
  color: var(--text-secondary);
  white-space: nowrap;
  flex-shrink: 0;
}

.inc-mem-body {
  padding: 10px 12px;
  border-top: 1px solid var(--border-subtle);
  background: #ffffff;
}

.inc-mem-loading {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: var(--font-small);
  color: var(--text-muted);
}

.inc-mem-notice {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 8px 10px;
  background: var(--bg-subtle);
  border-left: 3px solid #94a3b8;
  font-size: var(--font-small);
  color: var(--text-secondary);
}

.inc-mem-notice p {
  margin: 3px 0 0;
  color: var(--text-secondary);
  line-height: 1.5;
}

.inc-mem-err {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
  padding: 8px 10px;
  background: var(--danger-soft);
  border: 1px solid var(--danger-border);
  color: var(--danger-text);
  font-size: var(--font-small);
}

.inc-mem-err-row {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.inc-mem-detail {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.inc-mem-meta-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  font-size: var(--font-small);
  color: var(--text-muted);
}

.inc-mem-meta-item {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.inc-mem-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}

.inc-mem-block {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.inc-mem-label {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-muted);
}

.inc-mem-text {
  font-size: var(--font-small);
  color: var(--text-primary);
  line-height: 1.55;
}

.inc-chip-list {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.inc-chip {
  display: inline-block;
  padding: 1px 6px;
  font-size: var(--font-small);
  background: var(--bg-muted);
  border: 1px solid var(--border-default);
  color: var(--text-secondary);
}

.inc-chip-blue {
  background: var(--accent-soft);
  border-color: var(--accent-border);
  color: var(--accent-hover);
}

.inc-mem-steps {
  margin: 0;
  padding-left: 18px;
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: var(--font-small);
  color: var(--text-primary);
  line-height: 1.5;
}

.inc-mono {
  font-family: Consolas, 'JetBrains Mono', monospace;
}

@media (max-width: 720px) {
  .inc-mem-grid {
    grid-template-columns: 1fr;
  }

  .inc-mem-trigger {
    display: grid;
    grid-template-columns: auto 1fr auto;
  }

  .inc-mem-action-hint {
    grid-area: 1 / 3;
  }

  .inc-mem-summary {
    grid-column: 2 / -1;
    white-space: normal;
    overflow-wrap: anywhere;
  }
}
</style>
