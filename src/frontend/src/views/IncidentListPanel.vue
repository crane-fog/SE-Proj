<script setup lang="ts">
import { computed } from 'vue';
import { AlertCircle, AlertTriangle, RefreshCw, Search, X } from 'lucide-vue-next';
import type { IncidentStatus, IncidentSummary, NodeSummary } from '../api/models';
import {
  INCIDENT_STATUS_META,
  INCIDENT_STATUS_ORDER,
  formatRelativeTime,
  formatTimestamp,
  shortId,
} from './IncidentHelpers';

export type QuickTab = 'all' | 'active' | 'pending' | 'escalated' | 'resolved';

const props = defineProps<{
  incidents: IncidentSummary[];
  nodes: NodeSummary[];
  selectedIncidentId: string | null;
  statusFilter: IncidentStatus | '';
  nodeFilter: string;
  searchQuery: string;
  quickTab: QuickTab;
  loading: boolean;
  error: string | null;
  nowMs: number;
}>();

const emit = defineEmits<{
  (e: 'select', incidentId: string): void;
  (e: 'update:statusFilter', value: IncidentStatus | ''): void;
  (e: 'update:nodeFilter', value: string): void;
  (e: 'update:searchQuery', value: string): void;
  (e: 'update:quickTab', value: QuickTab): void;
  (e: 'retry'): void;
  (e: 'clearFilters'): void;
}>();

const nodeMap = computed(() => {
  const map = new Map<string, NodeSummary>();
  for (const n of props.nodes) {
    map.set(n.node_id, n);
  }
  return map;
});

function getNodeName(nodeId: string): string {
  return nodeMap.value.get(nodeId)?.name ?? `节点 ${shortId(nodeId)}`;
}

function isHostKeyMismatch(nodeId: string): boolean {
  return nodeMap.value.get(nodeId)?.host_key_mismatch === true;
}

