import { reactive } from 'vue';
import { del, get, post } from '../api/client';
import type { CreateSessionRequest, SessionUser } from '../api/models';

interface AuthState {
  user: SessionUser | null;
  checked: boolean;
  loading: boolean;
}

export const authState = reactive<AuthState>({
  user: null,
  checked: false,
  loading: false,
});

let pendingSessionCheck: Promise<SessionUser | null> | null = null;

export async function fetchSession(force = false): Promise<SessionUser | null> {
  if (!force && authState.checked) {
    return authState.user;
  }
  if (pendingSessionCheck) {
    return pendingSessionCheck;
  }

  authState.loading = true;
  pendingSessionCheck = get<SessionUser>('/session')
    .then((user) => {
      authState.user = user;
      authState.checked = true;
      return user;
    })
    .catch(() => {
      authState.user = null;
      authState.checked = true;
      return null;
    })
    .finally(() => {
      authState.loading = false;
      pendingSessionCheck = null;
    });

  return pendingSessionCheck;
}

export async function loginSession(
  credentials: CreateSessionRequest,
): Promise<SessionUser> {
  const user = await post<SessionUser>('/session', credentials);
  authState.user = user;
  authState.checked = true;
  return user;
}

export async function logoutSession(): Promise<void> {
  try {
    await del('/session');
  } finally {
    authState.user = null;
    authState.checked = true;
  }
}

export function clearSessionState(): void {
  authState.user = null;
  authState.checked = true;
}
