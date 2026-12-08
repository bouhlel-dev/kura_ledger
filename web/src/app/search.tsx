// The app-bar search box, shared with whichever list screen is on screen.
//
// Kura's list endpoints take an AIP-160 filter, not a free-text query, so the
// search box is deliberately a client-side filter over the page of rows already
// loaded. That keeps it honest (it never claims to search the whole ledger) and
// lets each screen decide which fields a query matches.

import { createContext, useContext, useMemo, useState, type ReactNode } from 'react';

interface SearchValue {
  query: string;
  setQuery: (query: string) => void;
}

const SearchContext = createContext<SearchValue | null>(null);

export function SearchProvider({ children }: { children: ReactNode }) {
  const [query, setQuery] = useState('');
  const value = useMemo<SearchValue>(() => ({ query, setQuery }), [query]);
  return <SearchContext.Provider value={value}>{children}</SearchContext.Provider>;
}

export function useSearch(): SearchValue {
  const value = useContext(SearchContext);
  if (!value) throw new Error('useSearch must be used inside a SearchProvider');
  return value;
}

/** matches reports whether any of the given fields contains the query. */
export function matches(query: string, ...fields: Array<string | undefined | null>): boolean {
  const needle = query.trim().toLowerCase();
  if (!needle) return true;
  return fields.some((field) => (field ?? '').toLowerCase().includes(needle));
}
