// Webhooks: the endpoints that receive signed ledger events, and the delivery
// log that shows how each attempt went. Deliveries that exhaust their retries
// land in the dead-letter queue and can be revived from here.

import { useMemo, useState } from 'react';

import { ApiError, api, asApiError } from '../api/client';
import type { WebhookDelivery, WebhookEndpoint } from '../api/types';
import { CopyButton } from '../components/CopyButton';
import { DataTable } from '../components/DataTable';
import { ModalDialog } from '../components/Dialog';
import { EmptyState } from '../components/EmptyState';
import { ErrorState } from '../components/ErrorState';
import { Icon } from '../components/Icon';
import { PageHeader } from '../components/PageHeader';
import { PaginationBar, usePagination } from '../components/Pagination';
import { StatusChip } from '../components/StatusChip';
import { Checkbox, TextField } from '../components/inputs';
import { useSnackbar } from '../components/Snackbar';
import { useAsync } from '../hooks/useAsync';
import { useI18n } from '../i18n';
import { formatDateTime, formatRelative } from '../money/format';
import { matches, useSearch } from '../app/search';
import { shortId, useIdempotencyKey } from './common';

/** Every event the ledger emits; an empty subscription means all of them. */
const EVENT_TYPES = [
  'account.created',
  'account.status_changed',
  'transfer.completed',
  'transfer.refunded',
  'hold.created',
  'hold.captured',
  'hold.released',
];

type Tab = 'endpoints' | 'deliveries';

export function Webhooks() {
  const { t } = useI18n();
  const { query } = useSearch();

  const [tab, setTab] = useState<Tab>('endpoints');
  const [createOpen, setCreateOpen] = useState(false);
  const [createdSecret, setCreatedSecret] = useState<string | undefined>();
  const [payload, setPayload] = useState<WebhookDelivery | null>(null);

  const endpointsState = useAsync(async (signal) => {
    const response = await api.listWebhookEndpoints({ pageSize: 100 }, signal);
    return response.webhookEndpoints;
  }, []);

  const deliveriesState = useAsync(async (signal) => {
    const response = await api.listWebhookDeliveries({ pageSize: 100 }, signal);
    return response.webhookDeliveries;
  }, []);

  const endpoints = endpointsState.data ?? [];
  const deliveries = deliveriesState.data ?? [];

  const visibleEndpoints = useMemo(
    () => endpoints.filter((endpoint) => matches(query, endpoint.url, endpoint.webhookEndpointId, endpoint.status)),
    [endpoints, query],
  );

  const visibleDeliveries = useMemo(
    () =>
      deliveries.filter((delivery) =>
        matches(query, delivery.eventType, delivery.status, delivery.endpointId, delivery.lastError),
      ),
    [deliveries, query],
  );

  return (
    <div className="kura-stack">
      <PageHeader title={t('webhooks.title')} subtitle={t('webhooks.subtitle')}>
        <md-filled-button onClick={() => setCreateOpen(true)}>
          <Icon slot="icon" name="add_link" />
          {t('webhooks.newEndpoint')}
        </md-filled-button>
      </PageHeader>

      <div className="kura-toolbar" role="tablist" aria-label={t('webhooks.title')}>
        <md-filter-chip
          label={t('webhooks.endpoints')}
          selected={tab === 'endpoints'}
          onClick={() => setTab('endpoints')}
        />
        <md-filter-chip
          label={t('webhooks.deliveries')}
          selected={tab === 'deliveries'}
          onClick={() => setTab('deliveries')}
        />
        <span className="kura-spacer" />
        <md-text-button
          type="button"
          onClick={tab === 'endpoints' ? endpointsState.reload : deliveriesState.reload}
        >
          <Icon slot="icon" name="refresh" />
          {t('common.refresh')}
        </md-text-button>
      </div>

      {tab === 'endpoints' ? (
        <EndpointsTable
          state={endpointsState}
          rows={visibleEndpoints}
          query={query}
          onChanged={endpointsState.reload}
          onCreated={() => setCreateOpen(true)}
        />
      ) : (
        <DeliveriesTable
          state={deliveriesState}
          rows={visibleDeliveries}
          query={query}
          onChanged={deliveriesState.reload}
          onInspect={setPayload}
        />
      )}

      <CreateEndpointDialog
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        onDone={(secret) => {
          endpointsState.reload();
          if (secret) setCreatedSecret(secret);
        }}
      />

      <SecretDialog secret={createdSecret} onClose={() => setCreatedSecret(undefined)} />

      <PayloadDialog delivery={payload} onClose={() => setPayload(null)} />
    </div>
  );
}

