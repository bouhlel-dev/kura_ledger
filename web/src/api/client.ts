// The Kura API client.
//
// One thin wrapper over fetch that:
//   - sends the API key as a bearer token and the active UI locale as
//     Accept-Language, so server errors come back translated;
//   - attaches an Idempotency-Key to every mutation (the API requires it);
//   - turns a google.rpc.Status response into a typed ApiError that carries the
//     reason, the localised message and the request id.

import type {
  Account,
  Balance,
  Hold,
  Journal,
  ListAccountsResponse,
  ListHoldsResponse,
  ListOperationsResponse,
  ListReconciliationsResponse,
  ListTransfersResponse,
  ListWebhookDeliveriesResponse,
  ListWebhookEndpointsResponse,
  Operation,
  Page,
  Reconciliation,
  Transfer,
  WebhookDelivery,
  WebhookEndpoint,
} from './types';

/** The key seeded by migrations/seed.sql, used until the user supplies their own. */
export const DEMO_API_KEY = 'kura_dev_key_2f8a1c9e4b7d6a3f';

const API_KEY_STORAGE = 'kura.apiKey';

// ---------------------------------------------------------------- error model

/**
 * ApiError is a failure from the API (or the network), projected from a
 * google.rpc.Status so the UI can react to `reason` and show `message`.
 */
export class ApiError extends Error {
  /** HTTP status, or 0 for a transport failure. */
  readonly status: number;
  /** google.rpc.Code number, or 14 (UNAVAILABLE) for a transport failure. */
  readonly code: number;
  /** google.rpc.Code name, e.g. "PERMISSION_DENIED". */
  readonly statusName: string;
  /** ErrorInfo.reason, e.g. "INSUFFICIENT_FUNDS". */
  readonly reason: string;
  /** Localised message from LocalizedMessage. */
  readonly requestId: string;
  readonly meta: Record<string, string>;
  /** True when the request never reached the server. */
  readonly network: boolean;

  constructor(init: {
    status: number;
    code: number;
    statusName: string;
    message: string;
    reason: string;
    requestId: string;
    meta?: Record<string, string>;
    network?: boolean;
  }) {
    super(init.message);
    this.name = 'ApiError';
    this.status = init.status;
    this.code = init.code;
    this.statusName = init.statusName;
    this.reason = init.reason;
    this.requestId = init.requestId;
    this.meta = init.meta ?? {};
    this.network = init.network ?? false;
  }
}

interface StatusDetail {
  '@type'?: string;
  reason?: string;
  domain?: string;
  metadata?: Record<string, string>;
  locale?: string;
  message?: string;
  requestId?: string;
}

interface ErrorEnvelope {
  error?: {
    code?: number;
    message?: string;
    status?: string;
    details?: StatusDetail[];
  };
}

function parseError(status: number, headerRequestId: string, body: unknown): ApiError {
  const envelope = body as ErrorEnvelope | null;
  const status0 = envelope?.error;
  const details = status0?.details ?? [];
  const info = details.find((d) => d['@type']?.endsWith('/ErrorInfo'));
  const localized = details.find((d) => d['@type']?.endsWith('/LocalizedMessage'));
  const requestInfo = details.find((d) => d['@type']?.endsWith('/RequestInfo'));

  return new ApiError({
    status,
    code: status0?.code ?? 13,
    statusName: status0?.status ?? 'UNKNOWN',
    message: localized?.message ?? status0?.message ?? `Request failed with status ${status}.`,
    reason: info?.reason ?? 'UNKNOWN',
    requestId: requestInfo?.requestId ?? info?.metadata?.request_id ?? headerRequestId,
    meta: info?.metadata,
  });
}

// ------------------------------------------------------------------- config

let apiLocale = 'en';
const listeners = new Set<(key: string) => void>();

/** setApiLocale tells the client which Accept-Language to advertise. */
export function setApiLocale(locale: string): void {
  apiLocale = locale;
}

