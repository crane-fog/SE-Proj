<script setup lang="ts">
import { ref, watch } from "vue";
import { RefreshCw, X } from "lucide-vue-next";
import { get } from "../api/client";
import type {
    ManifestDetail, ManifestProbeSummary, ManifestProbeDetail,
    ManifestProbePage, ManifestVersionPage, ManifestVersionSummary, ManifestVersionDetail,
} from "../api/models";
import { formatTime } from "../utils/format";
import ManifestObservations from "./ManifestObservations.vue";

const props = defineProps<{
    manifest: ManifestDetail;
    kind: "probes" | "versions";
    nodeName: string;
    now: number;
    dirty: boolean;
}>();
const emit = defineEmits<{ loadReport: [id: string] }>();

const purposes = {
    DryRun: "试运行", Periodic: "周期巡检", PreCheck: "修复前预检",
    Verify: "修复后复检", Manual: "手动探测",
};
const purpose = ref("");
const result = ref("");
const version = ref<number | "">("");
const probes = ref<ManifestProbeSummary[]>([]);
const versions = ref<ManifestVersionSummary[]>([]);
const nextCursor = ref<string>();
const loading = ref(false);
const error = ref("");
const detailDialog = ref<HTMLDialogElement>();
const probe = ref<ManifestProbeDetail>();
const snapshot = ref<ManifestVersionDetail>();
const detailError = ref("");
let listSequence = 0;
let detailSequence = 0;

function outcome(item: ManifestProbeSummary) {
    if (item.status === "Timeout") return { label: "探测超时", badge: "danger" };
    if (item.status === "Failed") return { label: "探测失败", badge: "danger" };
    return item.is_converged
        ? { label: "正常", badge: "success" }
        : { label: "存在漂移", badge: "warning" };
}

function duration(item: ManifestProbeSummary) {
    if (item.finished_at == null) return "—";
    const ms = item.finished_at - item.started_at;
    return ms < 1000 ? ms + " ms" : (ms / 1000).toFixed(2) + " s";
}

async function load(cursor?: string) {
    const seq = ++listSequence;
    loading.value = true;
    error.value = "";
    if (!cursor) {
        probes.value = [];
        versions.value = [];
        nextCursor.value = undefined;
    }
    const query = { manifest_id: props.manifest.manifest_id, cursor, limit: 20 };
    try {
        if (props.kind === "probes") {
            const page = await get<ManifestProbePage>("/manifests/probes", {
                ...query, purpose: purpose.value, version: version.value,
                status: ["Failed", "Timeout"].includes(result.value) ? result.value : undefined,
                is_converged: result.value === "ok" ? true : result.value === "drift" ? false : undefined,
            });
            if (seq !== listSequence) return;
            probes.value.push(...page.items);
            nextCursor.value = page.next_cursor;
        } else {
            const page = await get<ManifestVersionPage>("/manifests/versions", query);
            if (seq !== listSequence) return;
            versions.value.push(...page.items);
            nextCursor.value = page.next_cursor;
        }
    } catch (e) {
        if (seq === listSequence) error.value = e instanceof Error ? e.message : "加载历史失败";
    } finally {
        if (seq === listSequence) loading.value = false;
    }
}

watch([purpose, result, version, () => props.manifest.revision], () => void load(), { immediate: true });

async function showDetail(item: ManifestProbeSummary | ManifestVersionSummary) {
    const seq = ++detailSequence;
    detailError.value = "";
    probe.value = undefined;
    snapshot.value = undefined;
    detailDialog.value?.showModal();
    try {
        if ("probe_id" in item) {
            const data = await get<ManifestProbeDetail>("/manifests/probes/detail", { probe_id: item.probe_id });
            if (seq === detailSequence) probe.value = data;
        } else {
            const data = await get<ManifestVersionDetail>("/manifests/versions/detail", {
                manifest_id: item.manifest_id, version: item.version,
            });
            if (seq === detailSequence) snapshot.value = data;
        }
    } catch (e) {
        if (seq === detailSequence) detailError.value = e instanceof Error ? e.message : "无法加载详情";
    }
}
</script>

