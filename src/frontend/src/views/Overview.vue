<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from "vue";
import { RouterLink } from "vue-router";
import {
    AlertCircle,
    Check,
    CheckCircle,
    Copy,
    Eye,
    EyeOff,
    Info,
    RefreshCw,
    Search,
    ShieldAlert,
    Wifi,
    WifiOff,
    X,
} from "lucide-vue-next";
import { get, post } from "../api/client";
import type {
    ConnectionResult,
    ConnectionSuccess,
    IncidentSummary,
    ListManagedNodes200ResponseOneOfData,
    ManagedNode,
    NodeSummary,
    Overview,
    RegisterNode,
    RemovalReceipt,
} from "../api/models";
import { authState } from "../stores/auth";
import {
    formatRelativeTime,
    formatShortTime,
    formatTime,
    incidentStatusMeta,
    nodeHealthMeta,
    shortId,
    toStringList,
} from "../utils/format";

function isConnectionSuccess(res: ConnectionResult): res is ConnectionSuccess {
    return Boolean(res.connected) && "hostname" in res;
}

function connectionHostname(res: ConnectionResult): string {
    return isConnectionSuccess(res) ? res.hostname : "";
}

function connectionOsVersion(res: ConnectionResult): string {
    return isConnectionSuccess(res) ? res.os_version : "";
}

function connectionReason(res: ConnectionResult): string {
    return "reason" in res && typeof res.reason === "string"
        ? res.reason
        : "连接失败";
}

type NodeFilterTab = "all" | "alerts" | "online" | "unknown";

const loading = ref(true);
const refreshing = ref(false);
const errorMessage = ref("");
const lastSyncedAt = ref<number | null>(null);
const nowTick = ref(Date.now());

const overview = ref<Overview | null>(null);
const nodes = ref<NodeSummary[]>([]);
const nodeDetails = reactive<Record<string, ManagedNode>>({});
const testResults = reactive<Record<string, ConnectionResult>>({});
const testingNodes = reactive<Record<string, boolean>>({});
const latestTestBanner = ref<{
    nodeName: string;
    nodeId: string;
    result: ConnectionResult;
    testedAt: number;
} | null>(null);

const activeTab = ref<NodeFilterTab>("all");
const searchQuery = ref("");

// Registration panel state
const showRegisterPanel = ref(false);
const registerSectionRef = ref<HTMLElement | null>(null);
const registerToggle = ref<HTMLButtonElement | null>(null);
const registerName = ref<HTMLInputElement | null>(null);
const registering = ref(false);
const registerError = ref("");
const registerSuccess = ref("");
const showPassphrase = ref(false);
const keyFileInputRef = ref<HTMLInputElement | null>(null);

const registerForm = reactive({
    name: "",
    host: "",
    port: 22,
    ssh_user: "",
    private_key: "",
    passphrase: "",
});

// Detail modal state
const detailModalOpen = ref(false);
const detailLoading = ref(false);
const detailError = ref("");
const selectedNodeSummary = ref<NodeSummary | null>(null);
const selectedNodeDetail = ref<ManagedNode | null>(null);
const copiedId = ref<string | null>(null);

// Remove confirmation modal state
const removeTarget = ref<NodeSummary | null>(null);
const removing = ref(false);
const removeError = ref("");

const isAdmin = computed(() => authState.user?.role === "Admin");

const nodeMap = computed(() => {
    const map = new Map<string, NodeSummary>();
    for (const n of nodes.value) {
        map.set(n.node_id, n);
    }
    return map;
});

const mismatchNodeIds = computed(() => {
    const set = new Set<string>(
        toStringList(overview.value?.host_key_mismatch_node_ids),
    );
    for (const n of nodes.value) {
        if (n.host_key_mismatch) {
            set.add(n.node_id);
        }
    }
    return Array.from(set);
});

const mismatchNodes = computed(() =>
    mismatchNodeIds.value.map((id) => ({
        node_id: id,
        node: nodeMap.value.get(id) ?? null,
    })),
);

const activeIncidentsByNode = computed(() => {
    const map = new Map<string, IncidentSummary[]>();
    for (const inc of overview.value?.incidents ?? []) {
        if (inc.status === "Resolved") continue;
        const list = map.get(inc.node_id) ?? [];
        list.push(inc);
        map.set(inc.node_id, list);
    }
    return map;
});

const activeIncidents = computed(() =>
    (overview.value?.incidents ?? []).filter(
        (inc) => inc.status !== "Resolved",
    ),
);

const pendingApprovalCount = computed(
    () =>
        activeIncidents.value.filter((inc) => inc.status === "PendingApproval")
            .length,
);

const alertNodeCount = computed(
    () =>
        nodes.value.filter(
            (n) =>
                n.host_key_mismatch ||
                n.health_status === "Offline" ||
                (activeIncidentsByNode.value.get(n.node_id)?.length ?? 0) > 0,
        ).length,
);

const onlineNodeCount = computed(
    () =>
        nodes.value.filter(
            (n) => n.health_status === "Online" && !n.host_key_mismatch,
        ).length,
);

const unknownNodeCount = computed(
    () =>
        nodes.value.filter(
            (n) => n.health_status === "Unknown" && !n.host_key_mismatch,
        ).length,
);

const offlineOrMismatchCount = computed(
    () =>
        nodes.value.filter(
            (n) => n.host_key_mismatch || n.health_status === "Offline",
        ).length,
);

const filteredNodes = computed(() => {
    const q = searchQuery.value.trim().toLowerCase();
    return nodes.value.filter((node) => {
        const hasAlert =
            node.host_key_mismatch ||
            node.health_status === "Offline" ||
            (activeIncidentsByNode.value.get(node.node_id)?.length ?? 0) > 0;

        if (activeTab.value === "alerts" && !hasAlert) return false;
        if (
            activeTab.value === "online" &&
            !(node.health_status === "Online" && !node.host_key_mismatch)
        ) {
            return false;
        }
        if (
            activeTab.value === "unknown" &&
            !(node.health_status === "Unknown" && !node.host_key_mismatch)
        ) {
            return false;
        }

        if (!q) return true;
        const detail = nodeDetails[node.node_id];
        const haystack = [
            node.name,
            node.node_id,
            detail?.host ?? "",
            detail?.ssh_user ?? "",
        ]
            .join(" ")
            .toLowerCase();
        return haystack.includes(q);
    });
});

