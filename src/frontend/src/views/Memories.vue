<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { AlertTriangle, Check, CheckCircle2, ChevronDown, ChevronUp, Copy, ExternalLink, Info, Loader2, Plus, RefreshCw, RotateCcw, Search, Trash2, X } from 'lucide-vue-next'
import { get, post } from '../api/client'
import type {
  ActiveMemory,
  ArchiveActiveMemory200ResponseOneOfData,
  ChangeMemoryRequest,
  ConfirmDraftRequest,
  ConfirmDraftRequestDecisionEnum,
  DiscardMemoryDraft200ResponseOneOfData,
  EditActiveMemoryRequest,
  ListActiveMemories200ResponseOneOfData,
  ListMemoryDrafts200ResponseOneOfData,
  MemoryConfirmation,
  MemoryDraft,
} from '../api/models'

type MemoryTab = 'drafts' | 'active'
type ActiveSortKey = 'hits' | 'verified' | 'version'

interface ResolvedRefState {
  status: 'loading' | 'active' | 'inactive'
  memory?: ActiveMemory
}

interface NoticeBanner {
  type: 'success' | 'info'
  message: string
  targetMemoryId?: string
}

const route = useRoute()
const router = useRouter()

// Primary tab
const activeTab = ref<MemoryTab>('drafts')
const userPickedTab = ref(false)

// Notice toast & copy state
const notice = ref<NoticeBanner | null>(null)
const copiedKey = ref('')
let noticeTimer: number | null = null
let copyTimer: number | null = null
let isUnmounted = false

// Pending drafts state
const drafts = ref<MemoryDraft[]>([])
const draftsLoading = ref(false)
const draftsError = ref('')
const selectedDraftId = ref<string>('')

// Draft optional edit form state
const draftEditKeywords = ref<string[]>([])
const draftEditScopeTags = ref<string[]>([])
const draftEditRootCause = ref('')
const draftEditSteps = ref<string[]>([])
const newKeywordInput = ref('')
const newScopeTagInput = ref('')

// Draft decision & target selection
const draftDecision = ref<ConfirmDraftRequestDecisionEnum>('Create')
const selectedTargetMemoryId = ref<string>('')
const targetSearchFilter = ref('')
const resolvedRefMap = ref<Record<string, ResolvedRefState>>({})

// Draft action state
const confirmSubmitting = ref(false)
const discardSubmitting = ref(false)
const confirmDiscardOpen = ref(false)
const draftActionError = ref('')
const draftConflictDetected = ref(false)

// Active catalog (unfiltered full cache for reference resolution & target picking)
const allActiveMemories = ref<ActiveMemory[]>([])
// Active tab filtered/searched results from GET /memories
const activeMemories = ref<ActiveMemory[]>([])
const activeLoading = ref(false)
const activeError = ref('')
const searchInput = ref('')
const appliedKeywords = ref<string[]>([])
const selectedScopeFilter = ref('')
const activeSortBy = ref<ActiveSortKey>('hits')

// Active detail & in-place editor
const selectedActiveId = ref<string>('')
const activeDetail = ref<ActiveMemory | null>(null)
const activeDetailLoading = ref(false)
const activeDetailError = ref('')

const activeEditSteps = ref<string[]>([])
const activeEditSubmitting = ref(false)
const archiveSubmitting = ref(false)
const confirmArchiveOpen = ref(false)
const activeActionError = ref('')
const activeConflictDetected = ref(false)

// Helpers
function firstQueryString(val: unknown): string {
  if (typeof val === 'string') return val.trim()
  if (Array.isArray(val) && typeof val[0] === 'string') return val[0].trim()
  return ''
}

function extractErrorMessage(err: unknown, fallback = '操作失败，请稍后重试'): string {
  if (err instanceof Error && err.message) return err.message
  if (typeof err === 'string' && err.trim()) return err
  return fallback
}

function isLikelyVersionConflict(err: unknown): boolean {
  const msg = extractErrorMessage(err, '').toLowerCase()
  const keywords = [
    'version',
    'conflict',
    'stale',
    'outdated',
    '版本',
    '冲突',
    '变更',
    '过时',
    '已处理',
    '非 active',
    '不再有效',
    'pendingreview',
    'superseded',
    'archived',
    'discarded',
  ]
  if (keywords.some((k) => msg.includes(k))) return true
  if (typeof err === 'object' && err !== null) {
    const obj = err as { code?: unknown; reason?: unknown }
    if (typeof obj.reason === 'string') {
      const r = obj.reason.toLowerCase()
      if (r.includes('conflict') || r.includes('version') || r.includes('stale')) return true
    }
    if (obj.code === 400 || obj.code === 409) return true
  }
  return false
}

function shortId(id?: string): string {
  if (!id) return '—'
  return id.length > 8 ? id.slice(0, 8) : id
}

function formatTime(ms?: number | null): string {
  if (!ms || ms <= 0) return '尚无验证记录'
  try {
    const d = new Date(ms)
    const pad = (n: number) => String(n).padStart(2, '0')
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
  } catch {
    return '—'
  }
}

function parseKeywords(raw: string): string[] {
  const tokens = raw
    .split(/[\s,，;；]+/)
    .map((s) => s.trim())
    .filter((s) => s.length > 0)
  return Array.from(new Set(tokens))
}

function arraysEqual(a: string[], b: string[]): boolean {
  if (a.length !== b.length) return false
  for (let i = 0; i < a.length; i += 1) {
    if (a[i] !== b[i]) return false
  }
  return true
}

function showNotice(banner: NoticeBanner) {
  notice.value = banner
  if (noticeTimer !== null) window.clearTimeout(noticeTimer)
  noticeTimer = window.setTimeout(() => {
    notice.value = null
    noticeTimer = null
  }, 6500)
}

function dismissNotice() {
  notice.value = null
  if (noticeTimer !== null) {
    window.clearTimeout(noticeTimer)
    noticeTimer = null
  }
}

