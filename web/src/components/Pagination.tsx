// Client-side pagination for the list screens.
//
// The list endpoints already cap a response at one page (the screens ask for
// 100 rows), so paging here is presentational: it turns a long table into a
// short, scannable one. The hook owns the current page, resets it when a filter
// or search changes the row set, and clamps it when a reload returns fewer rows.

import { useEffect, useMemo, useState } from 'react';

import { useI18n } from '../i18n';
import { Icon } from './Icon';

export const DEFAULT_PAGE_SIZE = 10;

export interface Pager<T> {
  page: number;
  pageCount: number;
  pageRows: T[];
  from: number;
  to: number;
  total: number;
  setPage: (page: number) => void;
}

export function usePagination<T>(
  rows: T[],
  pageSize = DEFAULT_PAGE_SIZE,
  resetKey?: unknown,
): Pager<T> {
  const [page, setPageState] = useState(1);
  const total = rows.length;
  const pageCount = Math.max(1, Math.ceil(total / pageSize));

  // A filter or search changes the row set, so start again at the first page.
  useEffect(() => {
    setPageState(1);
  }, [resetKey, pageSize]);

  // A reload can leave the current page past the end; step back to the last page.
  useEffect(() => {
    if (page > pageCount) setPageState(pageCount);
  }, [page, pageCount]);

  const pageRows = useMemo(() => {
    const start = (page - 1) * pageSize;
    return rows.slice(start, start + pageSize);
  }, [rows, page, pageSize]);

  const setPage = (next: number) => setPageState(Math.min(Math.max(1, next), pageCount));
  const from = total === 0 ? 0 : (page - 1) * pageSize + 1;
  const to = Math.min(page * pageSize, total);

  return { page, pageCount, pageRows, from, to, total, setPage };
}

/**
 * PaginationBar renders the range, the page counter and the prev/next
 * controls. It hides itself when everything fits on one page.
 */
export function PaginationBar<T>({ pager, ariaLabel }: { pager: Pager<T>; ariaLabel?: string }) {
  const { t } = useI18n();
  const { page, pageCount, from, to, total, setPage } = pager;
  if (pageCount <= 1) return null;

  return (
    <nav className="kura-pagination" aria-label={ariaLabel ?? t('common.pagination')}>
      <span className="kura-pagination__range md-typescale-body-small">
        {t('common.pageRange', { from, to, total })}
      </span>
      <span className="kura-spacer" />
      <md-icon-button
        type="button"
        aria-label={t('common.previousPage')}
        title={t('common.previousPage')}
        disabled={page <= 1}
        onClick={() => setPage(page - 1)}
      >
        <Icon name="chevron_left" />
      </md-icon-button>
      <span className="kura-pagination__page md-typescale-label-medium">
        {t('common.pageOf', { page, pages: pageCount })}
      </span>
      <md-icon-button
        type="button"
        aria-label={t('common.nextPage')}
        title={t('common.nextPage')}
        disabled={page >= pageCount}
        onClick={() => setPage(page + 1)}
      >
        <Icon name="chevron_right" />
      </md-icon-button>
    </nav>
  );
}
