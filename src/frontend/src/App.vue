<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { RouterLink, RouterView, useRoute, useRouter } from 'vue-router';
import {
  BookOpen,
  FileCode,
  LayoutDashboard,
  LogOut,
  Menu,
  MessageSquare,
  Settings,
  ShieldAlert,
  User,
  X,
} from 'lucide-vue-next';
import { get } from './api/client';
import type { Overview } from './api/models';
import { authState, logoutSession } from './stores/auth';
import { toStringList } from './utils/format';

const route = useRoute();
const router = useRouter();

const mobileMenuOpen = ref(false);
const menuToggle = ref<HTMLButtonElement | null>(null);
const menuClose = ref<HTMLButtonElement | null>(null);
const mobileViewport = window.matchMedia('(max-width: 900px)');
const loggingOut = ref(false);

const navCounts = ref<{
  totalNodes: number | null;
  activeIncidents: number | null;
  mismatchCount: number;
}>({
  totalNodes: null,
  activeIncidents: null,
  mismatchCount: 0,
});

const isPublicRoute = computed(() => Boolean(route.meta.public));

let navPollTimer: number | null = null;

async function refreshNavCounts(): Promise<void> {
  if (!authState.user || isPublicRoute.value) {
    return;
  }
  try {
    const overview = await get<Overview>('/overview');
    const activeIncidents = (overview.incidents ?? []).filter(
      (inc) => inc.status !== 'Resolved',
    ).length;
    const mismatchIds = toStringList(overview.host_key_mismatch_node_ids);
    navCounts.value = {
      totalNodes: overview.total_nodes,
      activeIncidents,
      mismatchCount: mismatchIds.length,
    };
  } catch {
    // Keep last known sidebar badges silently on transient polling error
  }
}

function stopNavPolling(): void {
  if (navPollTimer !== null) {
    window.clearInterval(navPollTimer);
    navPollTimer = null;
  }
}

function startNavPolling(): void {
  stopNavPolling();
  if (!authState.user || isPublicRoute.value) {
    return;
  }
  void refreshNavCounts();
  navPollTimer = window.setInterval(() => {
    void refreshNavCounts();
  }, 15000);
}

function handleExternalNavRefresh(): void {
  void refreshNavCounts();
}

async function handleLogout(): Promise<void> {
  if (loggingOut.value) return;
  loggingOut.value = true;
  try {
    await logoutSession();
  } finally {
    loggingOut.value = false;
    mobileMenuOpen.value = false;
    navCounts.value = { totalNodes: null, activeIncidents: null, mismatchCount: 0 };
    stopNavPolling();
    await router.replace('/login');
  }
}

watch(
  () => [authState.user?.user_id, isPublicRoute.value] as const,
  ([userId, isPub]) => {
    if (userId && !isPub) {
      startNavPolling();
    } else {
      stopNavPolling();
    }
  },
  { immediate: true },
);

function closeMobileMenu(): void {
  mobileMenuOpen.value = false;
}

watch(mobileMenuOpen, (open) => {
  const target = open ? menuClose : menuToggle;
  target.value?.focus({ preventScroll: true });
}, { flush: 'post' });

onMounted(() => {
  mobileViewport.addEventListener('change', closeMobileMenu);
  window.addEventListener('nav:refresh', handleExternalNavRefresh);
});

onUnmounted(() => {
  mobileViewport.removeEventListener('change', closeMobileMenu);
  stopNavPolling();
  window.removeEventListener('nav:refresh', handleExternalNavRefresh);
});
</script>