<template>
    <section class="card flush">
        <div class="card-header">
            <h2 class="card-title">{{ manifest.name }} {{ kind === "probes" ? "探测历史" : "版本历史" }}</h2>
            <div class="row filters">
                <template v-if="kind === 'probes'">
                    <select v-model="purpose" aria-label="探测类型">
                        <option value="">全部类型</option>
                        <option v-for="(label, key) in purposes" :key="key" :value="key">{{ label }}</option>
                    </select>
                    <select v-model="result" aria-label="探测结果">
                        <option value="">全部结果</option>
                        <option value="ok">正常</option>
                        <option value="drift">存在漂移</option>
                        <option value="Failed">探测失败</option>
                        <option value="Timeout">探测超时</option>
                    </select>
                    <input v-model.number.lazy="version" type="number" min="1" :max="manifest.version"
                        placeholder="全部版本" aria-label="基线版本号" />
                </template>
                <button type="button" class="btn sm" :disabled="loading" @click="load()">
                    <RefreshCw :size="13" :class="{ spin: loading }" />刷新历史
                </button>
            </div>
        </div>
        <div v-if="error" role="alert" class="alert error">{{ error }}</div>
        <div class="table-wrap">
            <table v-if="kind === 'probes'" class="record-table" aria-label="探测历史">
                <thead><tr>
                    <th>探测时间</th><th>类型</th><th>基线版本</th><th class="record-state">结果</th>
                    <th>漂移 / 已观测</th><th>耗时</th>
                </tr></thead>
                <tbody>
                    <tr v-for="p in probes" :key="p.probe_id" class="selectable" @click="showDetail(p)">
                        <td><button type="button" class="text-action" @click.stop="showDetail(p)">{{ formatTime(p.started_at) }}</button></td>
                        <td data-label="类型">{{ purposes[p.purpose] }}</td>
                        <td data-label="基线版本">v{{ p.manifest_version }}</td>
                        <td class="record-state"><span class="badge" :class="outcome(p).badge">{{ outcome(p).label }}</span></td>
                        <td data-label="漂移 / 已观测">{{ p.rule_count ? p.drift_count + ' / ' + p.rule_count : '—' }}</td>
                        <td data-label="耗时">{{ duration(p) }}</td>
                    </tr>
                </tbody>
            </table>
            <table v-else class="record-table" aria-label="版本历史">
                <thead><tr><th>版本</th><th>保存时间</th><th>基线名称</th><th>巡检间隔</th></tr></thead>
                <tbody>
                    <tr v-for="v in versions" :key="v.version" class="selectable" @click="showDetail(v)">
                        <td><button type="button" class="text-action" @click.stop="showDetail(v)">查看 v{{ v.version }}</button>
                            <span v-if="v.version === manifest.version" class="badge info">当前版本</span>
                        </td>
                        <td data-label="保存时间">{{ formatTime(v.created_at) }}</td>
                        <td data-label="基线名称">{{ v.name }}</td>
                        <td data-label="巡检间隔">{{ v.interval_sec }} 秒</td>
                    </tr>
                </tbody>
            </table>
        </div>
        <div v-if="!error && !loading && !probes.length && !versions.length" class="history-footer muted">
            {{ kind === "probes" ? "暂无符合条件的探测记录" : "暂无版本记录" }}
        </div>
        <div v-if="loading || nextCursor" class="history-footer">
            <button class="btn sm" type="button" :disabled="loading" @click="load(nextCursor)">
                {{ loading ? "加载中…" : "加载更多" }}
            </button>
        </div>
    </section>

    <dialog ref="detailDialog" class="modal" aria-labelledby="history-title">
        <div class="modal-header">
            <h3 id="history-title">{{ kind === "probes" ? "探测详情" : "版本详情" }}</h3>
            <button type="button" class="btn sm" aria-label="关闭详情" @click="detailDialog?.close()"><X :size="16" /></button>
        </div>
        <div class="modal-body stack">
            <div v-if="detailError" class="alert error" role="alert">{{ detailError }}</div>
            <template v-else-if="probe">
                <div class="row">
                    <strong>{{ probe.name }} v{{ probe.manifest_version }}</strong>
                    <span>{{ purposes[probe.purpose] }}</span>
                    <span class="badge" :class="outcome(probe).badge">{{ outcome(probe).label }}</span>
                </div>
                <div class="row muted"><span>{{ nodeName }}</span><span>{{ formatTime(probe.started_at) }}</span><span>耗时 {{ duration(probe) }}</span></div>
                <div v-if="probe.error" class="alert error">{{ probe.error }}</div>
                <div v-if="probe.purpose === 'DryRun' && probe.valid_until" class="row">
                    <span>{{ probe.valid_until <= now ? "已过期" : "有效至" }} {{ formatTime(probe.valid_until) }}</span>
                    <button v-if="!dirty && manifest.status === 'Draft' && probe.manifest_version === manifest.version
                        && probe.status === 'Succeeded' && probe.valid_until > now"
                        class="btn sm primary" type="button" @click="emit('loadReport', probe.probe_id)">载入试运行报告</button>
                </div>
                <ManifestObservations :observations="probe.observations" />
            </template>
            <template v-else-if="snapshot">
                <strong>{{ snapshot.name }} v{{ snapshot.version }}</strong>
                <div class="row muted"><span>{{ formatTime(snapshot.created_at) }} 保存</span><span>每 {{ snapshot.interval_sec }} 秒巡检</span></div>
                <div>运维意图 {{ snapshot.ops_intent || "未填写" }}</div>
                <pre>{{ snapshot.yaml_content }}</pre>
            </template>
            <span v-else class="muted">正在加载详情…</span>
        </div>
    </dialog>
</template>

<style scoped>
.filters select, .filters input { width: auto; height: 30px; font-size: var(--font-small); }
.filters input { width: 106px; }
.selectable { cursor: pointer; }
.selectable:hover { background: var(--accent-soft); }
.history-footer { text-align: center; padding: 16px; }
dialog.modal { width: min(720px, 94vw); max-width: 94vw; padding: 0; color: var(--text-primary); }
dialog:not([open]) { display: none; }
dialog::backdrop { background: rgb(11 21 38 / 38%); }
.modal-body, td { overflow-wrap: anywhere; }
.modal-body > * { flex-shrink: 0; }
pre { margin: 0; padding: 14px; background: var(--bg-subtle); white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