function nodeNameById(nodeId: string): string {
    return nodeMap.value.get(nodeId)?.name ?? shortId(nodeId);
}

function resourcePercentBar(
    metric: string,
    unit: string,
    value: number,
): number | null {
    if (unit === "%" || metric.toLowerCase().includes("percent")) {
        return Math.min(100, Math.max(0, value));
    }
    return null;
}

function resourceBarTone(pct: number): string {
    if (pct >= 90) return "danger";
    if (pct >= 75) return "warning";
    return "ok";
}

async function prefetchNodeDetails(list: NodeSummary[]): Promise<void> {
    if (!isAdmin.value || list.length === 0) return;
    const targets = list.filter((n) => !nodeDetails[n.node_id]);
    if (targets.length === 0) return;

    await Promise.allSettled(
        targets.map(async (item) => {
            const detail = await get<ManagedNode>("/nodes/detail", {
                node_id: item.node_id,
            });
            nodeDetails[item.node_id] = detail;
        }),
    );
}

async function fetchDashboard(silent = false): Promise<void> {
    if (silent) {
        refreshing.value = true;
    } else {
        loading.value = true;
    }
    errorMessage.value = "";
    try {
        const [overviewData, nodesData] = await Promise.all([
            get<Overview>("/overview"),
            get<ListManagedNodes200ResponseOneOfData>("/nodes"),
        ]);
        overview.value = overviewData;
        nodes.value = nodesData.items ?? [];
        lastSyncedAt.value = Date.now();
        nowTick.value = Date.now();

        void prefetchNodeDetails(nodes.value);
    } catch (err) {
        errorMessage.value =
            err instanceof Error ? err.message : "加载节点列表失败";
    } finally {
        loading.value = false;
        refreshing.value = false;
    }
}

function notifyNavRefresh(): void {
    window.dispatchEvent(new Event("nav:refresh"));
}

async function handleTestNode(node: NodeSummary): Promise<void> {
    if (testingNodes[node.node_id]) return;
    testingNodes[node.node_id] = true;
    errorMessage.value = "";
    try {
        const result = await post<ConnectionResult>("/nodes/test", {
            node_id: node.node_id,
        });
        testResults[node.node_id] = result;
        latestTestBanner.value = {
            nodeName: node.name,
            nodeId: node.node_id,
            result,
            testedAt: Date.now(),
        };
        await fetchDashboard(true);
        notifyNavRefresh();
        if (
            selectedNodeSummary.value?.node_id === node.node_id &&
            detailModalOpen.value
        ) {
            await loadNodeDetailModal(node);
        }
    } catch (err) {
        errorMessage.value =
            err instanceof Error
                ? err.message
                : `测试节点 ${node.name} 连通性失败`;
    } finally {
        testingNodes[node.node_id] = false;
    }
}

async function loadNodeDetailModal(node: NodeSummary): Promise<void> {
    selectedNodeSummary.value = node;
    selectedNodeDetail.value = nodeDetails[node.node_id] ?? null;
    detailError.value = "";
    detailModalOpen.value = true;

    if (!isAdmin.value) return;

    detailLoading.value = true;
    try {
        const detail = await get<ManagedNode>("/nodes/detail", {
            node_id: node.node_id,
        });
        nodeDetails[node.node_id] = detail;
        selectedNodeDetail.value = detail;
    } catch (err) {
        detailError.value =
            err instanceof Error ? err.message : "读取节点连接详情失败";
    } finally {
        detailLoading.value = false;
    }
}

function closeDetailModal(): void {
    detailModalOpen.value = false;
    detailError.value = "";
}

function openRemoveModal(node: NodeSummary): void {
    removeTarget.value = node;
    removeError.value = "";
}

function closeRemoveModal(): void {
    if (removing.value) return;
    removeTarget.value = null;
    removeError.value = "";
}

async function confirmRemoveNode(): Promise<void> {
    const target = removeTarget.value;
    if (!target || removing.value) return;
    removing.value = true;
    removeError.value = "";
    try {
        await post<RemovalReceipt>("/nodes/remove", {
            node_id: target.node_id,
        });
        delete nodeDetails[target.node_id];
        delete testResults[target.node_id];
        if (latestTestBanner.value?.nodeId === target.node_id) {
            latestTestBanner.value = null;
        }
        if (selectedNodeSummary.value?.node_id === target.node_id) {
            detailModalOpen.value = false;
        }
        removeTarget.value = null;
        await fetchDashboard(true);
        notifyNavRefresh();
    } catch (err) {
        removeError.value =
            err instanceof Error ? err.message : "移除受管节点失败";
    } finally {
        removing.value = false;
    }
}

function openRegisterSection(): void {
    showRegisterPanel.value = true;
    registerError.value = "";
    registerSuccess.value = "";
    window.requestAnimationFrame(() => {
        registerName.value?.focus({ preventScroll: true });
        registerSectionRef.value?.scrollIntoView({ block: "start" });
    });
}

function triggerKeyFileSelect(): void {
    keyFileInputRef.value?.click();
}

function handleKeyFileSelected(event: Event): void {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
        if (typeof reader.result === "string") {
            registerForm.private_key = reader.result;
        }
    };
    reader.readAsText(file);
    input.value = "";
}

function resetRegisterForm(): void {
    registerForm.name = "";
    registerForm.host = "";
    registerForm.port = 22;
    registerForm.ssh_user = "";
    registerForm.private_key = "";
    registerForm.passphrase = "";
    showPassphrase.value = false;
}

