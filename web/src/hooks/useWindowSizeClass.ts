// Material 3 window size classes. The shell uses these to choose between a
// bottom navigation bar (compact), a navigation drawer (medium) and a
// navigation rail (expanded).

import { useEffect, useState } from 'react';

export type WindowSizeClass = 'compact' | 'medium' | 'expanded';

/** The inclusive minimum width of each class, per the M3 spec. */
export const BREAKPOINTS: Record<Exclude<WindowSizeClass, 'compact'>, number> = {
  medium: 600,
  expanded: 840,
};

export function classify(width: number): WindowSizeClass {
  if (width >= BREAKPOINTS.expanded) return 'expanded';
  if (width >= BREAKPOINTS.medium) return 'medium';
  return 'compact';
}

export function useWindowSizeClass(): WindowSizeClass {
  const [size, setSize] = useState<WindowSizeClass>(() =>
    typeof window === 'undefined' ? 'compact' : classify(window.innerWidth),
  );

  useEffect(() => {
    const onResize = () => setSize(classify(window.innerWidth));
    onResize();
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, []);

  return size;
}