async function copyText(text: string | undefined, key: string) {
  if (!text) return
  try {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      await navigator.clipboard.writeText(text)
    } else {
      const ta = document.createElement('textarea')
      ta.value = text
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      document.execCommand('copy')
      document.body.removeChild(ta)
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

function navigateToIncident(incidentId?: string) {
  if (!incidentId) return
  void router.push({ path: '/incidents', query: { incident_id: incidentId } })
}

// Computed maps & summaries
const activeCatalogMap = computed(() => {
  const map = new Map<string, ActiveMemory>()
  for (const m of allActiveMemories.value) {
    map.set(m.memory_id, m)
  }
  for (const m of activeMemories.value) {
    if (!map.has(m.memory_id)) map.set(m.memory_id, m)
  }
  if (activeDetail.value) {
    map.set(activeDetail.value.memory_id, activeDetail.value)
  }
  return map
})

const totalReuseHits = computed(() =>
  allActiveMemories.value.reduce((acc, m) => acc + (m.hit_count || 0), 0)
)

const modifiedDraftCount = computed(() => drafts.value.filter((d) => d.is_modified).length)

// Selected Draft computed
const selectedDraft = computed<MemoryDraft | null>(() => {
  if (!selectedDraftId.value) return null
  return drafts.value.find((d) => d.memory_id === selectedDraftId.value) ?? null
})

function getResolvedActive(memoryId: string): ActiveMemory | null {
  const fromCatalog = activeCatalogMap.value.get(memoryId)
  if (fromCatalog) return fromCatalog
  const entry = resolvedRefMap.value[memoryId]
  return entry?.status === 'active' && entry.memory ? entry.memory : null
}

const recommendedTarget = computed(() => selectedDraft.value?.review_target ?? null)
const recommendedTargetMemory = computed<ActiveMemory | null>(() =>
  recommendedTarget.value ? getResolvedActive(recommendedTarget.value.memory_id) : null
)

const normalizedDraftKeywords = computed(() =>
  draftEditKeywords.value.map((s) => s.trim()).filter((s) => s.length > 0)
)
const normalizedDraftScopeTags = computed(() =>
  draftEditScopeTags.value.map((s) => s.trim()).filter((s) => s.length > 0)
)
const normalizedDraftRootCause = computed(() => draftEditRootCause.value.trim())
const normalizedDraftSteps = computed(() =>
  draftEditSteps.value.map((s) => s.trim()).filter((s) => s.length > 0)
)

const draftFieldDiffs = computed(() => {
  const d = selectedDraft.value
  if (!d) {
    return {
      keywordsChanged: false,
      scopeTagsChanged: false,
      rootCauseChanged: false,
      stepsChanged: false,
      changedCount: 0,
    }
  }
  const keywordsChanged = !arraysEqual(normalizedDraftKeywords.value, d.symptom_keywords || [])
  const scopeTagsChanged = !arraysEqual(normalizedDraftScopeTags.value, d.scope_tags || [])
  const rootCauseChanged = normalizedDraftRootCause.value !== (d.root_cause || '').trim()
  const stepsChanged = !arraysEqual(normalizedDraftSteps.value, d.remediation_steps || [])
  const changedCount =
    Number(keywordsChanged) +
    Number(scopeTagsChanged) +
    Number(rootCauseChanged) +
    Number(stepsChanged)
  return {
    keywordsChanged,
    scopeTagsChanged,
    rootCauseChanged,
    stepsChanged,
    changedCount,
  }
})

const draftValidationError = computed(() => {
  if (!selectedDraft.value) return ''
  if (draftDecision.value !== 'Reuse') {
    if (!normalizedDraftRootCause.value) return '根因分析总结不能为空。'
    if (normalizedDraftSteps.value.length === 0) return '至少需要保留 1 条非空修复步骤。'
    if (draftEditSteps.value.some((s) => !s.trim())) return '存在空白修复步骤，请填写内容或删除空行。'
  }
  if (draftDecision.value === 'Reuse' || draftDecision.value === 'Replace') {
    if (!selectedTargetMemoryId.value) {
      return `选择「${draftDecision.value === 'Reuse' ? '复用已有记忆' : '替代旧记忆'}」时，请先选择一条生效中的目标记忆。`
    }
    if (!selectedTargetMemoryVersion.value) {
      return '无法确认所选目标记忆的当前版本号，请先刷新有效记忆列表。'
    }
  }
  return ''
})

// Target memory resolution for Reuse / Replace
const selectedTargetMemory = computed<ActiveMemory | null>(() => {
  const id = selectedTargetMemoryId.value
  if (!id) return null
  const fromCatalog = activeCatalogMap.value.get(id)
  if (fromCatalog) return fromCatalog
  const fromResolved = resolvedRefMap.value[id]
  if (fromResolved?.status === 'active' && fromResolved.memory) return fromResolved.memory
  return null
})

const selectedTargetMemoryVersion = computed<number | null>(() => {
  const id = selectedTargetMemoryId.value
  if (!id) return null
  if (selectedTargetMemory.value) return selectedTargetMemory.value.version
  if (selectedDraft.value?.review_target?.memory_id === id) {
    return selectedDraft.value.review_target.version
  }
  return null
})

const filteredTargetCandidates = computed<ActiveMemory[]>(() => {
  const q = targetSearchFilter.value.trim().toLowerCase()
  const list = allActiveMemories.value
  if (!q) return list
  return list.filter((m) => {
    if (m.memory_id.toLowerCase().includes(q)) return true
    if (m.root_cause.toLowerCase().includes(q)) return true
    if (m.symptom_keywords.some((k) => k.toLowerCase().includes(q))) return true
    if (m.scope_tags.some((t) => t.toLowerCase().includes(q))) return true
    return false
  })
})

const canConfirmDraft = computed(() => {
  if (!selectedDraft.value) return false
  if (confirmSubmitting.value || discardSubmitting.value) return false
  return !draftValidationError.value
})

// Active tab computed filters & sort
const availableScopeTags = computed<string[]>(() => {
  const set = new Set<string>()
  for (const m of activeMemories.value) {
    for (const tag of m.scope_tags || []) {
      if (tag) set.add(tag)
    }
  }
  return Array.from(set).sort((a, b) => a.localeCompare(b))
})

const displayedActiveMemories = computed<ActiveMemory[]>(() => {
  let list = [...activeMemories.value]
  if (selectedScopeFilter.value) {
    list = list.filter((m) => (m.scope_tags || []).includes(selectedScopeFilter.value))
  }
  if (activeSortBy.value === 'hits') {
    list.sort((a, b) => (b.hit_count || 0) - (a.hit_count || 0) || (b.last_verified_at || 0) - (a.last_verified_at || 0))
  } else if (activeSortBy.value === 'verified') {
    list.sort((a, b) => (b.last_verified_at || 0) - (a.last_verified_at || 0) || (b.hit_count || 0) - (a.hit_count || 0))
  } else {
    list.sort((a, b) => b.version - a.version || (b.hit_count || 0) - (a.hit_count || 0))
  }
  return list
})

const normalizedActiveEditSteps = computed(() =>
  activeEditSteps.value.map((s) => s.trim()).filter((s) => s.length > 0)
)

const isActiveStepsDirty = computed(() => {
  if (!activeDetail.value) return false
  return !arraysEqual(normalizedActiveEditSteps.value, activeDetail.value.remediation_steps || [])
})

const activeEditValidationError = computed(() => {
  if (!activeDetail.value) return ''
  if (normalizedActiveEditSteps.value.length === 0) return '至少需要保留 1 条非空修复步骤。'
  if (activeEditSteps.value.some((s) => !s.trim())) return '存在空白修复步骤，请填写内容或删除空行。'
  return ''
})

const canSaveActiveSteps = computed(() => {
  if (!activeDetail.value) return false
  if (activeEditSubmitting.value || archiveSubmitting.value) return false
  if (!isActiveStepsDirty.value) return false
  return !activeEditValidationError.value
})

// Resolve referenced / recommended memories on demand
async function ensureMemoryResolved(memoryId: string, forceFetch = false) {
  if (!memoryId) return
  if (!forceFetch) {
    const cached = activeCatalogMap.value.get(memoryId)
    if (cached) {
      resolvedRefMap.value = {
        ...resolvedRefMap.value,
        [memoryId]: { status: 'active', memory: cached },
      }
      return
    }
    const existing = resolvedRefMap.value[memoryId]
    if (existing && existing.status !== 'loading') return
  }

  resolvedRefMap.value = {
    ...resolvedRefMap.value,
    [memoryId]: { status: 'loading' },
  }
  try {
    const detail = await get<ActiveMemory>('/memories/detail', { memory_id: memoryId })
    if (isUnmounted) return
    resolvedRefMap.value = {
      ...resolvedRefMap.value,
      [memoryId]: { status: 'active', memory: detail },
    }
    // Keep full catalog up to date with freshest version
    const idx = allActiveMemories.value.findIndex((m) => m.memory_id === detail.memory_id)
    if (idx >= 0) {
      allActiveMemories.value[idx] = detail
    } else {
      allActiveMemories.value = [detail, ...allActiveMemories.value]
    }
  } catch {
    if (isUnmounted) return
    resolvedRefMap.value = {
      ...resolvedRefMap.value,
      [memoryId]: { status: 'inactive' },
    }
  }
}

function hydrateDraftEditor(draft: MemoryDraft | null, options: { preserveEdits?: boolean } = {}) {
  confirmDiscardOpen.value = false
  if (!options.preserveEdits) {
    draftActionError.value = ''
    draftConflictDetected.value = false
    newKeywordInput.value = ''
    newScopeTagInput.value = ''
    targetSearchFilter.value = ''
  }

  if (!draft) {
    draftEditKeywords.value = []
    draftEditScopeTags.value = []
    draftEditRootCause.value = ''
    draftEditSteps.value = []
    draftDecision.value = 'Create'
    selectedTargetMemoryId.value = ''
    return
  }

  if (!options.preserveEdits) {
    draftEditKeywords.value = [...(draft.symptom_keywords || [])]
    draftEditScopeTags.value = [...(draft.scope_tags || [])]
    draftEditRootCause.value = draft.root_cause || ''
    draftEditSteps.value =
      draft.remediation_steps && draft.remediation_steps.length > 0
        ? [...draft.remediation_steps]
        : ['']
    draftDecision.value = 'Create'
    selectedTargetMemoryId.value = draft.review_target?.memory_id || ''
  } else if (selectedTargetMemoryId.value && !activeCatalogMap.value.has(selectedTargetMemoryId.value)) {
    selectedTargetMemoryId.value = draft.review_target?.memory_id || ''
  }

  // Resolve server recommended target and referenced historical memories
  const toResolve = new Set<string>()
  if (draft.review_target?.memory_id) toResolve.add(draft.review_target.memory_id)
  for (const id of draft.referenced_memory_ids || []) {
    if (id) toResolve.add(id)
  }
  for (const id of toResolve) {
    void ensureMemoryResolved(id)
  }
}

function resetDraftEdits() {
  if (!selectedDraft.value) return
  draftEditKeywords.value = [...(selectedDraft.value.symptom_keywords || [])]
  draftEditScopeTags.value = [...(selectedDraft.value.scope_tags || [])]
  draftEditRootCause.value = selectedDraft.value.root_cause || ''
  draftEditSteps.value =
    selectedDraft.value.remediation_steps && selectedDraft.value.remediation_steps.length > 0
      ? [...selectedDraft.value.remediation_steps]
      : ['']
  newKeywordInput.value = ''
  newScopeTagInput.value = ''
}

function selectDraft(draft: MemoryDraft) {
  if (selectedDraftId.value === draft.memory_id) return
  selectedDraftId.value = draft.memory_id
  hydrateDraftEditor(draft)
}

// Draft tag & step editing helpers
function addDraftKeywords() {
  const tokens = parseKeywords(newKeywordInput.value)
  if (tokens.length === 0) return
  const merged = Array.from(new Set([...draftEditKeywords.value, ...tokens]))
  draftEditKeywords.value = merged
  newKeywordInput.value = ''
}

function removeDraftKeyword(idx: number) {
  draftEditKeywords.value = draftEditKeywords.value.filter((_, i) => i !== idx)
}

function addDraftScopeTags() {
  const tokens = parseKeywords(newScopeTagInput.value)
  if (tokens.length === 0) return
  const merged = Array.from(new Set([...draftEditScopeTags.value, ...tokens]))
  draftEditScopeTags.value = merged
  newScopeTagInput.value = ''
}

function removeDraftScopeTag(idx: number) {
  draftEditScopeTags.value = draftEditScopeTags.value.filter((_, i) => i !== idx)
}

function addDraftStep() {
  draftEditSteps.value = [...draftEditSteps.value, '']
}

function removeDraftStep(idx: number) {
  if (draftEditSteps.value.length <= 1) return
  draftEditSteps.value = draftEditSteps.value.filter((_, i) => i !== idx)
}

function moveDraftStep(idx: number, delta: -1 | 1) {
  const target = idx + delta
  if (target < 0 || target >= draftEditSteps.value.length) return
  const copy = [...draftEditSteps.value]
  const tmp = copy[idx]
  copy[idx] = copy[target]
  copy[target] = tmp
  draftEditSteps.value = copy
}

function pickTargetForDecision(memoryId: string | undefined, decision: 'Reuse' | 'Replace') {
  if (!memoryId) return
  draftDecision.value = decision
  selectedTargetMemoryId.value = memoryId
  draftActionError.value = ''
  void ensureMemoryResolved(memoryId, true)
}

function selectTargetMemory(memoryId: string | undefined) {
  if (!memoryId) return
  selectedTargetMemoryId.value = memoryId
  draftActionError.value = ''
  void ensureMemoryResolved(memoryId, true)
}

// API Fetchers
async function fetchDrafts(options: { preserveEdits?: boolean } = {}) {
  draftsLoading.value = true
  draftsError.value = ''
  try {
    const res = await get<ListMemoryDrafts200ResponseOneOfData>('/memories/drafts')
    if (isUnmounted) return
    const items = Array.isArray(res?.items) ? res.items : []
    drafts.value = items

    if (items.length === 0) {
      selectedDraftId.value = ''
      hydrateDraftEditor(null)
    } else {
      const stillExists = items.find((d) => d.memory_id === selectedDraftId.value)
      if (stillExists) {
        hydrateDraftEditor(stillExists, { preserveEdits: options.preserveEdits })
      } else {
        selectedDraftId.value = items[0].memory_id
        hydrateDraftEditor(items[0])
      }
    }
  } catch (err) {
    if (isUnmounted) return
    draftsError.value = extractErrorMessage(err, '加载待审记忆草案失败')
  } finally {
    if (!isUnmounted) draftsLoading.value = false
  }
}

async function fetchActiveCatalog() {
  try {
    const res = await get<ListActiveMemories200ResponseOneOfData>('/memories')
    if (isUnmounted) return
    allActiveMemories.value = Array.isArray(res?.items) ? res.items : []
    // Sync resolvedRefMap entries for active items
    const nextMap = { ...resolvedRefMap.value }
    for (const m of allActiveMemories.value) {
      if (nextMap[m.memory_id]) {
        nextMap[m.memory_id] = { status: 'active', memory: m }
      }
    }
    resolvedRefMap.value = nextMap
  } catch {
    // Active tab loader surfaces errors directly
  }
}

async function fetchActiveMemories(keywords: string[] = appliedKeywords.value) {
  activeLoading.value = true
  activeError.value = ''
  try {
    const clean = keywords.map((k) => k.trim()).filter((k) => k.length > 0)
    const query = clean.length > 0 ? { keywords: clean } : undefined
    const res = await get<ListActiveMemories200ResponseOneOfData>('/memories', query)
    if (isUnmounted) return
    const items = Array.isArray(res?.items) ? res.items : []
    activeMemories.value = items
    if (clean.length === 0) {
      allActiveMemories.value = items
    }

    if (selectedScopeFilter.value && !items.some((m) => (m.scope_tags || []).includes(selectedScopeFilter.value))) {
      selectedScopeFilter.value = ''
    }

    if (selectedActiveId.value) {
      const found = items.find((m) => m.memory_id === selectedActiveId.value)
      if (found) {
        void fetchActiveMemoryDetail(found.memory_id, { preserveEdits: false })
      } else if (items.length > 0 && !firstQueryString(route.query.memory_id)) {
        selectedActiveId.value = items[0].memory_id
        void fetchActiveMemoryDetail(items[0].memory_id)
      }
    } else if (items.length > 0) {
      selectedActiveId.value = items[0].memory_id
      void fetchActiveMemoryDetail(items[0].memory_id)
    } else {
      activeDetail.value = null
      activeEditSteps.value = []
    }
  } catch (err) {
    if (isUnmounted) return
    activeError.value = extractErrorMessage(err, '加载有效记忆库失败')
  } finally {
    if (!isUnmounted) activeLoading.value = false
  }
}

async function fetchActiveMemoryDetail(memoryId: string, options: { preserveEdits?: boolean } = {}) {
  if (!memoryId) {
    activeDetail.value = null
    activeEditSteps.value = []
    return
  }
  activeDetailLoading.value = true
  activeDetailError.value = ''
  confirmArchiveOpen.value = false
  if (!options.preserveEdits) {
    activeActionError.value = ''
    activeConflictDetected.value = false
  }
  try {
    const detail = await get<ActiveMemory>('/memories/detail', { memory_id: memoryId })
    if (isUnmounted || selectedActiveId.value !== memoryId) return
    activeDetail.value = detail
    if (!options.preserveEdits) {
      activeEditSteps.value =
        detail.remediation_steps && detail.remediation_steps.length > 0
          ? [...detail.remediation_steps]
          : ['']
    }
    // Keep list items synced with freshest version
    const idx = activeMemories.value.findIndex((m) => m.memory_id === detail.memory_id)
    if (idx >= 0) activeMemories.value[idx] = detail
    const cIdx = allActiveMemories.value.findIndex((m) => m.memory_id === detail.memory_id)
    if (cIdx >= 0) allActiveMemories.value[cIdx] = detail
  } catch (err) {
    if (isUnmounted) return
    activeDetailError.value = extractErrorMessage(err, '读取记忆详情失败（可能已被取代或归档）')
  } finally {
    if (!isUnmounted) activeDetailLoading.value = false
  }
}

async function refreshAllData() {
  await Promise.all([
    fetchDrafts({ preserveEdits: false }),
    fetchActiveMemories(appliedKeywords.value),
    appliedKeywords.value.length > 0 ? fetchActiveCatalog() : Promise.resolve(),
  ])
}

// Draft Confirm & Discard Actions
async function handleConfirmDraft() {
  const draft = selectedDraft.value
  if (!draft || !canConfirmDraft.value) return

  confirmSubmitting.value = true
  draftActionError.value = ''
  draftConflictDetected.value = false

  try {
    const payload: ConfirmDraftRequest = {
      memory_id: draft.memory_id,
      version: draft.version,
      decision: draftDecision.value,
    }

    // Per api/memory.yaml:
    // - Create MUST NOT include reviewed_memory_id / reviewed_memory_version
    // - Reuse / Replace MUST include BOTH reviewed_memory_id and reviewed_memory_version
    if (draftDecision.value === 'Reuse' || draftDecision.value === 'Replace') {
      if (!selectedTargetMemoryId.value || selectedTargetMemoryVersion.value === null) {
        draftActionError.value = '请先选择一条生效中的目标记忆。'
        confirmSubmitting.value = false
        return
      }
      payload.reviewed_memory_id = selectedTargetMemoryId.value
      payload.reviewed_memory_version = selectedTargetMemoryVersion.value
    }

    // Optional light edits apply to newly published memories (Create / Replace)
    if (draftDecision.value === 'Create' || draftDecision.value === 'Replace') {
      const diffs = draftFieldDiffs.value
      if (diffs.keywordsChanged) {
        payload.symptom_keywords = normalizedDraftKeywords.value
      }
      if (diffs.scopeTagsChanged) {
        payload.scope_tags = normalizedDraftScopeTags.value
      }
      if (diffs.rootCauseChanged) {
        payload.root_cause = normalizedDraftRootCause.value
      }
      if (diffs.stepsChanged) {
        payload.remediation_steps = normalizedDraftSteps.value
      }
    }

    const res = await post<MemoryConfirmation>('/memories/confirm', payload)
    if (isUnmounted) return

    const outcomeText =
      res.outcome === 'Created'
        ? `已保存为新记忆 #${shortId(res.active.memory_id)} (v${res.active.version})`
        : res.outcome === 'Reused'
          ? `已计入记忆 #${shortId(res.active.memory_id)} 的复用次数（当前 ${res.active.hit_count} 次），草案已丢弃`
          : `已发布新版记忆 #${shortId(res.active.memory_id)} (v${res.active.version})，旧版本已停用`

    showNotice({
      type: 'success',
      message: outcomeText,
      targetMemoryId: res.active.memory_id,
    })

    await Promise.all([
      fetchDrafts({ preserveEdits: false }),
      fetchActiveMemories(appliedKeywords.value),
      appliedKeywords.value.length > 0 ? fetchActiveCatalog() : Promise.resolve(),
    ])
  } catch (err) {
    if (isUnmounted) return
    draftActionError.value = extractErrorMessage(err, '确认记忆草案失败')
    draftConflictDetected.value = isLikelyVersionConflict(err)
  } finally {
    if (!isUnmounted) confirmSubmitting.value = false
  }
}

async function handleDiscardDraft() {
  const draft = selectedDraft.value
  if (!draft || discardSubmitting.value) return

  discardSubmitting.value = true
  draftActionError.value = ''
  draftConflictDetected.value = false

  try {
    const payload: ChangeMemoryRequest = {
      memory_id: draft.memory_id,
      version: draft.version,
    }
    const res = await post<DiscardMemoryDraft200ResponseOneOfData>('/memories/discard', payload)
    if (isUnmounted) return

    confirmDiscardOpen.value = false
    showNotice({
      type: 'info',
      message: `已丢弃草案 #${shortId(res.memory_id)}，原故障记录和已有记忆不受影响。`,
    })
    await fetchDrafts({ preserveEdits: false })
  } catch (err) {
    if (isUnmounted) return
    draftActionError.value = extractErrorMessage(err, '丢弃记忆草案失败')
    draftConflictDetected.value = isLikelyVersionConflict(err)
  } finally {
    if (!isUnmounted) discardSubmitting.value = false
  }
}

async function handleReloadDraftConflict() {
  draftActionError.value = ''
  draftConflictDetected.value = false
  await Promise.all([
    fetchDrafts({ preserveEdits: true }),
    fetchActiveCatalog(),
    selectedTargetMemoryId.value ? ensureMemoryResolved(selectedTargetMemoryId.value, true) : Promise.resolve(),
  ])
  showNotice({
    type: 'info',
    message: '已重新拉取最新草案与目标记忆版本，请核对版本与内容后重新提交。',
  })
}

function switchDecisionToCreate() {
  draftDecision.value = 'Create'
  draftActionError.value = ''
  draftConflictDetected.value = false
}

// Active Search, Edit & Archive Actions
async function handleActiveSearch() {
  appliedKeywords.value = parseKeywords(searchInput.value)
  await fetchActiveMemories(appliedKeywords.value)
}

async function removeAppliedKeyword(kw: string) {
  appliedKeywords.value = appliedKeywords.value.filter((k) => k !== kw)
  searchInput.value = appliedKeywords.value.join(' ')
  await fetchActiveMemories(appliedKeywords.value)
}

async function resetActiveSearch() {
  searchInput.value = ''
  appliedKeywords.value = []
  selectedScopeFilter.value = ''
  await fetchActiveMemories([])
}

function selectActiveMemory(memory: ActiveMemory) {
  selectedActiveId.value = memory.memory_id
  void fetchActiveMemoryDetail(memory.memory_id)
}

async function jumpToActiveMemory(memoryId?: string) {
  if (!memoryId) return
  userPickedTab.value = true
  activeTab.value = 'active'
  selectedActiveId.value = memoryId
  if (!activeMemories.value.some((m) => m.memory_id === memoryId) && appliedKeywords.value.length > 0) {
    searchInput.value = ''
    appliedKeywords.value = []
    selectedScopeFilter.value = ''
    await fetchActiveMemories([])
  }
  await fetchActiveMemoryDetail(memoryId)
}

function addActiveEditStep() {
  activeEditSteps.value = [...activeEditSteps.value, '']
}

function removeActiveEditStep(idx: number) {
  if (activeEditSteps.value.length <= 1) return
  activeEditSteps.value = activeEditSteps.value.filter((_, i) => i !== idx)
}

function moveActiveEditStep(idx: number, delta: -1 | 1) {
  const target = idx + delta
  if (target < 0 || target >= activeEditSteps.value.length) return
  const copy = [...activeEditSteps.value]
  const tmp = copy[idx]
  copy[idx] = copy[target]
  copy[target] = tmp
  activeEditSteps.value = copy
}

function resetActiveEditSteps() {
  if (!activeDetail.value) return
  activeEditSteps.value =
    activeDetail.value.remediation_steps && activeDetail.value.remediation_steps.length > 0
      ? [...activeDetail.value.remediation_steps]
      : ['']
  activeActionError.value = ''
  activeConflictDetected.value = false
}

async function handleSaveActiveSteps() {
  const current = activeDetail.value
  if (!current || !canSaveActiveSteps.value) return

  activeEditSubmitting.value = true
  activeActionError.value = ''
  activeConflictDetected.value = false

  try {
    const payload: EditActiveMemoryRequest = {
      memory_id: current.memory_id,
      version: current.version,
      remediation_steps: normalizedActiveEditSteps.value,
    }
    const updated = await post<ActiveMemory>('/memories/edit', payload)
    if (isUnmounted) return

    activeDetail.value = updated
    activeEditSteps.value = [...updated.remediation_steps]

    const idx = activeMemories.value.findIndex((m) => m.memory_id === updated.memory_id)
    if (idx >= 0) activeMemories.value[idx] = updated
    const cIdx = allActiveMemories.value.findIndex((m) => m.memory_id === updated.memory_id)
    if (cIdx >= 0) allActiveMemories.value[cIdx] = updated

    showNotice({
      type: 'success',
      message: `记忆 #${shortId(updated.memory_id)} 的修复步骤已更新到 v${updated.version}。`,
    })
  } catch (err) {
    if (isUnmounted) return
    activeActionError.value = extractErrorMessage(err, '保存修复步骤失败')
    activeConflictDetected.value = isLikelyVersionConflict(err)
  } finally {
    if (!isUnmounted) activeEditSubmitting.value = false
  }
}

async function handleArchiveActiveMemory() {
  const current = activeDetail.value
  if (!current || archiveSubmitting.value) return

  archiveSubmitting.value = true
  activeActionError.value = ''
  activeConflictDetected.value = false

  try {
    const payload: ChangeMemoryRequest = {
      memory_id: current.memory_id,
      version: current.version,
    }
    const res = await post<ArchiveActiveMemory200ResponseOneOfData>('/memories/archive', payload)
    if (isUnmounted) return

    confirmArchiveOpen.value = false
    showNotice({
      type: 'info',
      message: `记忆 #${shortId(res.memory_id)} 已归档，后续诊断不再引用它。`,
    })

    // Remove archived item and refresh
    activeMemories.value = activeMemories.value.filter((m) => m.memory_id !== current.memory_id)
    allActiveMemories.value = allActiveMemories.value.filter((m) => m.memory_id !== current.memory_id)
    selectedActiveId.value = activeMemories.value[0]?.memory_id || ''
    if (selectedActiveId.value) {
      await fetchActiveMemoryDetail(selectedActiveId.value)
    } else {
      activeDetail.value = null
      activeEditSteps.value = []
    }
  } catch (err) {
    if (isUnmounted) return
    activeActionError.value = extractErrorMessage(err, '归档有效记忆失败')
    activeConflictDetected.value = isLikelyVersionConflict(err)
  } finally {
    if (!isUnmounted) archiveSubmitting.value = false
  }
}

async function handleReloadActiveConflict(keepLocalSteps: boolean) {
  if (!selectedActiveId.value) return
  activeActionError.value = ''
  activeConflictDetected.value = false
  await Promise.all([
    fetchActiveMemoryDetail(selectedActiveId.value, { preserveEdits: keepLocalSteps }),
    fetchActiveMemories(appliedKeywords.value),
  ])
  showNotice({
    type: 'info',
    message: keepLocalSteps
      ? '已同步服务器最新版本号，并保留您编辑中的步骤文本，请复核后再次保存。'
      : '已加载服务器最新版本的修复步骤。',
  })
}

function switchTab(tab: MemoryTab) {
  userPickedTab.value = true
  activeTab.value = tab
}

function syncFromRoute() {
  const qTab = firstQueryString(route.query.tab)
  const qMemoryId = firstQueryString(route.query.memory_id)

  if (qMemoryId) {
    userPickedTab.value = true
    activeTab.value = 'active'
    selectedActiveId.value = qMemoryId
    void fetchActiveMemoryDetail(qMemoryId)
    return
  }

  if (qTab === 'drafts' || qTab === 'active') {
    userPickedTab.value = true
    activeTab.value = qTab
  }
}

watch(
  () => [route.query.tab, route.query.memory_id],
  () => {
    syncFromRoute()
  }
)

// A resolved incident is visible before its asynchronous draft. Fetch new
// arrivals without replacing an in-progress edit or a reviewed target version.
let arrivals: number | undefined
let fetchingArrivals = false
async function pollArrivals() {
  if (isUnmounted || document.hidden || fetchingArrivals || draftsLoading.value || confirmSubmitting.value || discardSubmitting.value) return
  fetchingArrivals = true
  const before = drafts.value
  try {
    const { items } = await get<ListMemoryDrafts200ResponseOneOfData>('/memories/drafts')
    if (isUnmounted || before !== drafts.value || draftsLoading.value || confirmSubmitting.value || discardSubmitting.value) return
    const known = new Set(before.map(d => d.memory_id))
    const incoming = items.filter(d => !known.has(d.memory_id))
    if (!incoming.length) return
    drafts.value = [...incoming, ...before]
    draftsError.value = ''
    if (!selectedDraftId.value) {
      selectedDraftId.value = incoming[0].memory_id
      hydrateDraftEditor(incoming[0])
    }
    if (!userPickedTab.value && !selectedActiveId.value) activeTab.value = 'drafts'
  } catch {
    // Preserve the current view. A manual refresh surfaces any persistent error.
  } finally {
    fetchingArrivals = false
  }
}

onMounted(async () => {
  arrivals = window.setInterval(pollArrivals, 2000)
  syncFromRoute()
  await Promise.all([fetchDrafts(), fetchActiveMemories([])])
  if (!isUnmounted && !userPickedTab.value) {
    activeTab.value = drafts.value.length > 0 ? 'drafts' : 'active'
  }
})

onUnmounted(() => {
  window.clearInterval(arrivals)
  isUnmounted = true
  if (noticeTimer !== null) {
    window.clearTimeout(noticeTimer)
    noticeTimer = null
  }
  if (copyTimer !== null) {
    window.clearTimeout(copyTimer)
    copyTimer = null
  }
})
</script>

<template>
  <div class="page memories-page">
    <!-- Top Header -->
    <header class="page-header">
      <div class="page-header-left">
        <h1>记忆管理</h1>
      </div>
      <div class="page-actions">
        <button
          type="button"
          class="btn"
          :disabled="draftsLoading || activeLoading"
          @click="refreshAllData"
        >
          <RefreshCw v-if="draftsLoading || activeLoading" class="icon-xs spin" />
          刷新
        </button>
      </div>
    </header>

    <!-- Action Feedback Banner -->
    <div v-if="notice" :class="['notice-bar', notice.type]">
      <div class="notice-body">
        <CheckCircle2 v-if="notice.type === 'success'" class="icon-sm shrink-0" />
        <Info v-else class="icon-sm shrink-0" />
        <span>{{ notice.message }}</span>
      </div>
      <div class="notice-actions">
        <button
          v-if="notice.targetMemoryId"
          type="button"
          class="btn btn-compact"
          @click="jumpToActiveMemory(notice?.targetMemoryId)"
        >
          查看该记忆
        </button>
        <button type="button" class="icon-btn" title="关闭提示" @click="dismissNotice">
          <X class="icon-xs" />
        </button>
      </div>
    </div>

    <div class="stats-grid">
      <div class="stat-card">
        <span class="stat-label">待审草案</span>
        <span class="stat-value">{{ drafts.length }}</span>
      </div>
      <div class="stat-card">
        <span class="stat-label">有效记忆</span>
        <span class="stat-value">{{ allActiveMemories.length }}</span>
      </div>
      <div class="stat-card">
        <span class="stat-label">累计复用次数</span>
        <span class="stat-value">{{ totalReuseHits }}</span>
      </div>
      <div class="stat-card">
        <span class="stat-label">人工调整草案</span>
        <span class="stat-value">{{ modifiedDraftCount }}</span>
      </div>
    </div>

    <div class="tab-group memory-tabs" role="group" aria-label="记忆视图">
      <button
        type="button"
        class="tab"
        :aria-pressed="activeTab === 'drafts'"
        :class="{ active: activeTab === 'drafts' }"
        @click="switchTab('drafts')"
      >
        待审草案
      </button>
      <button
        type="button"
        class="tab"
        :aria-pressed="activeTab === 'active'"
        :class="{ active: activeTab === 'active' }"
        @click="switchTab('active')"
      >
        有效记忆
      </button>
    </div>

    <!-- ================= TAB 1: PENDING REVIEW DRAFTS ================= -->
    <section v-if="activeTab === 'drafts'" class="tab-panel">
      <div v-if="draftsError" class="state-card bad">
        <AlertTriangle class="icon-md shrink-0" />
        <div class="state-text">
          <strong>加载待审草案失败</strong>
          <span>{{ draftsError }}</span>
        </div>
        <button type="button" class="btn primary" @click="fetchDrafts()">重新加载</button>
      </div>

      <div v-else-if="draftsLoading && drafts.length === 0" class="center-state-card">
        <Loader2 class="icon-lg spin text-accent" />
        <p class="muted">正在加载待审记忆草案...</p>
      </div>

      <div v-else-if="drafts.length === 0" class="empty-state">
        暂无待审草案
      </div>

      <div v-else class="master-detail-grid drafts-grid">
        <!-- Left: Pending Drafts Dense List -->
        <div class="panel-card">
          <div class="panel-header">
            <div class="panel-title-wrap">
              <span>草案列表</span>
              <span class="badge warn-badge">{{ drafts.length }} 条待处理</span>
            </div>
            <button
              type="button"
              class="icon-btn"
              title="刷新草案列表"
              :disabled="draftsLoading"
              @click="fetchDrafts()"
            >
              <RefreshCw class="icon-xs" :class="{ spin: draftsLoading }" />
            </button>
          </div>

          <div class="draft-list">
            <button
              v-for="draft in drafts"
              :key="draft.memory_id"
              type="button"
              class="draft-row-card"
              :class="{ active: draft.memory_id === selectedDraftId }"
              @click="selectDraft(draft)"
            >
              <div class="draft-row-top">
                <div class="id-ver">
                  <code class="mono-id">#{{ shortId(draft.memory_id) }}</code>
                  <span class="ver-chip">v{{ draft.version }}</span>
                </div>
                <span class="muted tiny mono">事件 #{{ shortId(draft.source_incident_id) }}</span>
              </div>

              <div class="draft-row-cause">{{ draft.root_cause }}</div>

              <div class="chip-wrap">
                <span
                  v-for="kw in (draft.symptom_keywords || []).slice(0, 4)"
                  :key="kw"
                  class="tag"
                >
                  {{ kw }}
                </span>
                <span v-if="(draft.symptom_keywords || []).length > 4" class="tag">
                  +{{ draft.symptom_keywords.length - 4 }}
                </span>
              </div>

              <div class="draft-row-flags">
                <span v-if="draft.is_modified" class="tag tag-amber">计划已调整</span>
                <span v-if="draft.review_target" class="tag tag-blue">含推荐目标</span>
                <span
                  v-if="draft.referenced_memory_ids && draft.referenced_memory_ids.length > 0"
                  class="tag tag-purple"
                >
                  引用 {{ draft.referenced_memory_ids.length }} 条记忆
                </span>
                <span class="muted tiny">
                  {{ (draft.remediation_steps || []).length }} 步修复模板
                </span>
              </div>
            </button>
          </div>
        </div>

        <!-- Right: Selected Draft Review & Decision Workbench -->
        <div v-if="selectedDraft" class="panel-card">
          <div class="panel-header">
            <div class="panel-title-wrap">
              <span>审核草案 #{{ shortId(selectedDraft.memory_id) }} (v{{ selectedDraft.version }})</span>
            </div>
            <div class="panel-header-right">
              <button
                type="button"
                class="link-btn mono"
                :title="`查看来源故障 ${selectedDraft.source_incident_id}`"
                @click="navigateToIncident(selectedDraft?.source_incident_id)"
              >
                来源: #{{ shortId(selectedDraft.source_incident_id) }}
                <ExternalLink class="icon-xs" />
              </button>
              <button
                type="button"
                class="icon-btn"
                title="复制完整草案 ID"
                @click="copyText(selectedDraft?.memory_id, 'draft-id')"
              >
                <Check v-if="copiedKey === 'draft-id'" class="icon-xs text-green" />
                <Copy v-else class="icon-xs" />
              </button>
            </div>
          </div>

          <div class="panel-body workbench-body">
            <!-- is_modified Advisory Callout -->
            <div v-if="selectedDraft.is_modified" class="alert-bar warn">
              <AlertTriangle class="icon-sm shrink-0" />
              <div>
                <strong>计划已调整。</strong>请核对修复步骤和引用记录，再决定如何处理草案。
              </div>
            </div>

            <!-- Section 1: Referenced Memories & Server Recommended Target -->
            <div
              v-if="selectedDraft.review_target || (selectedDraft.referenced_memory_ids && selectedDraft.referenced_memory_ids.length > 0)"
              class="sub-section"
            >
              <div class="sub-section-head">
                <span class="sub-title">
                  关联记忆
                </span>
              </div>

              <!-- Recommended Target Box -->
              <div v-if="recommendedTarget" class="ref-card">
                <div class="ref-card-head">
                  <div class="id-ver">
                    <span class="tag tag-blue">推荐目标</span>
                    <code class="mono-id">#{{ shortId(recommendedTarget.memory_id) }}</code>
                    <span class="ver-chip">
                      v{{ recommendedTargetMemory?.version ?? recommendedTarget.version }}
                    </span>
                  </div>
                  <div class="ref-actions">
                    <button
                      type="button"
                      class="btn btn-compact"
                      @click="pickTargetForDecision(recommendedTarget?.memory_id, 'Reuse')"
                    >
                      设为复用目标
                    </button>
                    <button
                      type="button"
                      class="btn btn-compact"
                      @click="pickTargetForDecision(recommendedTarget?.memory_id, 'Replace')"
                    >
                      设为替代目标
                    </button>
                    <button
                      type="button"
                      class="btn btn-compact"
                      @click="jumpToActiveMemory(recommendedTarget?.memory_id)"
                    >
                      详情
                    </button>
                  </div>
                </div>

                <div
                  v-if="resolvedRefMap[recommendedTarget.memory_id]?.status === 'loading'"
                  class="muted tiny loading-inline"
                >
                  <Loader2 class="icon-xs spin" /> 正在获取推荐目标的详细内容...
                </div>
                <div v-else-if="recommendedTargetMemory" class="ref-summary">
                  <div class="ref-cause">{{ recommendedTargetMemory.root_cause }}</div>
                  <div class="ref-meta muted tiny">
                    复用 {{ recommendedTargetMemory.hit_count }} 次 最近验证：{{ formatTime(recommendedTargetMemory.last_verified_at) }}
                  </div>
                </div>
                <div v-else class="muted tiny">
                  推荐目标可能已失效，请刷新核对或选择独立新增。
                </div>
              </div>

              <!-- Referenced Memory IDs -->
              <div
                v-if="selectedDraft.referenced_memory_ids && selectedDraft.referenced_memory_ids.length > 0"
                class="ref-list"
              >
                <div class="muted tiny ref-list-label">诊断引用</div>
                <div
                  v-for="refId in selectedDraft.referenced_memory_ids"
                  :key="refId"
                  class="ref-card"
                >
                  <div class="ref-card-head">
                    <div class="id-ver">
                      <code class="mono-id" :title="refId">#{{ shortId(refId) }}</code>
                      <template v-if="getResolvedActive(refId)">
                        <span class="ver-chip">v{{ getResolvedActive(refId)?.version }}</span>
                      </template>
                      <span
                        v-else-if="resolvedRefMap[refId]?.status === 'loading'"
                        class="tag"
                      >
                        加载中...
                      </span>
                      <span v-else class="tag">已取代或已归档</span>
                    </div>

                    <div v-if="getResolvedActive(refId)" class="ref-actions">
                      <button
                        type="button"
                        class="btn btn-compact"
                        @click="pickTargetForDecision(refId, 'Reuse')"
                      >
                        复用此条
                      </button>
                      <button
                        type="button"
                        class="btn btn-compact"
                        @click="pickTargetForDecision(refId, 'Replace')"
                      >
                        替代此条
                      </button>
                      <button
                        type="button"
                        class="btn btn-compact"
                        @click="jumpToActiveMemory(refId)"
                      >
                        查看
                      </button>
                    </div>
                  </div>
                  <div v-if="getResolvedActive(refId)" class="ref-cause">
                    {{ getResolvedActive(refId)?.root_cause }}
                  </div>
                </div>
              </div>
            </div>

            <!-- Section 2: Optional Light Editing of Draft Content -->
            <div class="sub-section">
              <div class="sub-section-head">
                <span class="sub-title">
                  草案内容
                </span>
                <div class="edit-meta-right">
                  <span v-if="draftFieldDiffs.changedCount > 0" class="tag tag-blue">
                    已编辑 {{ draftFieldDiffs.changedCount }} 项
                  </span>
                  <button
                    v-if="draftFieldDiffs.changedCount > 0"
                    type="button"
                    class="btn btn-compact"
                    @click="resetDraftEdits"
                  >
                    <RotateCcw class="icon-xs" />
                    还原原始草案
                  </button>
                </div>
              </div>

              <div class="two-col-fields">
                <!-- Symptom Keywords -->
                <div class="field">
                  <label>症状关键词</label>
                  <div class="chip-editor">
                    <div class="chip-wrap">
                      <span
                        v-for="(kw, idx) in draftEditKeywords"
                        :key="`${kw}-${idx}`"
                        class="editable-chip"
                      >
                        {{ kw }}
                        <button
                          type="button"
                          class="chip-remove"
                          title="移除关键词"
                          @click="removeDraftKeyword(idx)"
                        >
                          <X class="icon-xxs" />
                        </button>
                      </span>
                      <span v-if="draftEditKeywords.length === 0" class="muted tiny">暂无关键词</span>
                    </div>
                    <div class="chip-input-row">
                      <input
                        v-model="newKeywordInput"
                        type="text"
                        placeholder="输入关键词，回车或点击添加..."
                        @keydown.enter.prevent="addDraftKeywords"
                      />
                      <button type="button" class="btn btn-compact" @click="addDraftKeywords">
                        <Plus class="icon-xs" />
                        添加
                      </button>
                    </div>
                  </div>
                </div>

                <!-- Scope Tags -->
                <div class="field">
                  <label>适用范围</label>
                  <div class="chip-editor">
                    <div class="chip-wrap">
                      <span
                        v-for="(tg, idx) in draftEditScopeTags"
                        :key="`${tg}-${idx}`"
                        class="editable-chip scope"
                      >
                        {{ tg }}
                        <button
                          type="button"
                          class="chip-remove"
                          title="移除标签"
                          @click="removeDraftScopeTag(idx)"
                        >
                          <X class="icon-xxs" />
                        </button>
                      </span>
                      <span v-if="draftEditScopeTags.length === 0" class="muted tiny">暂无范围标签</span>
                    </div>
                    <div class="chip-input-row">
                      <input
                        v-model="newScopeTagInput"
                        type="text"
                        placeholder="如 service:caddy，回车添加..."
                        @keydown.enter.prevent="addDraftScopeTags"
                      />
                      <button type="button" class="btn btn-compact" @click="addDraftScopeTags">
                        <Plus class="icon-xs" />
                        添加
                      </button>
                    </div>
                  </div>
                </div>
              </div>

              <!-- Root Cause -->
              <div class="field">
                <label for="draft-root-cause">根因摘要</label>
                <textarea
                  id="draft-root-cause"
                  v-model="draftEditRootCause"
                  rows="3"
                  placeholder="填写故障根因（请勿包含密码或密钥）"
                />
              </div>

              <!-- Remediation Steps -->
              <div class="field">
                <div class="field-head-row">
                  <label>修复步骤（至少 1 步）</label>
                  <button type="button" class="btn btn-compact" @click="addDraftStep">
                    <Plus class="icon-xs" />
                    添加步骤
                  </button>
                </div>

                <div class="step-editor-list">
                  <div v-for="(_, idx) in draftEditSteps" :key="idx" class="step-row">
                    <span class="step-num">{{ idx + 1 }}</span>
                    <textarea
                      v-model="draftEditSteps[idx]"
                      rows="2"
                      class="mono-textarea"
                      :placeholder="`输入第 ${idx + 1} 步修复操作或命令`"
                    />
                    <div class="step-controls">
                      <button
                        type="button"
                        class="icon-btn"
                        title="上移"
                        :disabled="idx === 0"
                        @click="moveDraftStep(idx, -1)"
                      >
                        <ChevronUp class="icon-xs" />
                      </button>
                      <button
                        type="button"
                        class="icon-btn"
                        title="下移"
                        :disabled="idx === draftEditSteps.length - 1"
                        @click="moveDraftStep(idx, 1)"
                      >
                        <ChevronDown class="icon-xs" />
                      </button>
                      <button
                        type="button"
                        class="icon-btn danger-icon"
                        title="删除步骤"
                        :disabled="draftEditSteps.length <= 1"
                        @click="removeDraftStep(idx)"
                      >
                        <Trash2 class="icon-xs" />
                      </button>
                    </div>
                  </div>
                </div>
              </div>
            </div>

            <!-- Section 3: Explicit 3-Way Decision -->
            <div class="sub-section">
              <div class="sub-section-head">
                <span class="sub-title">
                  审核方式
                </span>
              </div>

              <div class="decision-grid" role="group" aria-label="记忆草案确认决策">
                <button
                  type="button"
                  class="decision-card"
                  :class="{ active: draftDecision === 'Create' }"
                  :aria-pressed="draftDecision === 'Create'"
                  @click="draftDecision = 'Create'"
                >
                  <div class="decision-head">
                    <span class="decision-title">独立新增</span>
                  </div>
                  <p class="decision-desc">
                    发布为新记忆，保留原有条目。
                  </p>
                </button>

                <button
                  type="button"
                  class="decision-card"
                  :class="{ active: draftDecision === 'Reuse' }"
                  :aria-pressed="draftDecision === 'Reuse'"
                  @click="draftDecision = 'Reuse'"
                >
                  <div class="decision-head">
                    <span class="decision-title">复用已有</span>
                  </div>
                  <p class="decision-desc">
                    更新目标记忆的复用次数和验证时间，丢弃本草案。
                  </p>
                </button>

                <button
                  type="button"
                  class="decision-card"
                  :class="{ active: draftDecision === 'Replace' }"
                  :aria-pressed="draftDecision === 'Replace'"
                  @click="draftDecision = 'Replace'"
                >
                  <div class="decision-head">
                    <span class="decision-title">替代旧记忆</span>
                  </div>
                  <p class="decision-desc">
                    发布新版本，原记忆停止使用。
                  </p>
                </button>
              </div>

              <div
                v-if="draftDecision === 'Reuse' && draftFieldDiffs.changedCount > 0"
                class="alert-bar"
              >
                <Info class="icon-sm shrink-0" />
                <span>
                  复用会丢弃当前草案及编辑内容。要保留更改，请选择独立新增或替代旧记忆。
                </span>
              </div>

              <!-- Target Picker for Reuse / Replace -->
              <div
                v-if="draftDecision === 'Reuse' || draftDecision === 'Replace'"
                class="target-picker-box"
              >
                <div class="target-picker-head">
                  <strong>
                    选择目标记忆并核对版本
                  </strong>
                  <button
                    type="button"
                    class="btn btn-compact"
                    @click="fetchActiveCatalog"
                  >
                    <RefreshCw class="icon-xs" />
                    刷新候选
                  </button>
                </div>

                <!-- Quick select pills -->
                <div
                  v-if="
                    recommendedTarget ||
                    (selectedDraft.referenced_memory_ids && selectedDraft.referenced_memory_ids.length > 0)
                  "
                  class="quick-targets"
                >
                  <span class="muted tiny">快捷选择：</span>
                  <button
                    v-if="recommendedTarget"
                    type="button"
                    class="quick-target-pill"
                    :class="{ active: selectedTargetMemoryId === recommendedTarget.memory_id }"
                    @click="selectTargetMemory(recommendedTarget?.memory_id)"
                  >
                    推荐目标 #{{ shortId(recommendedTarget.memory_id) }} (v{{
                      recommendedTargetMemory?.version ?? recommendedTarget.version
                    }})
                  </button>
                  <template v-for="refId in selectedDraft.referenced_memory_ids || []" :key="refId">
                    <button
                      v-if="
                        refId !== recommendedTarget?.memory_id &&
                        getResolvedActive(refId)
                      "
                      type="button"
                      class="quick-target-pill"
                      :class="{ active: selectedTargetMemoryId === refId }"
                      @click="selectTargetMemory(refId)"
                    >
                      引用 #{{ shortId(refId) }} (v{{ getResolvedActive(refId)?.version }})
                    </button>
                  </template>
                </div>

                <div class="target-filter-row">
                  <input
                    v-model="targetSearchFilter"
                    type="text"
                    placeholder="关键词、根因或标签"
                  />
                  <select v-model="selectedTargetMemoryId">
                    <option value="">请选择目标记忆</option>
                    <option
                      v-if="
                        recommendedTarget &&
                        !filteredTargetCandidates.some(
                          (m) => m.memory_id === recommendedTarget?.memory_id
                        )
                      "
                      :value="recommendedTarget.memory_id"
                    >
                      [推荐目标] #{{ shortId(recommendedTarget.memory_id) }} (v{{ recommendedTarget.version }})
                    </option>
                    <option
                      v-for="cand in filteredTargetCandidates"
                      :key="cand.memory_id"
                      :value="cand.memory_id"
                    >
                      #{{ shortId(cand.memory_id) }} (v{{ cand.version }} 复用 {{ cand.hit_count }} 次) — {{ cand.root_cause.slice(0, 52) }}
                    </option>
                  </select>
                </div>

                <!-- Selected Target Comparison Card -->
                <div v-if="selectedTargetMemory" class="target-preview">
                  <div class="target-preview-head">
                    <div class="id-ver">
                      <span class="tag tag-green">已选目标</span>
                      <code class="mono-id">#{{ shortId(selectedTargetMemory.memory_id) }}</code>
                      <span class="ver-chip">提交版本 v{{ selectedTargetMemory.version }}</span>
                    </div>
                    <span class="muted tiny">
                      复用 {{ selectedTargetMemory.hit_count }} 次 最近验证：{{ formatTime(selectedTargetMemory.last_verified_at) }}
                    </span>
                  </div>
                  <div class="compare-grid">
                    <div class="compare-col">
                      <div class="compare-label">目标旧记忆内容 (v{{ selectedTargetMemory.version }})</div>
                      <p class="compare-cause">{{ selectedTargetMemory.root_cause }}</p>
                      <ol class="compact-step-list">
                        <li v-for="(st, sIdx) in selectedTargetMemory.remediation_steps" :key="sIdx">
                          <code>{{ st }}</code>
                        </li>
                      </ol>
                    </div>
                    <div class="compare-col draft-side">
                      <div class="compare-label">当前待审草案 (v{{ selectedDraft.version }})</div>
                      <p class="compare-cause">{{ normalizedDraftRootCause || selectedDraft.root_cause }}</p>
                      <ol class="compact-step-list">
                        <li
                          v-for="(st, sIdx) in normalizedDraftSteps.length ? normalizedDraftSteps : selectedDraft.remediation_steps"
                          :key="sIdx"
                        >
                          <code>{{ st }}</code>
                        </li>
                      </ol>
                    </div>
                  </div>
                </div>
                <div v-else-if="selectedTargetMemoryId && selectedTargetMemoryVersion" class="alert-bar warn">
                  <Info class="icon-sm shrink-0" />
                  <span>
                    已选中目标 #{{ shortId(selectedTargetMemoryId) }} (v{{ selectedTargetMemoryVersion }})，但还没加载出详情，建议先点「刷新候选」核对。
                  </span>
                </div>
              </div>
            </div>

            <!-- Validation / Action Error / Version Conflict Box -->
            <div v-if="draftActionError" class="conflict-box">
              <div class="conflict-main">
                <AlertTriangle class="icon-sm shrink-0" />
                <div>
                  <strong>{{ draftConflictDetected ? '版本或状态冲突' : '操作未能完成' }}</strong>
                  <p class="conflict-msg">{{ draftActionError }}</p>
                </div>
              </div>
              <div class="conflict-actions">
                <button
                  type="button"
                  class="btn btn-compact primary"
                  @click="handleReloadDraftConflict"
                >
                  <RefreshCw class="icon-xs" />
                  重新拉取最新版本
                </button>
                <button
                  v-if="draftConflictDetected && draftDecision !== 'Create'"
                  type="button"
                  class="btn btn-compact"
                  @click="switchDecisionToCreate"
                >
                  改选独立新增
                </button>
              </div>
            </div>

            <div v-if="draftValidationError && !draftActionError" class="validation-hint">
              <Info class="icon-xs shrink-0" />
              <span>{{ draftValidationError }}</span>
            </div>

            <!-- Action Footer -->
            <div class="action-footer">
              <div class="discard-zone">
                <template v-if="!confirmDiscardOpen">
                  <button
                    type="button"
                    class="btn danger"
                    :disabled="confirmSubmitting || discardSubmitting"
                    @click="confirmDiscardOpen = true"
                  >
                    <Trash2 class="icon-xs" />
                    丢弃草案
                  </button>
                </template>
                <template v-else>
                  <span class="confirm-prompt">确认丢弃草案？将保留原故障记录与已有记忆。</span>
                  <button
                    type="button"
                    class="btn danger"
                    :disabled="discardSubmitting"
                    @click="handleDiscardDraft"
                  >
                    <Loader2 v-if="discardSubmitting" class="icon-xs spin" />
                    确认丢弃
                  </button>
                  <button
                    type="button"
                    class="btn"
                    :disabled="discardSubmitting"
                    @click="confirmDiscardOpen = false"
                  >
                    取消
                  </button>
                </template>
              </div>

              <button
                type="button"
                class="btn primary"
                :disabled="!canConfirmDraft"
                @click="handleConfirmDraft"
              >
                <Loader2 v-if="confirmSubmitting" class="icon-xs spin" />
                <CheckCircle2 v-else class="icon-xs" />
                {{
                  confirmSubmitting
                    ? '提交中...'
                    : draftDecision === 'Create'
                      ? '确认并独立新增'
                      : draftDecision === 'Reuse'
                        ? '确认复用目标记忆'
                        : '确认发布并替代旧记忆'
                }}
              </button>
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- ================= TAB 2: ACTIVE MEMORIES LIBRARY ================= -->
    <section v-else class="tab-panel">
      <!-- Search & Filter Toolbar -->
      <div class="toolbar-card">
        <form class="search-form" @submit.prevent="handleActiveSearch">
          <div class="search-input-wrap">
            <Search class="icon-xs search-icon" />
            <input
              v-model="searchInput"
              type="text"
              aria-label="搜索记忆"
              placeholder="症状关键词或标签，以空格或逗号分隔"
            />
          </div>
          <button type="submit" class="btn primary" :disabled="activeLoading">
            搜索
          </button>
          <button
            v-if="appliedKeywords.length > 0 || searchInput || selectedScopeFilter"
            type="button"
            class="btn"
            :disabled="activeLoading"
            @click="resetActiveSearch"
          >
            重置
          </button>
        </form>

        <div class="filter-bar-right">
          <div class="filter-control">
            <select v-model="selectedScopeFilter" aria-label="按范围标签筛选">
              <option value="">全部范围标签</option>
              <option v-for="tag in availableScopeTags" :key="tag" :value="tag">
                {{ tag }}
              </option>
            </select>
          </div>
          <select v-model="activeSortBy" aria-label="排序方式">
            <option value="hits">按复用次数排序</option>
            <option value="verified">按最近验证排序</option>
            <option value="version">按版本号排序</option>
          </select>
        </div>
      </div>

      <div v-if="appliedKeywords.length" class="search-meta-bar">
        <div class="chip-wrap">
          <span class="muted">关键词</span>
          <span v-for="kw in appliedKeywords" :key="kw" class="editable-chip">
            {{ kw }}
            <button
              type="button"
              class="chip-remove"
              title="移除此关键词"
              @click="removeAppliedKeyword(kw)"
            >
              <X class="icon-xxs" />
            </button>
          </span>
        </div>
      </div>

      <!-- Error / Loading / Empty States -->
      <div v-if="activeError" class="state-card bad">
        <AlertTriangle class="icon-md shrink-0" />
        <div class="state-text">
          <strong>加载有效记忆库失败</strong>
          <span>{{ activeError }}</span>
        </div>
        <button type="button" class="btn primary" @click="fetchActiveMemories(appliedKeywords)">
          重试
        </button>
      </div>

      <div
        v-else
        class="master-detail-grid active-grid"
        :class="{ 'list-only': !displayedActiveMemories.length }"
      >
        <div class="panel-card">
          <div class="table-wrap">
            <table class="record-table dense-table" aria-label="有效记忆">
              <thead>
                <tr>
                  <th>记忆 / 版本</th>
                  <th>根因与症状关键词</th>
                  <th>适用范围</th>
                  <th class="record-state">复用与验证</th>
                </tr>
              </thead>
              <tbody>
                <tr v-if="!displayedActiveMemories.length">
                  <td colspan="4" class="table-message">
                    {{ activeLoading ? '加载中…' : appliedKeywords.length || selectedScopeFilter ? '无匹配记忆' : '暂无有效记忆' }}
                  </td>
                </tr>
                <tr
                  v-for="mem in displayedActiveMemories"
                  :key="mem.memory_id"
                  class="clickable-row"
                  :class="{ selected: mem.memory_id === selectedActiveId }"
                  @click="selectActiveMemory(mem)"
                >
                  <td>
                    <div class="cell-stack">
                      <button
                        type="button"
                        class="text-action mono"
                        :title="mem.memory_id"
                        @click.stop="selectActiveMemory(mem)"
                      >
                        #{{ shortId(mem.memory_id) }}
                      </button>
                      <span class="ver-chip">v{{ mem.version }}</span>
                    </div>
                  </td>
                  <td data-label="根因与症状">
                    <div class="cell-stack">
                      <div class="cell-cause">{{ mem.root_cause }}</div>
                      <div class="chip-wrap">
                        <span
                          v-for="kw in (mem.symptom_keywords || []).slice(0, 3)"
                          :key="kw"
                          class="tag"
                        >
                          {{ kw }}
                        </span>
                        <span v-if="(mem.symptom_keywords || []).length > 3" class="tag">
                          +{{ mem.symptom_keywords.length - 3 }}
                        </span>
                      </div>
                    </div>
                  </td>
                  <td data-label="适用范围">
                    <div class="chip-wrap">
                      <span v-for="tg in mem.scope_tags || []" :key="tg" class="tag tag-blue">
                        {{ tg }}
                      </span>
                      <span v-if="!mem.scope_tags || mem.scope_tags.length === 0" class="muted tiny">—</span>
                    </div>
                  </td>
                  <td class="record-state">
                    <div class="cell-stack">
                      <span class="hit-text">复用 {{ mem.hit_count }} 次</span>
                      <span class="muted tiny">{{ formatTime(mem.last_verified_at) }}</span>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>

        <!-- Right: Selected Active Memory Detail & In-Place Editor -->
        <div v-if="displayedActiveMemories.length" class="panel-card">
          <div v-if="activeDetailLoading && !activeDetail" class="center-state-card inline-center">
            <Loader2 class="icon-md spin text-accent" />
            <span class="muted">正在读取有效记忆详情...</span>
          </div>

          <div v-else-if="activeDetailError" class="panel-body">
            <div class="conflict-box">
              <div class="conflict-main">
                <AlertTriangle class="icon-sm shrink-0" />
                <div>
                  <strong>读取详情失败</strong>
                  <p class="conflict-msg">{{ activeDetailError }}</p>
                </div>
              </div>
              <div class="conflict-actions">
                <button
                  type="button"
                  class="btn btn-compact primary"
                  @click="fetchActiveMemoryDetail(selectedActiveId)"
                >
                  重试
                </button>
                <button
                  type="button"
                  class="btn btn-compact"
                  @click="fetchActiveMemories(appliedKeywords)"
                >
                  刷新列表
                </button>
              </div>
            </div>
          </div>

          <template v-else-if="activeDetail">
            <div class="panel-header">
              <div class="panel-title-wrap">
                <span>记忆详情 #{{ shortId(activeDetail.memory_id) }} (v{{ activeDetail.version }})</span>
              </div>
              <div class="panel-header-right">
                <button
                  type="button"
                  class="link-btn mono"
                  :title="`查看来源故障 ${activeDetail.source_incident_id}`"
                  @click="navigateToIncident(activeDetail?.source_incident_id)"
                >
                  来源: #{{ shortId(activeDetail.source_incident_id) }}
                  <ExternalLink class="icon-xs" />
                </button>
                <button
                  type="button"
                  class="icon-btn"
                  title="复制完整记忆 ID"
                  @click="copyText(activeDetail?.memory_id, 'active-id')"
                >
                  <Check v-if="copiedKey === 'active-id'" class="icon-xs text-green" />
                  <Copy v-else class="icon-xs" />
                </button>
                <button
                  type="button"
                  class="icon-btn"
                  title="拉取最新版本"
                  :disabled="activeDetailLoading"
                  @click="fetchActiveMemoryDetail(activeDetail?.memory_id || '')"
                >
                  <RefreshCw class="icon-xs" :class="{ spin: activeDetailLoading }" />
                </button>
              </div>
            </div>

            <div class="panel-body workbench-body">
              <!-- Metadata Summary Grid -->
              <div class="meta-strip">
                <div class="meta-item">
                  <span class="muted">最近验证：</span>
                  <strong>{{ formatTime(activeDetail.last_verified_at) }}</strong>
                </div>
                <div class="meta-item">
                  <span class="muted">确认复用：</span>
                  <strong>{{ activeDetail.hit_count }} 次</strong>
                </div>
              </div>

              <!-- Read-only Keywords & Scope Tags -->
              <div class="two-col-fields readonly-grid">
                <div class="readonly-box">
                  <div class="readonly-label">症状关键词</div>
                  <div class="chip-wrap">
                    <span v-for="kw in activeDetail.symptom_keywords" :key="kw" class="tag">
                      {{ kw }}
                    </span>
                    <span v-if="!activeDetail.symptom_keywords?.length" class="muted tiny">—</span>
                  </div>
                </div>
                <div class="readonly-box">
                  <div class="readonly-label">适用范围</div>
                  <div class="chip-wrap">
                    <span v-for="tg in activeDetail.scope_tags" :key="tg" class="tag tag-blue">
                      {{ tg }}
                    </span>
                    <span v-if="!activeDetail.scope_tags?.length" class="muted tiny">—</span>
                  </div>
                </div>
              </div>

              <!-- Read-only Root Cause -->
              <div class="readonly-box">
                <div class="readonly-label">根因摘要</div>
                <p class="readonly-text">{{ activeDetail.root_cause }}</p>
              </div>

              <!-- Editable Remediation Steps (In-Place Update) -->
              <div class="sub-section">
                <div class="sub-section-head">
                  <span class="sub-title">
                    修复步骤
                  </span>
                  <div class="edit-meta-right">
                    <button
                      v-if="isActiveStepsDirty"
                      type="button"
                      class="btn btn-compact"
                      @click="resetActiveEditSteps"
                    >
                      <RotateCcw class="icon-xs" />
                      还原修改
                    </button>
                    <button type="button" class="btn btn-compact" @click="addActiveEditStep">
                      <Plus class="icon-xs" />
                      添加步骤
                    </button>
                  </div>
                </div>

                <div class="alert-bar">
                  <Info class="icon-sm shrink-0" />
                  <span>
                    当前版本 v{{ activeDetail.version }}。更新修复步骤后，历史诊断引用的快照保持不变。
                  </span>
                </div>

                <div class="step-editor-list">
                  <div v-for="(_, idx) in activeEditSteps" :key="idx" class="step-row">
                    <span class="step-num">{{ idx + 1 }}</span>
                    <textarea
                      v-model="activeEditSteps[idx]"
                      rows="2"
                      class="mono-textarea"
                      :placeholder="`输入第 ${idx + 1} 步修复模板...`"
                    />
                    <div class="step-controls">
                      <button
                        type="button"
                        class="icon-btn"
                        title="上移"
                        :disabled="idx === 0"
                        @click="moveActiveEditStep(idx, -1)"
                      >
                        <ChevronUp class="icon-xs" />
                      </button>
                      <button
                        type="button"
                        class="icon-btn"
                        title="下移"
                        :disabled="idx === activeEditSteps.length - 1"
                        @click="moveActiveEditStep(idx, 1)"
                      >
                        <ChevronDown class="icon-xs" />
                      </button>
                      <button
                        type="button"
                        class="icon-btn danger-icon"
                        title="删除步骤"
                        :disabled="activeEditSteps.length <= 1"
                        @click="removeActiveEditStep(idx)"
                      >
                        <Trash2 class="icon-xs" />
                      </button>
                    </div>
                  </div>
                </div>
              </div>

              <!-- Conflict / Validation Alerts -->
              <div v-if="activeActionError" class="conflict-box">
                <div class="conflict-main">
                  <AlertTriangle class="icon-sm shrink-0" />
                  <div>
                    <strong>{{ activeConflictDetected ? '记忆版本冲突或状态已变更' : '操作失败' }}</strong>
                    <p class="conflict-msg">{{ activeActionError }}</p>
                  </div>
                </div>
                <div class="conflict-actions">
                  <button
                    type="button"
                    class="btn btn-compact primary"
                    @click="handleReloadActiveConflict(false)"
                  >
                    <RefreshCw class="icon-xs" />
                    加载服务器最新版本
                  </button>
                  <button
                    v-if="activeConflictDetected && isActiveStepsDirty"
                    type="button"
                    class="btn btn-compact"
                    @click="handleReloadActiveConflict(true)"
                  >
                    同步版本号并保留当前编辑
                  </button>
                </div>
              </div>

              <div v-if="activeEditValidationError && !activeActionError" class="validation-hint">
                <Info class="icon-xs shrink-0" />
                <span>{{ activeEditValidationError }}</span>
              </div>

              <!-- Footer Actions: Archive & Save Edit -->
              <div class="action-footer">
                <div class="discard-zone">
                  <template v-if="!confirmArchiveOpen">
                    <button
                      type="button"
                      class="btn danger"
                      :disabled="activeEditSubmitting || archiveSubmitting"
                      @click="confirmArchiveOpen = true"
                    >
                      归档记录
                    </button>
                  </template>
                  <template v-else>
                    <span class="confirm-prompt">归档后诊断时不再参考这条记忆，确定归档？</span>
                    <button
                      type="button"
                      class="btn danger"
                      :disabled="archiveSubmitting"
                      @click="handleArchiveActiveMemory"
                    >
                      <Loader2 v-if="archiveSubmitting" class="icon-xs spin" />
                      确认归档
                    </button>
                    <button
                      type="button"
                      class="btn"
                      :disabled="archiveSubmitting"
                      @click="confirmArchiveOpen = false"
                    >
                      取消
                    </button>
                  </template>
                </div>

                <button
                  type="button"
                  class="btn primary"
                  :disabled="!canSaveActiveSteps"
                  @click="handleSaveActiveSteps"
                >
                  <Loader2 v-if="activeEditSubmitting" class="icon-xs spin" />
                  <CheckCircle2 v-else class="icon-xs" />
                  {{ activeEditSubmitting ? '保存中...' : `保存修复步骤 (v${activeDetail.version} → v${activeDetail.version + 1})` }}
                </button>
              </div>
            </div>
          </template>

          <div v-else class="center-state-card inline-center">
            <p class="muted">选择记忆查看详情。</p>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.memories-page {
  color: var(--text-primary);
}