function EndpointsTable({
  state,
  rows,
  query,
  onChanged,
  onCreated,
}: {
  state: ReturnType<typeof useAsync<WebhookEndpoint[]>>;
  rows: WebhookEndpoint[];
  query: string;
  onChanged: () => void;
  onCreated: () => void;
}) {
  const { t, locale } = useI18n();
  const snackbar = useSnackbar();
  const [busy, setBusy] = useState<string | null>(null);
  const pager = usePagination(rows, undefined, query);

  const toggle = async (endpoint: WebhookEndpoint) => {
    setBusy(endpoint.webhookEndpointId);
    try {
      if (endpoint.status === 'ACTIVE') await api.setWebhookEndpointStatus(endpoint.webhookEndpointId, 'disable');
      else await api.setWebhookEndpointStatus(endpoint.webhookEndpointId, 'enable');
      snackbar.show(t('common.saved'));
      onChanged();
    } catch (cause) {
      snackbar.show(asApiError(cause).message);
    } finally {
      setBusy(null);
    }
  };

  if (state.error) return <ErrorState error={state.error} onRetry={state.reload} />;

  return (
    <>
      <DataTable
        ariaLabel={t('webhooks.endpoints')}
        columns={[
        {
          id: 'url',
          header: t('webhooks.url'),
          cell: (row) => (
            <span className="kura-inline">
              <span className="kura-mono kura-ellipsis" title={row.url}>
                {row.url}
              </span>
              <CopyButton value={row.url} />
            </span>
          ),
        },
        {
          id: 'events',
          header: t('webhooks.events'),
          cell: (row) =>
            row.events.length === 0 ? (
              <span className="md-typescale-body-small">{t('common.all')}</span>
            ) : (
              <span className="kura-chips">
                {row.events.map((event) => (
                  <md-assist-chip key={event} label={event} />
                ))}
              </span>
            ),
        },
        { id: 'status', header: t('common.status'), cell: (row) => <StatusChip status={row.status} /> },
        {
          id: 'time',
          header: t('common.created'),
          cell: (row) => <span title={row.createTime}>{formatRelative(row.createTime, locale)}</span>,
        },
        {
          id: 'actions',
          header: t('common.actions'),
          align: 'end',
          cell: (row) => (
            <md-text-button type="button" onClick={() => toggle(row)} disabled={busy === row.webhookEndpointId}>
              {busy === row.webhookEndpointId
                ? t('common.loading')
                : row.status === 'ACTIVE'
                  ? t('webhooks.disable')
                  : t('webhooks.enable')}
            </md-text-button>
          ),
        },
      ]}
      rows={pager.pageRows}
      rowKey={(row) => row.webhookEndpointId}
      loading={state.loading}
      empty={
        <EmptyState
          icon="webhook"
          title={query ? t('common.noResults') : t('webhooks.empty')}
          hint={query ? t('common.noResultsHint') : t('webhooks.emptyHint')}
          action={<md-filled-tonal-button onClick={onCreated}>{t('webhooks.newEndpoint')}</md-filled-tonal-button>}
        />
      }
      />
      <PaginationBar pager={pager} ariaLabel={t('webhooks.endpoints')} />
    </>
  );
}