async function submitRegisterNode(runTestAfter: boolean): Promise<void> {
    registerError.value = "";
    registerSuccess.value = "";

    const name = registerForm.name.trim();
    const host = registerForm.host.trim();
    const sshUser = registerForm.ssh_user.trim();
    const privateKey = registerForm.private_key.trim();
    const port = Math.floor(Number(registerForm.port || 22));

    if (!name) {
        registerError.value = "请填写节点名称";
        return;
    }
    if (!host) {
        registerError.value = "请填写目标主机 IP 或域名";
        return;
    }
    if (!Number.isInteger(port) || port < 1 || port > 65535) {
        registerError.value = "SSH 端口必须是 1 到 65535 之间的整数";
        return;
    }
    if (!sshUser) {
        registerError.value = "请填写 SSH 登录用户名";
        return;
    }
    if (!privateKey) {
        registerError.value = "请粘贴或导入 SSH 私钥（PEM 格式）";
        return;
    }

    const payload: RegisterNode = {
        name,
        host,
        port,
        ssh_user: sshUser,
        private_key: privateKey,
    };
    if (registerForm.passphrase.trim().length > 0) {
        payload.passphrase = registerForm.passphrase;
    }

    registering.value = true;
    try {
        const created = await post<ManagedNode>("/nodes", payload);
        nodeDetails[created.node_id] = created;
        resetRegisterForm();
        registerSuccess.value = `节点「${created.name}」已注册（ID: ${shortId(created.node_id)}）`;
        await fetchDashboard(true);
        notifyNavRefresh();

        if (runTestAfter) {
            await handleTestNode({
                node_id: created.node_id,
                name: created.name,
                health_status: created.health_status,
                host_key_mismatch: created.host_key_mismatch,
                last_probe_at: created.last_probe_at,
            });
        }
    } catch (err) {
        registerError.value =
            err instanceof Error ? err.message : "添加节点失败";
    } finally {
        registering.value = false;
    }
}

async function copyText(text: string): Promise<void> {
    try {
        await navigator.clipboard.writeText(text);
        copiedId.value = text;
        window.setTimeout(() => {
            if (copiedId.value === text) {
                copiedId.value = null;
            }
        }, 1500);
    } catch {
        // Clipboard access unavailable
    }
}

let pollTimer: number | null = null;

onMounted(() => {
    void fetchDashboard(false);
    pollTimer = window.setInterval(() => {
        nowTick.value = Date.now();
        void fetchDashboard(true);
    }, 5000);
});

onUnmounted(() => {
    if (pollTimer !== null) {
        window.clearInterval(pollTimer);
        pollTimer = null;
    }
});
</script>