.memory-tabs {
  padding: 8px 16px 0;
  background: var(--bg-surface);
  border: 1px solid var(--border-default);
}

/* Notice Bar */
.notice-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  padding: 9px 14px;
  font-size: var(--font-small);
  border: 1px solid transparent;
  flex-wrap: wrap;
}

.notice-bar.success {
  background: var(--success-soft);
  border-color: var(--success-border);
  color: var(--success-text);
}

.notice-bar.info {
  background: var(--accent-soft);
  border-color: var(--accent-border);
  color: var(--text-secondary);
}

.notice-body {
  display: flex;
  align-items: center;
  gap: 8px;
}

.notice-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

/* Tab Panel */
.tab-panel {
  margin-top: -14px;
  background: var(--bg-surface);
  border: 1px solid var(--border-default);
  border-top: 0;
  min-width: 0;
}

/* Master-Detail Grid */
.master-detail-grid {
  display: grid;
  min-width: 0;
}

.drafts-grid {
  grid-template-columns: minmax(300px, 0.92fr) minmax(0, 1.48fr);
}

.active-grid {
  grid-template-columns: minmax(0, 1.15fr) minmax(0, 1fr);
}

.active-grid.list-only {
  grid-template-columns: minmax(0, 1fr);
}

.panel-card {
  overflow: hidden;
  min-width: 0;
}

