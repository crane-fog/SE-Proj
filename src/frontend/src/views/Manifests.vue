<script setup lang="ts">
import {
    computed,
    nextTick,
    onMounted,
    onUnmounted,
    reactive,
    ref,
    watch,
} from "vue";
import ManifestObservations from "./ManifestObservations.vue";
import ManifestHistory from "./ManifestHistory.vue";
import { useRoute, useRouter } from "vue-router";
import {
    AlertCircle,
    AlertTriangle,
    CheckCircle,
    RefreshCw,
    Pause, Play, Trash2, Pencil,
    XCircle,
} from "lucide-vue-next";
import { get, isApiError, post } from "../api/client";
import type {
    ActivateManifestRequest,
    ActivationResult,
    DryRunReport,
    DryRunRequest,
    ListManagedNodes200ResponseOneOfData,
    ListManifests200ResponseOneOfData,
    ManifestActionRequest,
    ManifestDetail,
    ManifestSummary,
    NodeSummary,
    SaveDraftRequest,
    ValidateManifestRequest,
    ValidateManifestResult,
    ValidationIssue,
} from "../api/models";
import {
    dryRunStatusMeta,
    formatShortTime,
    formatTime,
    manifestStatusMeta,
    scheduleStatusMeta,
    shortId,
} from "../utils/format";

interface YamlTemplate {
    id: "systemd" | "docker" | "port" | "cert" | "resource";
    label: string;
    desc: string;
    defaultKey: string;
    ruleBlock: string;
}

const YAML_TEMPLATES: YamlTemplate[] = [
    {
        id: "systemd",
        label: "systemd 服务",
        desc: "检查 systemd 单元活跃态",
        defaultKey: "web",
        ruleBlock: `  - type: systemd
    key: web
    unit: simple-ops-demo.service
    expected_state: active`,
    },
    {
        id: "docker",
        label: "docker 容器",
        desc: "检查容器运行态与健康态",
        defaultKey: "cache",
        ruleBlock: `  - type: docker
    key: cache
    container: simple-ops-cache
    expected_status: running
    require_healthy: true`,
    },
    {
        id: "port",
        label: "port 端口可达",
        desc: "检查 TCP 端口监听/连通",
        defaultKey: "ssh",
        ruleBlock: `  - type: port
    key: ssh
    host: 127.0.0.1
    port: 22
    protocol: tcp`,
    },
    {
        id: "cert",
        label: "cert 证书有效期",
        desc: "检查证书剩余有效天数",
        defaultKey: "local",
        ruleBlock: `  - type: cert
    key: local
    target: /etc/simple-ops-demo/server.crt
    min_days_remaining: 7`,
    },
    {
        id: "resource",
        label: "resource 宿主机资源",
        desc: "检查磁盘与内存占比上限",
        defaultKey: "root",
        ruleBlock: `  - type: resource
    key: root
    disk_mount: /
    max_disk_percent: 90
    max_mem_percent: 95`,
    },
];

const FULL_EXAMPLE_YAML = `rules:\n${YAML_TEMPLATES.map((t) => t.ruleBlock).join("\n")}\n`;

const route = useRoute();
const router = useRouter();

const nodes = ref<NodeSummary[]>([]);
const manifests = ref<ManifestSummary[]>([]);
const filterNodeId = ref("");
const loadingList = ref(true);
const loadingDetail = ref(false);
const listError = ref("");

// Editor & current manifest state
const selectedManifestId = ref<string | null>(null);
const loadedDetail = ref<ManifestDetail | null>(null);

const form = reactive({
    node_id: "",
    name: "",
    interval_sec: 60,
    ops_intent: "",
    yaml_content: "",
});

const savedSnapshot = ref("");
const templateInsertMode = ref<"replace" | "append">("replace");

// Editor refs for scroll sync & line jump
const yamlTextareaRef = ref<HTMLTextAreaElement | null>(null);
const gutterRef = ref<HTMLDivElement | null>(null);
const activeHighlightLine = ref<number | null>(null);

// Validation state
const validating = ref(false);
const validationPassed = ref(false);
const validationMessage = ref("");
const validationIssues = ref<ValidationIssue[]>([]);

// Save state
const saving = ref(false);
const actionError = ref("");
const actionSuccess = ref("");
const versionConflict = ref(false);

// Dry-run state
const runningDryRun = ref(false);
const refreshingReport = ref(false);
const dryRunReport = ref<DryRunReport | null>(null);
const nowMs = ref(Date.now());

// Activation state
const activating = ref(false);
const pollingActivation = ref(false);
const view = ref<"editor" | "probes" | "versions">("editor");
const editingPaused = ref(false);
const changingState = ref(false);
const busy = computed(() => loadingList.value || loadingDetail.value || saving.value || validating.value ||
    activating.value || runningDryRun.value || refreshingReport.value || changingState.value);
const deleteDialog = ref<HTMLDialogElement>();
type Action = "pause" | "resume" | "delete";
let pendingAction: { action: Action; request: ManifestActionRequest } | undefined;
let selectionSequence = 0;
let pollSequence = 0;
const pendingRequestContext = ref<{
    requestId: string;
    manifestId: string;
    version: number;
    probeId: string;
} | null>(null);

let activationPollTimer: number | null = null;
let countdownTimer: number | null = null;

const nodeMap = computed(() => {
    const m = new Map<string, NodeSummary>();
    for (const n of nodes.value) {
        m.set(n.node_id, n);
    }
    return m;
});

function nodeNameById(nodeId?: string): string {
    if (!nodeId) return "—";
    return nodeMap.value.get(nodeId)?.name ?? shortId(nodeId);
}

function stateBadge(item: ManifestSummary) {
    if (item.status === "Active" && item.schedule_status !== "Ready") {
        return item.schedule_status === "Pending"
            ? { label: "启用中", badgeClass: "info" }
            : { label: "未运行", badgeClass: "danger" };
    }
    return manifestStatusMeta(item.status);
}

function makeFormSnapshot(): string {
    return JSON.stringify({
        node_id: form.node_id,
        name: form.name.trim(),
        interval_sec: Number(form.interval_sec),
        ops_intent: form.ops_intent,
        yaml_content: form.yaml_content,
    });
}

const isDirty = computed(() => {
    if (!selectedManifestId.value) {
        return (
            form.name.trim().length > 0 ||
            form.yaml_content.trim().length > 0 ||
            form.ops_intent.trim().length > 0
        );
    }
    return makeFormSnapshot() !== savedSnapshot.value;
});

// The prefilled example is not a user edit, but must still be saved before activation.
const hasPendingEdits = computed(
    () =>
        Boolean(savedSnapshot.value) &&
        makeFormSnapshot() !== savedSnapshot.value,
);

