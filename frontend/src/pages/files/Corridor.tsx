import type { ReactNode } from 'react';

const HOOPS = Array.from({ length: 12 }, (_, i) => i);

/** A lit line running through rings: disk space, an upload on its way, the time a link has left. */
export function Corridor({ size, children }: { size: 'lg' | 'md' | 'sm'; children: ReactNode }) {
  return (
    <div className={`fm-line ${size}`} aria-hidden>
      <div className="fm-track">{children}</div>
      <span className="fm-hoops">
        {HOOPS.map((i) => (
          <i key={i} />
        ))}
      </span>
    </div>
  );
}
