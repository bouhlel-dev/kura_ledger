// Translating the ledger's enums into Kura's dictionaries, and mapping a
// status onto a semantic tone (which then becomes a colour role + icon).

import type { MessageKey } from '../i18n';

/** A semantic tone; each maps to a token-backed class in components.css. */
export type Tone = 'neutral' | 'positive' | 'warning' | 'negative' | 'info';

export function statusKey(status: string): MessageKey {
  return `status.${status}` as MessageKey;
}

export function kindKey(kind: string): MessageKey {
  return `kind.${kind}` as MessageKey;
}

export function accountTypeKey(type: string): MessageKey {
  return `accountType.${type}` as MessageKey;
}

export function directionKey(direction: string): MessageKey {
  return `direction.${direction}` as MessageKey;
}

const TONES: Record<string, Tone> = {
  // settled / healthy
  ACTIVE: 'positive',
  COMPLETED: 'positive',
  CAPTURED: 'positive',
  DONE: 'positive',
  DELIVERED: 'positive',
  SUCCEEDED: 'positive',
  // in flight
  PENDING: 'warning',
  RUNNING: 'warning',
  RETRYING: 'warning',
  OPEN: 'warning',
  FROZEN: 'warning',
  // terminal trouble
  FAILED: 'negative',
  DEAD: 'negative',
  REVERSED: 'negative',
  CLOSED: 'negative',
  EXPIRED: 'negative',
  CANCELLED: 'negative',
  DISABLED: 'negative',
  // released is a neutral end state
  RELEASED: 'neutral',
};

export function statusTone(status: string): Tone {
  return TONES[status] ?? 'neutral';
}

/** The Material Symbols glyph that pairs with a status tone. */
export function toneIcon(tone: Tone): string {
  switch (tone) {
    case 'positive':
      return 'check_circle';
    case 'warning':
      return 'schedule';
    case 'negative':
      return 'error';
    case 'info':
      return 'info';
    default:
      return 'circle';
  }
}

/**
 * moneyToneForKind picks the colour/icon an amount deserves. Only a deposit
 * and a withdrawal have an unambiguous direction from the ledger's point of
 * view; a transfer moves money between two accounts, so it stays neutral and
 * the From/To columns carry the meaning.
 */
export function moneyToneForKind(kind: string): 'neutral' | 'credit' | 'debit' {
  switch (kind) {
    case 'DEPOSIT':
      return 'credit';
    case 'WITHDRAWAL':
      return 'debit';
    default:
      return 'neutral';
  }
}

/** whichSide says whether an account is the source, the destination, or both. */
export function whichSide(accountId: string, sourceId?: string, destinationId?: string): 'source' | 'destination' | 'both' | 'none' {
  const isSource = sourceId === accountId;
  const isDestination = destinationId === accountId;
  if (isSource && isDestination) return 'both';
  if (isSource) return 'source';
  if (isDestination) return 'destination';
  return 'none';
}
