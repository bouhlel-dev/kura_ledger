// Reconciliation: check the ledger against itself (debits equal credits per
// currency, materialised balances still match the entry log) and, optionally,
// against an external settlement file. The run is a long-running operation, so
// the screen starts it, polls the operation, then renders the stored report.

import { useEffect, useMemo, useState } from 'react';

import { ApiError, api, asApiError } from '../api/client';
import type { Reconciliation } from '../api/types';
import { DataTable } from '../components/DataTable';
import { ModalDialog } from '../components/Dialog';
import { EmptyState } from '../components/EmptyState';
import { ErrorState } from '../components/ErrorState';
import { Icon } from '../components/Icon';
import { Money } from '../components/Money';
import { PageHeader } from '../components/PageHeader';
import { PaginationBar, usePagination } from '../components/Pagination';
import { LoadingRegion, Skeleton } from '../components/Skeleton';
import { StatusChip } from '../components/StatusChip';
import { useSnackbar } from '../components/Snackbar';
import { useAsync } from '../hooks/useAsync';
import { useI18n } from '../i18n';
import { formatNumber, formatRelative } from '../money/format';
import { matches, useSearch } from '../app/search';
import { shortId, useIdempotencyKey } from './common';

export function ReconciliationScreen() {
  const { t, locale } = useI18n();
  const { query } = useSearch();

  const listState = useAsync(async (signal) => {
    const response = await api.listReconciliations({ pageSize: 50 }, signal);
    return response.reconciliations;
  }, []);

  const [selectedId, setSelectedId] = useState<string>();
  const [startOpen, setStartOpen] = useState(false);

  // Default to the newest report so the screen is useful on first load.
  const rows = listState.data ?? [];
  useEffect(() => {
    if (!selectedId && rows.length > 0) setSelectedId(rows[0].reconciliationId);
  }, [rows, selectedId]);

  const reportState = useAsync(async (signal) => {
    if (!selectedId) return undefined;
    return api.getReconciliation(selectedId, signal);
  }, [selectedId]);

  const visible = useMemo(
    () => rows.filter((row) => matches(query, row.reconciliationId, row.status)),
    [rows, query],
  );
  const pager = usePagination(visible, undefined, query);

  const report = reportState.data;

  return (
    <div className="kura-stack">
      <PageHeader title={t('recon.title')} subtitle={t('recon.subtitle')}>
        <md-filled-button onClick={() => setStartOpen(true)}>
          <Icon slot="icon" name="fact_check" />
          {t('recon.start')}
        </md-filled-button>
      </PageHeader>

      {listState.error ? (
        <ErrorState error={listState.error} onRetry={listState.reload} />
      ) : (
        <>
          <DataTable
            ariaLabel={t('recon.title')}
            caption={t('recon.subtitle')}
            columns={[
            {
              id: 'time',
              header: t('common.created'),
              cell: (row: Reconciliation) => <span title={row.createTime}>{formatRelative(row.createTime, locale)}</span>,
            },
            { id: 'status', header: t('common.status'), cell: (row: Reconciliation) => <StatusChip status={row.status} /> },
            {
              id: 'debits',
              header: t('recon.totalDebits'),
              align: 'end',
              cell: (row: Reconciliation) => <span className="kura-mono">{row.totalDebits}</span>,
            },
            {
              id: 'credits',
              header: t('recon.totalCredits'),
              align: 'end',
              cell: (row: Reconciliation) => <span className="kura-mono">{row.totalCredits}</span>,
            },
            { id: 'drift', header: t('recon.snapshotDrift'), align: 'end', cell: (row: Reconciliation) => formatNumber(row.snapshotDriftCount, locale) },
            { id: 'mismatch', header: t('recon.settlementMismatches'), align: 'end', cell: (row: Reconciliation) => formatNumber(row.settlementMismatchCount, locale) },
          ]}
          rows={pager.pageRows}
          rowKey={(row) => row.reconciliationId}
          loading={listState.loading}
          onRowClick={(row) => setSelectedId(row.reconciliationId)}
          empty={
            <EmptyState
              icon="fact_check"
              title={t('recon.empty')}
              hint={t('recon.emptyHint')}
              action={<md-filled-tonal-button onClick={() => setStartOpen(true)}>{t('recon.start')}</md-filled-tonal-button>}
            />
          }
        />
          <PaginationBar pager={pager} ariaLabel={t('recon.title')} />
        </>
      )}

      <section className="kura-section">
        <div className="kura-section__header">
          <h2 className="kura-section__title md-typescale-title-medium">{t('recon.report')}</h2>
          {report ? <span className="kura-mono">{shortId(report.reconciliationId)}</span> : null}
        </div>
        {reportState.error ? (
          <ErrorState error={reportState.error} onRetry={reportState.reload} />
        ) : reportState.loading && !report ? (
          <LoadingRegion label={t('a11y.loading')}>
            <div className="kura-card kura-card--skeleton">
              <Skeleton width={200} height={18} />
              <Skeleton width={320} height={18} />
            </div>
          </LoadingRegion>
        ) : report ? (
          <Report report={report} />
        ) : (
          <EmptyState icon="fact_check" title={t('recon.empty')} hint={t('recon.emptyHint')} />
        )}
      </section>

      <StartDialog
        open={startOpen}
        onClose={() => setStartOpen(false)}
        onDone={(operationId) => {
          listState.reload();
          setSelectedId(undefined);
          void operationId;
        }}
      />
    </div>
  );
}

