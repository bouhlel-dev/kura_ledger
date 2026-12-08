// Kura's design tokens.
//
// One seed colour produces every colour in the product: `generate.mjs` expands
// SEED_COLOR into a full Material Design 3 scheme (light and dark) with
// @material/material-color-utilities, and emits theme.css. Nothing downstream
// hard-codes a colour; components consume the generated CSS custom properties.
//
// The non-colour scales below (type, shape, elevation, motion, state) are the
// Material 3 baseline tokens, declared once here so the generator and the
// application share a single source of truth.

/** The single seed colour the whole palette is derived from. */
export const SEED_COLOR = '#3f5bd9';

/**
 * Semantic roles for money. Colour is never the only signal: every one of these
 * is paired with an icon and a +/- sign in the UI, so they stay legible for
 * colour-blind users and in forced-colours mode.
 */
export const MONEY_SOURCES = [
  { name: 'credit', value: '#1e7a3c', blend: true }, // money in
  { name: 'debit', value: '#b3261e', blend: true }, // money out
  { name: 'pending', value: '#8a5300', blend: true }, // in flight, not settled
  { name: 'failed', value: '#7f3f98', blend: true }, // terminal failure
];

/** Material 3 type scale: role -> [size, line-height, weight, letter-spacing]. */
export const TYPE_SCALE = {
  'display-large': ['57px', '64px', 400, '-0.25px'],
  'display-medium': ['45px', '52px', 400, '0px'],
  'display-small': ['36px', '44px', 400, '0px'],
  'headline-large': ['32px', '40px', 400, '0px'],
  'headline-medium': ['28px', '36px', 400, '0px'],
  'headline-small': ['24px', '32px', 400, '0px'],
  'title-large': ['22px', '28px', 400, '0px'],
  'title-medium': ['16px', '24px', 500, '0.15px'],
  'title-small': ['14px', '20px', 500, '0.1px'],
  'body-large': ['16px', '24px', 400, '0.5px'],
  'body-medium': ['14px', '20px', 400, '0.25px'],
  'body-small': ['12px', '16px', 400, '0.4px'],
  'label-large': ['14px', '20px', 500, '0.1px'],
  'label-medium': ['12px', '16px', 500, '0.5px'],
  'label-small': ['11px', '16px', 500, '0.5px'],
};

/** Material 3 shape scale. */
export const SHAPE = {
  none: '0px',
  'extra-small': '4px',
  small: '8px',
  medium: '12px',
  large: '16px',
  'extra-large': '28px',
  full: '9999px',
};

/** Material 3 elevation levels, as box-shadow stacks over the shadow colour. */
export const ELEVATION = {
  0: 'none',
  1: '0 1px 2px 0 rgba(0,0,0,0.30), 0 1px 3px 1px rgba(0,0,0,0.15)',
  2: '0 1px 2px 0 rgba(0,0,0,0.30), 0 2px 6px 2px rgba(0,0,0,0.15)',
  3: '0 1px 3px 0 rgba(0,0,0,0.30), 0 4px 8px 3px rgba(0,0,0,0.15)',
  4: '0 2px 3px 0 rgba(0,0,0,0.30), 0 6px 10px 4px rgba(0,0,0,0.15)',
  5: '0 4px 4px 0 rgba(0,0,0,0.30), 0 8px 12px 6px rgba(0,0,0,0.15)',
};

/** Material 3 motion easing curves. */
export const EASING = {
  linear: 'cubic-bezier(0, 0, 1, 1)',
  standard: 'cubic-bezier(0.2, 0, 0, 1)',
  'standard-accelerate': 'cubic-bezier(0.3, 0, 1, 1)',
  'standard-decelerate': 'cubic-bezier(0, 0, 0, 1)',
  emphasized: 'cubic-bezier(0.2, 0, 0, 1)',
  'emphasized-accelerate': 'cubic-bezier(0.3, 0, 0, 1)',
  'emphasized-decelerate': 'cubic-bezier(0.05, 0.7, 0.1, 1)',
};

/** Material 3 motion durations. */
export const DURATION = {
  'short-1': '50ms',
  'short-2': '100ms',
  'short-3': '150ms',
  'short-4': '200ms',
  'medium-1': '250ms',
  'medium-2': '300ms',
  'medium-3': '350ms',
  'medium-4': '400ms',
  'long-1': '450ms',
  'long-2': '500ms',
  'long-3': '550ms',
  'long-4': '600ms',
  'extra-long-1': '700ms',
  'extra-long-2': '800ms',
  'extra-long-3': '900ms',
  'extra-long-4': '1000ms',
};

/** Material 3 state-layer opacities. */
export const STATE_LAYER = {
  hover: '0.08',
  focus: '0.10',
  pressed: '0.10',
  dragged: '0.16',
};

/** The three Material 3 window size classes, by inclusive minimum width. */
export const WINDOW_SIZE_CLASSES = [
  { name: 'compact', minWidth: 0 },
  { name: 'medium', minWidth: 600 },
  { name: 'expanded', minWidth: 840 },
];

/**
 * Material 3 surface-container tiers, as neutral-palette tones. Material Color
 * Utilities predates these roles, so they are read straight off the neutral
 * palette. "surface-tint" is the primary tone M3 applies over a surface to
 * convey tonal elevation; it is the only one taken from the primary palette.
 */
export const SURFACE_TONES = {
  light: {
    'surface-dim': 87,
    'surface-bright': 98,
    'surface-container-lowest': 100,
    'surface-container-low': 96,
    'surface-container': 94,
    'surface-container-high': 92,
    'surface-container-highest': 90,
    'surface-tint': 40,
  },
  dark: {
    'surface-dim': 6,
    'surface-bright': 24,
    'surface-container-lowest': 4,
    'surface-container-low': 10,
    'surface-container': 12,
    'surface-container-high': 17,
    'surface-container-highest': 22,
    'surface-tint': 80,
  },
};

export default {
  SEED_COLOR,
  MONEY_SOURCES,
  TYPE_SCALE,
  SHAPE,
  ELEVATION,
  EASING,
  DURATION,
  STATE_LAYER,
  SURFACE_TONES,
  WINDOW_SIZE_CLASSES,
};
