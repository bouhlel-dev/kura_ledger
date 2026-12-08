// A friendly empty state: an icon, a short title, a hint, and an optional
// action. Empty screens should tell the user what to do next.

import type { ReactNode } from 'react';

import { Icon } from './Icon';

export function EmptyState({
  icon = 'inbox',
  title,
  hint,
  action,
}: {
  icon?: string;
  title: string;
  hint?: string;
  action?: ReactNode;
}) {
  return (
    <div className="kura-empty">
      <span className="kura-empty__icon">
        <Icon name={icon} size={40} />
      </span>
      <p className="kura-empty__title md-typescale-title-medium">{title}</p>
      {hint ? <p className="kura-empty__hint md-typescale-body-medium">{hint}</p> : null}
      {action ? <div className="kura-empty__action">{action}</div> : null}
    </div>
  );
}
