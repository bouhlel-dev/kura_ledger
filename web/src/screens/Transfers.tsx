// Transfers: every move of money, as a balanced journal. The list is the
// ledger's activity feed, with the filters the API actually supports surfaced
// as selects.

import { useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';

import { api } from '../api/client';
import type { Transfer } from '../api/types';
import { DataTable, type Column } from '../components/DataTable';
import { EmptyState } from '../components/EmptyState';
import { ErrorState } from '../components/ErrorState';
import { Icon } from '../components/Icon';
import { Money } from '../components/Money';
import { PageHeader } from '../components/PageHeader';
import { PaginationBar, usePagination } from '../components/Pagination';
import { StatusChip } from '../components/StatusChip';
import { Select } from '../components/inputs';
import { useAsync } from '../hooks/useAsync';
import { useI18n } from '../i18n';
import { kindKey, moneyToneForKind, statusKey } from '../lib/labels';
import { formatRelative } from '../money/format';
import { matches, useSearch } from '../app/search';
import { eq, shortId, useAccountIndex, useAccounts } from './common';

const KINDS = ['DEPOSIT', 'WITHDRAWAL', 'TRANSFER', 'CONVERSION', 'REFUND', 'CAPTURE'];
const STATUSES = ['PENDING', 'COMPLETED', 'REVERSED', 'FAILED'];

export function Transfers() {
  const { t, locale } = useI18n();
  const { query } = useSearch();
  const navigate = useNavigate();

  const [status, setStatus] = useState('');
  const [kind, setKind] = useState('');

  const filter = useMemo(
    () => [status && eq('status', status), kind && eq('kind', kind)].filter(Boolean).join(' AND '),
    [status, kind],
  );

  const state = useAsync(async (signal) => {
    const response = await api.listTransfers({ pageSize: 100, filter: filter || undefined }, signal);
    return response.transfers;
  }, [filter]);

  const accounts = useAccounts();
  const accountIndex = useAccountIndex(accounts.data ?? []);

  const rows = useMemo(() => {
    return (state.data ?? []).filter((transfer) =>
      matches(
        query,
        transfer.transferId,
        transfer.kind,
        transfer.status,
        transfer.sourceId,
        transfer.destinationId,
        accountIndex.get(transfer.sourceId ?? '')?.ownerId,
        accountIndex.get(transfer.destinationId ?? '')?.ownerId,
      ),
    );
  }, [state.data, query, accountIndex]);
  const pager = usePagination(rows, undefined, `${filter}|${query}`);

  const columns: Array<Column<Transfer>> = [
    {
      id: 'time',
      header: t('common.created'),
      cell: (row) => <span title={row.createTime}>{formatRelative(row.createTime, locale)}</span>,
    },
    { id: 'kind', header: t('transfers.kind'), cell: (row) => t(kindKey(row.kind)) },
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
      id: 'destinationAmount',
      header: t('transfers.destinationAmount'),
      align: 'end',
      cell: (row) =>
        row.destinationAmount ? (
          <Money minorUnits={row.destinationAmount.minorUnits} currencyCode={row.destinationAmount.currencyCode} />
        ) : (
          <span className="kura-mono">—</span>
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
  ];

  return (
    <div className="kura-stack">
      <PageHeader title={t('transfers.title')} subtitle={t('transfers.subtitle')}>
        <md-filled-button onClick={() => navigate('/transfers/new')}>
          <Icon slot="icon" name="swap_horiz" />
          {t('transfers.new')}
        </md-filled-button>
      </PageHeader>

      <div className="kura-toolbar">
        <Select
          label={t('common.statusFilter')}
          value={status}
          options={[{ value: '', label: t('common.all') }, ...STATUSES.map((s) => ({ value: s, label: t(statusKey(s)) }))]}
          onValueChange={setStatus}
        />
        <Select
          label={t('common.kindFilter')}
          value={kind}
          options={[{ value: '', label: t('common.all') }, ...KINDS.map((k) => ({ value: k, label: t(kindKey(k)) }))]}
          onValueChange={setKind}
        />
      </div>

      {state.error ? (
        <ErrorState error={state.error} onRetry={state.reload} />
      ) : (
        <>
          <DataTable
            ariaLabel={t('transfers.title')}
            caption={t('transfers.subtitle')}
            columns={columns}
            rows={pager.pageRows}
            rowKey={(row) => row.transferId}
            loading={state.loading}
            onRowClick={(row) => navigate(`/transfers/${encodeURIComponent(row.transferId)}`)}
            empty={
              <EmptyState
                icon="swap_horiz"
                title={query || filter ? t('common.noResults') : t('transfers.empty')}
                hint={query || filter ? t('common.noResultsHint') : t('transfers.emptyHint')}
                action={
                  <md-filled-tonal-button onClick={() => navigate('/transfers/new')}>
                    {t('transfers.new')}
                  </md-filled-tonal-button>
                }
              />
            }
          />
          <PaginationBar pager={pager} ariaLabel={t('transfers.title')} />
        </>
      )}
    </div>
  );
}