<template>
  <RouterView v-if="isPublicRoute" />

  <div v-else class="app-shell">
    <div
      v-if="mobileMenuOpen"
      class="sidebar-overlay"
      @click="closeMobileMenu"
    />

    <aside id="navigation" class="sidebar" :class="{ open: mobileMenuOpen }" @keydown.esc="closeMobileMenu">
      <button
        ref="menuClose"
        class="mobile-close-btn"
        type="button"
        aria-label="关闭导航"
        @click="closeMobileMenu"
      >
        <X :size="18" />
      </button>

      <nav class="nav-list" aria-label="主导航" @click="closeMobileMenu">
        <RouterLink
          to="/overview"
          class="nav-item"
          active-class="active"
        >
          <span class="nav-item-main">
            <LayoutDashboard :size="16" />
            <span>节点管理</span>
          </span>
          <span
            v-if="navCounts.totalNodes !== null"
            class="nav-badge"
            :class="{ danger: navCounts.mismatchCount > 0 }"
          >
            {{ navCounts.totalNodes }}
          </span>
        </RouterLink>

        <RouterLink
          to="/manifests"
          class="nav-item"
          active-class="active"
        >
          <span class="nav-item-main">
            <FileCode :size="16" />
            <span>基线管理</span>
          </span>
        </RouterLink>

        <RouterLink
          to="/incidents"
          class="nav-item"
          active-class="active"
        >
          <span class="nav-item-main">
            <ShieldAlert :size="16" />
            <span>故障与审批</span>
          </span>
          <span
            v-if="navCounts.activeIncidents !== null && navCounts.activeIncidents > 0"
            class="nav-badge danger"
          >
            {{ navCounts.activeIncidents }}
          </span>
        </RouterLink>

        <RouterLink
          to="/chat"
          class="nav-item"
          active-class="active"
        >
          <span class="nav-item-main">
            <MessageSquare :size="16" />
            <span>排障对话</span>
          </span>
        </RouterLink>

        <RouterLink
          to="/memories"
          class="nav-item"
          active-class="active"
        >
          <span class="nav-item-main">
            <BookOpen :size="16" />
            <span>记忆管理</span>
          </span>
        </RouterLink>

        <div class="nav-divider" />

        <RouterLink
          to="/settings"
          class="nav-item"
          active-class="active"
        >
          <span class="nav-item-main">
            <Settings :size="16" />
            <span>系统设置</span>
          </span>
        </RouterLink>
      </nav>

      <div class="sidebar-footer">
        <RouterLink
          v-if="navCounts.mismatchCount > 0"
          to="/overview"
          class="mismatch-pill"
          @click="closeMobileMenu"
        >
          <ShieldAlert :size="14" />
          <span>{{ navCounts.mismatchCount }} 台节点指纹告警</span>
        </RouterLink>

        <div v-if="authState.user" class="user-card">
          <div class="user-avatar">
            <User :size="15" />
          </div>
          <div class="user-meta">
            <span class="user-name">{{ authState.user.username }}</span>
            <span class="user-role">{{ authState.user.role === 'Admin' ? '管理员' : authState.user.role }}</span>
          </div>
          <button
            type="button"
            class="logout-btn"
            :disabled="loggingOut"
            title="退出登录"
            aria-label="退出登录"
            @click="handleLogout"
          >
            <LogOut :size="15" />
          </button>
        </div>
      </div>
    </aside>

    <main class="content" :inert="mobileMenuOpen">
      <button
        type="button"
        ref="menuToggle"
        class="menu-toggle-btn"
        aria-label="打开导航"
        aria-controls="navigation"
        :aria-expanded="mobileMenuOpen"
        @click="mobileMenuOpen = true"
      >
        <Menu :size="19" />
      </button>
      <RouterView />
    </main>
  </div>
</template>

<style scoped>
.app-shell {
  --top-offset: 16px;
  display: flex;
  min-height: 100vh;
  width: 100%;
  background: var(--bg-canvas);
}

.sidebar {
  width: 208px;
  flex-shrink: 0;
  background: var(--bg-sidebar);
  color: var(--text-secondary);
  display: flex;
  flex-direction: column;
  position: sticky;
  top: 0;
  height: 100vh;
  height: 100dvh;
  border-right: 1px solid var(--border-default);
  z-index: 40;
}

.mobile-close-btn {
  display: none;
  align-self: flex-end;
  margin: 10px 10px 0;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  background: transparent;
  border: none;
  color: var(--text-muted);
  cursor: pointer;
  padding: 4px;
}

.mobile-close-btn:hover {
  background: var(--accent-soft);
  color: var(--accent);
}

