import type { ValidationIssue } from './models';

export class ApiError extends Error {
  readonly code: number;
  readonly reason?: string;
  readonly issues?: ValidationIssue[];

  constructor(
    message: string,
    code: number,
    reason?: string,
    issues?: ValidationIssue[],
  ) {
    super(message);
    this.name = 'ApiError';
    this.code = code;
    this.reason = reason;
    this.issues = issues;
  }
}

export function isApiError(error: unknown): error is ApiError {
  return error instanceof ApiError;
}

type UnauthorizedHandler = (error: ApiError) => void | Promise<void>;

let unauthorizedHandler: UnauthorizedHandler | null = null;

export function setUnauthorizedHandler(handler: UnauthorizedHandler | null): void {
  unauthorizedHandler = handler;
}

interface ApiEnvelope<T> {
  code: number;
  data: T;
}

interface ErrorDataShape {
  message?: string;
  reason?: string;
  issues?: ValidationIssue[];
}

function normalizePath(path: string): string {
  if (path.startsWith('/api/v1/')) {
    return path;
  }
  if (path === '/api/v1') {
    return path;
  }
  return `/api/v1${path.startsWith('/') ? path : `/${path}`}`;
}

function buildUrl(path: string, query?: Record<string, unknown>): string {
  const base = normalizePath(path);
  if (!query) {
    return base;
  }
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(query)) {
    if (value === undefined || value === null || value === '') {
      continue;
    }
    if (Array.isArray(value)) {
      for (const item of value) {
        if (item !== undefined && item !== null && item !== '') {
          params.append(key, String(item));
        }
      }
    } else {
      params.append(key, String(value));
    }
  }
  const qs = params.toString();
  return qs ? `${base}?${qs}` : base;
}

function isSessionEndpoint(path: string): boolean {
  const normalized = normalizePath(path);
  return normalized === '/api/v1/session';
}

async function request<T>(
  method: 'GET' | 'POST' | 'PUT' | 'DELETE',
  path: string,
  options?: {
    query?: Record<string, unknown>;
    body?: unknown;
  },
): Promise<T> {
  const url = buildUrl(path, options?.query);
  const headers: Record<string, string> = {
    Accept: 'application/json',
  };

  let payloadBody: string | undefined;
  if (options?.body !== undefined) {
    headers['Content-Type'] = 'application/json';
    payloadBody = JSON.stringify(options.body);
  }

  let response: Response;
  try {
    response = await fetch(url, {
      method,
      headers,
      body: payloadBody,
      credentials: 'same-origin',
    });
  } catch (err) {
    const message = err instanceof Error ? err.message : '网络连接失败';
    throw new ApiError(`无法连接服务端：${message}`, 0, 'network_error');
  }

  let parsed: unknown;
  try {
    parsed = await response.json();
  } catch {
    if (!response.ok) {
      throw new ApiError(
        `请求失败 (HTTP ${response.status})`,
        response.status,
      );
    }
    throw new ApiError('服务端响应格式异常', 500, 'invalid_json');
  }

  if (
    parsed !== null &&
    typeof parsed === 'object' &&
    'code' in parsed &&
    typeof (parsed as { code: unknown }).code === 'number'
  ) {
    const envelope = parsed as ApiEnvelope<T>;
    if (envelope.code === 200) {
      return envelope.data;
    }

    const errData = (envelope.data ?? {}) as ErrorDataShape;
    const message =
      typeof errData.message === 'string' && errData.message.trim().length > 0
        ? errData.message
        : `请求失败（错误码 ${envelope.code}）`;
    const issues = Array.isArray(errData.issues) ? errData.issues : undefined;
    const apiError = new ApiError(
      message,
      envelope.code,
      typeof errData.reason === 'string' ? errData.reason : undefined,
      issues,
    );

    if (
      envelope.code === 403 &&
      !isSessionEndpoint(path) &&
      unauthorizedHandler
    ) {
      void unauthorizedHandler(apiError);
    }
    throw apiError;
  }

  if (!response.ok) {
    throw new ApiError(`请求失败 (HTTP ${response.status})`, response.status);
  }

  return parsed as T;
}

export function get<T>(
  path: string,
  query?: Record<string, unknown>,
): Promise<T> {
  return request<T>('GET', path, { query });
}

export function post<T>(path: string, body?: unknown): Promise<T> {
  return request<T>('POST', path, { body });
}

export function put<T>(path: string, body?: unknown): Promise<T> {
  return request<T>('PUT', path, { body });
}

export function del<T = Record<string, never>>(
  path: string,
  query?: Record<string, unknown>,
): Promise<T> {
  return request<T>('DELETE', path, { query });
}
