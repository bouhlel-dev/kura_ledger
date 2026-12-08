// Create a transfer. A plain transfer moves one currency between two accounts;
// Convert is the cross-currency variant, which settles at Kura's stored rate
// and credits the recipient in their own currency.

import { useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';

import { ApiError, api, asApiError, newIdempotencyKey } from '../api/client';
import { EmptyState } from '../components/EmptyState';
import { ErrorState } from '../components/ErrorState';
import { Icon } from '../components/Icon';
import { PageHeader } from '../components/PageHeader';
import { Select, TextField } from '../components/inputs';
import { useI18n } from '../i18n';
import { parseMinor } from '../money/parse';
import { BackButton, useAccounts } from './common';

type Mode = 'transfer' | 'convert';

export function NewTransfer() {
  const { t } = useI18n();
  const navigate = useNavigate();

  const accounts = useAccounts();
  const options = useMemo(
    () => (accounts.data ?? []).map((account) => ({ value: account.accountId, label: `${account.accountId} · ${account.currencyCode}` })),
    [accounts.data],
  );
  const byId = useMemo(() => new Map((accounts.data ?? []).map((a) => [a.accountId, a])), [accounts.data]);

  const [mode, setMode] = useState<Mode>('transfer');
  const [source, setSource] = useState('');
  const [destination, setDestination] = useState('');
  const [amount, setAmount] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<ApiError>();

  const sourceCurrency = byId.get(source)?.currencyCode ?? '';
  const destinationCurrency = byId.get(destination)?.currencyCode ?? '';
  const minor = sourceCurrency ? parseMinor(amount, sourceCurrency) : null;

  const sameAccount = source !== '' && source === destination;
  const crossCurrency = sourceCurrency !== '' && destinationCurrency !== '' && sourceCurrency !== destinationCurrency;

  const canSubmit = source !== '' && destination !== '' && !sameAccount && minor !== null && !submitting;

  const submit = async () => {
    if (!canSubmit || minor === null) return;
    setSubmitting(true);
    setError(undefined);
    const body = {
      sourceId: source,
      destinationId: destination,
      amount: { currencyCode: sourceCurrency, minorUnits: minor },
    };
    try {
      const transfer = mode === 'convert' ? await api.convertTransfer(body, newIdempotencyKey()) : await api.createTransfer(body, newIdempotencyKey());
      navigate(`/transfers/${encodeURIComponent(transfer.transferId)}`);
    } catch (cause) {
      setError(asApiError(cause));
      setSubmitting(false);
    }
  };

  return (
    <div className="kura-stack">
      <BackButton to="/transfers" label={t('transfers.title')} />

      <PageHeader title={t('transfers.new')} subtitle={t('transfers.subtitle')} />

      {accounts.error ? (
        <ErrorState error={accounts.error} onRetry={accounts.reload} />
      ) : accounts.data && accounts.data.length === 0 ? (
        <EmptyState
          icon="account_balance_wallet"
          title={t('accounts.empty')}
          hint={t('accounts.emptyHint')}
          action={
            <md-filled-tonal-button onClick={() => navigate('/accounts?new=1')}>
              {t('accounts.new')}
            </md-filled-tonal-button>
          }
        />
      ) : (
        <div className="kura-card kura-card--outlined">
          <div className="kura-form">
            <Select
              label={t('transfers.kind')}
              value={mode}
              options={[
                { value: 'transfer', label: t('kind.TRANSFER') },
                { value: 'convert', label: t('transfers.convert') },
              ]}
              supportingText={mode === 'convert' ? t('transfers.convertHint') : undefined}
              onValueChange={(value) => setMode(value as Mode)}
            />
            <Select
              label={t('transfers.source')}
              value={source}
              options={options}
              onValueChange={(value) => {
                setSource(value);
                setAmount('');
              }}
            />
            <Select
              label={t('transfers.destination')}
              value={destination}
              options={options}
              error={sameAccount}
              errorText={sameAccount ? t('error.validation') : undefined}
              onValueChange={setDestination}
            />
            <TextField
              label={t('common.amount')}
              value={amount}
              onValueChange={setAmount}
              prefixText={sourceCurrency}
              inputMode="decimal"
              disabled={source === ''}
              supportingText={
                mode === 'convert' && crossCurrency
                  ? `${sourceCurrency} → ${destinationCurrency}`
                  : undefined
              }
              error={Boolean(error) || (amount.trim() !== '' && minor === null)}
              errorText={error ? error.message : amount.trim() !== '' && minor === null ? t('error.validation') : undefined}
            />
            {error ? <ErrorState error={error} /> : null}
            <div className="kura-row">
              <md-text-button type="button" onClick={() => navigate('/transfers')} disabled={submitting}>
                {t('common.cancel')}
              </md-text-button>
              <span className="kura-spacer" />
              <md-filled-button type="button" onClick={submit} disabled={!canSubmit}>
                {submitting ? <md-circular-progress indeterminate slot="icon" /> : <Icon slot="icon" name="swap_horiz" />}
                {t('common.confirm')}
              </md-filled-button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
