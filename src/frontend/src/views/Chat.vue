<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import MarkdownIt from 'markdown-it'
import { AlertTriangle, Check, CheckCircle2, Clock, Copy, ExternalLink, Loader2, RefreshCw, ShieldAlert, XCircle } from 'lucide-vue-next'
import { get, post } from '../api/client'
import type {
  ChatAccepted,
  ChatDetail,
  ChatStatus,
  IncidentDetail,
  IncidentSummary,
  ListIncidents200ResponseOneOfData,
  ListManagedNodes200ResponseOneOfData,
  MessageRequest,
  NodeSummary,
} from '../api/models'

type ChatMode = 'cluster' | 'node' | 'incident'

interface SessionHistoryItem {
  session_id: string
  mode: ChatMode
  status: ChatStatus
  node_id?: string
  incident_id?: string
  preview: string
  updated_at: number
}

const SESSION_HISTORY_KEY = 'sysops_chat_recent_sessions_v1'
const POLL_INTERVAL_ACTIVE_MS = 1500
const POLL_INTERVAL_APPROVAL_MS = 3000
const MAX_CONSECUTIVE_POLL_ERRORS = 3

const route = useRoute()
const router = useRouter()

// Mode & target selection state
const mode = ref<ChatMode>('cluster')
const selectedNodeId = ref<string>('')
const selectedIncidentId = ref<string>('')

// Reference lists from control plane
const nodes = ref<NodeSummary[]>([])
const nodesLoading = ref(false)
const nodesError = ref('')

const incidents = ref<IncidentSummary[]>([])
const incidentsLoading = ref(false)
const incidentsError = ref('')

const incidentDetail = ref<IncidentDetail | null>(null)
const incidentDetailLoading = ref(false)
const incidentDetailError = ref('')

// Active chat session state
const activeSessionId = ref<string>('')
const chatDetail = ref<ChatDetail | null>(null)
const chatLoading = ref(false)
const chatError = ref('')
const pollError = ref('')
const isPolling = ref(false)
const lastSyncedAt = ref<number | null>(null)

// Composer state
const draftMessage = ref('')
const sending = ref(false)
const sendError = ref('')

const recentSessions = ref<SessionHistoryItem[]>([])
const copiedKey = ref('')

// DOM ref & timer guards
const messageViewportRef = ref<HTMLElement | null>(null)
let pollTimer: number | null = null
let copyTimer: number | null = null
let pollGeneration = 0
let consecutivePollErrors = 0
let isUnmounted = false

// Helpers
function firstQueryString(val: unknown): string {
  if (typeof val === 'string') return val.trim()
  if (Array.isArray(val) && typeof val[0] === 'string') return val[0].trim()
  return ''
}

function extractErrorMessage(err: unknown, fallback = '请求失败，请稍后重试'): string {
  if (err instanceof Error && err.message) return err.message
  if (typeof err === 'string' && err.trim()) return err
  return fallback
}

function shortId(id?: string): string {
  if (!id) return '—'
  return id.length > 8 ? id.slice(0, 8) : id
}

function formatTime(ms?: number | null): string {
  if (!ms || ms <= 0) return '—'
  try {
    const d = new Date(ms)
    const pad = (n: number) => String(n).padStart(2, '0')
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
  } catch {
    return '—'
  }
}

function formatShortTime(ms?: number | null): string {
  if (!ms || ms <= 0) return ''
  try {
    const d = new Date(ms)
    const pad = (n: number) => String(n).padStart(2, '0')
    return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
  } catch {
    return ''
  }
}

async function copyText(text: string | undefined, key: string) {
  if (!text) return
  try {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      await navigator.clipboard.writeText(text)
    } else {
      const textarea = document.createElement('textarea')
      textarea.value = text
      textarea.style.position = 'fixed'
      textarea.style.opacity = '0'
      document.body.appendChild(textarea)
      textarea.select()
      document.execCommand('copy')
      document.body.removeChild(textarea)
    }
    copiedKey.value = key
    if (copyTimer !== null) window.clearTimeout(copyTimer)
    copyTimer = window.setTimeout(() => {
      copiedKey.value = ''
      copyTimer = null
    }, 1800)
  } catch {
    // Ignore clipboard rejection
  }
}