<template>
    <div class="page">
        <header class="page-header">
            <div class="page-header-left">
                <h1>节点管理</h1>
                <span v-if="lastSyncedAt" class="muted">
                    更新于 {{ formatShortTime(lastSyncedAt) }}
                </span>
            </div>

            <div class="page-actions">
                <button
                    type="button"
                    class="btn"
                    :disabled="loading || refreshing"
                    @click="fetchDashboard(true)"
                >
                    <RefreshCw v-if="refreshing" :size="14" class="spin" />
                    <span>刷新</span>
                </button>
                <RouterLink to="/chat" class="btn">
                    <span>集群诊断</span>
                </RouterLink>
                <button
                    v-if="isAdmin"
                    type="button"
                    class="btn primary"
                    ref="registerToggle"
                    :aria-expanded="showRegisterPanel"
                    aria-controls="register-node"
                    @click="openRegisterSection"
                >
                    <span>添加节点</span>
                </button>
            </div>
        </header>

        <div v-if="errorMessage" class="alert error" role="alert">
            <AlertCircle :size="16" class="alert-icon" />
            <div class="alert-body">{{ errorMessage }}</div>
        </div>

        <div
            v-if="mismatchNodes.length > 0"
            class="alert error mismatch-banner"
            role="alert"
        >
            <ShieldAlert :size="18" class="alert-icon" />
            <div class="alert-body stack">
                <div>
                    <strong
                        >安全提醒：{{ mismatchNodes.length }} 台节点的
                        SSH 主机指纹发生变化，已暂停所有远程操作</strong
                    >
                </div>
                <div class="mismatch-desc">
                    为防止连接被劫持，这些节点已自动标为离线。请通过其他方式（如云厂商控制台）确认服务器安全后，移除旧节点并重新添加。
                </div>
                <div class="mismatch-items">
                    <div
                        v-for="item in mismatchNodes"
                        :key="item.node_id"
                        class="mismatch-chip"
                    >
                        <span class="mono">
                            <strong>{{ item.node?.name ?? "未知节点" }}</strong>
                            ({{ shortId(item.node_id) }})
                        </span>
                        <button
                            v-if="item.node"
                            type="button"
                            class="btn sm"
                            @click="loadNodeDetailModal(item.node)"
                        >
                            查看详情
                        </button>
                        <button
                            v-if="isAdmin && item.node"
                            type="button"
                            class="btn sm danger"
                            @click="openRemoveModal(item.node)"
                        >
                            移除旧节点
                        </button>
                    </div>
                </div>
            </div>
        </div>

        <section class="stats-grid" aria-label="节点统计">
            <div class="stat-card">
                <span class="stat-label">节点总数</span>
                <span class="stat-value">{{
                    overview?.total_nodes ?? "—"
                }}</span>
            </div>
            <div class="stat-card">
                <span class="stat-label">健康节点</span>
                <span class="stat-value">{{
                    overview?.healthy_nodes ?? "—"
                }}</span>
            </div>
            <div class="stat-card">
                <span class="stat-label">离线节点</span>
                <div class="stat-line">
                    <span
                        class="stat-value"
                        :class="{ 'text-red': offlineOrMismatchCount > 0 }"
                    >
                        {{ overview ? offlineOrMismatchCount : "—" }}
                    </span>
                    <span v-if="mismatchNodeIds.length" class="stat-sub"
                        >指纹异常 {{ mismatchNodeIds.length }}</span
                    >
                </div>
            </div>
            <div class="stat-card">
                <span class="stat-label">未解决故障</span>
                <div class="stat-line">
                    <span class="stat-value">{{
                        overview ? activeIncidents.length : "—"
                    }}</span>
                    <RouterLink
                        v-if="pendingApprovalCount"
                        to="/incidents"
                        class="text-action"
                    >
                        待审批 {{ pendingApprovalCount }}
                    </RouterLink>
                </div>
            </div>
        </section>

        <div
            v-if="latestTestBanner"
            class="alert"
            :class="
                isConnectionSuccess(latestTestBanner.result)
                    ? 'success'
                    : 'error'
            "
        >
            <Wifi
                v-if="isConnectionSuccess(latestTestBanner.result)"
                :size="16"
                class="alert-icon"
            />
            <WifiOff v-else :size="16" class="alert-icon" />
            <div class="alert-body row-between">
                <div>
                    <strong
                        >SSH 连通性测试结果
                        {{ latestTestBanner.nodeName }}</strong
                    >
                    <span class="muted"
                        >（{{
                            formatShortTime(latestTestBanner.testedAt)
                        }}）</span
                    >
                    <div
                        v-if="isConnectionSuccess(latestTestBanner.result)"
                        class="test-detail-line"
                    >
                        连通成功 主机名
                        <code>{{
                            connectionHostname(latestTestBanner.result)
                        }}</code>
                        系统版本
                        <code>{{
                            connectionOsVersion(latestTestBanner.result)
                        }}</code>
                    </div>
                    <div v-else class="test-detail-line">
                        无法连接：{{
                            connectionReason(latestTestBanner.result)
                        }}
                    </div>
                </div>
                <button
                    type="button"
                    class="btn sm"
                    @click="latestTestBanner = null"
                >
                    <span>关闭</span>
                </button>
            </div>
        </div>

        <section class="card flush">
            <div class="card-header">
                <h2 class="card-title">节点列表</h2>
                <div class="node-filters">
                    <div class="tab-group">
                        <button
                            type="button"
                            class="tab"
                            :class="{ active: activeTab === 'all' }"
                            :aria-pressed="activeTab === 'all'"
                            @click="activeTab = 'all'"
                        >
                            全部 {{ nodes.length }}
                        </button>
                        <button
                            type="button"
                            class="tab"
                            :class="{ active: activeTab === 'alerts' }"
                            :aria-pressed="activeTab === 'alerts'"
                            @click="activeTab = 'alerts'"
                        >
                            异常 {{ alertNodeCount }}
                        </button>
                        <button
                            type="button"
                            class="tab"
                            :class="{ active: activeTab === 'online' }"
                            :aria-pressed="activeTab === 'online'"
                            @click="activeTab = 'online'"
                        >
                            在线 {{ onlineNodeCount }}
                        </button>
                        <button
                            type="button"
                            class="tab"
                            :class="{ active: activeTab === 'unknown' }"
                            :aria-pressed="activeTab === 'unknown'"
                            @click="activeTab = 'unknown'"
                        >
                            待探测 {{ unknownNodeCount }}
                        </button>
                    </div>
                    <div class="search-box">
                        <Search :size="14" class="search-icon" />
                        <input
                            v-model="searchQuery"
                            type="search"
                            aria-label="搜索节点"
                            placeholder="节点名称、主机或 ID"
                        />
                    </div>
                </div>
            </div>

            <div class="table-wrap node-list">
                <table class="record-table" aria-label="节点列表">
                    <thead>
                        <tr>
                            <th>节点名称 / ID</th>
                            <th>SSH 地址</th>
                            <th class="record-state">状态</th>
                            <th>最近探测</th>
                            <th>未解决故障</th>
                            <th class="col-actions">操作</th>
                        </tr>
                    </thead>
                    <tbody>
                        <tr v-if="!filteredNodes.length">
                            <td colspan="6" class="table-message">
                                {{
                                    loading
                                        ? "加载中…"
                                        : !overview
                                          ? "节点数据不可用"
                                          : nodes.length
                                            ? "无匹配节点"
                                            : "暂无节点"
                                }}
                            </td>
                        </tr>
                        <tr v-for="node in filteredNodes" :key="node.node_id">
                            <td>
                                <div class="node-name-cell">
                                    <strong>{{ node.name }}</strong>
                                    <span
                                        class="mono muted node-uuid"
                                        :title="node.node_id"
                                    >
                                        {{ shortId(node.node_id) }}
                                    </span>
                                </div>
                            </td>
                            <td data-label="SSH 地址">
                                <code
                                    v-if="nodeDetails[node.node_id]"
                                    class="node-address"
                                >
                                    {{ nodeDetails[node.node_id].ssh_user }}@{{
                                        nodeDetails[node.node_id].host
                                    }}:{{ nodeDetails[node.node_id].port }}
                                </code>
                                <span v-else class="muted">
                                    {{ isAdmin ? "加载中..." : "仅管理员可见" }}
                                </span>
                            </td>
                            <td class="record-state">
                                <div class="row">
                                    <span
                                        class="badge"
                                        :class="
                                            nodeHealthMeta(
                                                node.health_status,
                                                node.host_key_mismatch,
                                            ).badgeClass
                                        "
                                    >
                                        <span
                                            class="status-dot"
                                            :class="
                                                nodeHealthMeta(
                                                    node.health_status,
                                                    node.host_key_mismatch,
                                                ).dotClass
                                            "
                                        />
                                        {{
                                            nodeHealthMeta(
                                                node.health_status,
                                                node.host_key_mismatch,
                                            ).label
                                        }}
                                    </span>
                                    <span
                                        v-if="
                                            testResults[node.node_id] &&
                                            !isConnectionSuccess(
                                                testResults[node.node_id],
                                            )
                                        "
                                        class="badge danger"
                                    >
                                        测试失败
                                    </span>
                                </div>
                            </td>
                            <td data-label="最近探测">
                                <div
                                    v-if="node.last_probe_at"
                                    class="probe-time"
                                >
                                    <div>
                                        {{
                                            formatShortTime(node.last_probe_at)
                                        }}
                                    </div>
                                    <div class="muted sub-line">
                                        {{
                                            formatRelativeTime(
                                                node.last_probe_at,
                                                nowTick,
                                            )
                                        }}
                                    </div>
                                </div>
                                <span v-else class="muted">—</span>
                            </td>
                            <td data-label="未解决故障">
                                <template
                                    v-if="
                                        (activeIncidentsByNode.get(node.node_id)
                                            ?.length ?? 0) > 0
                                    "
                                >
                                    <RouterLink
                                        :to="{
                                            path: '/incidents',
                                            query: {
                                                incident_id:
                                                    activeIncidentsByNode.get(
                                                        node.node_id,
                                                    )?.[0]?.incident_id,
                                            },
                                        }"
                                        class="text-action"
                                    >
                                        {{
                                            activeIncidentsByNode.get(
                                                node.node_id,
                                            )?.length
                                        }}
                                        项
                                    </RouterLink>
                                </template>
                                <span v-else class="muted">0</span>
                            </td>
                            <td class="col-actions">
                                <div class="row actions-right">
                                    <button
                                        v-if="isAdmin"
                                        type="button"
                                        class="text-action"
                                        :disabled="
                                            Boolean(testingNodes[node.node_id])
                                        "
                                        @click="handleTestNode(node)"
                                    >
                                        <RefreshCw
                                            v-if="testingNodes[node.node_id]"
                                            :size="12"
                                            class="spin"
                                        />
                                        <span>{{
                                            testingNodes[node.node_id]
                                                ? "测试中"
                                                : "测试连接"
                                        }}</span>
                                    </button>
                                    <button
                                        type="button"
                                        class="text-action"
                                        @click="loadNodeDetailModal(node)"
                                    >
                                        详情
                                    </button>
                                    <RouterLink
                                        :to="{
                                            path: '/manifests',
                                            query: { node_id: node.node_id },
                                        }"
                                        class="text-action"
                                    >
                                        <span>基线</span>
                                    </RouterLink>
                                    <RouterLink
                                        :to="{
                                            path: '/chat',
                                            query: { node_id: node.node_id },
                                        }"
                                        class="text-action"
                                    >
                                        <span>排障</span>
                                    </RouterLink>
                                    <button
                                        v-if="isAdmin"
                                        type="button"
                                        class="text-action danger"
                                        @click="openRemoveModal(node)"
                                    >
                                        <span>移除</span>
                                    </button>
                                </div>
                            </td>
                        </tr>
                    </tbody>
                </table>
            </div>
        </section>

        <section
            v-if="isAdmin && showRegisterPanel"
            id="register-node"
            ref="registerSectionRef"
            class="card stack"
        >
            <div class="card-header">
                <div class="card-title">
                    <span>添加节点</span>
                </div>
                <button
                    type="button"
                    class="btn sm"
                    @click="
                        showRegisterPanel = false;
                        registerToggle?.focus();
                    "
                >
                    收起
                </button>
            </div>

            <form class="stack" @submit.prevent="submitRegisterNode(false)">
                <div v-if="registerError" class="alert error">
                    <AlertCircle :size="16" class="alert-icon" />
                    <div class="alert-body">{{ registerError }}</div>
                </div>

                <div v-if="registerSuccess" class="alert success">
                    <CheckCircle :size="16" class="alert-icon" />
                    <div class="alert-body">{{ registerSuccess }}</div>
                </div>

                <div class="register-grid">
                    <div class="field">
                        <label for="reg-name">
                            节点名称 <span class="required-mark">*</span>
                        </label>
                        <input
                            id="reg-name"
                            ref="registerName"
                            v-model="registerForm.name"
                            type="text"
                            placeholder="例如 prod-web-01"
                            :disabled="registering"
                            required
                        />
                    </div>

                    <div class="field">
                        <label for="reg-host">
                            主机地址 <span class="required-mark">*</span>
                        </label>
                        <input
                            id="reg-host"
                            v-model="registerForm.host"
                            type="text"
                            placeholder="公网/内网 IP 或域名"
                            :disabled="registering"
                            required
                        />
                    </div>

                    <div class="field">
                        <label for="reg-port">SSH 端口</label>
                        <input
                            id="reg-port"
                            v-model.number="registerForm.port"
                            type="number"
                            min="1"
                            max="65535"
                            step="1"
                            :disabled="registering"
                        />
                    </div>

                    <div class="field">
                        <label for="reg-user">
                            SSH 用户名 <span class="required-mark">*</span>
                        </label>
                        <input
                            id="reg-user"
                            autocomplete="off"
                            v-model="registerForm.ssh_user"
                            type="text"
                            placeholder="例如 root 或 sysops"
                            :disabled="registering"
                            required
                        />
                    </div>
                </div>

                <div class="field">
                    <div class="row-between">
                        <label for="reg-key">
                            SSH 私钥 <span class="required-mark">*</span>
                        </label>
                        <div>
                            <input
                                ref="keyFileInputRef"
                                type="file"
                                class="hidden-file-input"
                                accept=".pem,.key,.txt,*"
                                @change="handleKeyFileSelected"
                            />
                            <button
                                type="button"
                                class="btn sm"
                                :disabled="registering"
                                @click="triggerKeyFileSelect"
                            >
                                <span>导入私钥</span>
                            </button>
                        </div>
                    </div>
                    <textarea
                        id="reg-key"
                        v-model="registerForm.private_key"
                        class="mono"
                        rows="4"
                        placeholder="-----BEGIN OPENSSH PRIVATE KEY-----&#10;...&#10;-----END OPENSSH PRIVATE KEY-----"
                        :disabled="registering"
                        required
                    />
                    <span class="hint">
                        服务端加密保存私钥和口令，添加后无法查看明文。
                    </span>
                </div>

                <div class="field passphrase-field">
                    <label for="reg-passphrase">私钥口令（可选）</label>
                    <div class="pw-wrap">
                        <input
                            id="reg-passphrase"
                            v-model="registerForm.passphrase"
                            :type="showPassphrase ? 'text' : 'password'"
                            autocomplete="new-password"
                            placeholder="私钥无加密口令时请留空"
                            :disabled="registering"
                        />
                        <button
                            type="button"
                            class="pw-toggle"
                            :aria-label="
                                showPassphrase ? '隐藏口令' : '显示口令'
                            "
                            @click="showPassphrase = !showPassphrase"
                        >
                            <EyeOff v-if="showPassphrase" :size="14" />
                            <Eye v-else :size="14" />
                        </button>
                    </div>
                </div>

                <div class="card-footer">
                    <span class="muted">
                        首次连接将信任主机指纹。指纹变更后会阻断连接，需核实后移除并重新添加节点。
                    </span>
                    <div class="row">
                        <button
                            type="button"
                            class="btn"
                            :disabled="registering"
                            @click="resetRegisterForm"
                        >
                            清空表单
                        </button>
                        <button
                            type="submit"
                            class="btn"
                            :disabled="registering"
                        >
                            <span>{{ registering ? "添加中…" : "添加" }}</span>
                        </button>
                        <button
                            type="button"
                            class="btn primary"
                            :disabled="registering"
                            @click="submitRegisterNode(true)"
                        >
                            <RefreshCw
                                v-if="registering"
                                :size="14"
                                class="spin"
                            />
                            <span>{{
                                registering ? "正在处理..." : "添加并测试连接"
                            }}</span>
                        </button>
                    </div>
                </div>
            </form>
        </section>

        <div class="grid-2">
            <section class="card flush">
                <div class="card-header">
                    <div class="card-title">
                        <span>近期故障</span>
                    </div>
                    <RouterLink to="/incidents" class="text-action">
                        查看全部
                    </RouterLink>
                </div>

                <div class="table-wrap">
                    <table class="record-table" aria-label="近期故障">
                        <thead>
                            <tr>
                                <th>节点 / 规则</th>
                                <th class="record-state">状态</th>
                                <th>最近发生</th>
                                <th class="col-actions">操作</th>
                            </tr>
                        </thead>
                        <tbody>
                            <tr v-if="!overview?.incidents.length">
                                <td colspan="4" class="table-message">
                                    {{
                                        loading
                                            ? "加载中…"
                                            : overview
                                              ? "暂无故障"
                                              : "数据不可用"
                                    }}
                                </td>
                            </tr>
                            <tr
                                v-for="inc in overview?.incidents"
                                :key="inc.incident_id"
                            >
                                <td>
                                    <div>
                                        <strong>{{
                                            nodeNameById(inc.node_id)
                                        }}</strong>
                                    </div>
                                    <div class="muted sub-line">
                                        <code v-if="inc.rule_key">{{
                                            inc.rule_key
                                        }}</code>
                                        <span v-else>主动排障事件</span>
                                        <span class="mono">&nbsp;{{
                                            shortId(inc.incident_id)
                                        }}</span>
                                    </div>
                                </td>
                                <td class="record-state">
                                    <span
                                        class="badge"
                                        :class="
                                            incidentStatusMeta(inc.status)
                                                .badgeClass
                                        "
                                    >
                                        {{
                                            incidentStatusMeta(inc.status).label
                                        }}
                                    </span>
                                </td>
                                <td data-label="最近发生">
                                    <div class="probe-time">
                                        <div v-if="inc.drift_count">
                                            连续异常 ×{{ inc.drift_count }}
                                        </div>
                                        <div class="muted sub-line">
                                            {{
                                                formatShortTime(
                                                    inc.last_seen_at ??
                                                        inc.opened_at,
                                                )
                                            }}
                                        </div>
                                    </div>
                                </td>
                                <td class="col-actions">
                                    <div class="row actions-right">
                                        <RouterLink
                                            :to="{
                                                path: '/incidents',
                                                query: {
                                                    incident_id:
                                                        inc.incident_id,
                                                },
                                            }"
                                            class="text-action"
                                        >
                                            {{
                                                inc.status === "PendingApproval"
                                                    ? "前往审批"
                                                    : inc.status === "Escalated"
                                                      ? "处理升级"
                                                      : "详情"
                                            }}
                                        </RouterLink>
                                        <RouterLink
                                            :to="{
                                                path: '/chat',
                                                query: {
                                                    incident_id:
                                                        inc.incident_id,
                                                },
                                            }"
                                            class="text-action"
                                        >
                                            对话
                                        </RouterLink>
                                    </div>
                                </td>
                            </tr>
                        </tbody>
                    </table>
                </div>
            </section>

            <section class="card flush">
                <div class="card-header">
                    <div class="card-title">
                        <span>资源观测</span>
                    </div>
                </div>

                <div class="table-wrap">
                    <table class="record-table" aria-label="资源观测">
                        <thead>
                            <tr>
                                <th>节点</th>
                                <th>指标</th>
                                <th class="record-state">观测值</th>
                                <th>观测时间</th>
                            </tr>
                        </thead>
                        <tbody>
                            <tr v-if="!overview?.resources.length">
                                <td colspan="4" class="table-message">
                                    {{
                                        loading
                                            ? "加载中…"
                                            : overview
                                              ? "暂无观测数据"
                                              : "数据不可用"
                                    }}
                                </td>
                            </tr>
                            <tr
                                v-for="(res, idx) in overview?.resources"
                                :key="`${res.node_id}-${res.metric}-${idx}`"
                            >
                                <td>
                                    <strong>{{
                                        nodeNameById(res.node_id)
                                    }}</strong>
                                </td>
                                <td data-label="指标">
                                    <code>{{ res.metric }}</code>
                                </td>
                                <td class="record-state">
                                    <div class="metric-cell">
                                        <strong
                                            >{{ res.value
                                            }}{{ res.unit }}</strong
                                        >
                                        <div
                                            v-if="
                                                resourcePercentBar(
                                                    res.metric,
                                                    res.unit,
                                                    res.value,
                                                ) !== null
                                            "
                                            class="meter-track"
                                        >
                                            <div
                                                class="meter-fill"
                                                :class="
                                                    resourceBarTone(
                                                        resourcePercentBar(
                                                            res.metric,
                                                            res.unit,
                                                            res.value,
                                                        ) ?? 0,
                                                    )
                                                "
                                                :style="{
                                                    width: `${resourcePercentBar(res.metric, res.unit, res.value) ?? 0}%`,
                                                }"
                                            />
                                        </div>
                                    </div>
                                </td>
                                <td data-label="观测时间" class="muted">
                                    {{ formatShortTime(res.observed_at) }}
                                </td>
                            </tr>
                        </tbody>
                    </table>
                </div>
            </section>
        </div>

        <!-- Node Detail Modal -->
        <div
            v-if="detailModalOpen && selectedNodeSummary"
            class="modal-backdrop"
            @click.self="closeDetailModal"
        >
            <div
                class="modal"
                role="dialog"
                aria-modal="true"
                aria-label="节点详情"
            >
                <div class="modal-header">
                    <h3>
                        <span>节点详情 {{ selectedNodeSummary.name }}</span>
                    </h3>
                    <button
                        type="button"
                        class="btn sm icon-only"
                        aria-label="关闭弹窗"
                        @click="closeDetailModal"
                    >
                        <X :size="14" />
                    </button>
                </div>

                <div class="modal-body">
                    <div v-if="detailLoading" class="loading-state">
                        <RefreshCw :size="15" class="spin" />
                        <span>正在读取节点连接配置...</span>
                    </div>

                    <div v-if="detailError" class="alert error">
                        <AlertCircle :size="15" class="alert-icon" />
                        <div class="alert-body">{{ detailError }}</div>
                    </div>

                    <div
                        v-if="
                            selectedNodeDetail?.host_key_mismatch ||
                            selectedNodeSummary.host_key_mismatch
                        "
                        class="alert error"
                    >
                        <ShieldAlert :size="16" class="alert-icon" />
                        <div class="alert-body">
                            <strong>SSH 主机指纹已变化，已停止连接：</strong
                            >确认服务器安全后，请移除此节点并重新添加。
                        </div>
                    </div>

                    <dl class="detail-grid">
                        <dt>节点 UUID</dt>
                        <dd class="row">
                            <code class="uuid-full">{{
                                selectedNodeSummary.node_id
                            }}</code>
                            <button
                                type="button"
                                class="btn sm"
                                @click="copyText(selectedNodeSummary.node_id)"
                            >
                                <Check
                                    v-if="
                                        copiedId === selectedNodeSummary.node_id
                                    "
                                    :size="12"
                                />
                                <Copy v-else :size="12" />
                                <span>{{
                                    copiedId === selectedNodeSummary.node_id
                                        ? "已复制"
                                        : "复制"
                                }}</span>
                            </button>
                        </dd>

                        <dt>健康状态</dt>
                        <dd>
                            <span
                                class="badge"
                                :class="
                                    nodeHealthMeta(
                                        selectedNodeDetail?.health_status ??
                                            selectedNodeSummary.health_status,
                                        selectedNodeDetail?.host_key_mismatch ??
                                            selectedNodeSummary.host_key_mismatch,
                                    ).badgeClass
                                "
                            >
                                {{
                                    nodeHealthMeta(
                                        selectedNodeDetail?.health_status ??
                                            selectedNodeSummary.health_status,
                                        selectedNodeDetail?.host_key_mismatch ??
                                            selectedNodeSummary.host_key_mismatch,
                                    ).label
                                }}
                            </span>
                        </dd>

                        <dt>SSH 地址</dt>
                        <dd>
                            <code v-if="selectedNodeDetail">
                                {{ selectedNodeDetail.ssh_user }}@{{
                                    selectedNodeDetail.host
                                }}:{{ selectedNodeDetail.port }}
                            </code>
                            <span v-else class="muted">无连接配置信息</span>
                        </dd>

                        <dt>最近探测</dt>
                        <dd>
                            {{
                                formatTime(
                                    selectedNodeDetail?.last_probe_at ??
                                        selectedNodeSummary.last_probe_at,
                                )
                            }}
                        </dd>
                    </dl>
                </div>

                <div class="modal-footer">
                    <RouterLink
                        :to="{
                            path: '/manifests',
                            query: { node_id: selectedNodeSummary.node_id },
                        }"
                        class="btn"
                        @click="closeDetailModal"
                    >
                        管理基线
                    </RouterLink>
                    <RouterLink
                        :to="{
                            path: '/chat',
                            query: { node_id: selectedNodeSummary.node_id },
                        }"
                        class="btn"
                        @click="closeDetailModal"
                    >
                        发起排障
                    </RouterLink>
                    <button
                        v-if="isAdmin"
                        type="button"
                        class="btn primary"
                        :disabled="
                            Boolean(testingNodes[selectedNodeSummary.node_id])
                        "
                        @click="handleTestNode(selectedNodeSummary)"
                    >
                        <RefreshCw
                            v-if="testingNodes[selectedNodeSummary.node_id]"
                            :size="13"
                            class="spin"
                        />
                        <span>测试连通性</span>
                    </button>
                    <button type="button" class="btn" @click="closeDetailModal">
                        关闭
                    </button>
                </div>
            </div>
        </div>

        <!-- Remove Node Confirmation Modal -->
        <div
            v-if="removeTarget"
            class="modal-backdrop"
            @click.self="closeRemoveModal"
        >
            <div
                class="modal"
                role="dialog"
                aria-modal="true"
                aria-label="移除受管节点"
            >
                <div class="modal-header">
                    <h3>
                        <span>确认移除受管节点</span>
                    </h3>
                    <button
                        type="button"
                        class="btn sm icon-only"
                        :disabled="removing"
                        aria-label="关闭弹窗"
                        @click="closeRemoveModal"
                    >
                        <X :size="14" />
                    </button>
                </div>

                <div class="modal-body">
                    <div v-if="removeError" class="alert error">
                        <AlertCircle :size="15" class="alert-icon" />
                        <div class="alert-body">{{ removeError }}</div>
                    </div>

                    <p>
                        确定要将节点 <strong>{{ removeTarget.name }}</strong
                        >（<code>{{ shortId(removeTarget.node_id) }}</code
                        >）从在管列表中移除吗？
                    </p>
                    <div class="alert info">
                        <Info :size="15" class="alert-icon" />
                        <div class="alert-body">
                            移除仅影响节点管理记录，不会连接目标主机。历史故障和审计记录将保留。
                        </div>
                    </div>
                </div>

                <div class="modal-footer">
                    <button
                        type="button"
                        class="btn"
                        :disabled="removing"
                        @click="closeRemoveModal"
                    >
                        取消
                    </button>
                    <button
                        type="button"
                        class="btn danger"
                        :disabled="removing"
                        @click="confirmRemoveNode"
                    >
                        <RefreshCw v-if="removing" :size="13" class="spin" />
                        <span>{{
                            removing ? "正在移除..." : "确认移除节点"
                        }}</span>
                    </button>
                </div>
            </div>
        </div>
    </div>