export function getApiKey(): string {
  try {
    return localStorage.getItem(API_KEY_STORAGE) || DEMO_API_KEY;
  } catch {
    return DEMO_API_KEY;
  }
}

export function setApiKey(key: string): void {
  try {
    const trimmed = key.trim();
    if (trimmed) localStorage.setItem(API_KEY_STORAGE, trimmed);
    else localStorage.removeItem(API_KEY_STORAGE);
  } catch {
    /* storage unavailable; the demo key still applies */
  }
  for (const listener of listeners) listener(getApiKey());
}

/** onApiKeyChange subscribes to API-key changes (used to refetch on switch). */
export function onApiKeyChange(listener: (key: string) => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/** newIdempotencyKey mints a key for one mutating request. */
export function newIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  return `idem-${Date.now()}-${Math.random().toString(36).slice(2)}`;
}

/**
 * asApiError normalises anything thrown by the client. Rejections that are not
 * already an ApiError (a bug, or an aborted request that escaped) become a
 * generic INTERNAL failure so the UI always has something renderable.
 */
export function asApiError(cause: unknown): ApiError {
  if (cause instanceof ApiError) return cause;
  if (cause instanceof DOMException && cause.name === 'AbortError') {
    return new ApiError({
      status: 0,
      code: 1,
      statusName: 'CANCELLED',
      message: 'request aborted',
      reason: 'ABORTED',
      requestId: '',
    });
  }
  return new ApiError({
    status: 0,
    code: 13,
    statusName: 'INTERNAL',
    message: cause instanceof Error ? cause.message : String(cause),
    reason: 'UNKNOWN',
    requestId: '',
  });
}

// ------------------------------------------------------------------ requests

interface RequestOptions {
  method?: string;
  body?: unknown;
  query?: Record<string, string | number | undefined>;
  idempotencyKey?: string;
  signal?: AbortSignal;
}

function buildUrl(path: string, query?: RequestOptions['query']): string {
  if (!query) return path;
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(query)) {
    if (value !== undefined && value !== '') params.set(key, String(value));
  }
  const qs = params.toString();
  return qs ? `${path}?${qs}` : path;
}

async function request<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const method = options.method ?? 'GET';
  const headers: Record<string, string> = {
    Accept: 'application/json',
    'Accept-Language': apiLocale,
    Authorization: `Bearer ${getApiKey()}`,
  };
  if (options.body !== undefined) headers['Content-Type'] = 'application/json';
  if (method !== 'GET') headers['Idempotency-Key'] = options.idempotencyKey ?? newIdempotencyKey();

  let response: Response;
  try {
    response = await fetch(buildUrl(path, options.query), {
      method,
      headers,
      body: options.body === undefined ? undefined : JSON.stringify(options.body),
      signal: options.signal,
    });
  } catch (cause) {
    if (cause instanceof DOMException && cause.name === 'AbortError') throw cause;
    throw new ApiError({
      status: 0,
      code: 14,
      statusName: 'UNAVAILABLE',
      message: 'network',
      reason: 'NETWORK_UNAVAILABLE',
      requestId: '',
      network: true,
    });
  }

  const headerRequestId = response.headers.get('X-Request-Id') ?? '';
  const text = await response.text();
  const parsed: unknown = text ? safeJson(text) : null;

  if (!response.ok) throw parseError(response.status, headerRequestId, parsed);
  return parsed as T;
}

function safeJson(text: string): unknown {
  try {
    return JSON.parse(text);
  } catch {
    return null;
  }
}

function pageQuery(page?: Page, signal?: AbortSignal): RequestOptions {
  return {
    query: {
      page_size: page?.pageSize,
      page_token: page?.pageToken,
      filter: page?.filter,
    },
    signal,
  };
}

/** readOpts is the shape every read takes, so a screen can abort it. */
function readOpts(signal?: AbortSignal): RequestOptions {
  return { signal };
}

// -------------------------------------------------------------------- client

