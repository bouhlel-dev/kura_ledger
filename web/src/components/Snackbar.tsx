// Snackbars.
//
// Material Web ships no snackbar element, so Kura renders its own with the M3
// tokens (inverse-surface surface, extra-small corner, level-3 elevation). The
// provider exposes a single show() that any component can call.

import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';

interface SnackbarOptions {
  actionLabel?: string;
  onAction?: () => void;
  /** Milliseconds on screen; 0 keeps it until dismissed. */
  timeout?: number;
}

interface SnackbarValue {
  show: (message: string, options?: SnackbarOptions) => void;
}

interface SnackbarState {
  message: string;
  actionLabel?: string;
  onAction?: () => void;
  timeout: number;
  /** Changes on every show so an identical message still restarts the timer. */
  key: number;
}

const SnackbarContext = createContext<SnackbarValue | null>(null);

export function SnackbarProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<SnackbarState | null>(null);
  const [visible, setVisible] = useState(false);
  const timer = useRef<number | undefined>(undefined);

  const show = useCallback((message: string, options: SnackbarOptions = {}) => {
    setState({ message, actionLabel: options.actionLabel, onAction: options.onAction, timeout: options.timeout ?? 5000, key: Date.now() });
    setVisible(true);
  }, []);

  const dismiss = useCallback(() => setVisible(false), []);

  useEffect(() => {
    if (!visible || !state || state.timeout === 0) return;
    timer.current = window.setTimeout(() => setVisible(false), state.timeout);
    return () => window.clearTimeout(timer.current);
  }, [visible, state]);

  const value = useMemo<SnackbarValue>(() => ({ show }), [show]);

  return (
    <SnackbarContext.Provider value={value}>
      {children}
      {visible && state ? (
        <div className="kura-snackbar" role="status" aria-live="polite">
          <span className="kura-snackbar__message md-typescale-body-medium">{state.message}</span>
          {state.actionLabel ? (
            <button
              type="button"
              className="kura-snackbar__action md-typescale-label-large"
              onClick={() => {
                state.onAction?.();
                dismiss();
              }}
            >
              {state.actionLabel}
            </button>
          ) : null}
        </div>
      ) : null}
    </SnackbarContext.Provider>
  );
}

export function useSnackbar(): SnackbarValue {
  const value = useContext(SnackbarContext);
  if (!value) throw new Error('useSnackbar must be used inside a SnackbarProvider');
  return value;
}
