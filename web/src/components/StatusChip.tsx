// A status pill: the translated status name, its tone's colour and an icon.

import { statusKey, statusTone, toneIcon } from '../lib/labels';
import { useI18n } from '../i18n';
import { Icon } from './Icon';

export function StatusChip({ status, className }: { status: string; className?: string }) {
  const { t } = useI18n();
  const tone = statusTone(status);
  return (
    <span className={`kura-status kura-status--${tone}${className ? ` ${className}` : ''}`}>
      <Icon name={toneIcon(tone)} className="kura-status__icon" />
      <span>{t(statusKey(status))}</span>
    </span>
  );
}
