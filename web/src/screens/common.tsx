// Bits the screens share: reading the account list, indexing it by id, and the
// small helpers that turn Kura's resource ids into AIP-160 filters or sums.

import { useEffect, useMemo, useRef, type ReactNode } from 'react';
import { useNavigate } from 'react-router-dom';

import { api, newIdempotencyKey } from '../api/client';
import type { Account } from '../api/types';
import { Icon } from '../components/Icon';
import { useAsync, type AsyncState } from '../hooks/useAsync';
import { useI18n } from '../i18n';

/**
 * useAccounts loads the first page of accounts. Every screen that has to turn
 * an account id into something a human can read starts here; the list endpoint
 * caps page_size at 100, which comfortably covers a demo ledger.
 */
export function useAccounts(): AsyncState<Account[]> {
  return useAsync(async (signal) => {
    const response = await api.listAccounts({ pageSize: 100 }, signal);
    return response.accounts;
  }, []);
}

/** byId indexes a list of accounts for label lookups. */
export function useAccountIndex(accounts: Account[]): Map<string, Account> {
  return useMemo(() => new Map(accounts.map((account) => [account.accountId, account])), [accounts]);
}

/** eq renders one equality clause of an AIP-160 filter. */
export function eq(field: string, value: string): string {
  return `${field}="${value}"`;
}

/** sumMinor adds integer minor-unit amounts without ever touching a float. */
export function sumMinor(values: Array<string | bigint>): string {
  return values.reduce<bigint>((total, value) => total + BigInt(value || '0'), 0n).toString();
}

/** shortId trims a long resource id for a table cell. */
export function shortId(id: string, keep = 12): string {
  if (id.length <= keep + 1) return id;
  return `${id.slice(0, keep)}…`;
}

/**
 * useIdempotencyKey mints one Idempotency-Key per attempt at a form, so a
 * network retry is answered from the stored response instead of creating a
 * second resource. It is refreshed whenever the form (re)opens.
 */
export function useIdempotencyKey(active: boolean): { current: string } {
  const ref = useRef(newIdempotencyKey());
  useEffect(() => {
    if (active) ref.current = newIdempotencyKey();
  }, [active]);
  return ref;
}

/** Facts renders a definition list of label/value pairs for a detail page. */
export function Facts({ items }: { items: Array<{ label: string; value: ReactNode; mono?: boolean }> }) {
  return (
    <dl className="kura-facts">
      {items.map((item) => (
        <div key={item.label}>
          <dt className="kura-facts__label">{item.label}</dt>
          <dd className={`kura-facts__value md-typescale-body-medium${item.mono ? ' kura-mono' : ''}`}>{item.value}</dd>
        </div>
      ))}
    </dl>
  );
}

/** BackButton returns to a parent route, as a detail page should. */
export function BackButton({ to, label }: { to: string; label: string }) {
  const navigate = useNavigate();
  const { t } = useI18n();
  const title = `${t('common.back')} · ${label}`;
  return (
    <div className="kura-back">
      <md-icon-button type="button" onClick={() => navigate(to)} aria-label={title} title={title}>
        <Icon name="arrow_back" />
      </md-icon-button>
    </div>
  );
}
