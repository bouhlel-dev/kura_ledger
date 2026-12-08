// A small icon button that copies a value (an id, a request id) to the
// clipboard and confirms with a snackbar.

import { useI18n } from '../i18n';
import { useSnackbar } from './Snackbar';

export function CopyButton({ value, label }: { value: string; label?: string }) {
  const { t } = useI18n();
  const snackbar = useSnackbar();

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value);
      snackbar.show(t('common.copied'));
    } catch {
      snackbar.show(t('common.copyFailed'));
    }
  };

  return (
    <md-icon-button aria-label={label ?? t('common.copy')} type="button" onClick={copy}>
      <span className="material-symbols-rounded kura-icon" aria-hidden="true">
        content_copy
      </span>
    </md-icon-button>
  );
}