const yamlLineCount = computed(() => {
    const lines = form.yaml_content.split("\n").length;
    return Math.max(lines, 14);
});

const issueLineSet = computed(() => {
    const set = new Set<number>();
    for (const issue of validationIssues.value) {
        if (typeof issue.line === "number" && issue.line >= 1) {
            set.add(issue.line);
        }
    }
    return set;
});

const dryRunMatchesCurrent = computed(() => {
    const report = dryRunReport.value;
    const detail = loadedDetail.value;
    if (!report || !detail) return false;
    return (
        report.manifest_id === detail.manifest_id &&
        report.version === detail.version &&
        report.node_id === detail.node_id
    );
});

const dryRunRemainingSec = computed(() => {
    const validUntil = dryRunReport.value?.valid_until;
    if (validUntil === undefined || validUntil === null) return null;
    return Math.floor((validUntil - nowMs.value) / 1000);
});

const dryRunExpired = computed(() => {
    if (dryRunRemainingSec.value === null) return false;
    return dryRunRemainingSec.value <= 0;
});

const readOnly = computed(
    () =>
        Boolean(loadedDetail.value && loadedDetail.value.status !== "Draft" && !editingPaused.value) ||
        pollingActivation.value,
);

const canActivate = computed(() => {
    const report = dryRunReport.value;
    const detail = loadedDetail.value;
    if (readOnly.value || !report || !detail) return false;
    if (editingPaused.value || isDirty.value) return false;
    if (!dryRunMatchesCurrent.value) return false;
    if (report.status !== "Succeeded") return false;
    if (dryRunExpired.value) return false;
    return true;
});

const activateDisabledReason = computed(() => {
    if (readOnly.value) return "";
    if (editingPaused.value) return "保存后将生成新草稿，须重新试运行并激活。";
    if (!loadedDetail.value) return "请先保存基线草稿并试运行";
    if (isDirty.value) return "当前表单有未保存更改，请先保存草稿并重新试运行";
    if (!dryRunReport.value) return "激活基线前请先完成一次成功的试运行";
    if (!dryRunMatchesCurrent.value)
        return "当前试运行报告与已保存版本不一致，请重新试运行";
    if (dryRunReport.value.status !== "Succeeded") {
        return "上次试运行失败或超时，请重新试运行后再激活";
    }
    if (dryRunExpired.value) return "试运行报告已过期，请重新试运行";
    return "";
});

const driftedCount = computed(
    () =>
        (dryRunReport.value?.observations ?? []).filter((obs) => obs.drifted)
            .length,
);

function syncGutterScroll(): void {
    if (yamlTextareaRef.value && gutterRef.value) {
        gutterRef.value.scrollTop = yamlTextareaRef.value.scrollTop;
    }
}

function handleEditorKeydown(event: KeyboardEvent): void {
    if (readOnly.value || busy.value) return;
    if (event.key !== "Tab") return;
    event.preventDefault();
    const el = yamlTextareaRef.value;
    if (!el) return;
    const start = el.selectionStart;
    const end = el.selectionEnd;
    form.yaml_content = `${form.yaml_content.slice(0, start)}  ${form.yaml_content.slice(end)}`;
    void nextTick(() => {
        el.selectionStart = start + 2;
        el.selectionEnd = start + 2;
    });
}

function jumpToLine(lineNumber?: number): void {
    if (!lineNumber || lineNumber < 1) return;
    activeHighlightLine.value = lineNumber;
    const el = yamlTextareaRef.value;
    if (!el) return;
    const lines = form.yaml_content.split("\n");
    let offset = 0;
    for (let i = 0; i < Math.min(lineNumber - 1, lines.length); i += 1) {
        offset += lines[i].length + 1;
    }
    const lineLen = lines[lineNumber - 1]?.length ?? 0;
    el.focus();
    el.setSelectionRange(offset, offset + lineLen);
    const lineHeight = 20.4;
    el.scrollTop = Math.max(0, (lineNumber - 4) * lineHeight);
    syncGutterScroll();
}

function uniqueKeyForAppend(yaml: string, baseKey: string): string {
    const existingKeys = new Set<string>();
    const regex = /^\s*key:\s*([a-zA-Z0-9_.-]+)/gm;
    let match: RegExpExecArray | null;
    while ((match = regex.exec(yaml)) !== null) {
        existingKeys.add(match[1]);
    }
    if (!existingKeys.has(baseKey)) return baseKey;
    let suffix = 2;
    while (existingKeys.has(`${baseKey}-${suffix}`)) {
        suffix += 1;
    }
    return `${baseKey}-${suffix}`;
}

function applyTemplate(tpl: YamlTemplate): void {
    validationPassed.value = false;
    validationMessage.value = "";
    validationIssues.value = [];

    if (
        templateInsertMode.value === "append" &&
        form.yaml_content.trim().length > 0 &&
        /(^|\n)rules:\s*(\n|$)/.test(form.yaml_content)
    ) {
        const newKey = uniqueKeyForAppend(form.yaml_content, tpl.defaultKey);
        const block = tpl.ruleBlock.replace(
            `key: ${tpl.defaultKey}`,
            `key: ${newKey}`,
        );
        const trimmedEnd = form.yaml_content.replace(/\s+$/, "");
        form.yaml_content = `${trimmedEnd}\n${block}\n`;
    } else {
        form.yaml_content = `rules:\n${tpl.ruleBlock}\n`;
    }
}

function applyFullExampleTemplate(): void {
    validationPassed.value = false;
    validationMessage.value = "";
    validationIssues.value = [];
    form.yaml_content = FULL_EXAMPLE_YAML;
}

function clearFeedback(): void {
    actionError.value = "";
    actionSuccess.value = "";
    versionConflict.value = false;
}

function stopActivationPolling(): void {
    pollSequence++;
    if (activationPollTimer !== null) {
        window.clearTimeout(activationPollTimer);
        activationPollTimer = null;
    }
    pollingActivation.value = false;
}

function canLeaveEditor(): boolean {
    return !hasPendingEdits.value || window.confirm("有尚未保存的更改，确定放弃吗？");
}

function startNewDraft(): void {
    selectionSequence++;
    view.value = "editor";
    editingPaused.value = false;
    pendingAction = undefined;
    stopActivationPolling();
    clearFeedback();
    selectedManifestId.value = null;
    loadedDetail.value = null;
    dryRunReport.value = null;
    pendingRequestContext.value = null;
    validationPassed.value = false;
    validationMessage.value = "";
    validationIssues.value = [];
    activeHighlightLine.value = null;

    form.node_id = filterNodeId.value || nodes.value[0]?.node_id || "";
    form.name = "";
    form.interval_sec = 60;
    form.ops_intent = "";
    form.yaml_content = `rules:\n${YAML_TEMPLATES[0].ruleBlock}\n`;
    savedSnapshot.value = makeFormSnapshot();
}

