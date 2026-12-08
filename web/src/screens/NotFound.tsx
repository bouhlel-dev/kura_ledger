// The catch-all route. A missing page is a dead end, so it always offers a way
// back to the overview rather than leaving the user on a blank screen.

import { useNavigate } from 'react-router-dom';

import { EmptyState } from '../components/EmptyState';
import { useI18n } from '../i18n';

export function NotFound() {
  const { t } = useI18n();
  const navigate = useNavigate();

  return (
    <div className="kura-stack">
      <EmptyState
        icon="explore_off"
        title={t('error.notFoundTitle')}
        hint={t('error.notFoundHint')}
        action={
          <md-filled-tonal-button onClick={() => navigate('/')}>
            {t('error.backHome')}
          </md-filled-tonal-button>
        }
      />
    </div>
  );
}
