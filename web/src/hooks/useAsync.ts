// A minimal data-fetching hook: run a promise-returning function, track its
// loading/error/data state, abort it when the inputs change, and expose a
// reload(). Enough for a dashboard whose reads are all plain GETs.

import { useCallback, useEffect, useRef, useState } from 'react';

import { asApiError, onApiKeyChange, type ApiError } from '../api/client';

export interface AsyncState<T> {
  data: T | undefined;
  error: ApiError | undefined;
  loading: boolean;
  reload: () => void;
}

export function useAsync<T>(
  fn: (signal: AbortSignal) => Promise<T>,
  deps: readonly unknown[],
): AsyncState<T> {
  const [data, setData] = useState<T>();
  const [error, setError] = useState<ApiError>();
  const [loading, setLoading] = useState(true);
  const [nonce, setNonce] = useState(0);

  const fnRef = useRef(fn);
  fnRef.current = fn;

  useEffect(() => {
    const controller = new AbortController();
    let active = true;
    setLoading(true);

    fnRef.current(controller.signal).then(
      (value) => {
        if (!active) return;
        setData(value);
        setError(undefined);
        setLoading(false);
      },
      (cause: unknown) => {
        if (!active || controller.signal.aborted) return;
        setError(asApiError(cause));
        setLoading(false);
      },
    );

    return () => {
      active = false;
      controller.abort();
    };
    // The caller owns the dependency list; nonce is what reload() bumps.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, nonce]);

  const reload = useCallback(() => setNonce((n) => n + 1), []);

  // A different API key can see a different ledger, so every read refetches
  // when the key changes (the Settings screen is where it changes).
  useEffect(() => onApiKeyChange(() => setNonce((n) => n + 1)), []);

  return { data, error, loading, reload };
}