function applyLoadedDetail(detail: ManifestDetail): void {
    editingPaused.value = false;
    pendingAction = undefined;
    selectedManifestId.value = detail.manifest_id;
    loadedDetail.value = detail;
    form.node_id = detail.node_id;
    form.name = detail.name;
    form.interval_sec = detail.interval_sec;
    form.ops_intent = detail.ops_intent ?? "";
    form.yaml_content = detail.yaml_content;
    savedSnapshot.value = makeFormSnapshot();
}

async function fetchNodesAndManifests(): Promise<void> {
    loadingList.value = true;
    listError.value = "";
    try {
        const [nodesResp, manifestsResp] = await Promise.all([
            get<ListManagedNodes200ResponseOneOfData>("/nodes"),
            get<ListManifests200ResponseOneOfData>("/manifests", {
                node_id: filterNodeId.value || undefined,
            }),
        ]);
        nodes.value = nodesResp.items ?? [];
        manifests.value = manifestsResp.items ?? [];

        if (!form.node_id && nodes.value.length > 0) {
            form.node_id = filterNodeId.value || nodes.value[0].node_id;
        }

        const requested = route.query.manifest_id;
        if (
            typeof requested === "string" &&
            manifests.value.some((m) => m.manifest_id === requested)
        ) {
            await selectManifest(requested);
        } else if (
            selectedManifestId.value &&
            manifests.value.some(
                (m) => m.manifest_id === selectedManifestId.value,
            )
        ) {
            await selectManifest(selectedManifestId.value);
        } else if (manifests.value.length > 0) {
            await selectManifest(manifests.value[0].manifest_id);
        } else if (selectedManifestId.value || !form.yaml_content) {
            startNewDraft();
        }
    } catch (err) {
        listError.value =
            err instanceof Error ? err.message : "加载基线与节点列表失败";
    } finally {
        loadingList.value = false;
    }
}

async function refreshManifestListOnly(): Promise<void> {
    try {
        const manifestsResp = await get<ListManifests200ResponseOneOfData>(
            "/manifests",
            {
                node_id: filterNodeId.value || undefined,
            },
        );
        manifests.value = manifestsResp.items ?? [];
    } catch {
        // Non-fatal background list refresh
    }
}

async function selectManifest(manifestId: string): Promise<void> {
    const seq = ++selectionSequence;
    stopActivationPolling();
    clearFeedback();
    loadingDetail.value = true;
    validationPassed.value = false;
    validationMessage.value = "";
    validationIssues.value = [];
    activeHighlightLine.value = null;

    try {
        const detail = await get<ManifestDetail>("/manifests/detail", {
            manifest_id: manifestId,
        });
        if (seq !== selectionSequence) return;
        if (selectedManifestId.value !== detail.manifest_id) view.value = "editor";
        if (loadedDetail.value?.manifest_id !== detail.manifest_id ||
            loadedDetail.value?.revision !== detail.revision) {
            dryRunReport.value = null;
            pendingRequestContext.value = null;
        }
        applyLoadedDetail(detail);
        if (detail.status === "Active" && detail.schedule_status === "Pending") {
            startActivationPolling(detail.manifest_id);
        }
    } catch (err) {
        actionError.value =
            err instanceof Error ? err.message : "读取基线详情失败";
    } finally {
        if (seq === selectionSequence) loadingDetail.value = false;
    }
}

function validateBasicInputs(): string | null {
    if (!form.node_id) return "请选择目标受管节点";
    if (!form.name.trim()) return "请填写基线名称";
    const interval = Number(form.interval_sec);
    if (!Number.isInteger(interval) || interval < 1) {
        return "探测周期必须为大于等于 1 的整数秒";
    }
    if (!form.yaml_content.trim()) return "请编写或选择模板填入基线 YAML 内容";
    return null;
}

function handleApiFailure(err: unknown, fallback: string): void {
    if (isApiError(err)) {
        if (err.issues && err.issues.length > 0) {
            validationIssues.value = err.issues;
            validationPassed.value = false;
            const firstLine = err.issues.find(
                (i) => typeof i.line === "number",
            )?.line;
            if (firstLine) {
                activeHighlightLine.value = firstLine;
            }
        }
        if (
            err.code === 400 &&
            (err.reason?.toLowerCase().includes("version") ||
                /版本|刷新|修订号/.test(err.message))
        ) {
            versionConflict.value = true;
        }
        actionError.value = err.message;
    } else {
        actionError.value = err instanceof Error ? err.message : fallback;
    }
}

async function handleValidate(): Promise<boolean> {
    clearFeedback();
    validationPassed.value = false;
    validationMessage.value = "";
    validationIssues.value = [];
    activeHighlightLine.value = null;

    const basicErr = validateBasicInputs();
    if (basicErr) {
        actionError.value = basicErr;
        return false;
    }

    const payload: ValidateManifestRequest = {
        node_id: form.node_id,
        name: form.name.trim(),
        interval_sec: Math.floor(Number(form.interval_sec)),
        ops_intent: form.ops_intent.trim(),
        yaml_content: form.yaml_content,
    };

    validating.value = true;
    try {
        await post<ValidateManifestResult>("/manifests/validate", payload);
        validationPassed.value = true;
        validationMessage.value = "格式校验通过，可以保存草稿或试运行。";
        return true;
    } catch (err) {
        handleApiFailure(err, "基线 YAML 校验未通过");
        return false;
    } finally {
        validating.value = false;
    }
}

async function handleSaveDraft(): Promise<ManifestDetail | null> {
    clearFeedback();
    validationIssues.value = [];
    activeHighlightLine.value = null;

    const basicErr = validateBasicInputs();
    if (basicErr) {
        actionError.value = basicErr;
        return null;
    }

    const payload: SaveDraftRequest = {
        node_id: form.node_id,
        name: form.name.trim(),
        interval_sec: Math.floor(Number(form.interval_sec)),
        ops_intent: form.ops_intent.trim(),
        yaml_content: form.yaml_content,
    };
    if (loadedDetail.value) {
        payload.manifest_id = loadedDetail.value.manifest_id;
        payload.version = loadedDetail.value.version;
        payload.revision = loadedDetail.value.revision;
    }

    saving.value = true;
    try {
        const prevVersion = loadedDetail.value?.version;
        const saved = await post<ManifestDetail>("/manifests/save", payload);
        applyLoadedDetail(saved);
        dryRunReport.value = null;
        validationPassed.value = true;
        validationMessage.value = `草稿 v${saved.version} 已保存（暂未启用定时检查）。`;
        actionSuccess.value = `基线「${saved.name}」草稿 v${saved.version} 已保存。`;
        if (prevVersion !== undefined && prevVersion !== saved.version) {
            pendingRequestContext.value = null;
        }
        await refreshManifestListOnly();
        return saved;
    } catch (err) {
        handleApiFailure(err, "保存基线草稿失败");
        return null;
    } finally {
        saving.value = false;
    }
}

