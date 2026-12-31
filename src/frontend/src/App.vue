<script setup lang="ts">
import { onMounted, ref } from "vue";
import { SquareTerminal } from "lucide-vue-next";

const state = ref<"checking" | "online" | "offline">("checking");
const labels = { checking: "正在连接", online: "控制面已就绪", offline: "控制面不可用" };

async function check() {
  state.value = "checking";
  try {
    const response = await fetch("/healthz", { signal: AbortSignal.timeout(5000) });
    state.value = response.status === 204 ? "online" : "offline";
  } catch {
    state.value = "offline";
  }
}

onMounted(check);
</script>

<template>
  <main>
    <SquareTerminal :size="48" color="#0064d9" aria-hidden="true" />
    <h1>Simple Ops</h1>
    <p role="status" :class="state">{{ labels[state] }}</p>
    <button v-if="state === 'offline'" @click="check">重新连接</button>
  </main>
</template>

<style>
body { margin: 0; background: #f5f8fc; color: #16263d; font-family: system-ui, sans-serif; }
main { min-height: 100svh; display: grid; place-items: center; align-content: center; }
h1 { margin: 16px 0 0; letter-spacing: -0.04em; }
p { color: #53647a; }
p::before { content: ""; display: inline-block; width: 8px; height: 8px; border-radius: 50%; background: currentColor; margin-right: 8px; }
.online { color: #087654; }
.offline { color: #b43127; }
button { cursor: pointer; border: 0; border-radius: 6px; padding: 8px 16px; background: #0064d9; color: white; }
</style>
