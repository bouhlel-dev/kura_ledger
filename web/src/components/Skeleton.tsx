// Skeleton placeholders so a loading screen shows the shape of the content
// that is coming, rather than a spinner in an empty page.

import type { ReactNode } from 'react';

export function Skeleton({
  width,
  height = 16,
  radius,
  className,
}: {
  width?: string | number;
  height?: string | number;
  radius?: string;
  className?: string;
}) {
  return (
    <span
      className={`kura-skeleton${className ? ` ${className}` : ''}`}
      style={{ width, height, borderRadius: radius }}
      aria-hidden="true"
    />
  );
}

/** Wraps skeletons in a polite live region so the wait is announced once. */
export function LoadingRegion({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="kura-loading-region" role="status" aria-live="polite" aria-label={label}>
      {children}
    </div>
  );
}

/** A grid of card-shaped skeletons, matching the balance-card layout. */
export function SkeletonCards({ count = 3 }: { count?: number }) {
  return (
    <div className="kura-card-grid">
      {Array.from({ length: count }, (_, i) => (
        <div key={i} className="kura-card kura-card--skeleton">
          <Skeleton width={96} height={14} />
          <Skeleton width={160} height={34} />
          <Skeleton width={120} height={14} />
        </div>
      ))}
    </div>
  );
}