function DeliveriesTable({
  state,
  rows,
  query,
  onChanged,
  onInspect,
}: {
  state: ReturnType<typeof useAsync<WebhookDelivery[]>>;
  rows: WebhookDelivery[];
  query: string;
  onChanged: () => void;
  onInspect: (delivery: WebhookDelivery) => void;
}) {
  const { t, locale } = useI18n();
  const snackbar = useSnackbar();
  const [busy, setBusy] = useState<string | null>(null);
  const pager = usePagination(rows, undefined, query);

  const redeliver = async (delivery: WebhookDelivery) => {
    setBusy(delivery.webhookDeliveryId);
    try {
      await api.redeliverDelivery(delivery.webhookDeliveryId);
      snackbar.show(t('common.saved'));
      onChanged();
    } catch (cause) {
      snackbar.show(asApiError(cause).message);
    } finally {
      setBusy(null);
    }
  };

  if (state.error) return <ErrorState error={state.error} onRetry={state.reload} />;

  return (
    <>
      <DataTable
        ariaLabel={t('webhooks.deliveries')}
        columns={[
        {
          id: 'event',
          header: t('webhooks.event'),
          cell: (row) => <span className="kura-mono">{row.eventType}</span>,
        },
        {
          id: 'endpoint',
          header: t('webhooks.endpoint'),
          cell: (row) => <span className="kura-mono">{shortId(row.endpointId)}</span>,
        },
        { id: 'status', header: t('common.status'), cell: (row) => <StatusChip status={row.status} /> },
        { id: 'attempts', header: t('webhooks.attempts'), align: 'end', cell: (row) => row.attempts },
        {
          id: 'response',
          header: t('webhooks.responseCode'),
          align: 'end',
          cell: (row) =>
            row.responseCode === undefined ? (
              <span className="kura-mono">—</span>
            ) : (
              <span className="kura-mono">{row.responseCode}</span>
            ),
        },
        {
          id: 'next',
          header: t('webhooks.nextAttempt'),
          cell: (row) =>
            row.nextAttemptTime ? (
              <span title={formatDateTime(row.nextAttemptTime, locale)}>
                {formatRelative(row.nextAttemptTime, locale)}
              </span>
            ) : (
              <span className="kura-mono">—</span>
            ),
        },
        {
          id: 'error',
          header: t('webhooks.lastError'),
          cell: (row) =>
            row.lastError ? (
              <span className="kura-ellipsis" title={row.lastError}>
                {row.lastError}
              </span>
            ) : (
              <span className="kura-mono">—</span>
            ),
        },
        {
          id: 'actions',
          header: t('common.actions'),
          align: 'end',
          cell: (row) =>
            row.status === 'DEAD' ? (
              <md-text-button type="button" onClick={() => redeliver(row)} disabled={busy === row.webhookDeliveryId}>
                {t('webhooks.redeliver')}
              </md-text-button>
            ) : (
              <md-text-button type="button" onClick={() => onInspect(row)}>
                {t('webhooks.payload')}
              </md-text-button>
            ),
        },
      ]}
      rows={pager.pageRows}
      rowKey={(row) => row.webhookDeliveryId}
      loading={state.loading}
      onRowClick={onInspect}
      empty={
        <EmptyState
          icon="outbox"
          title={query ? t('common.noResults') : t('webhooks.noDeliveries')}
          hint={query ? t('common.noResultsHint') : t('webhooks.noDeliveriesHint')}
        />
      }
      />
      <PaginationBar pager={pager} ariaLabel={t('webhooks.deliveries')} />
    </>
  );
}

