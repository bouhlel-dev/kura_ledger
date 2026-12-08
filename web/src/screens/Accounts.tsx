// Accounts: every wallet, its derived balance, and the actions that open,
// freeze, close, fund and drain it.

import { useMemo, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';

import { ApiError, api, asApiError } from '../api/client';
import type { Account, Balance } from '../api/types';
import { DataTable, type Column } from '../components/DataTable';
import { ModalDialog } from '../components/Dialog';
import { EmptyState } from '../components/EmptyState';
import { ErrorState } from '../components/ErrorState';
import { Icon } from '../components/Icon';
import { Money } from '../components/Money';
import { PageHeader } from '../components/PageHeader';
import { PaginationBar, usePagination } from '../components/Pagination';
import { StatusChip } from '../components/StatusChip';
import { Checkbox, CURRENCY_OPTIONS, Select, TextField } from '../components/inputs';
import { useSnackbar } from '../components/Snackbar';
import { useAsync } from '../hooks/useAsync';
import { useI18n } from '../i18n';
import { accountTypeKey } from '../lib/labels';
import { formatRelative } from '../money/format';
import { matches, useSearch } from '../app/search';
import { eq, useIdempotencyKey } from './common';

const ACCOUNT_TYPES = ['ASSET', 'LIABILITY', 'EQUITY', 'REVENUE', 'EXPENSE'];
const ACCOUNT_STATUSES = ['ACTIVE', 'FROZEN', 'CLOSED'];

export function Accounts() {
  const { t, locale } = useI18n();
  const { query } = useSearch();
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();

  const [status, setStatus] = useState('');
  const [type, setType] = useState('');
  const [currency, setCurrency] = useState('');

  const filter = useMemo(
    () =>
      [status && eq('status', status), type && eq('type', type), currency && eq('currencyCode', currency)]
        .filter(Boolean)
        .join(' AND '),
    [status, type, currency],
  );

  const state = useAsync(async (signal) => {
    const response = await api.listAccounts({ pageSize: 100, filter: filter || undefined }, signal);
    return response.accounts;
  }, [filter]);

  const rows = state.data ?? [];

  // Balances are a per-account sub-resource, so the list asks for each one in
  // parallel. Keyed on the ids so a filter change refetches and nothing else.
  const ids = rows.map((account) => account.accountId).join(',');
  const balances = useAsync(async (signal) => {
    if (ids === '') return new Map<string, Balance>();
    const found = await Promise.all(
      rows.map((account) => api.getBalance(account.accountId, signal).catch(() => null)),
    );
    const map = new Map<string, Balance>();
    for (const balance of found) if (balance) map.set(balance.accountId, balance);
    return map;
  }, [ids]);

  const visible = useMemo(
    () => rows.filter((account) => matches(query, account.accountId, account.ownerId, account.type, account.currencyCode)),
    [rows, query],
  );
  const pager = usePagination(visible, undefined, `${filter}|${query}`);

  const columns: Array<Column<Account>> = [
    {
      id: 'accountId',
      header: t('accounts.accountId'),
      cell: (row) => <span className="kura-mono">{row.accountId}</span>,
    },
    { id: 'type', header: t('common.type'), cell: (row) => t(accountTypeKey(row.type)) },
    { id: 'currency', header: t('common.currency'), cell: (row) => <span className="kura-mono">{row.currencyCode}</span> },
    {
      id: 'owner',
      header: t('common.owner'),
      cell: (row) => (row.ownerId ? <span className="kura-mono">{row.ownerId}</span> : t('common.none')),
    },
    {
      id: 'balance',
      header: t('accounts.balance'),
      align: 'end',
      cell: (row) => {
        const balance = balances.data?.get(row.accountId);
        if (!balance) return <span className="kura-mono">—</span>;
        return <Money minorUnits={balance.minorUnits} currencyCode={balance.currencyCode} />;
      },
    },
    {
      id: 'available',
      header: t('accounts.available'),
      align: 'end',
      cell: (row) => {
        const balance = balances.data?.get(row.accountId);
        if (!balance) return <span className="kura-mono">—</span>;
        return <Money minorUnits={balance.availableMinorUnits} currencyCode={balance.currencyCode} />;
      },
    },
    { id: 'status', header: t('common.status'), cell: (row) => <StatusChip status={row.status} /> },
    {
      id: 'time',
      header: t('common.created'),
      cell: (row) => <span title={row.createTime}>{formatRelative(row.createTime, locale)}</span>,
    },
  ];

  const closeNew = () => {
    const next = new URLSearchParams(params);
    next.delete('new');
    setParams(next, { replace: true });
  };

  return (
    <div className="kura-stack">
      <PageHeader title={t('accounts.title')} subtitle={t('accounts.subtitle')}>
        <md-filled-button onClick={() => setParams({ new: '1' })}>
          <Icon slot="icon" name="add" />
          {t('accounts.new')}
        </md-filled-button>
      </PageHeader>

      <div className="kura-toolbar">
        <Select
          label={t('common.statusFilter')}
          value={status}
          options={[{ value: '', label: t('common.all') }, ...ACCOUNT_STATUSES.map((s) => ({ value: s, label: t(`status.${s}` as never) }))]}
          onValueChange={setStatus}
        />
        <Select
          label={t('common.type')}
          value={type}
          options={[{ value: '', label: t('common.all') }, ...ACCOUNT_TYPES.map((s) => ({ value: s, label: t(accountTypeKey(s)) }))]}
          onValueChange={setType}
        />
        <Select
          label={t('common.currency')}
          value={currency}
          options={[{ value: '', label: t('common.all') }, ...CURRENCY_OPTIONS]}
          onValueChange={setCurrency}
        />
      </div>

      {state.error ? (
        <ErrorState error={state.error} onRetry={state.reload} />
      ) : (
        <>
          <DataTable
            ariaLabel={t('accounts.title')}
            caption={t('accounts.subtitle')}
            columns={columns}
            rows={pager.pageRows}
            rowKey={(row) => row.accountId}
            loading={state.loading}
            onRowClick={(row) => navigate(`/accounts/${encodeURIComponent(row.accountId)}`)}
            empty={
              <EmptyState
                icon="account_balance_wallet"
                title={query || filter ? t('common.noResults') : t('accounts.empty')}
                hint={query || filter ? t('common.noResultsHint') : t('accounts.emptyHint')}
                action={
                  <md-filled-tonal-button onClick={() => setParams({ new: '1' })}>
                    {t('accounts.new')}
                  </md-filled-tonal-button>
                }
              />
            }
          />
          <PaginationBar pager={pager} ariaLabel={t('accounts.title')} />
        </>
      )}

      <NewAccountDialog open={params.get('new') === '1'} onClose={closeNew} onCreated={state.reload} />
    </div>
  );
}

function NewAccountDialog({
  open,
  onClose,
  onCreated,
}: {
  open: boolean;
  onClose: () => void;
  onCreated: () => void;
}) {
  const { t } = useI18n();
  const snackbar = useSnackbar();
  const idempotencyKey = useIdempotencyKey(open);

  const [accountId, setAccountId] = useState('');
  const [type, setType] = useState('ASSET');
  const [currencyCode, setCurrencyCode] = useState('USD');
  const [ownerId, setOwnerId] = useState('');
  const [allowNegative, setAllowNegative] = useState(false);

  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<ApiError>();

  const submit = async () => {
    setSubmitting(true);
    setError(undefined);
    try {
      await api.createAccount(
        {
          accountId: accountId.trim(),
          type,
          currencyCode,
          ownerId: ownerId.trim() || undefined,
          allowNegative,
        },
        idempotencyKey.current,
      );
    } catch (cause) {
      setError(asApiError(cause));
      setSubmitting(false);
      return;
    }
    setSubmitting(false);
    snackbar.show(t('common.saved'));
    onCreated();
    onClose();
  };

  const canSubmit = accountId.trim() !== '' && !submitting;

  return (
    <ModalDialog
      open={open}
      headline={t('accounts.new')}
      onClosed={onClose}
      onCancel={onClose}
      actions={
        <>
          <md-text-button type="button" onClick={onClose} disabled={submitting}>
            {t('common.cancel')}
          </md-text-button>
          <md-filled-button type="button" onClick={submit} disabled={!canSubmit}>
            {submitting ? <md-circular-progress indeterminate slot="icon" /> : <Icon slot="icon" name="add" />}
            {t('common.save')}
          </md-filled-button>
        </>
      }
    >
      <div className="kura-form">
        <TextField
          label={t('accounts.accountId')}
          value={accountId}
          onValueChange={setAccountId}
          required
          placeholder="acc_demo_wallet"
          errorText={error ? error.message : undefined}
          error={Boolean(error)}
          autofocus
        />
        <div className="kura-form__row">
          <Select
            label={t('common.type')}
            value={type}
            options={ACCOUNT_TYPES.map((value) => ({ value, label: t(accountTypeKey(value)) }))}
            onValueChange={setType}
          />
          <Select
            label={t('common.currency')}
            value={currencyCode}
            options={CURRENCY_OPTIONS}
            onValueChange={setCurrencyCode}
          />
        </div>
        <TextField
          label={t('accounts.ownerId')}
          value={ownerId}
          onValueChange={setOwnerId}
          placeholder="usr_demo"
          supportingText={t('common.none')}
        />
        <Checkbox
          label={t('accounts.allowNegative')}
          checked={allowNegative}
          onCheckedChange={setAllowNegative}
        />
      </div>
    </ModalDialog>
  );
}