export const api = {
  listAccounts(page?: Page, signal?: AbortSignal) {
    return request<ListAccountsResponse>('/v1/accounts', pageQuery(page, signal));
  },
  createAccount(
    body: {
      accountId: string;
      type: string;
      currencyCode: string;
      ownerId?: string;
      allowNegative?: boolean;
    },
    idempotencyKey?: string,
  ) {
    return request<Account>('/v1/accounts', { method: 'POST', body, idempotencyKey });
  },
  getAccount(accountId: string, signal?: AbortSignal) {
    return request<Account>(`/v1/accounts/${encodeURIComponent(accountId)}`, readOpts(signal));
  },
  getBalance(accountId: string, signal?: AbortSignal) {
    return request<Balance>(`/v1/accounts/${encodeURIComponent(accountId)}/balance`, readOpts(signal));
  },
  deposit(accountId: string, currencyCode: string, minorUnits: string, idempotencyKey?: string) {
    return request<Transfer>(`/v1/accounts/${encodeURIComponent(accountId)}:deposit`, {
      method: 'POST',
      body: { amount: { currencyCode, minorUnits } },
      idempotencyKey,
    });
  },
  withdraw(accountId: string, currencyCode: string, minorUnits: string, idempotencyKey?: string) {
    return request<Transfer>(`/v1/accounts/${encodeURIComponent(accountId)}:withdraw`, {
      method: 'POST',
      body: { amount: { currencyCode, minorUnits } },
      idempotencyKey,
    });
  },
  setAccountStatus(
    accountId: string,
    verb: 'freeze' | 'unfreeze' | 'close',
    etag: string,
    idempotencyKey?: string,
  ) {
    return request<Account>(`/v1/accounts/${encodeURIComponent(accountId)}:${verb}`, {
      method: 'POST',
      body: { etag },
      idempotencyKey,
    });
  },

  listTransfers(page?: Page, signal?: AbortSignal) {
    return request<ListTransfersResponse>('/v1/transfers', pageQuery(page, signal));
  },
  createTransfer(
    body: {
      transferId?: string;
      sourceId: string;
      destinationId: string;
      amount: { currencyCode: string; minorUnits: string };
    },
    idempotencyKey?: string,
  ) {
    return request<Transfer>('/v1/transfers', { method: 'POST', body, idempotencyKey });
  },
  convertTransfer(
    body: {
      transferId?: string;
      sourceId: string;
      destinationId: string;
      amount: { currencyCode: string; minorUnits: string };
    },
    idempotencyKey?: string,
  ) {
    return request<Transfer>('/v1/transfers:convert', { method: 'POST', body, idempotencyKey });
  },
  getTransfer(transferId: string, signal?: AbortSignal) {
    return request<Transfer>(`/v1/transfers/${encodeURIComponent(transferId)}`, readOpts(signal));
  },
  refundTransfer(
    transferId: string,
    body: { refundId?: string; amount?: { currencyCode: string; minorUnits: string } },
    idempotencyKey?: string,
  ) {
    return request<Transfer>(`/v1/transfers/${encodeURIComponent(transferId)}:refund`, {
      method: 'POST',
      body,
      idempotencyKey,
    });
  },

  listHolds(page?: Page, signal?: AbortSignal) {
    return request<ListHoldsResponse>('/v1/holds', pageQuery(page, signal));
  },
  createHold(
    body: {
      holdId?: string;
      accountId: string;
      amount: { currencyCode: string; minorUnits: string };
      expireTime?: string;
    },
    idempotencyKey?: string,
  ) {
    return request<Hold>('/v1/holds', { method: 'POST', body, idempotencyKey });
  },
  getHold(holdId: string, signal?: AbortSignal) {
    return request<Hold>(`/v1/holds/${encodeURIComponent(holdId)}`, readOpts(signal));
  },
  captureHold(holdId: string, amount?: { currencyCode: string; minorUnits: string }, idempotencyKey?: string) {
    return request<Hold>(`/v1/holds/${encodeURIComponent(holdId)}:capture`, {
      method: 'POST',
      body: amount ? { amount } : {},
      idempotencyKey,
    });
  },
  releaseHold(holdId: string, idempotencyKey?: string) {
    return request<Hold>(`/v1/holds/${encodeURIComponent(holdId)}:release`, {
      method: 'POST',
      body: {},
      idempotencyKey,
    });
  },

  getJournal(journalId: string, signal?: AbortSignal) {
    return request<Journal>(`/v1/journals/${encodeURIComponent(journalId)}`, readOpts(signal));
  },

  listWebhookEndpoints(page?: Page, signal?: AbortSignal) {
    return request<ListWebhookEndpointsResponse>('/v1/webhookEndpoints', pageQuery(page, signal));
  },
  createWebhookEndpoint(
    body: { webhookEndpointId?: string; url: string; events: string[] },
    idempotencyKey?: string,
  ) {
    return request<WebhookEndpoint>('/v1/webhookEndpoints', { method: 'POST', body, idempotencyKey });
  },
  getWebhookEndpoint(endpointId: string, signal?: AbortSignal) {
    return request<WebhookEndpoint>(`/v1/webhookEndpoints/${encodeURIComponent(endpointId)}`, readOpts(signal));
  },
  setWebhookEndpointStatus(endpointId: string, verb: 'enable' | 'disable', idempotencyKey?: string) {
    return request<WebhookEndpoint>(`/v1/webhookEndpoints/${encodeURIComponent(endpointId)}:${verb}`, {
      method: 'POST',
      body: {},
      idempotencyKey,
    });
  },
  listWebhookDeliveries(page?: Page, signal?: AbortSignal) {
    return request<ListWebhookDeliveriesResponse>('/v1/webhookDeliveries', pageQuery(page, signal));
  },
  getWebhookDelivery(deliveryId: string, signal?: AbortSignal) {
    return request<WebhookDelivery>(`/v1/webhookDeliveries/${encodeURIComponent(deliveryId)}`, readOpts(signal));
  },
  redeliverDelivery(deliveryId: string, idempotencyKey?: string) {
    return request<WebhookDelivery>(
      `/v1/webhookDeliveries/${encodeURIComponent(deliveryId)}:redeliver`,
      { method: 'POST', body: {}, idempotencyKey },
    );
  },

  listOperations(page?: Page, signal?: AbortSignal) {
    return request<ListOperationsResponse>('/v1/operations', pageQuery(page, signal));
  },
  getOperation(operationId: string, signal?: AbortSignal) {
    return request<Operation>(`/v1/operations/${encodeURIComponent(operationId)}`, readOpts(signal));
  },

  listReconciliations(page?: Page, signal?: AbortSignal) {
    return request<ListReconciliationsResponse>('/v1/reconciliations', pageQuery(page, signal));
  },
  getReconciliation(reconciliationId: string, signal?: AbortSignal) {
    return request<Reconciliation>(`/v1/reconciliations/${encodeURIComponent(reconciliationId)}`, readOpts(signal));
  },
  startReconciliation(settlementCsv?: string) {
    return request<Operation>('/v1/reconciliations', {
      method: 'POST',
      body: settlementCsv ? { settlementCsv } : {},
    });
  },

  /**
   * pollOperation waits for a long-running operation to finish. It resolves
   * with the terminal operation, or rejects if the caller aborts.
   */
  async pollOperation(
    operationId: string,
    options: { signal?: AbortSignal; intervalMs?: number; timeoutMs?: number } = {},
  ): Promise<Operation> {
    const interval = options.intervalMs ?? 1000;
    const deadline = Date.now() + (options.timeoutMs ?? 30_000);
    for (;;) {
      const op = await api.getOperation(operationId);
      if (op.done) return op;
      if (Date.now() > deadline) return op;
      await new Promise<void>((resolve, reject) => {
        const timer = setTimeout(resolve, interval);
        options.signal?.addEventListener(
          'abort',
          () => {
            clearTimeout(timer);
            reject(new DOMException('Aborted', 'AbortError'));
          },
          { once: true },
        );
      });
    }
  },
};