async function handleDryRun(): Promise<void> {
    clearFeedback();
    let target = loadedDetail.value;

    // Per OpenAPI spec: if form has unsaved edits or is new, save draft first to obtain version
    if (!target || isDirty.value || editingPaused.value) {
        const saved = await handleSaveDraft();
        if (!saved) return;
        target = saved;
    }

    runningDryRun.value = true;
    try {
        const payload: DryRunRequest = {
            manifest_id: target.manifest_id,
            version: target.version,
        };
        const report = await post<DryRunReport>("/manifests/dry-run", payload);
        dryRunReport.value = report;
        nowMs.value = Date.now();
        pendingRequestContext.value = null;

        if (report.status === "Succeeded") {
            actionSuccess.value = report.is_converged
                ? `试运行通过：${report.observations.length} 项检查全部正常，现在可以激活基线。`
                : `试运行完成，发现 ${report.observations.filter((o) => o.drifted).length} 项异常；结果有效，可以直接激活基线。`;
        } else {
            actionError.value =
                report.error ||
                `试运行未成功（${dryRunStatusMeta(report.status).label}），无法激活基线。`;
        }
    } catch (err) {
        handleApiFailure(err, "发起试运行探测失败");
    } finally {
        runningDryRun.value = false;
    }
}

async function fetchDryRunByProbeId(probeId: string): Promise<void> {
    const trimmed = probeId.trim();
    if (!trimmed) return;
    refreshingReport.value = true;
    actionError.value = "";
    try {
        const report = await get<DryRunReport>("/manifests/dry-run/result", {
            probe_id: trimmed,
        });
        if (report.manifest_id !== selectedManifestId.value) return;
        dryRunReport.value = report;
        nowMs.value = Date.now();
    } catch (err) {
        actionError.value =
            err instanceof Error ? err.message : "查询试运行报告失败";
    } finally {
        refreshingReport.value = false;
    }
}

// Both activation and resume register a schedule asynchronously. Poll the
// current detail, never apply an old operation receipt as current state.
function startActivationPolling(id: string): void {
    stopActivationPolling();
    pollingActivation.value = true;
    const seq = pollSequence;
    const poll = async () => {
        try {
            const latest = await get<ManifestDetail>("/manifests/detail", { manifest_id: id });
            if (seq !== pollSequence || selectedManifestId.value !== id) return;
            if (latest.schedule_status === "Pending") {
                activationPollTimer = window.setTimeout(poll, 1200);
                return;
            }
            stopActivationPolling();
            applyLoadedDetail(latest);
            clearFeedback();
            if (latest.schedule_status === "Ready") {
                actionSuccess.value = `基线「${latest.name}」v${latest.version} 已开始定时巡检。`;
            } else if (latest.schedule_status === "Failed") {
                actionError.value = latest.schedule_error || "调度注册失败，请暂停后重新恢复。";
            }
            await refreshManifestListOnly();
        } catch (err) {
            if (seq !== pollSequence) return;
            stopActivationPolling();
            clearFeedback();
            handleApiFailure(err, "查询调度状态失败，请刷新基线");
        }
    };
    activationPollTimer = window.setTimeout(poll, 800);
}

async function changeState(action: Action): Promise<void> {
    const detail = loadedDetail.value;
    if (!detail || busy.value || hasPendingEdits.value) return;
    clearFeedback();
    changingState.value = true;
    stopActivationPolling();
    try {
        if (!pendingAction || pendingAction.action !== action ||
            pendingAction.request.manifest_id !== detail.manifest_id ||
            pendingAction.request.revision !== detail.revision) {
            pendingAction = { action, request: {
                manifest_id: detail.manifest_id, version: detail.version,
                revision: detail.revision, request_id: crypto.randomUUID(),
            }};
        }
        await post<ManifestSummary>(`/manifests/${action}`, pendingAction.request);
        if (selectedManifestId.value !== detail.manifest_id) return;
        pendingAction = undefined;
        if (action === "delete") {
            manifests.value = manifests.value.filter(m => m.manifest_id !== detail.manifest_id);
            startNewDraft();
            if (manifests.value.length) await selectManifest(manifests.value[0].manifest_id);
            actionSuccess.value = `已删除基线「${detail.name}」，历史记录已保留。`;
        } else {
            await selectManifest(detail.manifest_id);
            if (!actionError.value) {
                actionSuccess.value = action === "pause" ? "基线已暂停，已停止周期巡检。" : "已提交恢复请求。";
            }
        }
        await refreshManifestListOnly();
    } catch (err) {
        handleApiFailure(err, "基线操作失败，请刷新后重试");
    } finally {
        changingState.value = false;
    }
}

function loadHistoricalReport(id: string) {
    view.value = "editor";
    clearFeedback();
    void fetchDryRunByProbeId(id);
}

async function handleActivate(): Promise<void> {
    clearFeedback();
    const detail = loadedDetail.value;
    const report = dryRunReport.value;
    if (!detail || !report || !canActivate.value || busy.value) return;

    let requestId: string;
    if (
        pendingRequestContext.value &&
        pendingRequestContext.value.manifestId === detail.manifest_id &&
        pendingRequestContext.value.version === detail.version &&
        pendingRequestContext.value.probeId === report.probe_id
    ) {
        requestId = pendingRequestContext.value.requestId;
    } else {
        requestId = crypto.randomUUID();
        pendingRequestContext.value = {
            requestId,
            manifestId: detail.manifest_id,
            version: detail.version,
            probeId: report.probe_id,
        };
    }

    const payload: ActivateManifestRequest = {
        manifest_id: detail.manifest_id,
        version: detail.version,
        probe_id: report.probe_id,
        revision: detail.revision,
        request_id: requestId,
    };

    activating.value = true;
    try {
        const res = await post<ActivationResult>(
            "/manifests/activate",
            payload,
        );
        if (selectedManifestId.value !== res.manifest_id) return;
        await selectManifest(res.manifest_id);
        if (!actionError.value && pollingActivation.value) actionSuccess.value = "正在启用定时巡检…";
        await refreshManifestListOnly();
    } catch (err) {
        handleApiFailure(err, "激活基线失败");
    } finally {
        activating.value = false;
    }
}

