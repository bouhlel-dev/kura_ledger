// The heading of a page: a title, an optional subtitle, and the page's
// primary actions on the trailing edge.

import type { ReactNode } from 'react';

export function PageHeader({
  title,
  subtitle,
  children,
}: {
  title: string;
  subtitle?: string;
  children?: ReactNode;
}) {
  return (
    <header className="kura-page-header">
      <div className="kura-page-header__text">
        <h1 className="kura-page-header__title md-typescale-headline-medium">{title}</h1>
        {subtitle ? <p className="kura-page-header__subtitle md-typescale-body-medium">{subtitle}</p> : null}
      </div>
      {children ? <div className="kura-page-header__actions">{children}</div> : null}
    </header>
  );
}
