import type { CSSProperties } from 'react';

import { useTheme } from '@/hooks/useTheme';
import { usePhotoUrl } from '@/lib/theme/photo';
import { OROSI_PANES } from './orosiPanes';

const SASH_LEFT = 'M0 830V330a270 270 0 0 1 540 0V830Z';
const SASH_RIGHT = 'M600 830V330a270 270 0 0 1 540 0V830Z';

function Orosi() {
  return (
    <svg className="orosi" viewBox="0 0 1440 900" preserveAspectRatio="xMinYMin slice">
      <defs>
        <filter id="oro-soft">
          <feGaussianBlur stdDeviation="3.2" />
        </filter>
        <filter id="oro-spill" x="-30%" y="-30%" width="160%" height="160%">
          <feGaussianBlur stdDeviation="38" />
        </filter>
        <clipPath id="oro-sash">
          <path d={SASH_LEFT} />
          <path d={SASH_RIGHT} />
        </clipPath>
        <linearGradient id="oro-fade" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stopColor="#fff" />
          <stop offset="0.62" stopColor="#fff" stopOpacity="0.8" />
          <stop offset="1" stopColor="#fff" stopOpacity="0.25" />
        </linearGradient>
        <mask id="oro-mask">
          <rect x="-300" y="-300" width="2200" height="1700" fill="url(#oro-fade)" />
        </mask>
        <g id="oro-glass">
          {OROSI_PANES.map((d, tint) => (
            <path key={tint} className={`pane p${tint}`} d={d} />
          ))}
        </g>
      </defs>
      <g className="orosi-light" mask="url(#oro-mask)">
        <g transform="matrix(-1.02 .16 .52 1.02 850 -110)">
          <g clipPath="url(#oro-sash)">
            <use href="#oro-glass" filter="url(#oro-spill)" opacity="0.6" />
            <use href="#oro-glass" filter="url(#oro-soft)" />
          </g>
        </g>
      </g>
    </svg>
  );
}

function Photo() {
  const url = usePhotoUrl();
  const style: CSSProperties | undefined = url ? { backgroundImage: `url("${url}")` } : undefined;
  return <div className="photo" style={style} />;
}

// The picture behind the panel; the look class on <body> colours it, so only two looks need markup.
export default function Backdrop() {
  const { look } = useTheme();
  return (
    <div className="bgfx" aria-hidden="true">
      {look === 'orosi' && <Orosi />}
      {look === 'photo' && <Photo />}
    </div>
  );
}
