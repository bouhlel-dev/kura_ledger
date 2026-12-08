// Turning what a human types into integer minor units, and back again.
//
// Money never goes through a float: a value like "12.34" becomes the integer
// 1234 by string arithmetic, so no rounding error can creep in. The parser is
// deliberately strict — more fractional digits than the currency allows is a
// rejection, not a silent round.

import { lookupCurrency } from './currencies';

const GROUPING = /[\s\u00a0\u202f'_]/g;

/**
 * parseMinor turns user input in major units into a minor-unit decimal string.
 * It returns null when the input is not a valid amount for the currency.
 *
 *   "12.34"   EUR -> "1234"
 *   "1 234,56" EUR -> "123456"   (fr grouping and a comma decimal mark)
 *   "1.234"   JPY -> "1234"
 *   "1.2345"  EUR -> null        (more precision than cents)
 */
export function parseMinor(input: string, currencyCode: string): string | null {
  const exponent = lookupCurrency(currencyCode).exponent;

  let s = (input ?? '').trim();
  if (s === '') return null;

  let negative = false;
  if (s.startsWith('-')) {
    negative = true;
    s = s.slice(1);
  } else if (s.startsWith('+')) {
    s = s.slice(1);
  }

  // Drop grouping characters so "1 234" and "1'234" read the same.
  s = s.replace(GROUPING, '');

  // The decimal mark is the one that comes last; the other, if any, groups.
  const lastDot = s.lastIndexOf('.');
  const lastComma = s.lastIndexOf(',');
  let mark = '';
  if (lastDot !== -1 && lastComma !== -1) mark = lastDot > lastComma ? '.' : ',';
  else if (lastDot !== -1) mark = '.';
  else if (lastComma !== -1) mark = ',';

  let whole = s;
  let frac = '';
  if (mark) {
    const parts = s.split(mark);
    if (parts.length > 2) return null;
    whole = parts[0];
    frac = parts[1] ?? '';
  }

  // Whatever is left is grouping: strip it.
  whole = whole.replace(/[.,]/g, '');
  frac = frac.replace(/[.,]/g, '');

  if (!/^\d*$/.test(whole) || !/^\d*$/.test(frac)) return null;
  if (whole === '' && frac === '') return null;

  if (exponent === 0) {
    // A currency without a minor unit has no decimal place: everything is whole.
    whole += frac;
    frac = '';
  }

  if (frac.length > exponent) {
    const excess = frac.slice(exponent);
    if (/[^0]/.test(excess)) return null;
    frac = frac.slice(0, exponent);
  }
  frac = frac.padEnd(exponent, '0');

  const digits = `${whole || '0'}${frac}`;
  if (digits.length > 19) return null; // would not fit an int64
  const value = BigInt(digits);
  return (negative ? -value : value).toString();
}

/**
 * minorToInput renders a minor-unit amount as an editable major-unit string,
 * using the given decimal mark. Used to seed an edit field from an existing
 * amount without going through a float.
 */
export function minorToInput(minorUnits: string, currencyCode: string, mark = '.'): string {
  const { exponent } = lookupCurrency(currencyCode);
  const value = BigInt(minorUnits || '0');
  const negative = value < 0n;
  const abs = negative ? -value : value;
  const scale = 10n ** BigInt(exponent);
  const whole = abs / scale;
  const frac = abs % scale;
  let text = whole.toString();
  if (exponent > 0) text += mark + frac.toString().padStart(exponent, '0');
  return negative ? `-${text}` : text;
}
