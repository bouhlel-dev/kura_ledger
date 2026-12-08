// The currencies Kura understands, mirroring api/internal/money/money.go.
//
// Amounts are always integer counts of a currency's minor unit, so the exponent
// below is what turns 1234 into "12.34" for EUR and into "1234" for JPY. Keeping
// this table here (rather than relying on Intl's currency database) means the
// dashboard and the ledger agree on every exponent.

export interface CurrencyInfo {
  code: string;
  exponent: number;
  symbol: string;
}

const REGISTRY: Record<string, CurrencyInfo> = {
  AUD: { code: 'AUD', exponent: 2, symbol: 'A$' },
  BHD: { code: 'BHD', exponent: 3, symbol: 'BD' },
  CAD: { code: 'CAD', exponent: 2, symbol: 'C$' },
  CHF: { code: 'CHF', exponent: 2, symbol: 'CHF' },
  CNY: { code: 'CNY', exponent: 2, symbol: 'CNY' },
  EUR: { code: 'EUR', exponent: 2, symbol: '€' },
  GBP: { code: 'GBP', exponent: 2, symbol: '£' },
  JPY: { code: 'JPY', exponent: 0, symbol: '¥' },
  KRW: { code: 'KRW', exponent: 0, symbol: '₩' },
  KWD: { code: 'KWD', exponent: 3, symbol: 'KD' },
  SGD: { code: 'SGD', exponent: 2, symbol: 'S$' },
  TND: { code: 'TND', exponent: 3, symbol: 'د.ت' },
  USD: { code: 'USD', exponent: 2, symbol: '$' },
};

const FALLBACK: Omit<CurrencyInfo, 'code'> = { exponent: 2, symbol: '' };

/** lookup resolves an ISO-4217 code, case-insensitively, with a sane fallback. */
export function lookupCurrency(code: string): CurrencyInfo {
  const key = (code || '').trim().toUpperCase();
  return REGISTRY[key] ?? { code: key, ...FALLBACK };
}

/** The codes the API seeds, in a stable order for pickers. */
export const CURRENCY_CODES = Object.keys(REGISTRY).sort();
