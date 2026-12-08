// One account: what it holds, what is reserved, what has moved through it, and
// the actions that fund, drain, freeze or close it. Modelled on the Google
// Cloud console detail page — a fact strip, then the derived numbers, then the
// activity log.

import { useMemo, useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';

import { ApiError, api, asApiError } from '../api/client';
import type { Account, Balance, Hold, Transfer } from '../api/types';
import { DataTable } from '../components/DataTable';
import { ModalDialog } from '../components/Dialog';
import { EmptyState } from '../components/EmptyState';
import { ErrorState, isNotFound } from '../components/ErrorState';
import { Icon } from '../components/Icon';
import { Money } from '../components/Money';
import { PageHeader } from '../components/PageHeader';
import { PaginationBar, usePagination } from '../components/Pagination';
import { LoadingRegion, Skeleton } from '../components/Skeleton';
import { StatusChip } from '../components/StatusChip';
import { TextField } from '../components/inputs';
import { useSnackbar } from '../components/Snackbar';
import { useAsync } from '../hooks/useAsync';
import { useI18n } from '../i18n';
import { accountTypeKey, kindKey, whichSide } from '../lib/labels';
import { formatDateTime, formatRelative } from '../money/format';
import { parseMinor } from '../money/parse';
import { matches, useSearch } from '../app/search';
import { BackButton, Facts, eq, shortId, useIdempotencyKey } from './common';

type StatusAction = 'freeze' | 'unfreeze' | 'close';
type AmountAction = 'deposit' | 'withdraw';

export function AccountDetail() {
  const { t, locale } = useI18n();
  const { accountId = '' } = useParams();
  const { query } = useSearch();
  const navigate = useNavigate();

  const accountState = useAsync((signal) => api.getAccount(accountId, signal), [accountId]);
  const balanceState = useAsync((signal) => api.getBalance(accountId, signal), [accountId]);

  // Open holds reduce the available balance; they are a filtered list of the
  // hold resource, keyed on the account.
  const holdsState = useAsync(async (signal) => {
    const response = await api.listHolds(
      { pageSize: 100, filter: `${eq('accountId', accountId)} AND ${eq('status', 'OPEN')}` },
      signal,
    );
    return response.holds;
  }, [accountId]);

  // There is no per-account entry endpoint, so the account's ledger activity is
  // the union of the transfers it sourced and those it received. Each transfer
  // is one balanced journal, so this is the account's side of the entry log.
  const activityState = useAsync(async (signal) => {
    const [outgoing, incoming] = await Promise.all([
      api.listTransfers({ pageSize: 100, filter: eq('sourceId', accountId) }, signal),
      api.listTransfers({ pageSize: 100, filter: eq('destinationId', accountId) }, signal),
    ]);
    const seen = new Map<string, Transfer>();
    for (const transfer of [...outgoing.transfers, ...incoming.transfers]) seen.set(transfer.transferId, transfer);
    return [...seen.values()].sort((a, b) => b.createTime.localeCompare(a.createTime));
  }, [accountId]);

  const [amountAction, setAmountAction] = useState<AmountAction | null>(null);
  const [statusAction, setStatusAction] = useState<StatusAction | null>(null);

  const reload = () => {
    accountState.reload();
    balanceState.reload();
    holdsState.reload();
    activityState.reload();
  };

  const account = accountState.data;

  const activity = useMemo(
    () =>
      (activityState.data ?? []).filter((transfer) =>
        matches(query, transfer.transferId, transfer.kind, transfer.sourceId, transfer.destinationId),
      ),
    [activityState.data, query],
  );

  const openHolds = useMemo(
    () => (holdsState.data ?? []).filter((hold) => matches(query, hold.holdId, hold.status)),
    [holdsState.data, query],
  );
  const holdsPager = usePagination(openHolds, 5, `${accountId}|${query}`);
  const activityPager = usePagination(activity, undefined, `${accountId}|${query}`);

  if (isNotFound(accountState.error)) {
    return (
      <div className="kura-stack">
        <BackButton to="/accounts" label={t('accounts.title')} />
        <EmptyState
          icon="search_off"
          title={t('accounts.notFound', { id: accountId })}
          hint={t('error.notFoundHint')}
        />
      </div>
    );
  }

  if (accountState.error) {
    return <ErrorState error={accountState.error} onRetry={accountState.reload} fullPage />;
  }

  // The account's counterparty is whichever side is not this account.
  const counterparty = (row: Transfer) => (row.sourceId === accountId ? row.destinationId : row.sourceId);

  return (
    <div className="kura-stack">
      <BackButton to="/accounts" label={t('accounts.title')} />

      <PageHeader title={account?.accountId ?? accountId} subtitle={account ? t(accountTypeKey(account.type)) : undefined}>
        {account ? <StatusChip status={account.status} /> : null}
        {account?.status === 'ACTIVE' ? (
          <>
            <md-filled-tonal-button type="button" onClick={() => setAmountAction('deposit')}>
              <Icon slot="icon" name="add" />
              {t('accounts.deposit')}
            </md-filled-tonal-button>
            <md-outlined-button type="button" onClick={() => setAmountAction('withdraw')}>
              <Icon slot="icon" name="remove" />
              {t('accounts.withdraw')}
            </md-outlined-button>
            <md-text-button type="button" onClick={() => setStatusAction('freeze')}>
              <Icon slot="icon" name="ac_unit" />
              {t('accounts.freeze')}
            </md-text-button>
            <md-text-button type="button" onClick={() => setStatusAction('close')}>
              <Icon slot="icon" name="lock" />
              {t('accounts.close')}
            </md-text-button>
          </>
        ) : null}
        {account?.status === 'FROZEN' ? (
          <>
            <md-filled-tonal-button type="button" onClick={() => setStatusAction('unfreeze')}>
              <Icon slot="icon" name="lock_open" />
              {t('accounts.unfreeze')}
            </md-filled-tonal-button>
            <md-text-button type="button" onClick={() => setStatusAction('close')}>
              <Icon slot="icon" name="lock" />
              {t('accounts.close')}
            </md-text-button>
          </>
        ) : null}
      </PageHeader>

      {!account ? (
        <LoadingRegion label={t('a11y.loading')}>
          <div className="kura-card kura-card--skeleton">
            <Skeleton width={160} height={16} />
            <Skeleton width={240} height={28} />
          </div>
        </LoadingRegion>
      ) : (
        <>
          <section className="kura-section">
            <BalanceCards balance={balanceState.data} currency={account.currencyCode} />
            {balanceState.error ? <ErrorState error={balanceState.error} onRetry={balanceState.reload} /> : null}
          </section>

          <section className="kura-section">
            <Facts
              items={[
                { label: t('common.id'), value: account.accountId, mono: true },
                { label: t('common.currency'), value: account.currencyCode, mono: true },
                { label: t('common.owner'), value: account.ownerId ?? t('common.none'), mono: Boolean(account.ownerId) },
                { label: t('accounts.allowNegative'), value: <Icon name={account.allowNegative ? 'check' : 'remove'} /> },
                { label: t('common.created'), value: formatDateTime(account.createTime, locale) },
                { label: t('common.updated'), value: formatDateTime(account.updateTime, locale) },
              ]}
            />
          </section>
        </>
      )}

      <section className="kura-section">
        <div className="kura-section__header">
          <h2 className="kura-section__title md-typescale-title-medium">{t('accounts.holds')}</h2>
        </div>
        {holdsState.error ? (
          <ErrorState error={holdsState.error} onRetry={holdsState.reload} />
        ) : (
          <>
            <DataTable
              ariaLabel={t('accounts.holds')}
              columns={[
                { id: 'holdId', header: t('common.id'), cell: (row: Hold) => <span className="kura-mono">{shortId(row.holdId)}</span> },
                {
                  id: 'amount',
                  header: t('common.amount'),
                  align: 'end',
                  cell: (row: Hold) => <Money minorUnits={row.amount.minorUnits} currencyCode={row.amount.currencyCode} tone="pending" />,
                },
                {
                  id: 'expires',
                  header: t('holds.expires'),
                  cell: (row: Hold) => (row.expireTime ? formatDateTime(row.expireTime, locale) : t('common.none')),
                },
                { id: 'status', header: t('common.status'), cell: (row: Hold) => <StatusChip status={row.status} /> },
              ]}
              rows={holdsPager.pageRows}
              rowKey={(row) => row.holdId}
              loading={holdsState.loading}
              empty={<EmptyState icon="lock_clock" title={t('holds.empty')} hint={t('holds.emptyHint')} />}
            />
            <PaginationBar pager={holdsPager} ariaLabel={t('accounts.holds')} />
          </>
        )}
      </section>

      <section className="kura-section">
        <div className="kura-section__header">
          <h2 className="kura-section__title md-typescale-title-medium">{t('accounts.ledger')}</h2>
          <span className="kura-section__hint md-typescale-body-small">{t('accounts.ledgerHint')}</span>
        </div>
        {activityState.error ? (
          <ErrorState error={activityState.error} onRetry={activityState.reload} />
        ) : (
          <>
            <DataTable
              ariaLabel={t('accounts.ledger')}
              columns={[
              {
                id: 'time',
                header: t('common.created'),
                cell: (row: Transfer) => <span title={row.createTime}>{formatRelative(row.createTime, locale)}</span>,
              },
              {
                id: 'direction',
                header: t('common.amount'),
                align: 'end',
                cell: (row: Transfer) => {
                  const side = whichSide(accountId, row.sourceId, row.destinationId);
                  const credit = side === 'destination';
                  return (
                    <Money
                      minorUnits={row.amount.minorUnits}
                      currencyCode={row.amount.currencyCode}
                      tone={credit ? 'credit' : 'debit'}
                      sign
                    />
                  );
                },
              },
              {
                id: 'counterparty',
                header: t('common.account'),
                cell: (row: Transfer) => {
                  const other = counterparty(row);
                  return <span className="kura-mono">{other ? shortId(other) : '—'}</span>;
                },
              },
              { id: 'kind', header: t('transfers.kind'), cell: (row: Transfer) => t(kindKey(row.kind)) },
              { id: 'status', header: t('common.status'), cell: (row: Transfer) => <StatusChip status={row.status} /> },
            ]}
            rows={activityPager.pageRows}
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
            <PaginationBar pager={activityPager} ariaLabel={t('accounts.ledger')} />
          </>
        )}
      </section>

      <AmountDialog
        open={amountAction !== null}
        action={amountAction}
        account={account}
        onClose={() => setAmountAction(null)}
        onDone={reload}
      />
      <StatusDialog
        open={statusAction !== null}
        action={statusAction}
        account={account}
        onClose={() => setStatusAction(null)}
        onDone={reload}
      />
    </div>
  );
}

function BalanceCards({ balance, currency }: { balance: Balance | undefined; currency: string }) {
  const { t } = useI18n();
  if (!balance) {
    return (
      <LoadingRegion label={t('a11y.loading')}>
        <div className="kura-card-grid">
          {[0, 1, 2].map((i) => (
            <div key={i} className="kura-card kura-card--skeleton">
              <Skeleton width={96} height={14} />
              <Skeleton width={150} height={30} />
            </div>
          ))}
        </div>
      </LoadingRegion>
    );
  }
  const cards: Array<{ label: string; minor: string }> = [
    { label: t('accounts.balance'), minor: balance.minorUnits },
    { label: t('accounts.holds'), minor: balance.holdsMinorUnits },
    { label: t('accounts.available'), minor: balance.availableMinorUnits },
  ];
  return (
    <LoadingRegion label={t('a11y.balanceChanged')}>
      <div className="kura-card-grid">
        {cards.map((card) => (
          <article className="kura-card kura-card--balance" key={card.label}>
            <span className="kura-card__label md-typescale-label-medium">{card.label}</span>
            <span className="kura-card__value md-typescale-headline-small">
              <Money minorUnits={card.minor} currencyCode={currency} tone={card.label === t('accounts.holds') ? 'pending' : 'neutral'} />
            </span>
          </article>
        ))}
      </div>
    </LoadingRegion>
  );
}

function AmountDialog({
  open,
  action,
  account,
  onClose,
  onDone,
}: {
  open: boolean;
  action: AmountAction | null;
  account: Account | undefined;
  onClose: () => void;
  onDone: () => void;
}) {
  const { t } = useI18n();
  const snackbar = useSnackbar();
  const idempotencyKey = useIdempotencyKey(open);

  const [amount, setAmount] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<ApiError>();

  const currency = account?.currencyCode ?? '';
  const minor = parseMinor(amount, currency);

  const submit = async () => {
    if (!account || !action || minor === null) return;
    setSubmitting(true);
    setError(undefined);
    try {
      if (action === 'deposit') await api.deposit(account.accountId, currency, minor, idempotencyKey.current);
      else await api.withdraw(account.accountId, currency, minor, idempotencyKey.current);
    } catch (cause) {
      setError(asApiError(cause));
      setSubmitting(false);
      return;
    }
    setSubmitting(false);
    setAmount('');
    snackbar.show(t('common.saved'));
    onDone();
    onClose();
  };

  return (
    <ModalDialog
      open={open}
      headline={action === 'withdraw' ? t('accounts.withdraw') : t('accounts.deposit')}
      onClosed={onClose}
      onCancel={onClose}
      actions={
        <>
          <md-text-button type="button" onClick={onClose} disabled={submitting}>
            {t('common.cancel')}
          </md-text-button>
          <md-filled-button type="button" onClick={submit} disabled={submitting || minor === null}>
            {submitting ? <md-circular-progress indeterminate slot="icon" /> : <Icon slot="icon" name="check" />}
            {t('common.confirm')}
          </md-filled-button>
        </>
      }
    >
      <div className="kura-form">
        <TextField
          label={t('common.amount')}
          value={amount}
          onValueChange={setAmount}
          prefixText={currency}
          inputMode="decimal"
          autofocus
          error={Boolean(error) || (amount.trim() !== '' && minor === null)}
          errorText={error ? error.message : amount.trim() !== '' && minor === null ? t('error.validation') : undefined}
        />
      </div>
    </ModalDialog>
  );
}

function StatusDialog({
  open,
  action,
  account,
  onClose,
  onDone,
}: {
  open: boolean;
  action: StatusAction | null;
  account: Account | undefined;
  onClose: () => void;
  onDone: () => void;
}) {
  const { t } = useI18n();
  const snackbar = useSnackbar();
  const idempotencyKey = useIdempotencyKey(open);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<ApiError>();

  const label = action ? t(`accounts.${action}` as 'accounts.freeze') : '';

  const submit = async () => {
    if (!account || !action) return;
    setSubmitting(true);
    setError(undefined);
    try {
      await api.setAccountStatus(account.accountId, action, account.etag, idempotencyKey.current);
    } catch (cause) {
      setError(asApiError(cause));
      setSubmitting(false);
      return;
    }
    setSubmitting(false);
    snackbar.show(t('common.saved'));
    onDone();
    onClose();
  };

  return (
    <ModalDialog
      open={open}
      type="alert"
      headline={label}
      onClosed={onClose}
      onCancel={onClose}
      actions={
        <>
          <md-text-button type="button" onClick={onClose} disabled={submitting}>
            {t('common.cancel')}
          </md-text-button>
          <md-filled-button type="button" onClick={submit} disabled={submitting}>
            {submitting ? <md-circular-progress indeterminate slot="icon" /> : <Icon slot="icon" name="check" />}
            {t('common.confirm')}
          </md-filled-button>
        </>
      }
    >
      {error ? <ErrorState error={error} onRetry={submit} /> : null}
      <p className="md-typescale-body-medium">
        {label} · <span className="kura-mono">{account?.accountId ?? ''}</span>
      </p>
    </ModalDialog>
  );
}