// Replies may contain remote logs. Keep raw HTML inert and avoid fetching images.
const markdown = new MarkdownIt({ html: false, breaks: true }).disable('image')
const fencesOnly = new MarkdownIt('zero').enable('fence')
const hasCodeFence = /^ {0,3}(?:`{3}|~{3})/m

markdown.renderer.rules.link_open = (tokens, idx, options, _env, renderer) => {
  tokens[idx].attrSet('target', '_blank')
  tokens[idx].attrSet('rel', 'noopener noreferrer')
  return renderer.renderToken(tokens, idx, options)
}

// Render the whole reply so fenced commands stay inside their list or quote.
markdown.renderer.rules.fence = (tokens, i, _options, env) => {
  const { info, content } = tokens[i]
  const language = markdown.utils.escapeHtml(info.trim().split(/\s+/)[0] || 'text')
  const code = markdown.utils.escapeHtml(content.replace(/\n$/, ''))
  const key = `code-${Number(env?.messageIndex)}-${i}`
  return `<div class="chat-code-block">
    <div class="code-head">
      <span>${language}</span>
      <button type="button" class="code-copy-btn" data-copy-key="${key}">${copiedKey.value === key ? '已复制' : '复制'}</button>
    </div>
    <pre><code>${code}</code></pre>
  </div>`
}
fencesOnly.renderer.rules.fence = markdown.renderer.rules.fence

function copyCode(event: MouseEvent) {
  const button = (event.target as Element).closest<HTMLButtonElement>('button[data-copy-key]')
  if (!button?.dataset.copyKey) return
  const code = button.closest('.chat-code-block')?.querySelector('code')
  if (code?.textContent) void copyText(code.textContent, button.dataset.copyKey)
}

// Lookup maps
const nodeMap = computed(() => {
  const map = new Map<string, NodeSummary>()
  for (const n of nodes.value) {
    map.set(n.node_id, n)
  }
  return map
})

const incidentMap = computed(() => {
  const map = new Map<string, IncidentSummary>()
  for (const inc of incidents.value) {
    map.set(inc.incident_id, inc)
  }
  return map
})

const effectiveNodeId = computed(() => {
  if (chatDetail.value?.node_id) return chatDetail.value.node_id
  if (mode.value === 'node') return selectedNodeId.value
  if (mode.value === 'incident') {
    return incidentDetail.value?.node_id || incidentMap.value.get(selectedIncidentId.value)?.node_id || ''
  }
  return ''
})

const effectiveIncidentId = computed(() => {
  if (chatDetail.value?.incident_id) return chatDetail.value.incident_id
  if (mode.value === 'incident') return selectedIncidentId.value
  return ''
})

const effectiveNode = computed<NodeSummary | null>(() => {
  const id = effectiveNodeId.value
  return id ? nodeMap.value.get(id) ?? null : null
})

const effectiveIncidentSummary = computed<IncidentSummary | null>(() => {
  const id = effectiveIncidentId.value
  return id ? incidentMap.value.get(id) ?? null : null
})

const activeIncidentDisplay = computed<IncidentDetail | IncidentSummary | null>(
  () => incidentDetail.value ?? effectiveIncidentSummary.value
)

const activeSessionMode = computed<ChatMode>(() => {
  if (!activeSessionId.value) return mode.value
  if (chatDetail.value) {
    if (chatDetail.value.incident_id && mode.value === 'incident') return 'incident'
    if (chatDetail.value.incident_id || chatDetail.value.node_id) {
      return mode.value === 'cluster' ? 'node' : mode.value
    }
    return 'cluster'
  }
  return mode.value
})

const currentStatus = computed<ChatStatus | null>(() => chatDetail.value?.status ?? null)

const isSessionLocked = computed(() => Boolean(activeSessionId.value))
const isWaitingApproval = computed(() => currentStatus.value === 'WaitingApproval')
const isRunningOrQueued = computed(
  () => currentStatus.value === 'Queued' || currentStatus.value === 'Running'
)
const isFailed = computed(() => currentStatus.value === 'Failed')
const isCancelled = computed(() => currentStatus.value === 'Cancelled')

const canSubmitMessage = computed(() => {
  if (sending.value) return false
  if (!/\S/.test(draftMessage.value)) return false
  if (isSessionLocked.value) {
    if (isRunningOrQueued.value || isWaitingApproval.value) return false
    return true
  }
  if (mode.value === 'node' && !selectedNodeId.value) return false
  if (mode.value === 'incident' && !selectedIncidentId.value) return false
  return true
})

const composerPlaceholder = computed(() => {
  if (isWaitingApproval.value) return '等待审批，暂时无法追问'
  if (isRunningOrQueued.value) return '诊断完成后可继续追问'
  if (isSessionLocked.value) return '输入追问内容'
  if (mode.value === 'cluster') return '输入集群状态或故障相关问题'
  if (mode.value === 'node') return '描述节点异常、发生时间和影响范围'
  return '补充故障线索或输入问题'
})

function statusMeta(status: ChatStatus | null): { label: string; cls: string } {
  switch (status) {
    case 'Queued':
      return { label: '排队调度中', cls: 'st-blue' }
    case 'Running':
      return { label: '分析排查中', cls: 'st-blue' }
    case 'WaitingApproval':
      return { label: '待审批计划', cls: 'st-amber' }
    case 'Completed':
      return { label: '本轮已完成', cls: 'st-green' }
    case 'Cancelled':
      return { label: '已取消', cls: 'st-muted' }
    case 'Failed':
      return { label: '执行失败', cls: 'st-red' }
    default:
      return { label: '未开始', cls: 'st-muted' }
  }
}

function nodeHealthLabel(status: NodeSummary['health_status']): { text: string; cls: string } {
  switch (status) {
    case 'Online':
      return { text: '在线', cls: 'st-green' }
    case 'Offline':
      return { text: '离线', cls: 'st-red' }
    default:
      return { text: '未知', cls: 'st-muted' }
  }
}

function incidentStatusLabel(status: IncidentSummary['status']): { text: string; cls: string } {
  switch (status) {
    case 'Open':
      return { text: '待处理', cls: 'st-blue' }
    case 'Diagnosing':
      return { text: '诊断中', cls: 'st-blue' }
    case 'PendingApproval':
      return { text: '待审批', cls: 'st-amber' }
    case 'Executing':
      return { text: '执行修复中', cls: 'st-purple' }
    case 'Escalated':
      return { text: '已升级人工', cls: 'st-red' }
    case 'Resolved':
      return { text: '已解决', cls: 'st-green' }
    default:
      return { text: status, cls: 'st-muted' }
  }
}

const scopeOptions: { mode: ChatMode; description: string }[] = [
  { mode: 'cluster', description: '查询节点状态、近期故障和已有记忆' },
  { mode: 'node', description: '检查指定节点的服务和资源状态' },
  { mode: 'incident', description: '沿用已有故障记录继续排查' },
]

function modeTitle(m: ChatMode): string {
  if (m === 'cluster') return '集群诊断'
  if (m === 'node') return '节点排障'
  return '关联故障'
}

// Session history persistence (only real sessions created/opened in this browser)
function loadSessionHistory() {
  try {
    const raw = sessionStorage.getItem(SESSION_HISTORY_KEY)
    if (!raw) return
    const parsed = JSON.parse(raw)
    if (Array.isArray(parsed)) {
      recentSessions.value = parsed.slice(0, 12)
    }
  } catch {
    // Ignore storage errors
  }
}

function saveSessionHistory() {
  try {
    sessionStorage.setItem(SESSION_HISTORY_KEY, JSON.stringify(recentSessions.value.slice(0, 12)))
  } catch {
    // Ignore storage errors
  }
}

function recordRecentSession(detail: ChatDetail, fallbackPreview?: string) {
  const inferredMode: ChatMode =
    detail.incident_id && mode.value === 'incident'
      ? 'incident'
      : detail.incident_id || detail.node_id
        ? mode.value === 'cluster'
          ? 'node'
          : mode.value
        : 'cluster'

  const firstUserMsg = detail.messages.find((m) => m.role === 'user')?.text
  const preview = (firstUserMsg || fallbackPreview || '排障会话').slice(0, 48)

  const item: SessionHistoryItem = {
    session_id: detail.session_id,
    mode: inferredMode,
    status: detail.status,
    node_id: detail.node_id,
    incident_id: detail.incident_id,
    preview,
    updated_at: Date.now(),
  }

  const next = [item, ...recentSessions.value.filter((s) => s.session_id !== detail.session_id)]
  recentSessions.value = next.slice(0, 12)
  saveSessionHistory()
}

// API loading functions
async function fetchNodes() {
  nodesLoading.value = true
  nodesError.value = ''
  try {
    const res = await get<ListManagedNodes200ResponseOneOfData>('/nodes')
    nodes.value = Array.isArray(res?.items) ? res.items : []
  } catch (err) {
    nodesError.value = extractErrorMessage(err, '加载节点列表失败')
  } finally {
    nodesLoading.value = false
  }
}

async function fetchIncidents() {
  incidentsLoading.value = true
  incidentsError.value = ''
  try {
    const res = await get<ListIncidents200ResponseOneOfData>('/incidents')
    incidents.value = Array.isArray(res?.items) ? res.items : []
  } catch (err) {
    incidentsError.value = extractErrorMessage(err, '加载故障列表失败')
  } finally {
    incidentsLoading.value = false
  }
}

async function fetchIncidentDetail(incidentId: string) {
  if (!incidentId) {
    incidentDetail.value = null
    incidentDetailError.value = ''
    return
  }
  incidentDetailLoading.value = true
  incidentDetailError.value = ''
  try {
    const res = await get<IncidentDetail>('/incidents/detail', { incident_id: incidentId })
    if (effectiveIncidentId.value === incidentId || selectedIncidentId.value === incidentId) {
      incidentDetail.value = res
    }
  } catch (err) {
    incidentDetailError.value = extractErrorMessage(err, '读取故障详情失败')
  } finally {
    incidentDetailLoading.value = false
  }
}

// Polling engine with strict cleanup
function stopPolling() {
  pollGeneration += 1
  isPolling.value = false
  if (pollTimer !== null) {
    window.clearTimeout(pollTimer)
    pollTimer = null
  }
}

async function scrollToBottom() {
  await nextTick()
  const el = messageViewportRef.value
  if (el) {
    el.scrollTop = el.scrollHeight
  }
}

async function fetchChatDetail(sessionId: string, options: { silent?: boolean; generation?: number } = {}) {
  if (!sessionId) return
  const gen = options.generation ?? pollGeneration
  if (!options.silent) {
    chatLoading.value = true
    chatError.value = ''
  }
  try {
    const prevMsgCount = chatDetail.value?.messages.length ?? 0
    const detail = await get<ChatDetail>('/chat/detail', { session_id: sessionId })
    if (isUnmounted || gen !== pollGeneration) return

    chatDetail.value = detail
    lastSyncedAt.value = Date.now()
    consecutivePollErrors = 0
    pollError.value = ''
    chatError.value = ''

    // Keep bound references synced
    if (detail.incident_id) {
      if (incidentDetail.value?.incident_id !== detail.incident_id) {
        void fetchIncidentDetail(detail.incident_id)
      }
      if (!incidentMap.value.has(detail.incident_id)) {
        void fetchIncidents()
      }
    }
    if (detail.node_id && !nodeMap.value.has(detail.node_id)) {
      void fetchNodes()
    }

    recordRecentSession(detail)

    if (detail.messages.length !== prevMsgCount) {
      await scrollToBottom()
    }

    // Decide whether to continue polling
    if (detail.status === 'Queued' || detail.status === 'Running') {
      scheduleNextPoll(sessionId, POLL_INTERVAL_ACTIVE_MS, gen)
    } else if (detail.status === 'WaitingApproval') {
      scheduleNextPoll(sessionId, POLL_INTERVAL_APPROVAL_MS, gen)
    } else {
      isPolling.value = false
      if (pollTimer !== null) {
        window.clearTimeout(pollTimer)
        pollTimer = null
      }
    }
  } catch (err) {
    if (isUnmounted || gen !== pollGeneration) return
    const msg = extractErrorMessage(err, '获取排障会话详情失败')
    if (options.silent) {
      consecutivePollErrors += 1
      pollError.value = `状态同步中断：${msg}`
      if (consecutivePollErrors < MAX_CONSECUTIVE_POLL_ERRORS) {
        scheduleNextPoll(sessionId, POLL_INTERVAL_APPROVAL_MS, gen)
      } else {
        isPolling.value = false
      }
    } else {
      chatError.value = msg
      isPolling.value = false
    }
  } finally {
    if (!options.silent && gen === pollGeneration) {
      chatLoading.value = false
    }
  }
}

function scheduleNextPoll(sessionId: string, delayMs: number, gen: number) {
  if (isUnmounted || gen !== pollGeneration) return
  if (pollTimer !== null) {
    window.clearTimeout(pollTimer)
    pollTimer = null
  }
  isPolling.value = true
  pollTimer = window.setTimeout(() => {
    pollTimer = null
    if (isUnmounted || gen !== pollGeneration) return
    void fetchChatDetail(sessionId, { silent: true, generation: gen })
  }, delayMs)
}

function openRecentSession(item: SessionHistoryItem) {
  mode.value = item.mode
  selectedNodeId.value = item.node_id ?? ''
  selectedIncidentId.value = item.incident_id ?? ''
  void openSession(item.session_id, true)
}

async function openSession(sessionId: string, syncRoute = true) {
  const trimmed = sessionId.trim()
  if (!trimmed) return
  stopPolling()
  activeSessionId.value = trimmed
  chatDetail.value = null
  chatError.value = ''
  pollError.value = ''
  sendError.value = ''
  consecutivePollErrors = 0

  if (syncRoute) {
    const nextQuery: Record<string, string> = { session_id: trimmed }
    if (mode.value === 'incident' && selectedIncidentId.value) {
      nextQuery.incident_id = selectedIncidentId.value
    } else if (mode.value === 'node' && selectedNodeId.value) {
      nextQuery.node_id = selectedNodeId.value
    }
    void router.replace({ path: '/chat', query: nextQuery })
  }

  const gen = pollGeneration
  await fetchChatDetail(trimmed, { silent: false, generation: gen })

  // The async refresh may finish after a different session is selected.
  const detail = chatDetail.value as ChatDetail | null
  if (gen !== pollGeneration || detail?.session_id !== trimmed) return
  if (detail.incident_id) {
    selectedIncidentId.value = detail.incident_id
    if (detail.node_id) selectedNodeId.value = detail.node_id
    if (mode.value === 'cluster') mode.value = 'incident'
  } else if (detail.node_id) {
    selectedNodeId.value = detail.node_id
    mode.value = 'node'
  } else {
    mode.value = 'cluster'
  }
}

function startNewSession(targetMode?: ChatMode, preselectNodeId?: string, preselectIncidentId?: string) {
  stopPolling()
  chatLoading.value = false
  activeSessionId.value = ''
  chatDetail.value = null
  chatError.value = ''
  pollError.value = ''
  sendError.value = ''
  lastSyncedAt.value = null

  if (targetMode) {
    mode.value = targetMode
  }
  if (preselectNodeId !== undefined) {
    selectedNodeId.value = preselectNodeId
  }
  if (preselectIncidentId !== undefined) {
    selectedIncidentId.value = preselectIncidentId
  }

  const nextQuery: Record<string, string> = {}
  if (mode.value === 'node' && selectedNodeId.value) {
    nextQuery.node_id = selectedNodeId.value
  } else if (mode.value === 'incident' && selectedIncidentId.value) {
    nextQuery.incident_id = selectedIncidentId.value
  }
  void router.replace({ path: '/chat', query: nextQuery })
}

function handleModeChange(nextMode: ChatMode) {
  if (sending.value || nextMode === activeSessionMode.value) return
  if (activeSessionId.value) {
    startNewSession(nextMode)
    return
  }
  mode.value = nextMode
  sendError.value = ''
  if (nextMode === 'incident' && selectedIncidentId.value) {
    void fetchIncidentDetail(selectedIncidentId.value)
  }
}

async function handleSendMessage() {
  const text = draftMessage.value.trim()
  if (!text || !canSubmitMessage.value) return

  sending.value = true
  sendError.value = ''

  try {
    const payload: MessageRequest = { message: text }

    if (activeSessionId.value) {
      // Follow-up reuses bound session context; avoid sending mismatched target IDs
      payload.session_id = activeSessionId.value
    } else if (mode.value === 'node') {
      payload.node_id = selectedNodeId.value
    } else if (mode.value === 'incident') {
      payload.incident_id = selectedIncidentId.value
      const matchedNode =
        incidentDetail.value?.incident_id === selectedIncidentId.value
          ? incidentDetail.value.node_id
          : incidentMap.value.get(selectedIncidentId.value)?.node_id
      if (matchedNode) {
        payload.node_id = matchedNode
      }
    }
    // mode === 'cluster': omit session_id, node_id, incident_id

    const isFirstNodeMessage = !activeSessionId.value && mode.value === 'node'
    const accepted = await post<ChatAccepted>('/chat/messages', payload)
    draftMessage.value = ''
    activeSessionId.value = accepted.session_id

    if (isFirstNodeMessage) {
      window.dispatchEvent(new Event('nav:refresh'))
    }

    // Optimistically reflect queued/running status before first detail poll returns
    if (!chatDetail.value || chatDetail.value.session_id !== accepted.session_id) {
      chatDetail.value = {
        session_id: accepted.session_id,
        status: accepted.status,
        node_id: payload.node_id,
        incident_id: payload.incident_id,
        messages: [{ role: 'user', text, created_at: Date.now() }],
      }
    } else {
      chatDetail.value = {
        ...chatDetail.value,
        status: accepted.status,
        messages: [
          ...chatDetail.value.messages,
          { role: 'user', text, created_at: Date.now() },
        ],
      }
    }
    recordRecentSession(chatDetail.value, text)
    await scrollToBottom()

    // Sync session_id in query for page-reload resilience
    const nextQuery: Record<string, string> = { session_id: accepted.session_id }
    if (chatDetail.value.incident_id) nextQuery.incident_id = chatDetail.value.incident_id
    else if (chatDetail.value.node_id) nextQuery.node_id = chatDetail.value.node_id
    void router.replace({ path: '/chat', query: nextQuery })

    stopPolling()
    const gen = pollGeneration
    await fetchChatDetail(accepted.session_id, { silent: false, generation: gen })
  } catch (err) {
    sendError.value = extractErrorMessage(err, '发送消息失败')
  } finally {
    sending.value = false
  }
}

function handleComposerKeydown(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
    e.preventDefault()
    void handleSendMessage()
  }
}

function handleManualRefresh() {
  if (!activeSessionId.value) return
  consecutivePollErrors = 0
  pollError.value = ''
  stopPolling()
  const gen = pollGeneration
  void fetchChatDetail(activeSessionId.value, { silent: false, generation: gen })
}

function navigateToIncident(incidentId?: string) {
  if (!incidentId) return
  void router.push({ path: '/incidents', query: { incident_id: incidentId } })
}

function applyRouteQuery() {
  const qSession = firstQueryString(route.query.session_id)
  const qIncident = firstQueryString(route.query.incident_id)
  const qNode = firstQueryString(route.query.node_id)

  if (qSession && qSession !== activeSessionId.value) {
    if (qIncident) {
      mode.value = 'incident'
      selectedIncidentId.value = qIncident
    } else if (qNode) {
      mode.value = 'node'
      selectedNodeId.value = qNode
    }
    void openSession(qSession, false)
    return
  }

  if (!qSession) {
    if (qIncident) {
      if (activeSessionId.value && chatDetail.value?.incident_id !== qIncident) {
        stopPolling()
        activeSessionId.value = ''
        chatDetail.value = null
      }
      mode.value = 'incident'
      selectedIncidentId.value = qIncident
      if (qNode) selectedNodeId.value = qNode
      void fetchIncidentDetail(qIncident)
    } else if (qNode) {
      if (activeSessionId.value && chatDetail.value?.node_id !== qNode) {
        stopPolling()
        activeSessionId.value = ''
        chatDetail.value = null
      }
      mode.value = 'node'
      selectedNodeId.value = qNode
    }
  }
}

watch(selectedIncidentId, (id) => {
  if (mode.value === 'incident') {
    void fetchIncidentDetail(id)
  }
})

watch(
  () => [route.query.session_id, route.query.incident_id, route.query.node_id],
  () => {
    applyRouteQuery()
  }
)

onMounted(() => {
  loadSessionHistory()
  void Promise.all([fetchNodes(), fetchIncidents()])
  applyRouteQuery()
})

onUnmounted(() => {
  isUnmounted = true
  stopPolling()
  if (copyTimer !== null) {
    window.clearTimeout(copyTimer)
    copyTimer = null
  }
})
</script>

<template>
  <div class="page chat-page">
    <!-- Top Header -->
    <header class="page-header">
      <div class="page-header-left">
        <h1>排障对话</h1>
        <span v-if="activeSessionId" :class="['status-pill', statusMeta(currentStatus).cls]">
          <Loader2 v-if="isRunningOrQueued" class="icon-xs spin" />
          <Clock v-else-if="isWaitingApproval" class="icon-xs" />
          <CheckCircle2 v-else-if="currentStatus === 'Completed'" class="icon-xs" />
          <XCircle v-else-if="isFailed || isCancelled" class="icon-xs" />
          {{ statusMeta(currentStatus).label }}
        </span>
      </div>

      <div class="page-actions">
        <button
          v-if="activeSessionId"
          type="button"
          class="btn"
          :disabled="chatLoading"
          @click="handleManualRefresh"
        >
          <RefreshCw v-if="chatLoading" class="icon-xs spin" />
          刷新会话
        </button>
        <button
          type="button"
          class="btn primary"
          @click="startNewSession()"
        >
          新建会话
        </button>
      </div>
    </header>

    <!-- Main Responsive Grid -->
    <div class="card flush chat-workbench">
      <!-- Left Sidebar: Mode, Context & Session Metadata -->
      <aside class="chat-sidebar">
        <!-- Mode Selector Card -->
        <section class="sidebar-card">
          <div class="section-head">
            <span class="section-title">诊断范围</span>
          </div>

          <div class="mode-list" role="group" aria-label="诊断范围">
            <button
              v-for="option in scopeOptions"
              :key="option.mode"
              type="button"
              class="mode-option"
              :aria-pressed="activeSessionMode === option.mode"
              :disabled="sending"
              @click="handleModeChange(option.mode)"
            >
              <span class="mode-name">{{ modeTitle(option.mode) }}</span>
              <span class="mode-desc">{{ option.description }}</span>
            </button>
          </div>
        </section>

        <!-- Target Selection / Bound Context Card -->
        <section v-if="activeSessionMode === 'node'" class="sidebar-card">
          <div class="section-head">
            <span class="section-title">目标节点</span>
            <button
              type="button"
              class="icon-btn"
              title="刷新节点列表"
              :disabled="nodesLoading"
              @click="fetchNodes"
            >
              <RefreshCw class="icon-xs" :class="{ spin: nodesLoading }" />
            </button>
          </div>

          <div v-if="nodesError" class="inline-alert bad">
            <span>{{ nodesError }}</span>
            <button type="button" class="btn btn-compact" @click="fetchNodes">重试</button>
          </div>

          <div class="field">
            <label for="chat-node-select">选择排查节点</label>
            <select
              id="chat-node-select"
              v-model="selectedNodeId"
              :disabled="isSessionLocked || nodesLoading"
            >
              <option value="">请选择节点</option>
              <option v-for="node in nodes" :key="node.node_id" :value="node.node_id">
                {{ node.name }}（{{ nodeHealthLabel(node.health_status).text }}{{ node.host_key_mismatch ? ' 指纹变化阻断' : '' }}）
              </option>
            </select>
          </div>

          <div v-if="!nodesLoading && !nodesError && nodes.length === 0" class="empty-mini">
            请先在“节点管理”中添加节点。
          </div>

          <div v-if="effectiveNode" class="context-detail-box">
            <div class="kv-row">
              <span class="kv-k">节点名称</span>
              <span class="kv-v strong">{{ effectiveNode.name }}</span>
            </div>
            <div class="kv-row">
              <span class="kv-k">健康状态</span>
              <span :class="['status-pill sm', nodeHealthLabel(effectiveNode.health_status).cls]">
                {{ nodeHealthLabel(effectiveNode.health_status).text }}
              </span>
            </div>
            <div class="kv-row">
              <span class="kv-k">最近探测</span>
              <span class="kv-v mono">{{ formatTime(effectiveNode.last_probe_at) }}</span>
            </div>
            <div class="kv-row">
              <span class="kv-k">Node ID</span>
              <span class="kv-v mono" :title="effectiveNode.node_id">{{ shortId(effectiveNode.node_id) }}</span>
            </div>
          </div>

          <div v-if="effectiveNode?.host_key_mismatch" class="inline-alert bad">
            <ShieldAlert class="icon-sm shrink-0" />
            <div>
              <strong>SSH 主机指纹变化阻断</strong>
              <p class="alert-desc">
                该节点 SSH 主机指纹已变化，已暂停远程连接。确认安全后，请在节点管理中移除并重新添加。
              </p>
            </div>
          </div>
        </section>

        <section v-if="activeSessionMode === 'incident'" class="sidebar-card">
          <div class="section-head">
            <span class="section-title">关联故障事件</span>
            <button
              type="button"
              class="icon-btn"
              title="刷新故障列表"
              :disabled="incidentsLoading"
              @click="fetchIncidents"
            >
              <RefreshCw class="icon-xs" :class="{ spin: incidentsLoading }" />
            </button>
          </div>

          <div v-if="incidentsError" class="inline-alert bad">
            <span>{{ incidentsError }}</span>
            <button type="button" class="btn btn-compact" @click="fetchIncidents">重试</button>
          </div>

          <div class="field">
            <label for="chat-incident-select">选择故障事件</label>
            <select
              id="chat-incident-select"
              v-model="selectedIncidentId"
              :disabled="isSessionLocked || incidentsLoading"
            >
              <option value="">请选择故障</option>
              <option
                v-if="selectedIncidentId && !incidentMap.has(selectedIncidentId)"
                :value="selectedIncidentId"
              >
                #{{ shortId(selectedIncidentId) }}（URL 指定）
              </option>
              <option v-for="inc in incidents" :key="inc.incident_id" :value="inc.incident_id">
                #{{ shortId(inc.incident_id) }} {{ nodeMap.get(inc.node_id)?.name || shortId(inc.node_id) }} {{ incidentStatusLabel(inc.status).text }}{{ inc.rule_key ? ` ${inc.rule_key}` : '' }}
              </option>
            </select>
          </div>

          <div v-if="!incidentsLoading && !incidentsError && incidents.length === 0 && !selectedIncidentId" class="empty-mini">
            暂无故障，可切换至“节点排障”。
          </div>

          <div v-if="incidentDetailLoading" class="loading-mini">
            <Loader2 class="icon-xs spin" /> 读取故障上下文...
          </div>

          <div v-else-if="incidentDetailError" class="inline-alert bad">
            <span>{{ incidentDetailError }}</span>
            <button
              type="button"
              class="btn btn-compact"
              @click="fetchIncidentDetail(effectiveIncidentId)"
            >
              重试
            </button>
          </div>

          <div v-else-if="activeIncidentDisplay" class="context-detail-box">
            <div class="kv-row">
              <span class="kv-k">事件状态</span>
              <span :class="['status-pill sm', incidentStatusLabel(activeIncidentDisplay.status).cls]">
                {{ incidentStatusLabel(activeIncidentDisplay.status).text }}
              </span>
            </div>
            <div class="kv-row">
              <span class="kv-k">所属节点</span>
              <span class="kv-v strong">
                {{
                  nodeMap.get(activeIncidentDisplay.node_id)?.name ||
                  shortId(activeIncidentDisplay.node_id)
                }}
              </span>
            </div>
            <div v-if="activeIncidentDisplay.rule_key" class="kv-row">
              <span class="kv-k">异常规则</span>
              <span class="kv-v mono">{{ activeIncidentDisplay.rule_key }}</span>
            </div>
            <div v-if="activeIncidentDisplay.drift_count" class="kv-row">
              <span class="kv-k">连续异常</span>
              <span class="kv-v">{{ activeIncidentDisplay.drift_count }} 次</span>
            </div>
            <div v-if="incidentDetail?.root_cause" class="kv-block">
              <span class="kv-k">已定位根因</span>
              <p class="kv-paragraph">{{ incidentDetail.root_cause }}</p>
            </div>
            <div class="context-footer">
              <button
                type="button"
                class="btn btn-compact"
                @click="navigateToIncident(activeIncidentDisplay?.incident_id)"
              >
                <ExternalLink class="icon-xs" />
                打开故障与审批页
              </button>
            </div>
          </div>

          <div v-if="effectiveNode?.host_key_mismatch" class="inline-alert bad">
            <ShieldAlert class="icon-sm shrink-0" />
            <div>
              <strong>所属节点 SSH 指纹异常</strong>
              <p class="alert-desc">该节点 SSH 主机指纹已变化，已暂停连接。确认安全后，请在节点管理中移除并重新添加。</p>
            </div>
          </div>
        </section>

        <!-- Active Session Info Card -->
        <section v-if="activeSessionId" class="sidebar-card">
          <div class="section-head">
            <span class="section-title">会话信息</span>
          </div>

          <div class="context-detail-box">
            <div class="kv-row">
              <span class="kv-k">会话 ID</span>
              <div class="id-copy">
                <code :title="activeSessionId">{{ shortId(activeSessionId) }}</code>
                <button
                  type="button"
                  class="icon-btn"
                  title="复制完整会话 ID"
                  @click="copyText(activeSessionId, 'session')"
                >
                  <Check v-if="copiedKey === 'session'" class="icon-xs text-green" />
                  <Copy v-else class="icon-xs" />
                </button>
              </div>
            </div>

            <div v-if="chatDetail?.node_id" class="kv-row">
              <span class="kv-k">绑定节点</span>
              <span class="kv-v strong">
                {{ nodeMap.get(chatDetail.node_id)?.name || shortId(chatDetail.node_id) }}
              </span>
            </div>

            <div v-if="chatDetail?.incident_id" class="kv-row">
              <span class="kv-k">关联事件</span>
              <button
                type="button"
                class="link-btn mono"
                :title="chatDetail.incident_id"
                @click="navigateToIncident(chatDetail?.incident_id)"
              >
                #{{ shortId(chatDetail.incident_id) }}
                <ExternalLink class="icon-xs" />
              </button>
            </div>

            <div v-if="chatDetail?.plan_id" class="kv-row">
              <span class="kv-k">待审计划</span>
              <div class="id-copy">
                <code :title="chatDetail.plan_id">{{ shortId(chatDetail.plan_id) }}</code>
                <button
                  type="button"
                  class="icon-btn"
                  title="复制计划 ID"
                  @click="copyText(chatDetail?.plan_id, 'plan')"
                >
                  <Check v-if="copiedKey === 'plan'" class="icon-xs text-green" />
                  <Copy v-else class="icon-xs" />
                </button>
              </div>
            </div>
          </div>
        </section>

        <!-- Recent Sessions in This Browser Tab -->
        <section v-if="recentSessions.length > 0" class="sidebar-card">
          <div class="section-head">
            <span class="section-title">最近会话</span>
            <span class="muted count-text">{{ recentSessions.length }}</span>
          </div>

          <div class="recent-list">
            <button
              v-for="item in recentSessions"
              :key="item.session_id"
              type="button"
              class="recent-item"
              :class="{ active: item.session_id === activeSessionId }"
              @click="openRecentSession(item)"
            >
              <div class="recent-top">
                <span class="recent-mode">{{ modeTitle(item.mode) }}</span>
                <span :class="['status-pill xs', statusMeta(item.status).cls]">
                  {{ statusMeta(item.status).label }}
                </span>
              </div>
              <div class="recent-preview">{{ item.preview }}</div>
              <div class="recent-meta">
                <span>{{ formatShortTime(item.updated_at) }}</span>
              </div>
            </button>
          </div>
        </section>
      </aside>

      <!-- Right Main Conversation Area -->
      <section class="chat-main">
        <!-- Conversation Header -->
        <div class="conv-header">
          <div class="conv-title-group">
            <span class="conv-title">
              {{
                activeSessionMode === 'cluster'
                  ? '集群诊断'
                  : activeSessionMode === 'node'
                    ? `节点排障 ${effectiveNode?.name || (effectiveNodeId ? shortId(effectiveNodeId) : '未选择节点')}`
                    : `故障排障 ${effectiveIncidentId ? `#${shortId(effectiveIncidentId)}` : '未选择事件'}`
              }}
            </span>
            <span v-if="activeSessionMode === 'cluster'" class="muted">仅读取已有数据，不执行 SSH</span>
            <span v-else class="muted">
              <template v-if="activeSessionMode === 'node' && !isSessionLocked">发送后创建故障记录。</template>
              审查后可执行只读 SSH 命令，变更须审批。
            </span>
          </div>

          <div class="conv-meta-right">
            <span v-if="isPolling" class="sync-hint">
              <Loader2 class="icon-xs spin" />
              {{ isWaitingApproval ? '等待审批状态更新...' : '实时同步诊断进度...' }}
            </span>
            <span v-else-if="lastSyncedAt" class="muted sync-hint">
              已同步 {{ formatShortTime(lastSyncedAt) }}
            </span>
          </div>
        </div>

        <!-- WaitingApproval Prominent Banner -->
        <div v-if="isWaitingApproval && chatDetail" class="approval-banner">
          <div class="approval-banner-body">
            <ShieldAlert class="icon-md shrink-0 text-amber" />
            <div>
              <div class="approval-title">
                修复计划待审批，已暂停追问
              </div>
              <div class="approval-desc">
                计划 <code>{{ chatDetail.plan_id || '待关联' }}</code> 批准后本次对话即结束；如果驳回并填写要求，AI 会按要求重新诊断。
              </div>
            </div>
          </div>
          <div class="approval-actions">
            <button
              v-if="chatDetail.incident_id"
              type="button"
              class="btn primary"
              @click="navigateToIncident(chatDetail.incident_id)"
            >
              查看审批
            </button>
            <button type="button" class="btn" @click="handleManualRefresh">
              <RefreshCw class="icon-xs" />
              刷新状态
            </button>
          </div>
        </div>

        <!-- Failed / Cancelled / Poll Error / Load Error Banners -->
        <div v-if="isFailed && chatDetail" class="status-banner bad">
          <XCircle class="icon-sm shrink-0" />
          <div class="banner-text">
            <strong>会话处理失败</strong>
            <span>{{ chatDetail.error_summary || '诊断出错了，请检查模型设置或节点连接后重试。' }}</span>
          </div>
          <button type="button" class="btn btn-compact" @click="startNewSession(activeSessionMode)">
            新建会话
          </button>
        </div>

        <div v-if="isCancelled && chatDetail" class="status-banner warn">
          <AlertTriangle class="icon-sm shrink-0" />
          <div class="banner-text">
            <strong>当前会话已取消</strong>
            <span>{{ chatDetail.error_summary || '该排障会话已被中止（例如故障被人工接手或关闭）。如需继续排查请新建会话。' }}</span>
          </div>
          <button type="button" class="btn btn-compact" @click="startNewSession(activeSessionMode)">
            新建会话
          </button>
        </div>

        <div v-if="chatError || pollError" class="status-banner bad">
          <AlertTriangle class="icon-sm shrink-0" />
          <div class="banner-text">
            <span>{{ chatError || pollError }}</span>
          </div>
          <button type="button" class="btn btn-compact" @click="handleManualRefresh">
            重试同步
          </button>
        </div>

        <!-- Message Viewport -->
        <div ref="messageViewportRef" class="message-viewport">
          <!-- Initial loading when opening session by ID -->
          <div v-if="chatLoading && (!chatDetail || chatDetail.messages.length === 0)" class="center-state">
            <Loader2 class="icon-lg spin text-accent" />
            <p class="muted">正在加载排障会话与消息记录...</p>
          </div>

          <!-- Message Stream -->
          <div v-else-if="chatDetail" class="message-list">
            <article
              v-for="(msg, idx) in chatDetail.messages"
              v-memo="[msg.text, copiedKey]"
              :key="`${msg.role}-${idx}-${msg.created_at ?? 0}`"
              :class="['message-row', msg.role === 'user' ? 'is-user' : 'is-assistant']"
            >
              <div class="message-bubble">
                <div class="message-meta">
                  <span class="role-label">
                    {{ msg.role === 'user' ? '提问' : '诊断结果' }}
                  </span>
                  <span v-if="msg.created_at" class="msg-time">{{ formatTime(msg.created_at) }}</span>
                </div>

                <p
                  v-if="msg.role === 'user' && !hasCodeFence.test(msg.text)"
                  class="message-content msg-plain"
                >{{ msg.text }}</p>
                <div
                  v-else
                  class="message-content"
                  :class="msg.role === 'assistant' ? 'msg-markdown' : 'msg-plain'"
                  @click="copyCode"
                  v-html="(msg.role === 'assistant' ? markdown : fencesOnly).render(msg.text, { messageIndex: idx })"
                />
              </div>
            </article>

            <!-- Live processing bubble -->
            <div v-if="isRunningOrQueued" class="message-row is-assistant">
              <div class="message-bubble thinking-bubble">
                <Loader2 class="icon-sm spin text-accent shrink-0" />
                <div>
                  <div class="thinking-title">
                    {{ currentStatus === 'Queued' ? '等待诊断…' : '正在执行只读诊断…' }}
                  </div>
                  <div class="muted thinking-sub">
                    正在持续更新进展…
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- Composer Area -->
        <div class="composer-wrap">
          <div v-if="sendError" class="error composer-error">
            <AlertTriangle class="icon-xs shrink-0" />
            <span>{{ sendError }}</span>
          </div>

          <div
            v-if="!isSessionLocked && mode === 'node' && !selectedNodeId"
            class="composer-hint warn"
          >
            请先选择目标节点。
          </div>
          <div
            v-else-if="!isSessionLocked && mode === 'incident' && !selectedIncidentId"
            class="composer-hint warn"
          >
            请先选择故障。
          </div>

          <div class="composer-box" :class="{ disabled: isWaitingApproval || isRunningOrQueued }">
            <textarea
              v-model="draftMessage"
              aria-label="排障问题"
              rows="3"
              :placeholder="composerPlaceholder"
              :disabled="sending || isWaitingApproval || isRunningOrQueued"
              @keydown="handleComposerKeydown"
            />
            <div class="composer-footer">
              <span class="muted shortcut-hint">
                <template v-if="isWaitingApproval">
                  请先审批当前的修复计划
                </template>
                <template v-else>
                  Ctrl+Enter 发送
                </template>
              </span>

              <button
                type="button"
                class="btn primary send-btn"
                :disabled="!canSubmitMessage"
                @click="handleSendMessage"
              >
                <Loader2 v-if="sending" class="icon-xs spin" />
                {{ sending ? '提交中...' : isSessionLocked ? '发送追问' : '发送问题' }}
              </button>
            </div>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.chat-page {
  flex: 1;
  min-height: 0;
  max-width: none;
  color: var(--text-primary);
}

/* Workbench layout */
.chat-workbench {
  flex: 1 0 432px;
  display: grid;
  grid-template-rows: minmax(0, 1fr);
  grid-template-columns: 284px minmax(0, 1fr);
}

.chat-sidebar {
  overflow-y: auto;
  min-width: 0;
  border-right: 1px solid var(--border-default);
}

.sidebar-card {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 12px;
  padding: 16px;
}

.sidebar-card + .sidebar-card {
  border-top: 1px solid var(--border-default);
}

.section-head,
.mode-option {
  display: flex;
  gap: 6px;
}

.section-head {
  justify-content: space-between;
  align-items: center;
}

.section-title,
.conv-title {
  font-size: var(--font-section);
  font-weight: 600;
}

.mode-list {
  margin: 0 -16px;
}

.mode-option {
  width: 100%;
  flex-direction: column;
  text-align: left;
  padding: 12px 14px;
  background: transparent;
  border: 0;
  border-left: 2px solid transparent;
  color: var(--text-primary);
  cursor: pointer;
}

.mode-option:hover:not(:disabled) {
  background: var(--bg-subtle);
}

.mode-option[aria-pressed="true"] {
  border-left-color: var(--accent);
  color: var(--accent);
  background: var(--accent-soft);
}

.mode-option:disabled {
  cursor: default;
}

.mode-name {
  font-size: var(--font-body);
  font-weight: 600;
}

.mode-desc {
  font-size: var(--font-small);
  color: var(--text-muted);
  line-height: 1.5;
}

/* Context detail box */
.context-detail-box {
  display: flex;
  flex-direction: column;
  gap: 8px;
  font-size: var(--font-small);
  overflow-wrap: anywhere;
}

.kv-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
}

.kv-k {
  color: var(--text-muted);
  font-size: var(--font-small);
  flex-shrink: 0;
}

.kv-v {
  color: var(--text-primary);
  font-size: var(--font-small);
  text-align: right;
  word-break: break-all;
}

.kv-v.strong {
  font-weight: 600;
}

.kv-block {
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding-top: 4px;
  border-top: 1px solid var(--border-default);
}

.kv-paragraph {
  margin: 0;
  font-size: var(--font-small);
  color: var(--text-primary);
  line-height: 1.45;
}

.context-footer {
  padding-top: 6px;
  border-top: 1px solid var(--border-default);
  display: flex;
  justify-content: flex-end;
}

.id-copy {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.id-copy code {
  font-family: Consolas, Monaco, monospace;
  font-size: var(--font-small);
  background: #ffffff;
  border: 1px solid var(--border-default);
  padding: 1px 5px;
}

.link-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: none;
  background: transparent;
  color: var(--accent);
  font-size: var(--font-small);
  font-weight: 600;
  cursor: pointer;
  padding: 0;
}

.link-btn:hover {
  text-decoration: underline;
}

.icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  border: 1px solid var(--border-default);
  background: #ffffff;
  color: var(--text-secondary);
  cursor: pointer;
  padding: 0;
}

.icon-btn:hover:not(:disabled) {
  background: var(--bg-muted);
  color: var(--text-primary);
}

.icon-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

/* Recent sessions */
.recent-list {
  display: flex;
  flex-direction: column;
  margin: 0 -16px;
  max-height: 240px;
  overflow-y: auto;
}

.recent-item {
  text-align: left;
  padding: 9px 14px;
  border: none;
  border-left: 2px solid transparent;
  background: var(--bg-surface);
  color: inherit;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.recent-item:hover {
  background: var(--bg-subtle);
}

.recent-item.active {
  border-left-color: var(--accent);
  background: var(--accent-soft);
}

.recent-top {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 6px;
}

.recent-mode {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-secondary);
}

.recent-preview {
  font-size: var(--font-small);
  color: var(--text-primary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.recent-meta {
  text-align: right;
  font-size: var(--font-small);
  color: var(--text-muted);
}

.count-text {
  font-size: var(--font-small);
}

/* Main conversation card */
.chat-main {
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 430px;
  overflow-y: auto;
}

.conv-header {
  padding: 16px;
  border-bottom: 1px solid var(--border-default);
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.conv-title-group {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.conv-meta-right {
  display: flex;
  align-items: center;
  gap: 8px;
}

.sync-hint {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: var(--font-small);
  color: var(--text-muted);
}

/* WaitingApproval Banner */
.approval-banner {
  padding: 11px 16px;
  background: var(--warning-soft);
  border-bottom: 1px solid var(--warning-border);
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

.approval-banner-body {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  flex: 1;
  min-width: 240px;
}

.approval-title {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--warning-text);
}

.approval-desc {
  font-size: var(--font-small);
  color: #78350f;
  margin-top: 2px;
  line-height: 1.45;
}

.approval-desc code {
  font-family: Consolas, Monaco, monospace;
  background: rgba(255, 255, 255, 0.75);
  padding: 1px 5px;
  border: 1px solid var(--warning-border);
}

.approval-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

/* Status Banners */
.status-banner {
  padding: 9px 16px;
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: var(--font-small);
  border-bottom: 1px solid transparent;
}

.status-banner.bad {
  background: var(--danger-soft);
  color: var(--danger-text);
  border-bottom-color: var(--danger-border);
}

.status-banner.warn {
  background: var(--warning-soft);
  color: var(--warning-text);
  border-bottom-color: var(--warning-border);
}

.banner-text {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

/* Message Viewport */
.message-viewport {
  flex: 1;
  min-height: 160px;
  overflow-y: auto;
  padding: 18px 20px;
  display: flex;
  flex-direction: column;
}

.center-state {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  min-height: 260px;
}

.message-row + .message-row {
  border-top: 1px solid var(--border-subtle);
  margin-top: 16px;
  padding-top: 16px;
}

.message-bubble {
  overflow-wrap: anywhere;
}

.message-meta {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  margin-bottom: 6px;
}

.role-label {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-secondary);
}

.msg-time {
  font-size: var(--font-small);
  color: var(--text-muted);
  font-family: Consolas, Monaco, monospace;
}

p.msg-plain,
.msg-plain :deep(p) {
  white-space: pre-wrap;
  line-height: 1.6;
}

.msg-markdown {
  line-height: 1.7;
}

.msg-markdown :deep(:is(h1, h2, h3, h4, h5, h6)) {
  margin: 14px 0 6px;
  font-size: var(--font-body);
  font-weight: 600;
  line-height: 1.5;
}

.msg-markdown :deep(:is(h1, h2)) {
  font-size: var(--font-section);
}

.message-content :deep(:is(p, ol, ul, blockquote, table, hr, .chat-code-block)),
.msg-markdown :deep(> pre) {
  margin: 8px 0;
}

.msg-markdown :deep(:is(ol, ul)) {
  padding-left: 1.6em;
}

.msg-markdown :deep(li + li) {
  margin-top: 3px;
}

.msg-markdown :deep(blockquote) {
  padding: 4px 12px;
  border-left: 3px solid var(--border-strong);
  color: var(--text-secondary);
  background: var(--bg-subtle);
}

.msg-markdown :deep(hr) {
  border: 0;
  border-top: 1px solid var(--border-default);
}

.msg-markdown :deep(table) {
  display: block;
  overflow-x: auto;
}

.msg-markdown :deep(:is(th, td)) {
  padding: 6px 10px;
  border: 1px solid var(--border-default);
  min-width: 5em;
}

.message-content :deep(> :first-child),
.msg-markdown :deep(blockquote > :first-child) {
  margin-top: 0;
}

.message-content :deep(> :last-child),
.msg-markdown :deep(blockquote > :last-child) {
  margin-bottom: 0;
}

.message-content :deep(.chat-code-block) {
  overflow: hidden;
  border: 1px solid #1e293b;
  background: var(--bg-code);
  padding: 0;
}

.message-content :deep(.code-head) {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 4px 10px;
  background: #1e293b;
  color: #cbd5e1;
  font-size: var(--font-small);
  font-family: Consolas, Monaco, monospace;
}

.message-content :deep(.code-copy-btn) {
  flex-shrink: 0;
  background: transparent;
  border: 1px solid var(--text-secondary);
  color: var(--code-text);
  padding: 2px 7px;
  font-size: var(--font-small);
  cursor: pointer;
}

.message-content :deep(.code-copy-btn:hover) {
  background: var(--text-secondary);
}

.message-content :deep(pre) {
  padding: 10px 12px;
  overflow-x: auto;
  font-family: Consolas, Monaco, monospace;
  font-size: var(--font-small);
  line-height: 1.5;
  color: var(--code-text);
  background: var(--bg-code);
}

.message-content :deep(pre code) {
  background: transparent;
  color: inherit;
  padding: 0;
  border-radius: 0;
  font-size: inherit;
}

.thinking-bubble {
  display: flex;
  align-items: center;
  gap: 10px;
  background: #ffffff;
  border-color: var(--accent-border);
}

.thinking-title {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-secondary);
}

.thinking-sub {
  font-size: var(--font-small);
  margin-top: 2px;
}

/* Composer */
.composer-wrap {
  padding: 12px 16px;
  background: #ffffff;
  border-top: 1px solid var(--border-default);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.composer-error {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 7px 10px;
  background: var(--danger-soft);
  border: 1px solid var(--danger-border);
  color: var(--danger-hover);
  font-size: var(--font-small);
}

.composer-hint {
  font-size: var(--font-small);
  padding: 6px 10px;
}

.composer-hint.warn {
  background: var(--warning-soft);
  border: 1px solid var(--warning-border);
  color: var(--warning-text);
}

.composer-box {
  display: flex;
  flex-direction: column;
  gap: 8px;
  border: 1px solid var(--border-strong);
  padding: 8px 10px;
  background: #ffffff;
  transition: border-color 0.15s ease;
}

.composer-box:focus-within {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px rgba(0, 100, 217, 0.12);
}

.composer-box.disabled {
  background: var(--bg-subtle);
  border-color: var(--border-default);
}

.composer-box textarea {
  width: 100%;
  border: none;
  outline: none;
  resize: vertical;
  min-height: 58px;
  max-height: 180px;
  font-size: var(--font-body);
  line-height: 1.5;
  color: var(--text-primary);
  background: transparent;
  padding: 0;
  box-shadow: none;
}

.composer-box textarea:focus {
  border: none;
  box-shadow: none;
}

.composer-footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.shortcut-hint {
  font-size: var(--font-small);
}

.send-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

/* Status Pills & Inline Alerts */
.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: var(--font-small);
  color: var(--text-secondary);
}

.st-green {
  color: var(--success-text);
}

.st-amber {
  color: var(--warning-text);
}

.st-red {
  color: var(--danger-text);
}

.inline-alert {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 10px;
  font-size: var(--font-small);
  line-height: 1.45;
}

.inline-alert.bad {
  background: var(--danger-soft);
  border: 1px solid var(--danger-border);
  color: var(--danger-text);
}

.alert-desc {
  margin: 3px 0 0;
  font-size: var(--font-small);
}

.empty-mini,
.loading-mini {
  font-size: var(--font-small);
  color: var(--text-muted);
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 6px 2px;
}

.btn-compact {
  padding: 4px 9px;
  font-size: var(--font-small);
  height: auto;
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.mono {
  font-family: Consolas, Monaco, monospace;
}

.text-accent {
  color: var(--accent);
}

.text-amber {
  color: var(--warning);
}

.text-green {
  color: var(--success);
}

.shrink-0 {
  flex-shrink: 0;
}

.icon-xs {
  width: 13px;
  height: 13px;
}

.icon-sm {
  width: 15px;
  height: 15px;
}

.icon-md {
  width: 18px;
  height: 18px;
}

.icon-lg {
  width: 24px;
  height: 24px;
}

@media (max-width: 960px) {
  .chat-workbench {
    flex-basis: auto;
    grid-template-rows: auto 1fr;
    grid-template-columns: minmax(0, 1fr);
  }

  .chat-sidebar {
    border-right: 0;
    border-bottom: 1px solid var(--border-default);
  }

  .mode-list {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    margin: 0;
  }

  .mode-option {
    align-items: center;
    padding: 8px 0;
    border: none;
    border-bottom: 2px solid transparent;
  }

  .mode-option[aria-pressed="true"] {
    border-bottom-color: var(--accent);
  }

  .mode-option .mode-desc {
    display: none;
  }

  .chat-main {
    height: auto;
    min-height: 0;
  }

  .message-viewport {
    flex: auto;
    padding: 16px;
    max-height: 60vh;
  }
}
</style>