function CreateEndpointDialog({
  open,
  onClose,
  onDone,
}: {
  open: boolean;
  onClose: () => void;
  onDone: (secret?: string) => void;
}) {
  const { t } = useI18n();
  const snackbar = useSnackbar();
  const idempotencyKey = useIdempotencyKey(open);

  const [url, setUrl] = useState('');
  const [events, setEvents] = useState<string[]>([]);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<ApiError>();

  const valid = /^https?:\/\/.+/.test(url.trim());

  const submit = async () => {
    if (!valid) return;
    setSubmitting(true);
    setError(undefined);
    try {
      const endpoint = await api.createWebhookEndpoint({ url: url.trim(), events }, idempotencyKey.current);
      snackbar.show(t('common.saved'));
      setUrl('');
      setEvents([]);
      onDone(endpoint.secret);
      onClose();
    } catch (cause) {
      setError(asApiError(cause));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <ModalDialog
      open={open}
      headline={t('webhooks.newEndpoint')}
      onClosed={onClose}
      onCancel={onClose}
      actions={
        <>
          <md-text-button type="button" onClick={onClose} disabled={submitting}>
            {t('common.cancel')}
          </md-text-button>
          <md-filled-button type="button" onClick={submit} disabled={!valid || submitting}>
            {submitting ? <md-circular-progress indeterminate slot="icon" /> : <Icon slot="icon" name="add_link" />}
            {t('common.save')}
          </md-filled-button>
        </>
      }
    >
      <div className="kura-form">
        <TextField
          label={t('webhooks.url')}
          value={url}
          onValueChange={setUrl}
          type="url"
          placeholder="https://example.com/hooks/kura"
          required
          autofocus
          error={Boolean(error) || (url.trim() !== '' && !valid)}
          errorText={error ? error.message : url.trim() !== '' && !valid ? t('error.validation') : undefined}
        />
        <div className="kura-section">
          <span className="md-typescale-label-large">{t('webhooks.events')}</span>
          <p className="kura-section__hint md-typescale-body-small">{t('common.all')}</p>
          <div className="kura-form">
            {EVENT_TYPES.map((event) => (
              <Checkbox
                key={event}
                label={event}
                checked={events.includes(event)}
                onCheckedChange={(checked) =>
                  setEvents((current) =>
                    checked ? [...current, event] : current.filter((value) => value !== event),
                  )
                }
              />
            ))}
          </div>
        </div>
      </div>
    </ModalDialog>
  );
}

function SecretDialog({ secret, onClose }: { secret: string | undefined; onClose: () => void }) {
  const { t } = useI18n();
  return (
    <ModalDialog
      open={Boolean(secret)}
      type="alert"
      headline={t('webhooks.secret')}
      onClosed={onClose}
      onCancel={onClose}
      actions={
        <md-filled-button type="button" onClick={onClose}>
          {t('common.close')}
        </md-filled-button>
      }
    >
      <p className="md-typescale-body-medium">{t('webhooks.secretHint')}</p>
      {secret ? (
        <div className="kura-card kura-card--outlined">
          <span className="kura-inline">
            <code className="kura-mono kura-break">{secret}</code>
            <CopyButton value={secret} />
          </span>
        </div>
      ) : null}
    </ModalDialog>
  );
}

function PayloadDialog({ delivery, onClose }: { delivery: WebhookDelivery | null; onClose: () => void }) {
  const { t } = useI18n();
  const body = useMemo(() => {
    if (!delivery) return '';
    return delivery.payload === undefined ? '' : JSON.stringify(delivery.payload, null, 2);
  }, [delivery]);

  return (
    <ModalDialog
      open={delivery !== null}
      headline={t('webhooks.payload')}
      onClosed={onClose}
      onCancel={onClose}
      actions={
        <md-text-button type="button" onClick={onClose}>
          {t('common.close')}
        </md-text-button>
      }
    >
      {delivery ? (
        <div className="kura-form">
          <span className="kura-inline">
            <span className="kura-mono">{delivery.eventType}</span>
            <StatusChip status={delivery.status} />
          </span>
          {body ? (
            <pre className="kura-code-block kura-mono">{body}</pre>
          ) : (
            <p className="md-typescale-body-medium">{t('common.none')}</p>
          )}
        </div>
      ) : null}
    </ModalDialog>
  );
}
