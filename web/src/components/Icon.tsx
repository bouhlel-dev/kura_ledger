// A single Material Symbols Rounded glyph.
//
// Icons are always decorative here: they accompany text that already carries
// the meaning, so they are hidden from assistive tech.

export function Icon({
  name,
  size,
  className,
  title,
  slot,
}: {
  name: string;
  /** Font size in pixels; defaults to the surrounding text size. */
  size?: number;
  className?: string;
  /** When set the icon is exposed to assistive tech with this label. */
  title?: string;
  /** Forwarded to the host so the icon can fill a named slot of a parent. */
  slot?: string;
}) {
  return (
    <span
      className={`material-symbols-rounded kura-icon${className ? ` ${className}` : ''}`}
      style={size ? { fontSize: `${size}px` } : undefined}
      slot={slot}
      aria-hidden={title ? undefined : true}
      role={title ? 'img' : undefined}
      aria-label={title}
    >
      {name}
    </span>
  );
}