function Report({ report }: { report: Reconciliation }) {
  const { t, locale } = useI18n();
  const details = report.details;
  const balanced = details?.balanced ?? false;

  return (
    <div className="kura-stack">
      <div className="kura-row">
        <span className={`kura-status kura-status--${balanced ? 'positive' : 'negative'}`}>
          <Icon name={balanced ? 'check_circle' : 'error'} className="kura-status__icon" />
          {balanced ? t('recon.balanced') : t('recon.unbalanced')}
        </span>
        <span className="kura-spacer" />
        <span className="kura-mono md-typescale-body-small">
          {t('recon.totalDebits')} {report.totalDebits} · {t('recon.totalCredits')} {report.totalCredits}
        </span>
      </div>

      {details && details.currencies.length > 0 ? (
        <div className="kura-section">
          <h3 className="kura-section__title md-typescale-title-small">{t('recon.byCurrency')}</h3>
          <DataTable
            ariaLabel={t('recon.byCurrency')}
            columns={[
              { id: 'currency', header: t('common.currency'), cell: (row) => <span className="kura-mono">{row.currency}</span> },
              {
                id: 'debits',
                header: t('recon.totalDebits'),
                align: 'end',
                cell: (row) => <Money minorUnits={row.debits} currencyCode={row.currency} tone="debit" />,
              },
              {
                id: 'credits',
                header: t('recon.totalCredits'),
                align: 'end',
                cell: (row) => <Money minorUnits={row.credits} currencyCode={row.currency} tone="credit" />,
              },
            ]}
            rows={details.currencies}
            rowKey={(row) => row.currency}
          />
        </div>
      ) : null}

      <div className="kura-section">
        <h3 className="kura-section__title md-typescale-title-small">{t('recon.snapshotDrift')}</h3>
        <p className="kura-section__hint md-typescale-body-small">{t('recon.driftHint')}</p>
        <DataTable
          ariaLabel={t('recon.snapshotDrift')}
          columns={[
            { id: 'account', header: t('recon.driftAccount'), cell: (row) => <span className="kura-mono">{row.accountId}</span> },
            { id: 'snapshot', header: t('recon.snapshot'), align: 'end', cell: (row) => <span className="kura-mono">{row.snapshotMinor}</span> },
            { id: 'derived', header: t('recon.derived'), align: 'end', cell: (row) => <span className="kura-mono">{row.derivedMinor}</span> },
          ]}
          rows={details?.snapshotDrifts ?? []}
          rowKey={(row) => row.accountId}
          empty={<EmptyState icon="check_circle" title={t('recon.balanced')} />}
        />
      </div>

      {details?.settlement ? (
        <div className="kura-section">
          <div className="kura-section__header">
            <h3 className="kura-section__title md-typescale-title-small">{t('recon.settlementMismatches')}</h3>
            <span className="kura-mono md-typescale-body-small">
              {t('recon.rows')} {formatNumber(details.settlement.rows, locale)}
            </span>
          </div>
          <DataTable
            ariaLabel={t('recon.settlementMismatches')}
            columns={[
              { id: 'transfer', header: t('recon.mismatchTransfer'), cell: (row) => <span className="kura-mono">{shortId(row.transferId)}</span> },
              { id: 'reason', header: t('recon.mismatchReason'), cell: (row) => row.reason },
            ]}
            rows={details.settlement.mismatches}
            rowKey={(row) => row.transferId}
            empty={<EmptyState icon="check_circle" title={t('recon.balanced')} />}
          />
        </div>
      ) : null}
    </div>
  );
}

function StartDialog({ open, onClose, onDone }: { open: boolean; onClose: () => void; onDone: (operationId: string) => void }) {
  const { t } = useI18n();
  const snackbar = useSnackbar();
  const idempotencyKey = useIdempotencyKey(open);
  const [csv, setCsv] = useState('');
  const [running, setRunning] = useState(false);
  const [waiting, setWaiting] = useState(false);
  const [error, setError] = useState<ApiError>();

  const start = async () => {
    setRunning(true);
    setError(undefined);
    try {
      const operation = await api.startReconciliation(csv.trim() || undefined);
      setWaiting(true);
      const finished = await api.pollOperation(operation.operationId, { intervalMs: 1000, timeoutMs: 30_000 });
      setWaiting(false);
      setRunning(false);
      if (!finished.done) {
        snackbar.show(t('recon.awaiting'));
      } else {
        snackbar.show(t('common.saved'));
      }
      onDone(finished.operationId);
      onClose();
    } catch (cause) {
      setWaiting(false);
      setRunning(false);
      setError(asApiError(cause));
    }
  };

  // The key is only meaningful for the start call; refresh it whenever the
  // dialog opens.
  void idempotencyKey;

  return (
    <ModalDialog
      open={open}
      headline={t('recon.start')}
      onClosed={onClose}
      onCancel={onClose}
      actions={
        <>
          <md-text-button type="button" onClick={onClose} disabled={running}>
            {t('common.cancel')}
          </md-text-button>
          <md-filled-button type="button" onClick={start} disabled={running}>
            {running ? <md-circular-progress indeterminate slot="icon" /> : <Icon slot="icon" name="play_arrow" />}
            {t('recon.start')}
          </md-filled-button>
        </>
      }
    >
      <div className="kura-form">
        <label className="md-typescale-body-small kura-card__label" htmlFor="kura-settlement">
          {t('recon.settlementCsv')}
        </label>
        <textarea
          id="kura-settlement"
          className="kura-textarea kura-mono"
          rows={6}
          value={csv}
          placeholder={'transfer_id,amount_minor,currency'}
          onChange={(event) => setCsv(event.target.value)}
        />
        <p className="kura-section__hint md-typescale-body-small">{t('recon.settlementHint')}</p>
        {waiting ? (
          <div className="kura-progress">
            <md-linear-progress indeterminate />
            <span className="md-typescale-body-small">{t('recon.running')}</span>
          </div>
        ) : null}
        {error ? <ErrorState error={error} onRetry={start} /> : null}
      </div>
    </ModalDialog>
  );
}
