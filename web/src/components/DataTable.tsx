// A data table.
//
// Generic over the row type so each screen declares its columns and cells.
// Shows skeleton rows while loading and an empty state when there is nothing.

import type { ReactNode } from 'react';

import { Skeleton } from './Skeleton';

export interface Column<T> {
  id: string;
  header: ReactNode;
  cell: (row: T) => ReactNode;
  align?: 'start' | 'end' | 'center';
  className?: string;
}

export function DataTable<T>({
  columns,
  rows,
  rowKey,
  loading = false,
  skeletonRows = 5,
  caption,
  empty,
  onRowClick,
  ariaLabel,
}: {
  columns: Array<Column<T>>;
  rows: T[];
  rowKey: (row: T) => string;
  loading?: boolean;
  skeletonRows?: number;
  caption?: string;
  empty?: ReactNode;
  onRowClick?: (row: T) => void;
  ariaLabel?: string;
}) {
  if (!loading && rows.length === 0 && empty) return <>{empty}</>;

  const showSkeleton = loading && rows.length === 0;

  return (
    <div className="kura-table-wrap">
      <table className="kura-table" aria-label={ariaLabel}>
        {caption ? <caption className="sr-only">{caption}</caption> : null}
        <thead>
          <tr>
            {columns.map((column) => (
              <th
                key={column.id}
                scope="col"
                className={`kura-table__head kura-table__cell--${column.align ?? 'start'}${column.className ? ` ${column.className}` : ''}`}
              >
                {column.header}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {showSkeleton
            ? Array.from({ length: skeletonRows }, (_, rowIndex) => (
                <tr key={rowIndex} className="kura-table__row">
                  {columns.map((column) => (
                    <td key={column.id} className={`kura-table__cell kura-table__cell--${column.align ?? 'start'}`}>
                      <Skeleton width={column.align === 'end' ? 72 : 140} height={16} />
                    </td>
                  ))}
                </tr>
              ))
            : rows.map((row) => {
                const clickable = Boolean(onRowClick);
                return (
                  <tr
                    key={rowKey(row)}
                    className={`kura-table__row${clickable ? ' kura-table__row--clickable' : ''}`}
                    tabIndex={clickable ? 0 : undefined}
                    onClick={clickable ? () => onRowClick?.(row) : undefined}
                    onKeyDown={
                      clickable
                        ? (event) => {
                            if (event.key === 'Enter' || event.key === ' ') {
                              event.preventDefault();
                              onRowClick?.(row);
                            }
                          }
                        : undefined
                    }
                  >
                    {columns.map((column) => (
                      <td
                        key={column.id}
                        className={`kura-table__cell kura-table__cell--${column.align ?? 'start'}${column.className ? ` ${column.className}` : ''}`}
                      >
                        {column.cell(row)}
                      </td>
                    ))}
                  </tr>
                );
              })}
        </tbody>
      </table>
    </div>
  );
}
