<script setup lang="ts">
import { ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { AlertCircle, Eye, EyeOff, RefreshCw } from 'lucide-vue-next';
import { loginSession } from '../stores/auth';

const route = useRoute();
const router = useRouter();

const username = ref('admin');
const password = ref('');
const showPassword = ref(false);
const submitting = ref(false);
const errorMessage = ref('');

function resolveRedirect(): string {
  const raw = route.query.redirect;
  if (
    typeof raw === 'string' &&
    raw.startsWith('/') &&
    !raw.startsWith('//') &&
    !raw.startsWith('/login')
  ) {
    return raw;
  }
  return '/overview';
}

function fillDefaultUsername(): void {
  username.value = 'admin';
  errorMessage.value = '';
}

async function handleSubmit(): Promise<void> {
  const trimmedUser = username.value.trim();
  if (!trimmedUser) {
    errorMessage.value = '请输入用户名';
    return;
  }
  if (!password.value) {
    errorMessage.value = '请输入登录密码';
    return;
  }

  submitting.value = true;
  errorMessage.value = '';
  try {
    await loginSession({
      username: trimmedUser,
      password: password.value,
    });
    await router.replace(resolveRedirect());
  } catch (err) {
    errorMessage.value =
      err instanceof Error ? err.message : '登录失败，请检查账号或密码';
  } finally {
    submitting.value = false;
  }
}
</script>

<template>
  <div class="login-shell">
    <section class="form-panel">
      <div class="login-card">
        <h1>管理员登录</h1>

        <div v-if="errorMessage" class="alert error" role="alert">
          <AlertCircle :size="16" class="alert-icon" />
          <div class="alert-body">{{ errorMessage }}</div>
        </div>

        <form class="login-form" @submit.prevent="handleSubmit">
          <div class="field">
            <div class="label-row">
              <label for="login-username">用户名</label>
              <button
                v-if="username !== 'admin'"
                type="button"
                class="quick-link"
                @click="fillDefaultUsername"
              >
                使用默认账号
              </button>
            </div>
            <div class="input-with-icon">
              <input
                id="login-username"
                v-model="username"
                type="text"
                autocomplete="username"
                placeholder="请输入用户名（默认 admin）"
                :disabled="submitting"
                required
              />
            </div>
          </div>

          <div class="field">
            <label for="login-password">密码</label>
            <div class="input-with-icon">
              <input
                id="login-password"
                v-model="password"
                :type="showPassword ? 'text' : 'password'"
                autocomplete="current-password"
                placeholder="请输入管理员密码"
                :disabled="submitting"
                required
              />
              <button
                type="button"
                class="toggle-pw-btn"
                :aria-label="showPassword ? '隐藏密码' : '显示密码'"
                @click="showPassword = !showPassword"
              >
                <EyeOff v-if="showPassword" :size="15" />
                <Eye v-else :size="15" />
              </button>
            </div>
          </div>

          <button
            type="submit"
            class="btn primary submit-btn"
            :disabled="submitting"
          >
            <RefreshCw v-if="submitting" :size="15" class="spin" />
            <span>{{ submitting ? '登录中…' : '登录' }}</span>
          </button>
        </form>

        <div class="login-hint">
          随机密码仅在首次启动的终端显示。
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.login-shell {
  min-height: 100vh;
  min-height: 100dvh;
  display: grid;
  place-items: center;
  padding: 20px;
  background: var(--bg-canvas);
}

.form-panel {
  width: min(100%, 400px);
  min-width: 0;
}

.login-card {
  width: 100%;
  background: var(--bg-surface);
  border: 1px solid var(--border-default);
  padding: 30px clamp(18px, 5vw, 30px);
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.login-card h1 {
  font-size: var(--font-page);
}

.login-form {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.label-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.label-row label {
  font-size: var(--font-body);
  color: var(--text-secondary);
}

.quick-link {
  background: transparent;
  border: none;
  padding: 0;
  font-size: var(--font-small);
  color: var(--accent);
  cursor: pointer;
  font-family: inherit;
}

.quick-link:hover {
  text-decoration: underline;
}

.input-with-icon {
  position: relative;
  display: flex;
  align-items: center;
}

.input-with-icon input {
  padding-right: 36px;
  height: 40px;
}

.toggle-pw-btn {
  position: absolute;
  right: 6px;
  width: 28px;
  height: 28px;
  border: none;
  background: transparent;
  color: var(--text-muted);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}

.toggle-pw-btn:hover {
  background: var(--bg-muted);
  color: var(--text-primary);
}

.submit-btn {
  width: 100%;
  height: 40px;
  font-size: 14px;
  font-weight: 600;
  margin-top: 4px;
}

.login-hint {
  font-size: var(--font-small);
  line-height: 1.6;
  color: var(--text-muted);
  border-top: 1px solid var(--border-default);
  padding-top: 16px;
}

</style>