async function handleFilterNodeChange(): Promise<void> {
    if (!canLeaveEditor()) {
        filterNodeId.value = typeof route.query.node_id === "string" ? route.query.node_id : "";
        return;
    }
    startNewDraft();
    await router.replace({
        path: "/manifests",
        query: filterNodeId.value ? { node_id: filterNodeId.value } : undefined,
    });
    await fetchNodesAndManifests();
}

watch(
    () => route.query.node_id,
    (val) => {
        const next = typeof val === "string" ? val : "";
        if (next !== filterNodeId.value) {
            filterNodeId.value = next;
            void fetchNodesAndManifests();
        }
    },
);

onMounted(() => {
    if (typeof route.query.node_id === "string") {
        filterNodeId.value = route.query.node_id;
    }
    void fetchNodesAndManifests();
    countdownTimer = window.setInterval(() => {
        nowMs.value = Date.now();
    }, 1000);
});

onUnmounted(() => {
    selectionSequence++;
    stopActivationPolling();
    if (countdownTimer !== null) {
        window.clearInterval(countdownTimer);
        countdownTimer = null;
    }
});
</script>

<template>
    <div class="page">
        <header class="page-header">
            <div class="page-header-left">
                <div class="page-header-title-row">
                    <h1>基线管理</h1>
                    <span v-if="hasPendingEdits" class="badge warning"
                        >未保存更改</span
                    >
                </div>
            </div>

            <div class="page-actions">
                <select
                    v-model="filterNodeId"
                    class="node-filter-select"
                    :disabled="busy"
                    aria-label="按节点筛选基线"
                    @change="handleFilterNodeChange"
                >
                    <option value="">全部节点</option>
                    <option
                        v-for="n in nodes"
                        :key="n.node_id"
                        :value="n.node_id"
                    >
                        {{ n.name }}
                    </option>
                </select>

                <button
                    type="button"
                    class="btn"
                    :disabled="busy"
                    @click="canLeaveEditor() && fetchNodesAndManifests()"
                >
                    <RefreshCw v-if="loadingList" :size="14" class="spin" />
                    <span>刷新</span>
                </button>

                <button
                    type="button"
                    class="btn primary"
                    @click="canLeaveEditor() && startNewDraft()"
                    :disabled="busy"
                >
                    <span>新建基线</span>
                </button>
            </div>
        </header>

        <div v-if="listError" class="alert error">
            <AlertCircle :size="16" class="alert-icon" />
            <div class="alert-body">{{ listError }}</div>
        </div>

        <div v-if="actionError" class="alert error" role="alert">
            <AlertCircle :size="16" class="alert-icon" />
            <div class="alert-body row-between">
                <div>{{ actionError }}</div>
                <button
                    v-if="versionConflict && selectedManifestId"
                    type="button"
                    class="btn sm"
                    @click="canLeaveEditor() && selectManifest(selectedManifestId)"
                >
                    <span>加载最新版本</span>
                </button>
            </div>
        </div>

        <div v-if="actionSuccess" class="alert success" role="status">
            <CheckCircle :size="16" class="alert-icon" />
            <div class="alert-body">{{ actionSuccess }}</div>
        </div>

        <!-- Manifests Selector List -->
        <section class="card flush">
            <div class="card-header">
                <h2 class="card-title">基线列表</h2>
                <span class="muted">共 {{ manifests.length }} 条</span>
            </div>

            <div class="table-wrap">
                <table class="record-table" aria-label="基线列表">
                    <thead>
                        <tr>
                            <th>基线名称</th>
                            <th>目标节点</th>
                            <th>版本</th>
                            <th class="record-state">状态</th>
                            <th>调度状态</th>
                            <th>调度说明</th>
                        </tr>
                    </thead>
                    <tbody>
                        <tr v-if="!manifests.length">
                            <td colspan="6" class="table-message">
                                {{
                                    loadingList
                                        ? "加载中…"
                                        : listError
                                          ? "基线数据不可用"
                                          : "暂无基线"
                                }}
                            </td>
                        </tr>
                        <tr
                            v-for="item in manifests"
                            :key="item.manifest_id"
                            class="clickable-row"
                            :class="{
                                'row-selected':
                                    selectedManifestId === item.manifest_id,
                            }"
                            @click="!busy && canLeaveEditor() && selectManifest(item.manifest_id)"
                        >
                            <td>
                                <button
                                    class="text-action"
                                    type="button"
                                    :disabled="busy"
                                    @click.stop="canLeaveEditor() && selectManifest(item.manifest_id)"
                                >
                                    {{ item.name }}
                                </button>
                            </td>
                            <td data-label="目标节点">
                                {{ nodeNameById(item.node_id) }}
                            </td>
                            <td data-label="版本">v{{ item.version }}</td>
                            <td class="record-state">
                                <span
                                    class="badge"
                                    :class="
                                        stateBadge(item).badgeClass
                                    "
                                >
                                    {{ stateBadge(item).label }}
                                </span>
                            </td>
                            <td data-label="调度状态">
                                <span
                                    class="badge"
                                    :class="
                                        scheduleStatusMeta(item.schedule_status)
                                            .badgeClass
                                    "
                                >
                                    {{
                                        scheduleStatusMeta(item.schedule_status)
                                            .label
                                    }}
                                </span>
                            </td>
                            <td
                                data-label="调度说明"
                                :class="{ 'no-note': !item.schedule_error }"
                            >
                                <span
                                    v-if="item.schedule_error"
                                    class="error-inline"
                                >
                                    {{ item.schedule_error }}
                                </span>
                                <span v-else class="muted">—</span>
                            </td>
                        </tr>
                    </tbody>
                </table>
            </div>
        </section>

        <div v-if="loadedDetail" class="row-between manifest-toolbar">
            <div class="tab-group" role="group" aria-label="基线视图">
                <button class="tab" :class="{ active: view === 'editor' }" :aria-pressed="view === 'editor'"
                    type="button" @click="view = 'editor'">基线详情</button>
                <button class="tab" :class="{ active: view === 'probes' }" :aria-pressed="view === 'probes'"
                    type="button" @click="view = 'probes'">探测历史</button>
                <button class="tab" :class="{ active: view === 'versions' }" :aria-pressed="view === 'versions'"
                    type="button" @click="view = 'versions'">版本历史</button>
            </div>
            <div class="row">
                <button v-if="loadedDetail.status === 'Active'" type="button" class="btn sm"
                    :disabled="busy" @click="changeState('pause')">
                    <Pause :size="14" />暂停基线
                </button>
                <template v-if="loadedDetail.status === 'Suspended'">
                    <button v-if="editingPaused" type="button" class="btn sm" :disabled="busy"
                        @click="canLeaveEditor() && selectManifest(loadedDetail.manifest_id)">取消编辑</button>
                    <template v-else>
                        <button type="button" class="btn sm" :disabled="busy"
                            @click="editingPaused = true; view = 'editor'; clearFeedback()">
                            <Pencil :size="14" />编辑基线
                        </button>
                        <button type="button" class="btn primary sm" :disabled="busy"
                            @click="changeState('resume')"><Play :size="14" />恢复巡检</button>
                    </template>
                </template>
                <button v-if="loadedDetail.status !== 'Active' && !editingPaused" class="btn danger-ghost sm"
                    type="button" :disabled="busy || hasPendingEdits"
                    :title="hasPendingEdits ? '请先保存或放弃修改' : '删除基线'" @click="deleteDialog?.showModal()">
                    <Trash2 :size="14" />删除基线
                </button>
            </div>
        </div>

        <dialog ref="deleteDialog" class="modal" aria-labelledby="delete-title">
            <div class="modal-header"><h3 id="delete-title">删除基线</h3></div>
            <div class="modal-body">
                确认删除「{{ loadedDetail?.name }}」吗？删除后会从列表隐藏，历史版本和探测记录仍会保留。当前控制台不支持撤销删除。
            </div>
            <div class="modal-footer">
                <button type="button" class="btn" autofocus @click="deleteDialog?.close()">取消</button>
                <button type="button" class="btn danger" @click="deleteDialog?.close(); changeState('delete')">确认删除</button>
            </div>
        </dialog>

        <ManifestHistory v-if="loadedDetail && view !== 'editor'"
            :key="[loadedDetail.manifest_id, loadedDetail.version, view].join('-')"
            :manifest="loadedDetail" :kind="view" :now="nowMs" :dirty="hasPendingEdits || busy"
            :node-name="nodeNameById(loadedDetail.node_id)" @load-report="loadHistoricalReport" />

        <div v-show="view === 'editor'" class="workspace-grid">
            <!-- Left: Metadata + Templates + YAML Editor + Workflow Actions -->
            <section class="card stack">
                <div class="card-header">
                    <div class="card-title">
                        <span>
                            {{
                                loadedDetail
                                    ? `${readOnly ? "基线详情" : "基线编辑"} ${loadedDetail.name} (v${loadedDetail.version})`
                                    : "基线草稿"
                            }}
                        </span>
                    </div>
                    <span v-if="loadingDetail" class="muted row">
                        <RefreshCw :size="13" class="spin" /> 载入中...
                    </span>
                </div>

                <p v-if="loadedDetail?.status === 'Active'" class="muted">
                    如需修改配置，请先暂停基线，再选择「编辑基线」。
                </p>
                <p v-else-if="loadedDetail?.status === 'Suspended'" class="muted">
                    {{ editingPaused
                        ? "保存会生成新版本，原版本将保留在版本历史中。"
                        : "可以直接恢复当前版本的巡检，或编辑并保存为新草稿。"
                    }}
                </p>

                <div class="meta-grid">
                    <div class="field">
                        <label for="mf-node">
                            目标节点 <span class="required-mark">*</span>
                        </label>
                        <select
                            id="mf-node"
                            v-model="form.node_id"
                            :disabled="Boolean(loadedDetail) || busy"
                        >
                            <option value="" disabled>请选择受管节点</option>
                            <option
                                v-for="n in nodes"
                                :key="n.node_id"
                                :value="n.node_id"
                            >
                                {{ n.name }} ({{ shortId(n.node_id) }})
                            </option>
                        </select>
                        <span v-if="loadedDetail && !readOnly" class="hint">
                            更换节点需新建草稿。
                        </span>
                    </div>

                    <div class="field">
                        <label for="mf-name">
                            基线名称 <span class="required-mark">*</span>
                        </label>
                        <input
                            id="mf-name"
                            :readonly="readOnly || busy"
                            v-model="form.name"
                            type="text"
                            placeholder="例如 web-core-baseline"
                        />
                    </div>

                    <div class="field">
                        <label for="mf-interval">
                            巡检间隔（秒） <span class="required-mark">*</span>
                        </label>
                        <input
                            id="mf-interval"
                            :readonly="readOnly || busy"
                            v-model.number="form.interval_sec"
                            type="number"
                            min="1"
                            step="1"
                        />
                    </div>
                </div>

                <div class="field">
                    <label for="mf-intent">运维意图（可选）</label>
                    <textarea
                        id="mf-intent"
                        :readonly="readOnly || busy"
                        v-model="form.ops_intent"
                        rows="3"
                        placeholder="此内容将会在排障时提供给 Agent 作为参考，例如：保障核心反向代理服务与 TLS 证书可用，磁盘与内存不超过安全阈值"
                    />
                </div>

                <!-- 5 Preset Templates per ref/yaml.md -->
                <div v-if="!readOnly" class="template-bar">
                    <div class="row-between">
                        <span class="template-title">
                            <span>规则模板</span>
                        </span>
                        <div class="tab-group">
                            <button
                                type="button"
                                class="tab"
                                :class="{
                                    active: templateInsertMode === 'replace',
                                }"
                                @click="templateInsertMode = 'replace'"
                            >
                                替换
                            </button>
                            <button
                                type="button"
                                class="tab"
                                :class="{
                                    active: templateInsertMode === 'append',
                                }"
                                @click="templateInsertMode = 'append'"
                            >
                                追加
                            </button>
                        </div>
                    </div>
                    <div class="template-chips">
                        <button
                            v-for="tpl in YAML_TEMPLATES"
                            :key="tpl.id"
                            type="button"
                            class="btn sm"
                            :title="tpl.desc"
                            :disabled="busy"
                            @click="applyTemplate(tpl)"
                        >
                            <span>{{ tpl.label }}</span>
                        </button>
                        <button
                            type="button"
                            class="btn sm"
                            :disabled="busy"
                            @click="applyFullExampleTemplate"
                        >
                            完整示例
                        </button>
                    </div>
                </div>

                <!-- Line-Numbered YAML Editor -->
                <div class="field">
                    <div class="row-between">
                        <label for="mf-yaml">
                            YAML 基线定义 <span class="required-mark">*</span>
                        </label>
                        <span class="muted"
                            >顶层仅允许 <code>rules</code> 数组</span
                        >
                    </div>

                    <div class="yaml-editor">
                        <div
                            ref="gutterRef"
                            class="yaml-gutter"
                            aria-hidden="true"
                        >
                            <div
                                v-for="lineNo in yamlLineCount"
                                :key="lineNo"
                                class="gutter-line"
                                :class="{
                                    'is-error': issueLineSet.has(lineNo),
                                    'is-active': activeHighlightLine === lineNo,
                                }"
                            >
                                {{ lineNo }}
                            </div>
                        </div>
                        <textarea
                            id="mf-yaml"
                            :readonly="readOnly || busy"
                            ref="yamlTextareaRef"
                            v-model="form.yaml_content"
                            class="yaml-textarea mono"
                            spellcheck="false"
                            rows="16"
                            placeholder="rules:&#10;  - type: systemd&#10;    key: web&#10;    unit: simple-ops-demo.service&#10;    expected_state: active"
                            @scroll="syncGutterScroll"
                            @keydown="handleEditorKeydown"
                        />
                    </div>
                </div>

                <!-- Validation Results -->
                <div
                    v-if="
                        !readOnly &&
                        validationPassed &&
                        validationIssues.length === 0
                    "
                    class="alert success"
                >
                    <CheckCircle :size="16" class="alert-icon" />
                    <div class="alert-body">{{ validationMessage }}</div>
                </div>

                <div v-if="validationIssues.length > 0" class="issues-panel">
                    <div class="issues-head">
                        <XCircle :size="15" />
                        <span
                            >发现 {{ validationIssues.length }} 处 YAML
                            校验错误（点击行号定位）</span
                        >
                    </div>
                    <ul class="issues-list">
                        <li
                            v-for="(issue, idx) in validationIssues"
                            :key="idx"
                            class="issue-item"
                            :class="{ clickable: Boolean(issue.line) }"
                            @click="jumpToLine(issue.line)"
                        >
                            <span v-if="issue.line" class="badge danger"
                                >第 {{ issue.line }} 行</span
                            >
                            <code v-if="issue.field">{{ issue.field }}</code>
                            <span>{{ issue.message }}</span>
                        </li>
                    </ul>
                </div>

                <!-- Action Bar -->
                <div v-if="!readOnly" class="workflow-bar">
                    <div class="row">
                        <button
                            type="button"
                            class="btn"
                            :disabled="busy"
                            @click="handleValidate"
                        >
                            <RefreshCw
                                v-if="validating"
                                :size="14"
                                class="spin"
                            />
                            <span>{{
                                validating ? "校验中..." : "校验 YAML"
                            }}</span>
                        </button>

                        <button
                            type="button"
                            class="btn primary"
                            :disabled="busy"
                            @click="handleSaveDraft"
                        >
                            <RefreshCw v-if="saving" :size="14" class="spin" />
                            <span>{{ saving ? "保存中..." : "保存草稿" }}</span>
                        </button>

                        <button
                            type="button"
                            class="btn"
                            :disabled="busy"
                            @click="handleDryRun"
                        >
                            <RefreshCw
                                v-if="runningDryRun"
                                :size="14"
                                class="spin"
                            />
                            <span>
                                {{
                                    runningDryRun
                                        ? "试运行探测中..."
                                        : editingPaused || isDirty || !loadedDetail
                                          ? "保存并试运行"
                                          : "立即试运行"
                                }}
                            </span>
                        </button>
                    </div>

                    <button
                        type="button"
                        class="btn primary"
                        :disabled="!canActivate || busy"
                        :title="activateDisabledReason"
                        @click="handleActivate"
                    >
                        <RefreshCw v-if="activating" :size="14" class="spin" />
                        <span>{{
                            activating ? "提交激活中..." : "激活基线"
                        }}</span>
                    </button>
                </div>

                <div
                    v-if="activateDisabledReason && !canActivate"
                    class="muted activate-hint"
                >
                    {{ activateDisabledReason }}
                </div>

                <p v-if="pollingActivation" class="muted row" role="status">
                    <RefreshCw :size="14" class="spin" />正在注册周期巡检，页面会自动更新。
                </p>
                <p v-else-if="loadedDetail?.schedule_error" class="alert error">
                    {{ loadedDetail.schedule_error }}
                </p>
            </section>

            <!-- Right: Dry-Run Report & Schema Reference -->
            <div class="stack">
                <section v-if="!readOnly || dryRunReport" class="card stack">
                    <div class="card-header">
                        <div class="card-title">
                            <span>试运行报告</span>
                        </div>
                        <button
                            v-if="dryRunReport"
                            type="button"
                            class="btn sm"
                            :disabled="busy"
                            @click="fetchDryRunByProbeId(dryRunReport.probe_id)"
                        >
                            <RefreshCw
                                :size="12"
                                :class="{ spin: refreshingReport }"
                            />
                            <span>刷新报告</span>
                        </button>
                    </div>

                    <p v-if="!dryRunReport" class="muted">
                        试运行后，报告会显示在这里。试运行只读取节点状态，不会修改配置。
                    </p>

                    <template v-else>
                        <div class="report-badges">
                            <span
                                class="badge"
                                :class="
                                    dryRunStatusMeta(dryRunReport.status)
                                        .badgeClass
                                "
                            >
                                {{
                                    dryRunStatusMeta(dryRunReport.status).label
                                }}
                            </span>

                            <span
                                v-if="dryRunReport.status === 'Succeeded'"
                                class="badge"
                                :class="
                                    dryRunReport.is_converged
                                        ? 'success'
                                        : 'warning'
                                "
                            >
                                {{
                                    dryRunReport.is_converged
                                        ? "全部正常"
                                        : `发现 ${driftedCount} 项异常（仍可激活）`
                                }}
                            </span>

                            <span
                                v-if="!dryRunMatchesCurrent"
                                class="badge danger"
                            >
                                非当前编辑版本报告
                            </span>

                            <span
                                v-if="dryRunRemainingSec !== null"
                                class="badge"
                                :class="dryRunExpired ? 'danger' : 'info'"
                            >
                                {{
                                    dryRunExpired
                                        ? "报告已过期"
                                        : `有效期剩余 ${dryRunRemainingSec} 秒`
                                }}
                            </span>
                        </div>

                        <div class="report-meta-grid">
                            <div>
                                <span class="meta-label">已观测规则</span>
                                <span class="meta-val">{{ dryRunReport.observations.length }} 项</span>
                            </div>
                            <div>
                                <span class="meta-label">绑定节点 / 版本</span>
                                <span class="meta-val">
                                    {{ nodeNameById(dryRunReport.node_id) }}
                                    <code>v{{ dryRunReport.version }}</code>
                                </span>
                            </div>
                            <div>
                                <span class="meta-label">探测完成时间</span>
                                <span class="meta-val">{{
                                    formatShortTime(dryRunReport.finished_at)
                                }}</span>
                            </div>
                            <div>
                                <span class="meta-label">有效截止时间</span>
                                <span class="meta-val">{{
                                    formatTime(dryRunReport.valid_until)
                                }}</span>
                            </div>
                        </div>

                        <div v-if="dryRunReport.error" class="alert error">
                            <AlertTriangle :size="16" class="alert-icon" />
                            <div class="alert-body">
                                <strong>采集失败原因：</strong
                                >{{ dryRunReport.error }}
                            </div>
                        </div>

                        <div
                            v-if="
                                dryRunReport.status === 'Succeeded' &&
                                !dryRunReport.is_converged
                            "
                            class="alert warn"
                        >
                            <AlertTriangle :size="15" class="alert-icon" />
                            <div class="alert-body">
                                当前有检查项不符合基线，但探测本身正常。激活后，系统会自动为这些异常建单并开始诊断。
                            </div>
                        </div>

                        <ManifestObservations :observations="dryRunReport.observations" />
                    </template>
                </section>

                <details class="card schema-card">
                    <summary>YAML 规则说明</summary>
                    <ul class="schema-list">
                        <li>
                            顶层仅允许
                            <code>rules</code> 数组；每条规则必须有唯一
                            <code>key</code>（正则
                            <code>^[a-zA-Z0-9_.-]{1,64}$</code>），报告标识为
                            <code>type:key</code>。
                        </li>
                        <li>
                            <code>systemd</code
                            >：<code>unit</code>、<code>expected_state</code>（必填）
                        </li>
                        <li>
                            <code>docker</code
                            >：<code>container</code>、<code>expected_status</code>（必填），<code>require_healthy</code>（默认
                            <code>false</code>）
                        </li>
                        <li>
                            <code>port</code
                            >：<code>port</code>（必填），<code>host</code>（默认
                            <code>127.0.0.1</code
                            >），<code>protocol</code>（默认 <code>tcp</code>）
                        </li>
                        <li>
                            <code>cert</code>：<code>target</code>（文件路径或
                            <code>host:port</code
                            >）、<code>min_days_remaining</code>（必填）
                        </li>
                        <li>
                            <code>resource</code>：允许仅磁盘（<code
                                >disk_mount</code
                            >
                            与
                            <code>max_disk_percent</code>
                            同时提供）、仅内存（<code>max_mem_percent</code>）或同时提供。
                        </li>
                    </ul>
                </details>
            </div>
        </div>
    </div>