</template>

<style scoped>
.stat-line {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: 4px 12px;
}

.node-filters {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 10px 24px;
    max-width: 100%;
}

.text-red {
    color: var(--danger);
}

.mismatch-banner {
    padding: 14px 16px;
}

.mismatch-desc {
    font-size: var(--font-small);
    line-height: 1.55;
}

.mismatch-items {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
}

.mismatch-chip {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    max-width: 100%;
    min-width: 0;
    gap: 8px;
    color: var(--text-primary);
    overflow-wrap: anywhere;
}

.test-detail-line {
    margin-top: 3px;
    font-size: var(--font-small);
}

.search-box {
    position: relative;
    display: flex;
    align-items: center;
    width: 220px;
}

.search-box input {
    height: 32px;
    padding-left: 30px;
    font-size: var(--font-small);
}

.search-icon {
    position: absolute;
    left: 9px;
    color: #94a3b8;
    pointer-events: none;
}

.record-table code {
    background: none;
    padding: 0;
    color: inherit;
}

.node-address {
    word-break: normal;
    overflow-wrap: anywhere;
}

.node-name-cell {
    display: flex;
    flex-direction: column;
    gap: 2px;
}

.node-uuid {
    font-size: var(--font-small);
}

.sub-line {
    font-size: var(--font-small);
    margin-top: 2px;
}

