<script setup lang="ts">
import type { RuleObservation } from "../api/models";
import { formatJsonValue } from "../utils/format";

defineProps<{ observations: RuleObservation[] }>();

function formatObserved(value: unknown): string {
    if (typeof value !== "object" || value === null || Array.isArray(value))
        return formatJsonValue(value);
    const v = value as Record<string, unknown>;
    if ("reachable" in v)
        return [
            v.host + ":" + v.port,
            v.reachable ? "TCP 可达" : "TCP 不可达",
        ].join("\n");
    if ("status" in v) return [v.status, v.health].filter(Boolean).join(" ");
    if ("days_remaining" in v) return "剩余 " + v.days_remaining + " 天";
    if ("min_days_remaining" in v)
        return "至少 " + v.min_days_remaining + " 天";
    const metrics: string[] = [];
    if ("disk_percent" in v) metrics.push("磁盘 " + v.disk_percent + "%");
    if ("max_disk_percent" in v)
        metrics.push("磁盘 ≤ " + v.max_disk_percent + "%");
    if ("mem_percent" in v) metrics.push("内存 " + v.mem_percent + "%");
    if ("max_mem_percent" in v)
        metrics.push("内存 ≤ " + v.max_mem_percent + "%");
    return metrics.length ? metrics.join("\n") : formatJsonValue(value);
}
</script>

<template>
    <div
        v-if="observations.length > 0"
        class="report-table"
    >
        <article
            v-for="obs in observations"
            :key="obs.rule_key"
            class="observation"
        >
            <div class="row-between">
                <code>{{ obs.rule_key }}</code>
                <span
                    class="badge"
                    :class="
                        obs.drifted ? 'danger' : 'success'
                    "
                >
                    {{ obs.drifted ? "异常" : "正常" }}
                </span>
            </div>
            <div class="values">
                <div :title="formatJsonValue(obs.expected)">
                    <small>期望</small
                    >{{ formatObserved(obs.expected) }}
                </div>
                <div
                    :title="formatJsonValue(obs.actual)"
                    :class="{
                        'drifted-actual': obs.drifted,
                    }"
                >
                    <small>实测</small
                    >{{ formatObserved(obs.actual) }}
                </div>
            </div>
        </article>
    </div>
</template>

<style scoped>
.observation {
    padding: 10px 12px;
}
.observation + .observation {
    border-top: 1px solid var(--border-default);
}
.values {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px;
    margin-top: 6px;
}
.values > div {
    white-space: pre-line;
    overflow-wrap: anywhere;
    font-size: var(--font-small);
    line-height: 1.6;
}
.values small {
    display: block;
    color: var(--text-muted);
    font-size: var(--font-small);
}
.report-table {
    border: 1px solid var(--border-default);
}

.drifted-actual {
    background: var(--danger-soft);
    color: var(--danger-text);
    font-weight: 600;
}
.observation code { overflow-wrap: anywhere; }
</style>
