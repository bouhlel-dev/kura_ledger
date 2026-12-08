// A human-readable failure screen.
//
// Every API error carries a google.rpc reason and a request id; the screen
// shows the reason in plain language, the request id (with a copy button) and
// a retry, so a user can quote something useful when reporting a problem.

import { ApiError } from '../api/client';
import { useI18n } from '../i18n';
import { CopyButton } from './CopyButton';
import { Icon } from './Icon';

export function ErrorState({
  error,
  onRetry,
  fullPage = false,
}: {
  error: ApiError;
  onRetry?: () => void;
  fullPage?: boolean;
}) {
  const { t } = useI18n();

  const description = describe(error, t);

  return (
    <div className={`kura-error${fullPage ? ' kura-error--page' : ''}`} role="alert">
      <span className="kura-error__icon">
        <Icon name={error.network ? 'cloud_off' : 'error'} size={40} />
      </span>
      <h2 className="kura-error__title md-typescale-title-large">{t('error.title')}</h2>
      <p className="kura-error__message md-typescale-body-medium">{description}</p>

      <dl className="kura-error__facts">
        <div className="kura-error__fact">
          <dt>{t('common.reason')}</dt>
          <dd className="kura-mono">{error.reason}</dd>
        </div>
        {error.requestId ? (
          <div className="kura-error__fact">
            <dt>{t('common.requestId')}</dt>
            <dd className="kura-mono">{error.requestId}</dd>
          </div>
        ) : null}
      </dl>

      <div className="kura-error__actions">
        {onRetry ? (
          <md-filled-tonal-button onClick={onRetry}>
            <Icon name="refresh" slot="icon" />
            {t('common.retry')}
          </md-filled-tonal-button>
        ) : null}
        {error.requestId ? <CopyButton value={error.requestId} label={t('common.copy')} /> : null}
      </div>

      {error.requestId ? <p className="kura-error__hint md-typescale-body-small">{t('error.requestId')}</p> : null}
    </div>
  );
}

type Translate = ReturnType<typeof useI18n>['t'];

function describe(error: ApiError, t: Translate): string {
  if (error.network) return t('error.network');
  switch (error.statusName) {
    case 'NOT_FOUND':
      return t('error.notFound');
    case 'PERMISSION_DENIED':
      return t('error.forbidden');
    case 'UNAUTHENTICATED':
      return t('error.unauthorized');
    case 'RESOURCE_EXHAUSTED':
      return t('error.rateLimited', { seconds: error.meta['retry_after'] ?? '60' });
    case 'INVALID_ARGUMENT':
    case 'FAILED_PRECONDITION':
    case 'ALREADY_EXISTS':
      return error.message || t('error.validation');
    case 'INTERNAL':
    case 'UNAVAILABLE':
      return error.message || t('error.server');
    default:
      return error.message || t('error.generic');
  }
}

export function isNotFound(error: ApiError | undefined): boolean {
  return error?.statusName === 'NOT_FOUND' || error?.status === 404;
}
