// The overview screen: what the ledger is worth right now, and what happened
// last. Modelled on the Google Pay / Wallet home, where the balances come
// first and everything else is secondary.

import { useMemo } from 'react';
import { useNavigate } from 'react-router-dom';

import { api } from '../api/client';
import type { Balance, Transfer } from '../api/types';
import { DataTable, type Column } from '../components/DataTable';
import { EmptyState } from '../components/EmptyState';
import { ErrorState } from '../components/ErrorState';
import { Icon } from '../components/Icon';
import { Money } from '../components/Money';
import { PageHeader } from '../components/PageHeader';
import { LoadingRegion, SkeletonCards } from '../components/Skeleton';
import { StatusChip } from '../components/StatusChip';
import { useAsync } from '../hooks/useAsync';
import { useI18n } from '../i18n';
import { kindKey, moneyToneForKind } from '../lib/labels';
import { formatRelative } from '../money/format';
import { matches, useSearch } from '../app/search';
import { shortId, useAccountIndex, useAccounts } from './common';

const RECENT_LIMIT = 8;

export function Home() {
  const { t, locale } = useI18n();
  const { query } = useSearch();
  const navigate = useNavigate();

  const accountsState = useAccounts();
  const accountList = accountsState.data ?? [];
  const accountIndex = useAccountIndex(accountList);

  // There is no "all balances" endpoint: the balance is a singleton
  // sub-resource of each account (AIP-156), so the overview asks per account.
  const balancesState = useAsync(async (signal) => {
    if (accountList.length === 0) return [];
    const results = await Promise.all(
      accountList.map((account) => api.getBalance(account.accountId, signal).catch(() => null)),
    );
    return results.filter((balance): balance is Balance => balance !== null);
  }, [accountsState.data]);

  const activityState = useAsync(async (signal) => {
    const response = await api.listTransfers({ pageSize: 100 }, signal);
    return response.transfers;
  }, []);

  // One card per currency: the ledger never mixes currencies, so neither does
  // the overview.
  const totals = useMemo(() => {
    const byCurrency = new Map<string, { total: bigint; accounts: number }>();
    for (const balance of balancesState.data ?? []) {
      const entry = byCurrency.get(balance.currencyCode) ?? { total: 0n, accounts: 0 };
      entry.total += BigInt(balance.minorUnits || '0');
      entry.accounts += 1;
      byCurrency.set(balance.currencyCode, entry);
    }
    return [...byCurrency.entries()].sort(([a], [b]) => a.localeCompare(b));
  }, [balancesState.data]);

  const recent = useMemo(() => {
    const rows = activityState.data ?? [];
    return rows
      .filter((transfer) =>
        matches(
          query,
          transfer.transferId,
          transfer.kind,
          transfer.sourceId,
          transfer.destinationId,
          accountIndex.get(transfer.sourceId ?? '')?.ownerId,
          accountIndex.get(transfer.destinationId ?? '')?.ownerId,
        ),
      )
      .slice(0, RECENT_LIMIT);
  }, [activityState.data, query, accountIndex]);

  const columns: Array<Column<Transfer>> = [
    {
      id: 'kind',
      header: t('common.type'),
      cell: (row) => <span className="md-typescale-label-large">{t(kindKey(row.kind))}</span>,
    },
    {
      id: 'amount',
      header: t('common.amount'),
      align: 'end',
      cell: (row) => (
        <Money
          minorUnits={row.amount.minorUnits}
          currencyCode={row.amount.currencyCode}
          tone={moneyToneForKind(row.kind)}
          sign={row.kind === 'DEPOSIT' || row.kind === 'WITHDRAWAL'}
        />
      ),
    },
    {
      id: 'source',
      header: t('transfers.source'),
      cell: (row) => <span className="kura-mono">{row.sourceId ? shortId(row.sourceId) : '—'}</span>,
    },
    {
      id: 'destination',
      header: t('transfers.destination'),
      cell: (row) => <span className="kura-mono">{row.destinationId ? shortId(row.destinationId) : '—'}</span>,
    },
    { id: 'status', header: t('common.status'), cell: (row) => <StatusChip status={row.status} /> },
    {
      id: 'time',
      header: t('common.created'),
      cell: (row) => <span title={row.createTime}>{formatRelative(row.createTime, locale)}</span>,
    },
  ];

  return (
    <div className="kura-stack">
      <PageHeader title={t('home.title')} subtitle={t('home.subtitle')} />

      {accountsState.error ? <ErrorState error={accountsState.error} onRetry={accountsState.reload} /> : null}

      {!accountsState.error ? (
        <section className="kura-section">
          <div className="kura-section__header">
            <h2 className="kura-section__title md-typescale-title-medium">{t('home.byCurrency')}</h2>
          </div>

          {balancesState.loading && accountList.length > 0 ? (
            <LoadingRegion label={t('a11y.loading')}>
              <SkeletonCards count={Math.min(accountList.length, 4)} />
            </LoadingRegion>
          ) : totals.length === 0 ? (
            <EmptyState
              icon="account_balance_wallet"
              title={t('home.emptyTitle')}
              hint={t('home.emptyHint')}
              action={
                <md-filled-tonal-button onClick={() => navigate('/accounts?new=1')}>
                  <Icon slot="icon" name="add" />
                  {t('accounts.new')}
                </md-filled-tonal-button>
              }
            />
          ) : (
            <LoadingRegion label={t('a11y.balanceChanged')}>
              <div className="kura-card-grid">
                {totals.map(([currency, entry]) => (
                  <article className="kura-card kura-card--balance" key={currency}>
                    <span className="kura-card__currency md-typescale-label-medium">
                      <Icon name="payments" size={18} />
                      {currency}
                    </span>
                    <span className="kura-card__value md-typescale-headline-medium">
                      <Money minorUnits={entry.total.toString()} currencyCode={currency} />
                    </span>
                    <span className="kura-card__meta md-typescale-body-small">
                      {t('home.accountCount', { count: entry.accounts })}
                    </span>
                  </article>
                ))}
              </div>
            </LoadingRegion>
          )}
        </section>
      ) : null}

      <section className="kura-section">
        <div className="kura-section__header">
          <h2 className="kura-section__title md-typescale-title-medium">{t('home.recentActivity')}</h2>
          <md-text-button onClick={() => navigate('/transfers')}>
            {t('home.viewAll')}
            <Icon slot="icon" name="arrow_forward" />
          </md-text-button>
        </div>

        {activityState.error ? (
          <ErrorState error={activityState.error} onRetry={activityState.reload} />
        ) : (
          <DataTable
            ariaLabel={t('home.recentActivity')}
            columns={columns}
            rows={recent}
            rowKey={(row) => row.transferId}
            loading={activityState.loading}
            onRowClick={(row) => navigate(`/transfers/${encodeURIComponent(row.transferId)}`)}
            empty={
              <EmptyState
                icon="receipt_long"
                title={query ? t('common.noResults') : t('home.noActivity')}
                hint={query ? t('common.noResultsHint') : t('home.noActivityHint')}
              />
            }
          />
        )}
      </section>
    </div>
  );
}