</template>

<style scoped>
.node-filter-select {
    width: 190px;
    height: 34px;
}

.clickable-row {
    cursor: pointer;
}


.error-inline {
    color: var(--danger);
    font-size: var(--font-small);
}

.workspace-grid {
    display: grid;
    grid-template-columns: minmax(0, 1.25fr) minmax(340px, 1fr);
    gap: 16px;
    align-items: start;
}

.meta-grid {
    display: grid;
    grid-template-columns: minmax(0, 1.2fr) minmax(0, 1.2fr) minmax(
            110px,
            0.8fr
        );
    gap: 12px;
}

.template-bar {
    padding: 4px 0;
    display: flex;
    flex-direction: column;
    gap: 8px;
}

.template-title {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: var(--font-small);
    font-weight: 600;
    color: var(--text-secondary);
}

.template-chips {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
}

.yaml-editor {
    display: flex;
    border: 1px solid #334155;
    overflow: hidden;
    background: var(--bg-code);
}

.yaml-gutter {
    width: 44px;
    flex-shrink: 0;
    background: #0b1220;
    border-right: 1px solid #1e293b;
    padding: 10px 0;
    overflow: hidden;
    user-select: none;
    font-family: var(--font-mono);
    font-size: var(--font-small);
    line-height: 1.7;
    max-height: 360px;
}