.nav-list {
  padding: calc(12px + var(--top-offset)) 0 12px;
  display: flex;
  flex-direction: column;
  gap: 0;
  flex: 1;
  overflow-y: auto;
}

.nav-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  position: relative;
  min-height: 42px;
  padding: 9px 20px;
  color: var(--text-secondary);
  font-size: 14px;
  font-weight: 400;
  text-decoration: none;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.nav-item:hover {
  background: var(--bg-sidebar-hover);
  color: var(--accent);
  text-decoration: none;
}

.nav-item.active {
  background: var(--accent-soft);
  color: var(--accent-hover);
  font-weight: 600;
}

.nav-item.active::before {
  content: "";
  position: absolute;
  left: 0;
  width: 3px;
  height: 100%;
  background: var(--accent);
}

.nav-item-main {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}

.nav-badge {
  color: var(--text-muted);
  font-size: var(--font-small);
  font-variant-numeric: tabular-nums;
}

.nav-item .nav-badge.danger {
  color: var(--danger-text);
  font-weight: 600;
}

.nav-divider {
  height: 1px;
  background: var(--border-default);
  margin: 8px 16px;
}

.sidebar-footer {
  padding: 8px 10px;
  border-top: 1px solid var(--border-default);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.mismatch-pill {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 7px 10px;
  background: var(--danger-soft);
  border: 1px solid rgba(248, 113, 113, 0.35);
  color: var(--danger-text);
  font-size: var(--font-small);
  font-weight: 600;
  text-decoration: none;
}

.mismatch-pill:hover {
  background: var(--danger-border);
  text-decoration: none;
}

.user-card {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 8px 10px;
  background: var(--bg-surface);
}

.user-avatar {
  width: 30px;
  height: 30px;
  background: var(--bg-muted);
  color: var(--text-secondary);
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.user-meta {
  display: flex;
  flex-direction: column;
  min-width: 0;
  flex: 1;
}

.user-name {
  font-size: var(--font-small);
  font-weight: 600;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.user-role {
  font-size: var(--font-small);
  color: var(--text-muted);
}

.logout-btn {
  background: transparent;
  border: 1px solid transparent;
  color: var(--text-muted);
  width: 28px;
  height: 28px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.logout-btn:hover:not(:disabled) {
  background: rgba(239, 68, 68, 0.16);
  color: var(--danger-text);
}

.logout-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.menu-toggle-btn {
  display: none;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  border: 1px solid var(--border-default);
  color: var(--text-primary);
  background: var(--bg-subtle);
  cursor: pointer;
}

.content {
  position: relative;
  flex: 1;
  padding: calc(20px + var(--top-offset)) 24px 32px;
  width: 100%;
  min-width: 0;
}

.content:has(> .chat-page) {
  display: flex;
  flex-direction: column;
  min-height: 100dvh;
}

@media (min-width: 961px) {
  .content:has(> .chat-page) {
    height: 100dvh;
  }
}

.sidebar-overlay {
  display: none;
}

@media (max-width: 900px) {
  .app-shell {
    --top-offset: 8px;
  }

  .sidebar {
    position: fixed;
    left: 0;
    top: 0;
    bottom: 0;
    display: none;
  }

  .sidebar.open {
    display: flex;
    box-shadow: var(--shadow-lg);
  }

  .mobile-close-btn {
    display: inline-flex;
  }

  .menu-toggle-btn {
    display: inline-flex;
    position: absolute;
    top: calc(14px + var(--top-offset));
    left: 14px;
    z-index: 1;
  }

  .content :deep(.page-header) {
    align-items: flex-start;
  }

  .content :deep(.page-header > :first-child) {
    padding-left: 46px;
    min-height: 36px;
    max-width: 100%;
  }

  .sidebar-overlay {
    display: block;
    position: fixed;
    inset: 0;
    background: rgba(15, 23, 42, 0.55);
    z-index: 35;
  }

  .content {
    padding: calc(14px + var(--top-offset)) 14px 24px;
  }
}
</style>
