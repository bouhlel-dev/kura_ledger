// Rendering an amount.
//
// Colour is never the only signal: a directional amount carries an icon and a
// +/- sign as well as a colour, so it survives colour-blindness and forced
// colours. Digits use tabular figures so columns of money line up.

import { formatMinor } from '../money/format';
import { useI18n } from '../i18n';
import { Icon } from './Icon';

export type MoneyTone = 'neutral' | 'credit' | 'debit' | 'pending' | 'failed';

const GLYPH: Record<MoneyTone, { icon: string; sign: string }> = {
  neutral: { icon: '', sign: '' },
  credit: { icon: 'south_west', sign: '+' },
  debit: { icon: 'north_east', sign: '\u2212' },
  pending: { icon: 'schedule', sign: '' },
  failed: { icon: 'block', sign: '' },
};

export function Money({
  minorUnits,
  currencyCode,
  tone = 'neutral',
  sign = false,
  className,
}: {
  /** Minor units as a decimal string. */
  minorUnits: string;
  currencyCode: string;
  tone?: MoneyTone;
  /** Pair the amount with its +/- sign (recommended for credit/debit). */
  sign?: boolean;
  className?: string;
}) {
  const { locale, t } = useI18n();
  const { icon, sign: glyph } = GLYPH[tone];
  const text = formatMinor(minorUnits, currencyCode, locale);

  const toneLabel =
    tone === 'credit'
      ? t('money.credit')
      : tone === 'debit'
        ? t('money.debit')
        : tone === 'pending'
          ? t('money.pending')
          : tone === 'failed'
            ? t('money.failed')
            : '';

  return (
    <span className={`kura-money kura-money--${tone}${className ? ` ${className}` : ''}`}>
      {icon ? <Icon name={icon} className="kura-money__icon" /> : null}
      {toneLabel ? <span className="sr-only">{toneLabel}</span> : null}
      {sign && glyph ? <span className="kura-money__sign" aria-hidden="true">{glyph}</span> : null}
      <span className="kura-money__value">{text}</span>
    </span>
  );
}
