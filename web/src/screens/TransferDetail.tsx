// One transfer: the balanced journal it produced, and the refund actions that
// reverse it (in full, or in part).

import { useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';

import { ApiError, api, asApiError } from '../api/client';
import type { Entry, Transfer } from '../api/types';
import { CopyButton } from '../components/CopyButton';
import { DataTable } from '../components/DataTable';
import { ModalDialog } from '../components/Dialog';
import { EmptyState } from '../components/EmptyState';
import { ErrorState, isNotFound } from '../components/ErrorState';
import { Icon } from '../components/Icon';
import { Money } from '../components/Money';
import { PageHeader } from '../components/PageHeader';
import { LoadingRegion, Skeleton } from '../components/Skeleton';
import { StatusChip } from '../components/StatusChip';
import { TextField } from '../components/inputs';
import { useSnackbar } from '../components/Snackbar';
import { useAsync } from '../hooks/useAsync';
import { useI18n } from '../i18n';
import { directionKey, kindKey, moneyToneForKind } from '../lib/labels';
import { formatDateTime } from '../money/format';
import { minorToInput, parseMinor } from '../money/parse';
import { BackButton, Facts, useIdempotencyKey } from './common';

export function TransferDetail() {
  const { t, locale } = useI18n();
  const { transferId = '' } = useParams();
  const navigate = useNavigate();

  const transferState = useAsync((signal) => api.getTransfer(transferId, signal), [transferId]);
  const transfer = transferState.data;

  const journalId = transfer?.journalId ?? '';
  const journalState = useAsync(async (signal) => {
    if (!journalId) return undefined;
    return api.getJournal(journalId, signal);
  }, [journalId]);

  const [refundOpen, setRefundOpen] = useState(false);

  if (isNotFound(transferState.error)) {
    return (
      <div className="kura-stack">
        <BackButton to="/transfers" label={t('transfers.title')} />
        <EmptyState icon="search_off" title={t('transfers.notFound', { id: transferId })} hint={t('error.notFoundHint')} />
      </div>
    );
  }

  if (transferState.error) {
    return <ErrorState error={transferState.error} onRetry={transferState.reload} fullPage />;
  }

  const remaining = transfer
    ? (BigInt(transfer.amount.minorUnits) - BigInt(transfer.refundedAmount.minorUnits)).toString()
    : '0';
  const canRefund =
    transfer !== undefined &&
    transfer.status === 'COMPLETED' &&
    transfer.kind !== 'REFUND' &&
    BigInt(remaining) > 0n;

  const entries: Entry[] = journalState.data?.entries ?? [];

  return (
    <div className="kura-stack">
      <BackButton to="/transfers" label={t('transfers.title')} />

      <PageHeader title={transfer ? t(kindKey(transfer.kind)) : t('common.loading')}>
        {transfer ? <StatusChip status={transfer.status} /> : null}
        {canRefund ? (
          <md-filled-tonal-button type="button" onClick={() => setRefundOpen(true)}>
            <Icon slot="icon" name="undo" />
            {t('transfers.refund')}
          </md-filled-tonal-button>
        ) : null}
      </PageHeader>

      {!transfer ? (
        <LoadingRegion label={t('a11y.loading')}>
          <div className="kura-card kura-card--skeleton">
            <Skeleton width={200} height={16} />
            <Skeleton width={280} height={30} />
          </div>
        </LoadingRegion>
      ) : (
        <>
          <section className="kura-section">
            <div className="kura-card-grid">
              <article className="kura-card kura-card--balance">
                <span className="kura-card__label md-typescale-label-medium">{t('common.amount')}</span>
                <span className="kura-card__value md-typescale-headline-small">
                  <Money
                    minorUnits={transfer.amount.minorUnits}
                    currencyCode={transfer.amount.currencyCode}
                    tone={moneyToneForKind(transfer.kind)}
                    sign={transfer.kind === 'DEPOSIT' || transfer.kind === 'WITHDRAWAL'}
                  />
                </span>
              </article>
              {transfer.destinationAmount ? (
                <article className="kura-card kura-card--balance">
                  <span className="kura-card__label md-typescale-label-medium">{t('transfers.destinationAmount')}</span>
                  <span className="kura-card__value md-typescale-headline-small">
                    <Money
                      minorUnits={transfer.destinationAmount.minorUnits}
                      currencyCode={transfer.destinationAmount.currencyCode}
                    />
                  </span>
                  <span className="kura-card__meta md-typescale-body-small">{t('transfers.crossCurrency')}</span>
                </article>
              ) : null}
              {BigInt(transfer.refundedAmount.minorUnits) > 0n ? (
                <article className="kura-card kura-card--balance">
                  <span className="kura-card__label md-typescale-label-medium">{t('transfers.refunded')}</span>
                  <span className="kura-card__value md-typescale-headline-small">
                    <Money
                      minorUnits={transfer.refundedAmount.minorUnits}
                      currencyCode={transfer.refundedAmount.currencyCode}
                      tone="debit"
                    />
                  </span>
                  <span className="kura-card__meta md-typescale-body-small">
                    {t('common.amount')} {formatDateTime(transfer.createTime, locale)}
                  </span>
                </article>
              ) : null}
            </div>
          </section>

          <section className="kura-section">
            <Facts
              items={[
                { label: t('common.id'), value: transfer.transferId, mono: true },
                {
                  label: t('transfers.source'),
                  value: transfer.sourceId ? (
                    <span className="kura-inline">
                      <button type="button" className="kura-link kura-mono" onClick={() => navigate(`/accounts/${encodeURIComponent(transfer.sourceId ?? '')}`)}>
                        {transfer.sourceId}
                      </button>
                      <CopyButton value={transfer.sourceId} />
                    </span>
                  ) : (
                    t('common.none')
                  ),
                },
                {
                  label: t('transfers.destination'),
                  value: transfer.destinationId ? (
                    <span className="kura-inline">
                      <button type="button" className="kura-link kura-mono" onClick={() => navigate(`/accounts/${encodeURIComponent(transfer.destinationId ?? '')}`)}>
                        {transfer.destinationId}
                      </button>
                      <CopyButton value={transfer.destinationId} />
                    </span>
                  ) : (
                    t('common.none')
                  ),
                },
                { label: t('common.requestId'), value: transfer.requestId, mono: true },
                { label: t('common.created'), value: formatDateTime(transfer.createTime, locale) },
                {
                  label: t('transfers.entries'),
                  value: journalState.data ? journalState.data.journalId : t('common.none'),
                  mono: true,
                },
              ]}
            />
          </section>

          <section className="kura-section">
            <div className="kura-section__header">
              <h2 className="kura-section__title md-typescale-title-medium">{t('common.entries')}</h2>
            </div>
            {journalState.error ? (
              <ErrorState error={journalState.error} onRetry={journalState.reload} />
            ) : (
              <DataTable
                ariaLabel={t('common.entries')}
                columns={[
                  {
                    id: 'account',
                    header: t('common.account'),
                    cell: (row: Entry) => <span className="kura-mono">{row.accountId}</span>,
                  },
                  {
                    id: 'direction',
                    header: t('transfers.entry'),
                    cell: (row: Entry) => t(directionKey(row.direction)),
                  },
                  {
                    id: 'amount',
                    header: t('common.amount'),
                    align: 'end',
                    cell: (row: Entry) => (
                      <Money
                        minorUnits={row.amount.minorUnits}
                        currencyCode={row.amount.currencyCode}
                        tone={row.direction === 'CREDIT' ? 'credit' : 'debit'}
                        sign
                      />
                    ),
                  },
                ]}
                rows={entries}
                rowKey={(row) => `${row.accountId}:${row.direction}`}
                loading={journalState.loading && entries.length === 0}
                empty={<EmptyState icon="receipt_long" title={t('common.noResults')} />}
              />
            )}
          </section>
        </>
      )}

      <RefundDialog
        open={refundOpen}
        transfer={transfer}
        remaining={remaining}
        onClose={() => setRefundOpen(false)}
        onDone={transferState.reload}
      />
    </div>
  );
}

function RefundDialog({
  open,
  transfer,
  remaining,
  onClose,
  onDone,
}: {
  open: boolean;
  transfer: Transfer | undefined;
  remaining: string;
  onClose: () => void;
  onDone: () => void;
}) {
  const { t } = useI18n();
  const snackbar = useSnackbar();
  const idempotencyKey = useIdempotencyKey(open);
  const [amount, setAmount] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<ApiError>();

  const currency = transfer?.amount.currencyCode ?? '';
  const parsed = amount.trim() === '' ? null : parseMinor(amount, currency);
  const tooMuch = parsed !== null && BigInt(parsed) > BigInt(remaining);

  const submit = async (full: boolean) => {
    if (!transfer) return;
    setSubmitting(true);
    setError(undefined);
    try {
      const body =
        full || parsed === null
          ? {}
          : { amount: { currencyCode: currency, minorUnits: parsed } };
      await api.refundTransfer(transfer.transferId, body, idempotencyKey.current);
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
      headline={t('transfers.refund')}
      onClosed={onClose}
      onCancel={onClose}
      actions={
        <>
          <md-text-button type="button" onClick={onClose} disabled={submitting}>
            {t('common.cancel')}
          </md-text-button>
          <md-outlined-button type="button" onClick={() => submit(true)} disabled={submitting}>
            {t('transfers.refundFull')}
          </md-outlined-button>
          <md-filled-button type="button" onClick={() => submit(false)} disabled={submitting || parsed === null || tooMuch}>
            {submitting ? <md-circular-progress indeterminate slot="icon" /> : <Icon slot="icon" name="undo" />}
            {t('transfers.refundPartial')}
          </md-filled-button>
        </>
      }
    >
      <div className="kura-form">
        <p className="md-typescale-body-medium">
          {t('common.amount')}: <Money minorUnits={remaining} currencyCode={currency} />
        </p>
        <TextField
          label={t('transfers.refundPartial')}
          value={amount}
          onValueChange={setAmount}
          prefixText={currency}
          inputMode="decimal"
          placeholder={minorToInput(remaining, currency)}
          autofocus
          error={Boolean(error) || tooMuch}
          errorText={error ? error.message : tooMuch ? t('error.validation') : undefined}
        />
      </div>
    </ModalDialog>
  );
}