.col-actions {
    text-align: right;
    white-space: nowrap;
}

.node-list {
    container: nodes / inline-size;
}

.actions-right {
    justify-content: flex-end;
    flex-wrap: nowrap;
    gap: 14px;
}

.register-grid {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 12px;
}

.hidden-file-input {
    display: none;
}

.passphrase-field {
    max-width: 420px;
}

.pw-wrap {
    position: relative;
    display: flex;
    align-items: center;
}

.pw-wrap input {
    padding-right: 36px;
}

.pw-toggle {
    position: absolute;
    right: 5px;
    width: 26px;
    height: 26px;
    border: none;
    background: transparent;
    color: var(--text-muted);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
}

.pw-toggle:hover {
    background: var(--bg-muted);
    color: var(--text-primary);
}

.metric-cell {
    display: flex;
    align-items: center;
    gap: 10px;
}

.meter-track {
    width: 84px;
    height: 6px;
    background: var(--border-default);
    overflow: hidden;
    flex-shrink: 0;
}

.meter-fill {
    height: 100%;
    transition: width 0.25s ease;
}

.meter-fill.ok {
    background: var(--text-muted);
}

.meter-fill.warning {
    background: var(--warning);
}

.meter-fill.danger {
    background: var(--danger);
}

.detail-grid {
    display: grid;
    grid-template-columns: 110px minmax(0, 1fr);
    gap: 10px 14px;
    margin: 0;
    align-items: center;
}

.detail-grid dt {
    font-size: var(--font-small);
    font-weight: 600;
    color: var(--text-muted);
}

.detail-grid dd {
    margin: 0;
    min-width: 0;
    overflow-wrap: anywhere;
}

.uuid-full {
    word-break: break-all;
}

@media (max-width: 1020px) {
    .register-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
    }
}

@media (min-width: 761px) {
    @container nodes (max-width: 840px) {
        .record-table th,
        .record-table td {
            padding-inline: 8px;
        }

        .col-actions {
            width: 150px;
        }

        .actions-right {
            flex-wrap: wrap;
            gap: 2px 14px;
        }
    }
}

@media (max-width: 760px) {
    .record-table .actions-right {
        justify-content: flex-start;
        flex-wrap: wrap;
        gap: 4px 16px;
    }

    .actions-right .text-action {
        min-height: 32px;
    }

    .node-name-cell,
    .probe-time {
        flex-flow: row wrap;
        display: flex;
        align-items: baseline;
        gap: 0 10px;
    }

    .probe-time .sub-line {
        margin-top: 0;
    }
}

@media (max-width: 640px) {
    .register-grid {
        grid-template-columns: 1fr;
    }

    .node-filters,
    .search-box {
        width: 100%;
    }
}
</style>