.gutter-line {
    padding: 0 8px 0 4px;
    text-align: right;
    color: #b5bfce;
    font-variant-numeric: tabular-nums;
}

.gutter-line.is-error {
    background: rgba(220, 38, 38, 0.32);
    color: #fca5a5;
    font-weight: 600;
}

.gutter-line.is-active {
    background: rgba(59, 130, 246, 0.35);
    color: #ffffff;
}

.yaml-textarea {
    flex: 1;
    border: none;
    border-radius: 0;
    background: var(--bg-code);
    color: #e2e8f0;
    font-size: var(--font-small);
    line-height: 1.7;
    padding: 10px 12px;
    height: 360px;
    resize: vertical;
    tab-size: 2;
}

.yaml-textarea:focus {
    box-shadow: none;
    border: none;
}

.issues-panel {
    border: 1px solid var(--danger-border);
    background: var(--danger-soft);
    overflow: hidden;
}

.issues-head {
    padding: 8px 12px;
    background: #fee2e2;
    color: var(--danger-text);
    font-size: var(--font-small);
    font-weight: 600;
    display: flex;
    align-items: center;
    gap: 6px;
}

.issues-list {
    list-style: none;
    margin: 0;
    padding: 6px 10px;
    display: flex;
    flex-direction: column;
    gap: 5px;
}