const filteredIncidents = computed(() => {
  const q = props.searchQuery.trim().toLowerCase();
  const list = props.incidents.filter((item) => {
    if (props.quickTab === 'active' && item.status === 'Resolved') return false;
    if (props.quickTab === 'pending' && item.status !== 'PendingApproval') return false;
    if (props.quickTab === 'escalated' && item.status !== 'Escalated') return false;
    if (props.quickTab === 'resolved' && item.status !== 'Resolved') return false;

    if (q) {
      const nodeName = getNodeName(item.node_id).toLowerCase();
      const hay = [
        item.incident_id,
        item.node_id,
        nodeName,
        item.rule_key ?? '',
        item.manifest_id ?? '',
        INCIDENT_STATUS_META[item.status]?.label ?? item.status,
      ]
        .join(' ')
        .toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });

  // Sort by operational priority when viewing all/active, then latest activity desc
  const priorityMap: Record<IncidentStatus, number> = {
    PendingApproval: 0,
    Escalated: 1,
    Executing: 2,
    Diagnosing: 3,
    Open: 4,
    Resolved: 5,
  };

  return [...list].sort((a, b) => {
    const pa = priorityMap[a.status] ?? 9;
    const pb = priorityMap[b.status] ?? 9;
    if (pa !== pb) return pa - pb;
    const ta = a.last_seen_at ?? a.opened_at;
    const tb = b.last_seen_at ?? b.opened_at;
    return tb - ta;
  });
});

const tabCounts = computed(() => {
  let active = 0;
  let pending = 0;
  let escalated = 0;
  let resolved = 0;
  for (const item of props.incidents) {
    if (item.status === 'Resolved') {
      resolved += 1;
    } else {
      active += 1;
    }
    if (item.status === 'PendingApproval') pending += 1;
    if (item.status === 'Escalated') escalated += 1;
  }
  return {
    all: props.incidents.length,
    active,
    pending,
    escalated,
    resolved,
  };
});

const hasAnyFilter = computed(
  () =>
    props.statusFilter !== '' ||
    props.nodeFilter !== '' ||
    props.searchQuery.trim() !== '' ||
    props.quickTab !== 'all',
);

function onStatusSelect(event: Event) {
  const val = (event.target as HTMLSelectElement).value as IncidentStatus | '';
  emit('update:statusFilter', val);
  if (val !== '') {
    emit('update:quickTab', 'all');
  }
}

function onNodeSelect(event: Event) {
  emit('update:nodeFilter', (event.target as HTMLSelectElement).value);
}

function onSearchInput(event: Event) {
  emit('update:searchQuery', (event.target as HTMLInputElement).value);
}

function onSelectQuickTab(tab: QuickTab) {
  emit('update:quickTab', tab);
  if (props.statusFilter !== '') {
    emit('update:statusFilter', '');
  }
}
</script>

<template>
  <aside class="inc-list-panel card">
    <div class="inc-list-header">
      <div class="inc-list-title">
        <span>故障列表</span>
        <span class="inc-count-pill">{{ filteredIncidents.length }}</span>
      </div>
      <button
        v-if="hasAnyFilter"
        type="button"
        class="inc-link-btn"
        @click="emit('clearFilters')"
      >
        <span>重置筛选</span>
      </button>
    </div>

    <div class="inc-quick-tabs" role="tablist" aria-label="快捷状态筛选">
      <button
        type="button"
        role="tab"
        :aria-selected="quickTab === 'all' && !statusFilter"
        class="inc-qtab"
        :class="{ active: quickTab === 'all' && !statusFilter }"
        @click="onSelectQuickTab('all')"
      >
        全部 <span>{{ tabCounts.all }}</span>
      </button>
      <button
        type="button"
        role="tab"
        :aria-selected="quickTab === 'pending' && !statusFilter"
        class="inc-qtab warn"
        :class="{ active: quickTab === 'pending' && !statusFilter }"
        @click="onSelectQuickTab('pending')"
      >
        待审批 <span>{{ tabCounts.pending }}</span>
      </button>
      <button
        type="button"
        role="tab"
        :aria-selected="quickTab === 'escalated' && !statusFilter"
        class="inc-qtab danger"
        :class="{ active: quickTab === 'escalated' && !statusFilter }"
        @click="onSelectQuickTab('escalated')"
      >
        已升级 <span>{{ tabCounts.escalated }}</span>
      </button>
      <button
        type="button"
        role="tab"
        :aria-selected="quickTab === 'active' && !statusFilter"
        class="inc-qtab"
        :class="{ active: quickTab === 'active' && !statusFilter }"
        @click="onSelectQuickTab('active')"
      >
        进行中 <span>{{ tabCounts.active }}</span>
      </button>
      <button
        type="button"
        role="tab"
        :aria-selected="quickTab === 'resolved' && !statusFilter"
        class="inc-qtab"
        :class="{ active: quickTab === 'resolved' && !statusFilter }"
        @click="onSelectQuickTab('resolved')"
      >
        已解决 <span>{{ tabCounts.resolved }}</span>
      </button>
    </div>

    <div class="inc-filters">
      <div class="inc-search-box">
        <Search :size="14" class="inc-search-icon" />
        <input
          type="text"
          class="inc-search-input"
          :value="searchQuery"
          placeholder="故障 ID、节点或规则"
          aria-label="搜索故障事件"
          @input="onSearchInput"
        />
        <button
          v-if="searchQuery"
          type="button"
          class="inc-clear-icon"
          aria-label="清空搜索"
          @click="emit('update:searchQuery', '')"
        >
          <X :size="13" />
        </button>
      </div>

      <div class="inc-select-row">
        <select
          class="inc-select"
          :value="nodeFilter"
          aria-label="按节点筛选"
          @change="onNodeSelect"
        >
          <option value="">全部节点</option>
          <option v-for="n in nodes" :key="n.node_id" :value="n.node_id">
            {{ n.name }}{{ n.host_key_mismatch ? ' (指纹异常)' : '' }}
          </option>
        </select>

        <select
          class="inc-select"
          :value="statusFilter"
          aria-label="按状态筛选"
          @change="onStatusSelect"
        >
          <option value="">全部状态</option>
          <option v-for="st in INCIDENT_STATUS_ORDER" :key="st" :value="st">
            {{ INCIDENT_STATUS_META[st].label }}
          </option>
        </select>
      </div>
    </div>

    <div v-if="error" class="inc-list-feedback is-error">
      <div class="inc-feedback-row">
        <AlertCircle :size="15" />
        <span>{{ error }}</span>
      </div>
      <button type="button" class="btn sm" @click="emit('retry')">
        <RefreshCw :size="13" />
        <span>重试加载</span>
      </button>
    </div>

    <div v-else-if="loading && incidents.length === 0" class="inc-list-state">
      <RefreshCw :size="18" class="spin" />
      <span>加载中…</span>
    </div>

    <div v-else-if="filteredIncidents.length === 0" class="inc-list-state">
      {{ hasAnyFilter ? '无匹配故障' : '暂无故障' }}
    </div>

    <ul v-else class="inc-items" role="listbox" aria-label="故障列表">
      <li
        v-for="item in filteredIncidents"
        :key="item.incident_id"
        role="option"
        :aria-selected="item.incident_id === selectedIncidentId"
        class="inc-item"
        :class="{ selected: item.incident_id === selectedIncidentId }"
        tabindex="0"
        @click="emit('select', item.incident_id)"
        @keydown.enter.prevent="emit('select', item.incident_id)"
      >
        <div class="inc-item-top">
          <div class="inc-item-node">
            <strong class="inc-node-name">{{ getNodeName(item.node_id) }}</strong>
            <AlertTriangle
              v-if="isHostKeyMismatch(item.node_id)"
              :size="13"
              class="inc-mismatch-ico"
              title="SSH 主机指纹异常"
            />
          </div>
          <span
            class="badge"
            :class="`inc-tag-${INCIDENT_STATUS_META[item.status]?.tone ?? 'neutral'}`"
          >
            {{ INCIDENT_STATUS_META[item.status]?.shortLabel ?? item.status }}
          </span>
        </div>

        <div class="inc-item-rule">
          <template v-if="item.rule_key">
            <code class="inc-rule-code">{{ item.rule_key }}</code>
          </template>
          <template v-else>
            <span class="inc-interactive-chip">
              主动排障
            </span>
          </template>
          <span v-if="item.drift_count && item.drift_count > 1" class="inc-drift-badge">
            异常 ×{{ item.drift_count }}
          </span>
        </div>

        <div class="inc-item-meta">
          <span class="inc-mono">#{{ shortId(item.incident_id) }} v{{ item.version }}</span>
          <span
            class="inc-time"
            :title="formatTimestamp(item.last_seen_at ?? item.opened_at)"
          >
            {{ formatRelativeTime(item.last_seen_at ?? item.opened_at, nowMs) }}
          </span>
        </div>
      </li>
    </ul>
  </aside>
</template>

<style scoped>
.inc-list-panel {
  padding: 0;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  background: var(--bg-panel);
  border: 1px solid var(--border-default);
}

.inc-list-header {
  padding: 12px 16px;
  background: var(--bg-surface);
  border-bottom: 1px solid var(--border-default);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.inc-list-title {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: var(--font-section);
  font-weight: 600;
  color: var(--text-primary);
}

.inc-count-pill {
  font-size: var(--font-small);
  color: var(--text-muted);
  font-weight: 400;
}

.inc-link-btn {
  display: inline-flex;
  align-items: center;
  gap: 3px;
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

.inc-quick-tabs {
  display: flex;
  gap: 0 12px;
  flex-wrap: wrap;
  padding: 4px 12px 0;
}

.inc-qtab {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 7px 0;
  border: 0;
  border-bottom: 2px solid transparent;
  background: transparent;
  color: var(--text-secondary);
  font-size: var(--font-small);
  cursor: pointer;
}

.inc-qtab:hover,
.inc-qtab.active {
  color: var(--accent);
}

.inc-qtab.active {
  border-bottom-color: currentColor;
  font-weight: 600;
}

.inc-filters {
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  border-bottom: 1px solid var(--border-default);
  background: #ffffff;
}

.inc-search-box {
  position: relative;
  display: flex;
  align-items: center;
}

.inc-search-icon {
  position: absolute;
  left: 9px;
  color: #94a3b8;
  pointer-events: none;
}

.inc-search-box input[type='text'].inc-search-input {
  width: 100%;
  height: 32px;
  padding: 0 26px 0 28px;
  border: 1px solid var(--border-strong);
  font-size: var(--font-small);
  color: var(--text-primary);
  background: #ffffff;
}

.inc-search-box input[type='text'].inc-search-input:focus {
  outline: none;
  border-color: var(--accent);
  box-shadow: 0 0 0 2px rgba(0, 100, 217, 0.12);
}

.inc-clear-icon {
  position: absolute;
  right: 6px;
  border: none;
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
  padding: 2px;
  display: inline-flex;
  align-items: center;
}

.inc-select-row {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 6px;
}

.inc-select-row select.inc-select {
  width: 100%;
  height: 32px;
  padding: 0 7px;
  border: 1px solid var(--border-strong);
  font-size: var(--font-small);
  color: var(--text-primary);
  background: #ffffff;
}

.inc-list-feedback {
  margin: 10px;
  padding: 10px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  font-size: var(--font-small);
}

.inc-list-feedback.is-error {
  background: var(--danger-soft);
  border: 1px solid var(--danger-border);
  color: var(--danger-text);
}

.inc-feedback-row {
  display: flex;
  align-items: flex-start;
  gap: 6px;
}

.inc-list-state {
  padding: 24px 12px;
  text-align: center;
  color: var(--text-muted);
  font-size: var(--font-small);
}

@media (min-width: 760px) {
  .list-only .inc-filters {
    flex-direction: row;
    gap: 12px;
  }

  .list-only .inc-search-box {
    width: 260px;
  }

  .list-only .inc-select-row {
    width: min(50%, 390px);
    gap: 12px;
  }
}

.inc-items {
  list-style: none;
  margin: 0;
  padding: 0;
  max-height: calc(100vh - 280px);
  min-height: 160px;
  overflow-y: auto;
}

.inc-item {
  padding: 12px 14px;
  border-bottom: 1px solid var(--border-subtle);
  border-left: 3px solid transparent;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.inc-item:hover {
  background: var(--bg-subtle);
}

.inc-item.selected {
  background: var(--accent-soft);
  border-left-color: var(--accent);
}

.inc-item:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 1px;
}

.inc-item-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}

.inc-item-node {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
}

.inc-node-name {
  font-size: var(--font-small);
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.inc-mismatch-ico {
  color: var(--danger);
  flex-shrink: 0;
}

.inc-item-rule {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  min-width: 0;
}

.inc-rule-code {
  font-family: Consolas, 'JetBrains Mono', monospace;
  font-size: var(--font-small);
  color: var(--text-secondary);
  background: var(--bg-muted);
  border: 1px solid var(--border-default);
  padding: 1px 5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 100%;
}

.inc-interactive-chip {
  color: var(--text-secondary);
  font-size: var(--font-small);
}

.inc-drift-badge {
  color: var(--warning-text);
  white-space: nowrap;
  font-size: var(--font-small);
}

.inc-item-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: var(--font-small);
  color: var(--text-muted);
}

.inc-mono {
  font-family: Consolas, 'JetBrains Mono', monospace;
}

.inc-time {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  white-space: nowrap;
}

@media (max-width: 1099px) {
  .inc-items {
    max-height: 360px;
    min-height: 120px;
  }
}
</style>
