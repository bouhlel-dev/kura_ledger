// The places the shell can take you. One list drives the navigation rail, the
// modal drawer and the bottom bar, so a destination can never drift between
// them.

import type { MessageKey } from '../i18n';

export interface Destination {
  to: string;
  labelKey: MessageKey;
  /** A Material Symbols Rounded glyph. */
  icon: string;
  /** True when the destination earns a spot in the compact bottom bar. */
  primary: boolean;
  /** Match the path exactly (only the index route needs this). */
  end?: boolean;
}

export const DESTINATIONS: Destination[] = [
  { to: '/', labelKey: 'nav.home', icon: 'home', primary: true, end: true },
  { to: '/accounts', labelKey: 'nav.accounts', icon: 'account_balance_wallet', primary: true },
  { to: '/transfers', labelKey: 'nav.transfers', icon: 'swap_horiz', primary: true },
  { to: '/holds', labelKey: 'nav.holds', icon: 'lock_clock', primary: true },
  { to: '/reconciliation', labelKey: 'nav.reconciliations', icon: 'fact_check', primary: false },
  { to: '/webhooks', labelKey: 'nav.webhooks', icon: 'webhook', primary: false },
  { to: '/settings', labelKey: 'nav.settings', icon: 'settings', primary: false },
];

/** PRIMARY holds the four destinations the compact bottom bar shows directly. */
export const PRIMARY = DESTINATIONS.filter((d) => d.primary);

/** SECONDARY is everything else, reached through the bottom bar's More menu. */
export const SECONDARY = DESTINATIONS.filter((d) => !d.primary);
