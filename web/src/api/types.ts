// Types for the resources the Kura API returns.
//
// These mirror api/internal/httpx/views.go exactly. Money is always a string of
// minor units (never a float), so a 64-bit value survives JSON intact.

export type AccountType = 'ASSET' | 'LIABILITY' | 'EQUITY' | 'REVENUE' | 'EXPENSE';
export type AccountStatus = 'ACTIVE' | 'FROZEN' | 'CLOSED';

export type TransferKind = 'DEPOSIT' | 'WITHDRAWAL' | 'TRANSFER' | 'CONVERSION' | 'REFUND' | 'CAPTURE';
export type TransferStatus = 'PENDING' | 'COMPLETED' | 'REVERSED' | 'FAILED';

export type HoldStatus = 'OPEN' | 'CAPTURED' | 'RELEASED' | 'EXPIRED';

export type EntryDirection = 'DEBIT' | 'CREDIT';

export type OperationState = 'PENDING' | 'RUNNING' | 'DONE' | 'FAILED' | 'CANCELLED';

export type ReconciliationStatus = 'RUNNING' | 'COMPLETED' | 'FAILED';

export type WebhookEndpointStatus = 'ACTIVE' | 'DISABLED';
export type WebhookDeliveryStatus = 'PENDING' | 'DELIVERED' | 'RETRYING' | 'DEAD';

/** An amount: an integer count of a currency's minor unit. */
export interface Amount {
  currencyCode: string;
  /** Minor units as a decimal string, e.g. "123456" for 1 234,56 EUR. */
  minorUnits: string;
}

export interface Account {
  name: string;
  accountId: string;
  type: AccountType;
  currencyCode: string;
  ownerId?: string;
  allowNegative: boolean;
  status: AccountStatus;
  /** Optimistic-concurrency token, carried back on conditional updates. */
  etag: string;
  createTime: string;
  updateTime: string;
}

export interface Balance {
  name: string;
  accountId: string;
  currencyCode: string;
  minorUnits: string;
  holdsMinorUnits: string;
  availableMinorUnits: string;
  formatted: string;
  availableFormatted: string;
}

export interface Transfer {
  name: string;
  transferId: string;
  kind: TransferKind;
  status: TransferStatus;
  sourceId?: string;
  destinationId?: string;
  amount: Amount;
  destinationAmount?: Amount;
  journalId?: string;
  refundOf?: string;
  refundedAmount: Amount;
  requestId: string;
  createTime: string;
}

export interface Hold {
  name: string;
  holdId: string;
  accountId: string;
  status: HoldStatus;
  amount: Amount;
  capturedAmount?: Amount;
  journalId?: string;
  etag: string;
  expireTime?: string;
  requestId: string;
  createTime: string;
}

export interface Entry {
  accountId: string;
  direction: EntryDirection;
  amount: Amount;
}

export interface Journal {
  name: string;
  journalId: string;
  kind: string;
  currencyCode: string;
  requestId: string;
  createTime: string;
  entries: Entry[];
}

export interface Operation {
  name: string;
  operationId: string;
  kind: string;
  state: OperationState;
  done: boolean;
  response?: unknown;
  error?: unknown;
  requestId: string;
  createTime: string;
  updateTime: string;
}

/** One materialised balance that disagrees with the entry log it derives from. */
export interface SnapshotDrift {
  accountId: string;
  uptoSeq: number;
  snapshotMinor: string;
  derivedMinor: string;
}

export interface CurrencyTotals {
  currency: string;
  debits: string;
  credits: string;
}

export interface SettlementMismatch {
  transferId: string;
  reason: string;
}

export interface SettlementDetail {
  rows: number;
  mismatches: SettlementMismatch[];
}

/** The immutable body of a reconciliation report. */
export interface ReconciliationDetails {
  balanced: boolean;
  currencies: CurrencyTotals[];
  imbalances: CurrencyTotals[];
  snapshotDrifts: SnapshotDrift[];
  settlement?: SettlementDetail;
}

export interface Reconciliation {
  name: string;
  reconciliationId: string;
  operationId?: string;
  status: ReconciliationStatus;
  totalDebits: string;
  totalCredits: string;
  snapshotDriftCount: number;
  settlementMismatchCount: number;
  details?: ReconciliationDetails;
  createTime: string;
}

export interface WebhookEndpoint {
  name: string;
  webhookEndpointId: string;
  url: string;
  events: string[];
  status: WebhookEndpointStatus;
  /** Present only on the response to creation. */
  secret?: string;
  createTime: string;
}

export interface WebhookDelivery {
  name: string;
  webhookDeliveryId: string;
  endpointId: string;
  eventId?: string;
  eventType: string;
  status: WebhookDeliveryStatus;
  attempts: number;
  responseCode?: number;
  lastError?: string;
  nextAttemptTime?: string;
  payload?: unknown;
  createTime: string;
  completeTime?: string;
}

export interface ListAccountsResponse {
  accounts: Account[];
  nextPageToken?: string;
}
export interface ListTransfersResponse {
  transfers: Transfer[];
  nextPageToken?: string;
}
export interface ListHoldsResponse {
  holds: Hold[];
  nextPageToken?: string;
}
export interface ListOperationsResponse {
  operations: Operation[];
  nextPageToken?: string;
}
export interface ListReconciliationsResponse {
  reconciliations: Reconciliation[];
  nextPageToken?: string;
}
export interface ListWebhookEndpointsResponse {
  webhookEndpoints: WebhookEndpoint[];
  nextPageToken?: string;
}
export interface ListWebhookDeliveriesResponse {
  webhookDeliveries: WebhookDelivery[];
  nextPageToken?: string;
}

/** Page is the common list-query shape (AIP-158). */
export interface Page {
  pageSize?: number;
  pageToken?: string;
  filter?: string;
}
