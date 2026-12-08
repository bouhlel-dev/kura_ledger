// Holds: funds reserved without moving. A hold lowers the available balance
// while leaving the ledger balance untouched, so it is its own resource.

import { useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';

import { ApiError, api, asApiError } from '../api/client';
import type { Hold } from '../api/types';
import { DataTable } from '../components/DataTable';
import { ModalDialog } from '../components/Dialog';
import { EmptyState } from '../components/EmptyState';
import { ErrorState } from '../components/ErrorState';
import { Icon } from '../components/Icon';
import { Money } from '../components/Money';
import { PageHeader } from '../components/PageHeader';
import { PaginationBar, usePagination } from '../components/Pagination';
import { StatusChip } from '../components/StatusChip';
import { Select, TextField } from '../components/inputs';
import { useSnackbar } from '../components/Snackbar';
import { useAsync } from '../hooks/useAsync';
import { useI18n } from '../i18n';
import { statusKey } from '../lib/labels';
import { formatDateTime, formatRelative } from '../money/format';
import { minorToInput, parseMinor } from '../money/parse';
import { matches, useSearch } from '../app/search';
import { eq, shortId, useAccountIndex, useAccounts, useIdempotencyKey } from './common';

const STATUSES = ['OPEN', 'CAPTURED', 'RELEASED', 'EXPIRED'];

export function Holds() {
  const { t, locale } = useI18n();
  const { query } = useSearch();
  const navigate = useNavigate();

  const [status, setStatus] = useState('');
  const [accountId, setAccountId] = useState('');

  const filter = useMemo(
    () => [status && eq('status', status), accountId && eq('accountId', accountId)].filter(Boolean).join(' AND '),
    [status, accountId],
  );

  const state = useAsync(async (signal) => {
    const response = await api.listHolds({ pageSize: 100, filter: filter || undefined }, signal);
    return response.holds;
  }, [filter]);

  const accounts = useAccounts();
  const accountIndex = useAccountIndex(accounts.data ?? []);
  const accountOptions = useMemo(
    () => [{ value: '', label: t('common.all') }, ...(accounts.data ?? []).map((a) => ({ value: a.accountId, label: `${a.accountId} · ${a.currencyCode}` }))],
    [accounts.data, t],
  );

  const [createOpen, setCreateOpen] = useState(false);
  const [captureTarget, setCaptureTarget] = useState<Hold | null>(null);
  const [releaseTarget, setReleaseTarget] = useState<Hold | null>(null);

  const rows = useMemo(
    () =>
      (state.data ?? []).filter((hold) =>
        matches(query, hold.holdId, hold.status, hold.accountId, accountIndex.get(hold.accountId)?.ownerId),
      ),
    [state.data, query, accountIndex],
  );
  const pager = usePagination(rows, undefined, `${filter}|${query}`);

  return (
    <div className="kura-stack">
      <PageHeader title={t('holds.title')} subtitle={t('holds.subtitle')}>
        <md-filled-button onClick={() => setCreateOpen(true)}>
          <Icon slot="icon" name="lock_clock" />
          {t('holds.new')}
        </md-filled-button>
      </PageHeader>

      <p className="kura-section__hint md-typescale-body-small">{t('holds.amountHint')}</p>

      <div className="kura-toolbar">
        <Select
          label={t('common.statusFilter')}
          value={status}
          options={[{ value: '', label: t('common.all') }, ...STATUSES.map((s) => ({ value: s, label: t(statusKey(s)) }))]}
          onValueChange={setStatus}
        />
        <Select label={t('common.account')} value={accountId} options={accountOptions} onValueChange={setAccountId} />
      </div>

      {state.error ? (
        <ErrorState error={state.error} onRetry={state.reload} />
      ) : (
        <>
          <DataTable
            ariaLabel={t('holds.title')}
            caption={t('holds.subtitle')}
            columns={[
            { id: 'holdId', header: t('common.id'), cell: (row: Hold) => <span className="kura-mono">{shortId(row.holdId)}</span> },
            {
              id: 'account',
              header: t('common.account'),
              cell: (row: Hold) => (
                <button type="button" className="kura-link kura-mono" onClick={() => navigate(`/accounts/${encodeURIComponent(row.accountId)}`)}>
                  {row.accountId}
                </button>
              ),
            },
            {
              id: 'amount',
              header: t('common.amount'),
              align: 'end',
              cell: (row: Hold) => <Money minorUnits={row.amount.minorUnits} currencyCode={row.amount.currencyCode} tone="pending" />,
            },
            {
              id: 'captured',
              header: t('holds.capturedAmount'),
              align: 'end',
              cell: (row: Hold) =>
                row.capturedAmount ? (
                  <Money minorUnits={row.capturedAmount.minorUnits} currencyCode={row.capturedAmount.currencyCode} />
                ) : (
                  <span className="kura-mono">—</span>
                ),
            },
            { id: 'status', header: t('common.status'), cell: (row: Hold) => <StatusChip status={row.status} /> },
            {
              id: 'time',
              header: t('common.created'),
              cell: (row: Hold) => <span title={row.createTime}>{formatRelative(row.createTime, locale)}</span>,
            },
            {
              id: 'actions',
              header: t('common.actions'),
              align: 'end',
              cell: (row: Hold) =>
                row.status === 'OPEN' ? (
                  <span className="kura-inline">
                    <md-text-button type="button" onClick={() => setCaptureTarget(row)}>
                      {t('holds.capture')}
                    </md-text-button>
                    <md-text-button type="button" onClick={() => setReleaseTarget(row)}>
                      {t('holds.release')}
                    </md-text-button>
                  </span>
                ) : (
                  <span className="kura-mono">{row.expireTime ? formatDateTime(row.expireTime, locale) : '—'}</span>
                ),
            },
          ]}
          rows={pager.pageRows}
          rowKey={(row) => row.holdId}
          loading={state.loading}
          empty={
            <EmptyState
              icon="lock_clock"
              title={query || filter ? t('common.noResults') : t('holds.empty')}
              hint={query || filter ? t('common.noResultsHint') : t('holds.emptyHint')}
              action={
                <md-filled-tonal-button onClick={() => setCreateOpen(true)}>{t('holds.new')}</md-filled-tonal-button>
              }
            />
          }
        />
          <PaginationBar pager={pager} ariaLabel={t('holds.title')} />
        </>
      )}

      <CreateHoldDialog open={createOpen} onClose={() => setCreateOpen(false)} onDone={state.reload} />
      <CaptureHoldDialog hold={captureTarget} onClose={() => setCaptureTarget(null)} onDone={state.reload} />
      <ReleaseHoldDialog hold={releaseTarget} onClose={() => setReleaseTarget(null)} onDone={state.reload} />
    </div>
  );
}

function CreateHoldDialog({ open, onClose, onDone }: { open: boolean; onClose: () => void; onDone: () => void }) {
  const { t } = useI18n();
  const snackbar = useSnackbar();
  const idempotencyKey = useIdempotencyKey(open);
  const accounts = useAccounts();

  const [accountId, setAccountId] = useState('');
  const [amount, setAmount] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<ApiError>();

  const account = (accounts.data ?? []).find((a) => a.accountId === accountId);
  const currency = account?.currencyCode ?? '';
  const parsed = currency ? parseMinor(amount, currency) : null;

  const submit = async () => {
    if (!account || parsed === null) return;
    setSubmitting(true);
    setError(undefined);
    try {
      await api.createHold(
        { accountId: account.accountId, amount: { currencyCode: currency, minorUnits: parsed } },
        idempotencyKey.current,
      );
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
      headline={t('holds.new')}
      onClosed={onClose}
      onCancel={onClose}
      actions={
        <>
          <md-text-button type="button" onClick={onClose} disabled={submitting}>
            {t('common.cancel')}
          </md-text-button>
          <md-filled-button type="button" onClick={submit} disabled={submitting || parsed === null}>
            {submitting ? <md-circular-progress indeterminate slot="icon" /> : <Icon slot="icon" name="lock_clock" />}
            {t('common.confirm')}
          </md-filled-button>
        </>
      }
    >
      <div className="kura-form">
        <Select
          label={t('common.account')}
          value={accountId}
          options={[{ value: '', label: t('common.none') }, ...(accounts.data ?? []).map((a) => ({ value: a.accountId, label: `${a.accountId} · ${a.currencyCode}` }))]}
          required
          onValueChange={(value) => {
            setAccountId(value);
            setAmount('');
          }}
        />
        <TextField
          label={t('common.amount')}
          value={amount}
          onValueChange={setAmount}
          prefixText={currency}
          inputMode="decimal"
          disabled={!account}
          supportingText={t('holds.amountHint')}
          error={Boolean(error) || (amount.trim() !== '' && parsed === null)}
          errorText={error ? error.message : amount.trim() !== '' && parsed === null ? t('error.validation') : undefined}
        />
      </div>
    </ModalDialog>
  );
}

function CaptureHoldDialog({ hold, onClose, onDone }: { hold: Hold | null; onClose: () => void; onDone: () => void }) {
  const { t } = useI18n();
  const snackbar = useSnackbar();
  const open = hold !== null;
  const idempotencyKey = useIdempotencyKey(open);

  const [amount, setAmount] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<ApiError>();

  const currency = hold?.amount.currencyCode ?? '';
  const parsed = amount.trim() === '' ? null : parseMinor(amount, currency);
  const tooMuch = parsed !== null && hold !== null && BigInt(parsed) > BigInt(hold.amount.minorUnits);

  const submit = async () => {
    if (!hold) return;
    setSubmitting(true);
    setError(undefined);
    try {
      const body = parsed === null ? undefined : { currencyCode: currency, minorUnits: parsed };
      await api.captureHold(hold.holdId, body, idempotencyKey.current);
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
      headline={t('holds.capture')}
      onClosed={onClose}
      onCancel={onClose}
      actions={
        <>
          <md-text-button type="button" onClick={onClose} disabled={submitting}>
            {t('common.cancel')}
          </md-text-button>
          <md-filled-button type="button" onClick={submit} disabled={submitting || tooMuch}>
            {submitting ? <md-circular-progress indeterminate slot="icon" /> : <Icon slot="icon" name="check" />}
            {t('common.confirm')}
          </md-filled-button>
        </>
      }
    >
      <div className="kura-form">
        <p className="md-typescale-body-medium">
          {t('common.amount')}:{' '}
          {hold ? <Money minorUnits={hold.amount.minorUnits} currencyCode={hold.amount.currencyCode} /> : null}
        </p>
        <TextField
          label={t('common.amount')}
          value={amount}
          onValueChange={setAmount}
          prefixText={currency}
          inputMode="decimal"
          placeholder={hold ? minorToInput(hold.amount.minorUnits, currency) : undefined}
          supportingText={t('holds.amountHint')}
          autofocus
          error={Boolean(error) || tooMuch}
          errorText={error ? error.message : tooMuch ? t('error.validation') : undefined}
        />
      </div>
    </ModalDialog>
  );
}

function ReleaseHoldDialog({ hold, onClose, onDone }: { hold: Hold | null; onClose: () => void; onDone: () => void }) {
  const { t } = useI18n();
  const snackbar = useSnackbar();
  const open = hold !== null;
  const idempotencyKey = useIdempotencyKey(open);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<ApiError>();

  const submit = async () => {
    if (!hold) return;
    setSubmitting(true);
    setError(undefined);
    try {
      await api.releaseHold(hold.holdId, idempotencyKey.current);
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
      headline={t('holds.release')}
      onClosed={onClose}
      onCancel={onClose}
      actions={
        <>
          <md-text-button type="button" onClick={onClose} disabled={submitting}>
            {t('common.cancel')}
          </md-text-button>
          <md-filled-button type="button" onClick={submit} disabled={submitting}>
            {submitting ? <md-circular-progress indeterminate slot="icon" /> : <Icon slot="icon" name="lock_open" />}
            {t('common.confirm')}
          </md-filled-button>
        </>
      }
    >
      {error ? <ErrorState error={error} /> : null}
      <p className="md-typescale-body-medium kura-mono">{hold?.holdId ?? ''}</p>
    </ModalDialog>
  );
}
