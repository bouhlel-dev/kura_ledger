// Theme state: light, dark, or follow the OS.
//
// The generated theme.css already knows how to paint both schemes: an explicit
// choice writes data-theme on <html>, while "system" sets no attribute at all
// and lets the prefers-color-scheme media query decide. This provider keeps the
// stored choice and exposes the currently-resolved scheme for JS that needs it
// (charts, for instance).

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react';

export type ThemeMode = 'light' | 'dark' | 'system';
export type ResolvedTheme = 'light' | 'dark';

const STORAGE_KEY = 'kura.theme';

interface ThemeValue {
  /** The user's choice. */
  mode: ThemeMode;
  /** What is actually showing once "system" is resolved. */
  resolved: ResolvedTheme;
  setMode: (mode: ThemeMode) => void;
  /** Toggle flips between light and dark, leaving "system" for a light view. */
  toggle: () => void;
}

const ThemeContext = createContext<ThemeValue | null>(null);

function readStoredMode(): ThemeMode {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (raw === 'light' || raw === 'dark' || raw === 'system') return raw;
  } catch {
    /* storage unavailable */
  }
  return 'system';
}

function systemPrefersDark(): boolean {
  return typeof matchMedia === 'function' && matchMedia('(prefers-color-scheme: dark)').matches;
}

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [mode, setModeState] = useState<ThemeMode>(readStoredMode);
  const [systemDark, setSystemDark] = useState(systemPrefersDark);

  // Track the OS preference so "system" updates live.
  useEffect(() => {
    if (typeof matchMedia !== 'function') return;
    const query = matchMedia('(prefers-color-scheme: dark)');
    const onChange = (event: MediaQueryListEvent) => setSystemDark(event.matches);
    query.addEventListener('change', onChange);
    return () => query.removeEventListener('change', onChange);
  }, []);

  const resolved: ResolvedTheme = mode === 'system' ? (systemDark ? 'dark' : 'light') : mode;

  // Reflect the choice on <html>: an explicit scheme pins data-theme; "system"
  // clears it so the media query in theme.css takes over.
  useEffect(() => {
    const root = document.documentElement;
    if (mode === 'system') {
      delete root.dataset.theme;
    } else {
      root.dataset.theme = mode;
    }
  }, [mode]);

  useEffect(() => {
    try {
      if (mode === 'system') localStorage.removeItem(STORAGE_KEY);
      else localStorage.setItem(STORAGE_KEY, mode);
    } catch {
      /* storage unavailable; the in-memory choice still applies */
    }
  }, [mode]);

  const setMode = useCallback((next: ThemeMode) => setModeState(next), []);
  // Flip what the user currently sees, not the stored mode, so a click always
  // changes the scheme: with the OS on dark and mode "system", the first click
  // should go light rather than pin "dark" and look like a no-op.
  const toggle = useCallback(
    () => setModeState(resolved === 'dark' ? 'light' : 'dark'),
    [resolved],
  );

  const value = useMemo<ThemeValue>(() => ({ mode, resolved, setMode, toggle }), [mode, resolved, setMode, toggle]);

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>;
}

export function useTheme(): ThemeValue {
  const value = useContext(ThemeContext);
  if (!value) throw new Error('useTheme must be used inside a ThemeProvider');
  return value;
}