.panel-card + .panel-card {
  border-left: 1px solid var(--border-default);
}

.panel-header {
  padding: 12px 16px;
  border-bottom: 1px solid var(--border-default);
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.panel-title-wrap {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: var(--font-section);
  font-weight: 600;
  color: var(--text-primary);
  flex-wrap: wrap;
}

.panel-header-right {
  display: flex;
  align-items: center;
  gap: 6px;
}

.panel-body {
  padding: 14px;
}

.workbench-body {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

/* Draft List */
.draft-list {
  display: flex;
  flex-direction: column;
  max-height: 760px;
  overflow-y: auto;
}

.draft-row-card {
  width: 100%;
  text-align: left;
  padding: 11px 14px;
  border: none;
  border-bottom: 1px solid var(--bg-muted);
  border-left: 3px solid transparent;
  background: #ffffff;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-family: inherit;
  transition: background 0.12s ease;
}

.draft-row-card:hover {
  background: var(--bg-subtle);
}

.draft-row-card.active {
  background: var(--accent-soft);
  border-left-color: var(--accent);
}

.draft-row-top {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.id-ver {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.mono-id {
  font-family: Consolas, Monaco, monospace;
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-primary);
  background: transparent;
  padding: 0;
}

.ver-chip {
  color: var(--text-muted);
  font-family: var(--font-mono);
  font-size: var(--font-small);
}

.draft-row-cause {
  font-size: var(--font-small);
  color: var(--text-primary);
  line-height: 1.45;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.draft-row-flags {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

/* Sub-sections */
.sub-section {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding-top: 10px;
  border-top: 1px solid var(--bg-muted);
}

.sub-section:first-child {
  padding-top: 0;
  border-top: none;
}

.sub-section-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.sub-title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-primary);
}

.edit-meta-right {
  display: flex;
  align-items: center;
  gap: 6px;
}

/* References & Recommended Target */
.ref-card {
  border: 1px solid var(--border-default);
  padding: 9px 11px;
  background: var(--bg-subtle);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.ref-card-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.ref-actions {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: wrap;
}

.ref-summary {
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.ref-cause {
  font-size: var(--font-small);
  color: var(--text-primary);
  line-height: 1.45;
}

.ref-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.ref-list-label {
  font-weight: 600;
}

/* Form Editors */
.two-col-fields {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}

.chip-editor {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.chip-wrap {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: wrap;
}

.editable-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 7px;
  font-size: var(--font-small);
  background: #ffffff;
  color: var(--text-primary);
  border: 1px solid var(--border-strong);
}

.editable-chip.scope {
  background: var(--accent-soft);
  color: var(--accent-hover);
  border-color: var(--accent-border);
}

.chip-remove {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: none;
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
  padding: 0;
}

.chip-remove:hover {
  color: var(--danger);
}

.chip-input-row {
  display: flex;
  gap: 6px;
}

.chip-input-row input {
  flex: 1;
  min-width: 0;
  height: 30px;
  font-size: var(--font-small);
}

.field-head-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  margin-bottom: 4px;
}

.step-editor-list {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.step-row {
  display: grid;
  grid-template-columns: 24px minmax(0, 1fr) auto;
  gap: 8px;
  align-items: start;
}

.step-num {
  width: 24px;
  height: 24px;
  margin-top: 4px;
  color: var(--text-muted);
  font-size: var(--font-small);
  font-weight: 600;
  display: flex;
  align-items: center;
  justify-content: center;
}

.mono-textarea {
  font-family: Consolas, Monaco, monospace;
  font-size: var(--font-small);
  line-height: 1.45;
  width: 100%;
  resize: vertical;
}

.step-controls {
  display: flex;
  flex-direction: column;
  gap: 3px;
}

/* Decision Radio Cards */
.decision-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
}

.decision-card {
  text-align: left;
  padding: 10px 11px;
  border: 1px solid var(--border-strong);
  background: #ffffff;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 5px;
  font-family: inherit;
  transition: border-color 0.15s ease, background 0.15s ease;
}

.decision-card:hover {
  border-color: var(--accent-border);
  background: var(--bg-subtle);
}

.decision-card.active {
  border-color: var(--accent);
  background: var(--accent-soft);
  box-shadow: 0 0 0 1px rgba(0, 100, 217, 0.2);
}

.decision-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.decision-title {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-primary);
}

.decision-desc {
  margin: 0;
  font-size: var(--font-small);
  color: var(--text-secondary);
  line-height: 1.45;
}

/* Target Picker */
.target-picker-box {
  border: 1px solid var(--accent-border);
  padding: 11px 12px;
  background: var(--bg-subtle);
  display: flex;
  flex-direction: column;
  gap: 9px;
}

.target-picker-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  font-size: var(--font-small);
  color: var(--text-secondary);
}

.quick-targets {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.quick-target-pill {
  padding: 3px 9px;
  border: 1px solid var(--border-strong);
  background: #ffffff;
  color: var(--text-secondary);
  font-size: var(--font-small);
  cursor: pointer;
  font-family: inherit;
}

.quick-target-pill:hover {
  border-color: var(--accent);
  color: var(--accent-hover);
}

.quick-target-pill.active {
  background: var(--accent);
  border-color: var(--accent);
  color: #ffffff;
  font-weight: 600;
}

.target-filter-row {
  display: grid;
  grid-template-columns: 0.9fr 1.1fr;
  gap: 8px;
}

.target-preview {
  border: 1px solid var(--border-default);
  background: #ffffff;
  padding: 10px 11px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.target-preview-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  padding-bottom: 6px;
  border-bottom: 1px solid var(--bg-muted);
}

.compare-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}

.compare-col {
  background: var(--bg-subtle);
  border: 1px solid var(--border-default);
  padding: 8px 10px;
}

.compare-col.draft-side {
  background: var(--accent-soft);
  border-color: var(--accent-border);
}

.compare-label {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-secondary);
  margin-bottom: 4px;
}

.compare-cause {
  margin: 0 0 6px;
  font-size: var(--font-small);
  color: var(--text-primary);
  line-height: 1.45;
}

.compact-step-list {
  margin: 0;
  padding-left: 16px;
  display: flex;
  flex-direction: column;
  gap: 3px;
  font-size: var(--font-small);
  color: var(--text-secondary);
}

.compact-step-list code {
  font-family: Consolas, Monaco, monospace;
  word-break: break-all;
  background: transparent;
  padding: 0;
}

/* Active Toolbar & Table */
.toolbar-card {
  padding: 14px 16px;
  background: #ffffff;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.search-form {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 1;
  min-width: min(100%, 260px);
  flex-wrap: wrap;
}

.search-input-wrap {
  position: relative;
  flex: 1;
  min-width: min(100%, 180px);
}

.search-icon {
  position: absolute;
  left: 9px;
  top: 50%;
  transform: translateY(-50%);
  color: var(--text-muted);
  pointer-events: none;
}

.search-input-wrap input {
  width: 100%;
  height: 34px;
  padding-left: 28px;
}

.filter-bar-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.filter-bar-right select {
  width: auto;
  min-width: min(100%, 140px);
  max-width: 100%;
  height: 34px;
}

.filter-control {
  max-width: 100%;
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.search-meta-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  padding: 0 16px 12px;
}

@media (min-width: 761px) {
  .dense-table th,
  .dense-table td:not(.table-message) {
    padding: 9px 10px;
    vertical-align: top;
  }

  .dense-table th:nth-child(3) {
    width: 22%;
  }

  .dense-table .record-state {
    white-space: nowrap;
  }
}

.clickable-row {
  cursor: pointer;
  transition: background 0.12s ease;
}

.clickable-row:hover {
  background: var(--bg-subtle);
}

.clickable-row.selected {
  background: var(--accent-soft);
}

.cell-stack {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.cell-cause {
  color: var(--text-primary);
  font-weight: 500;
  line-height: 1.4;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.hit-text {
  color: var(--text-primary);
}

/* Active Detail Read-only Blocks */
.meta-strip {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 18px;
  font-size: var(--font-small);
}

.meta-item {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.readonly-box {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.readonly-label {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-secondary);
}

.readonly-text {
  margin: 0;
  font-size: var(--font-small);
  color: var(--text-primary);
  line-height: 1.55;
  white-space: pre-wrap;
}

/* Alerts & Conflict Boxes */
.alert-bar {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 8px 11px;
  font-size: var(--font-small);
  line-height: 1.45;
  color: var(--text-secondary);
  background: var(--bg-subtle);
}

.alert-bar.warn {
  border-left: 3px solid var(--warning);
  background: var(--warning-soft);
  color: var(--warning-text);
}

.alert-bar code {
  font-family: Consolas, Monaco, monospace;
  background: rgba(255, 255, 255, 0.7);
  padding: 1px 4px;
}

.conflict-box {
  border: 1px solid var(--danger-border);
  border-left: 3px solid var(--danger);
  background: var(--danger-soft);
  color: var(--danger-text);
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.conflict-main {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  font-size: var(--font-small);
}

.conflict-msg {
  margin: 2px 0 0;
  line-height: 1.45;
}

.conflict-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.validation-hint {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: var(--font-small);
  color: var(--warning-text);
  background: var(--warning-soft);
  border: 1px solid var(--warning-border);
  padding: 7px 10px;
}

/* Action Footer */
.action-footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  padding-top: 12px;
  border-top: 1px solid var(--border-default);
  flex-wrap: wrap;
}

.discard-zone {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.confirm-prompt {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--danger-hover);
}

/* Empty / Loading / Error Cards */
.state-card {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 14px 16px;
  flex-wrap: wrap;
}

.state-card.bad {
  background: var(--danger-soft);
  border: 1px solid var(--danger-border);
  color: var(--danger-text);
}

.state-text {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 2px;
  font-size: var(--font-small);
}

.center-state-card {
  display: flex;
  gap: 8px;
  justify-content: center;
  align-items: center;
  padding: 18px 16px;
}

.tag {
  display: inline-block;
  padding: 1px 5px;
  font-size: var(--font-small);
  background: var(--bg-subtle);
  color: var(--text-secondary);
  overflow-wrap: anywhere;
}

.tag-green {
  color: var(--success-text);
}

.tag-amber {
  color: var(--warning-text);
}

.warn-badge {
  color: var(--text-muted);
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

.icon-btn.danger-icon:hover:not(:disabled) {
  background: var(--danger-soft);
  border-color: var(--danger-border);
  color: var(--danger);
}

.icon-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.btn-compact {
  padding: 4px 9px;
  font-size: var(--font-small);
  height: auto;
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.loading-inline {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.tiny {
  font-size: var(--font-small);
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

.icon-xxs {
  width: 11px;
  height: 11px;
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

.spin {
  animation: spin 1s linear infinite;
}

@keyframes spin {
  from {
    transform: rotate(0deg);
  }
  to {
    transform: rotate(360deg);
  }
}

/* Responsive */
@media (max-width: 1100px) {
  .panel-card + .panel-card {
    border-left: 0;
    border-top: 1px solid var(--border-default);
  }

  .drafts-grid,
  .active-grid {
    grid-template-columns: minmax(0, 1fr);
  }

  .compare-grid {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 760px) {
  .decision-grid,
  .two-col-fields,
  .target-filter-row {
    grid-template-columns: 1fr;
  }
}
</style>
