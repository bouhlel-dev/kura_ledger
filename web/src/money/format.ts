// Locale-aware formatting of money, dates and numbers.
//
// Amounts travel as strings of minor units (the API never sends a float, so a
// 64-bit value survives JSON). Everything here formats for display only; it
// never does arithmetic on money beyond dividing by the currency scale, which
// is exact for the exponents Kura uses.

import { lookupCurrency } from './currencies';
import type { Locale } from '../i18n/locales';

const TAGS: Record<Locale, string> = {
  en: 'en-US',
  fr: 'fr-FR',
  ja: 'ja-JP',
};

/** Where a currency mark sits relative to the number, per locale. */
const SYMBOL_POSITION: Record<Locale, 'prefix' | 'suffix'> = {
  en: 'prefix',
  fr: 'suffix',
  ja: 'prefix',
};

// A narrow no-break space, which is the conventional French separator between
// the number and the currency mark, e.g. "1 234,56 €".
const NBSP = '\u202f';

/** toMinorUnits parses a string (or number) of minor units into a bigint. */
export function toMinorUnits(value: string | number | bigint): bigint {
  if (typeof value === 'bigint') return value;
  if (typeof value === 'number') return BigInt(Math.trunc(value));
  const trimmed = value.trim();
  if (trimmed === '') return 0n;
  return BigInt(trimmed);
}

function groupInteger(digits: string, locale: Locale): string {
  // Let Intl do the grouping so fr and ja get their own conventions.
  const n = Number(digits);
  if (!Number.isFinite(n)) return digits;
  return new Intl.NumberFormat(TAGS[locale], { useGrouping: true, maximumFractionDigits: 0 }).format(n);
}

/**
 * formatMinor renders an integer minor-unit amount for a locale.
 *
 *   JPY 1234   -> "¥1,234"        (ja)
 *   EUR 123456 -> "1 234,56 €"    (fr)
 *   TND 1234567-> "1 234,567 TND" (fr)
 *   USD 123456 -> "$1,234.56"     (en)
 */
export function formatMinor(
  amount: string | number | bigint,
  currencyCode: string,
  locale: Locale,
  options: { sign?: boolean; bare?: boolean } = {},
): string {
  const { exponent, symbol } = lookupCurrency(currencyCode);
  const value = toMinorUnits(amount);
  const negative = value < 0n;
  const abs = negative ? -value : value;

  const scale = 10n ** BigInt(exponent);
  const whole = abs / scale;
  const frac = abs % scale;

  const wholeText = groupInteger(whole.toString(), locale);
  let text = wholeText;
  if (exponent > 0) {
    const fracText = frac.toString().padStart(exponent, '0');
    const decimal = new Intl.NumberFormat(TAGS[locale]).formatToParts(0.5).find((p) => p.type === 'decimal')?.value ?? '.';
    text = `${wholeText}${decimal}${fracText}`;
  }

  if (!options.bare) {
    const mark = symbol || currencyCode;
    text = SYMBOL_POSITION[locale] === 'prefix' ? `${mark}${text}` : `${text}${NBSP}${mark}`;
  }

  if (negative) return `-${text}`;
  if (options.sign && value > 0n) return `+${text}`;
  return text;
}

/** formatDateTime renders an RFC-3339 timestamp for a locale. */
export function formatDateTime(iso: string | undefined | null, locale: Locale): string {
  if (!iso) return '';
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '';
  return new Intl.DateTimeFormat(TAGS[locale], {
    dateStyle: 'medium',
    timeStyle: 'short',
  }).format(date);
}

/** formatDate renders the date part only. */
export function formatDate(iso: string | undefined | null, locale: Locale, style: 'short' | 'medium' | 'long' = 'medium'): string {
  if (!iso) return '';
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '';
  return new Intl.DateTimeFormat(TAGS[locale], { dateStyle: style }).format(date);
}

/** formatNumber renders a plain integer with the locale's grouping. */
export function formatNumber(value: number, locale: Locale): string {
  return new Intl.NumberFormat(TAGS[locale]).format(value);
}

/**
 * formatRelative renders a coarse "3 hours ago" style label, falling back to an
 * absolute date for anything older than a week.
 */
export function formatRelative(iso: string | undefined | null, locale: Locale, now: Date = new Date()): string {
  if (!iso) return '';
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '';
  const diffMs = date.getTime() - now.getTime();
  const absMs = Math.abs(diffMs);
  const rtf = new Intl.RelativeTimeFormat(TAGS[locale], { numeric: 'auto' });
  const units: Array<[Intl.RelativeTimeFormatUnit, number]> = [
    ['year', 365 * 24 * 3600e3],
    ['month', 30 * 24 * 3600e3],
    ['week', 7 * 24 * 3600e3],
    ['day', 24 * 3600e3],
    ['hour', 3600e3],
    ['minute', 60e3],
  ];
  for (const [unit, ms] of units) {
    if (absMs >= ms) return rtf.format(Math.round(diffMs / ms), unit);
  }
  if (absMs < 45e3) return rtf.format(0, 'second');
  return rtf.format(Math.round(diffMs / 60e3), 'minute');
}

/** bcp47 returns the Intl tag for a Kura locale. */
export function bcp47(locale: Locale): string {
  return TAGS[locale];
}