.issue-item {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
    font-size: var(--font-small);
    color: #7f1d1d;
    padding: 5px 6px;
}

.issue-item.clickable {
    cursor: pointer;
}

.issue-item.clickable:hover {
    background: rgba(220, 38, 38, 0.08);
}

.workflow-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
    padding-top: 8px;
    border-top: 1px solid var(--border-subtle);
}

.activate-hint {
    font-size: var(--font-small);
}

dialog.modal { width: min(440px, 94vw); padding: 0; color: var(--text-primary); }
dialog:not([open]) { display: none; }
dialog::backdrop { background: rgb(11 21 38 / 38%); }
.modal-body { overflow-wrap: anywhere; }
.manifest-toolbar { border-bottom: 1px solid var(--border-default); padding-bottom: 8px; }
.manifest-toolbar .tab { min-height: 34px; }

.report-badges {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
}

.report-meta-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px 12px;
    background: var(--bg-subtle);
    border: 1px solid var(--border-default);
    padding: 10px 12px;
}

.meta-label {
    display: block;
    font-size: var(--font-small);
    color: var(--text-muted);
    margin-bottom: 2px;
}

.meta-val {
    font-size: var(--font-small);
    font-weight: 600;
    color: var(--text-primary);
}

.schema-card {
    overflow-wrap: anywhere;
}

.schema-card summary {
    cursor: pointer;
    font-weight: 600;
    font-size: var(--font-section);
}

.schema-list {
    margin: 12px 0 0;
    padding-left: 18px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    font-size: var(--font-small);
    color: var(--text-secondary);
    line-height: 1.55;
}

@media (max-width: 1160px) {
    .workspace-grid {
        grid-template-columns: 1fr;
    }
}

@media (max-width: 760px) {
    .record-table .no-note {
        display: none;
    }

    .meta-grid {
        grid-template-columns: 1fr;
    }

    .report-meta-grid {
        grid-template-columns: 1fr;
    }
}
</style>
