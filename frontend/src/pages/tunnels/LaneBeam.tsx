import { useId } from 'react';

import type { TunnelState } from './TunnelParts';

const W = 330;
const MID = 22;
const RINGS = 9;
const BROKEN_FROM = 3;
const BROKEN_TO = 5;
const THIN = 1.5;
const THICK = 11;
const UNCOUNTED = 4;

// Half the beam's height. The scale is logarithmic: 1 Mbit/s must show and 1000 must still fit the rings.
export function beamHalf(mbps: number | null): number {
  if (mbps === null) return UNCOUNTED;
  return Math.min(THICK, THIN + 3.2 * Math.log10(1 + Math.max(0, mbps)));
}

export function LaneBeam({ state, rate }: { state: TunnelState; rate: number | null }) {
  const id = useId().replace(/:/g, '');
  const lit = state === 'ok';
  const half = beamHalf(rate);
  const beam = { x: 8, width: W - 16, y: MID - half, height: half * 2, rx: half };
  const rings = Array.from({ length: RINGS }, (_, i) => i).filter(
    (i) => state !== 'bad' || i < BROKEN_FROM || i > BROKEN_TO,
  );
  return (
    <svg
      className="lane-beam"
      viewBox={`0 0 ${W} 44`}
      preserveAspectRatio="none"
      aria-hidden="true"
    >
      <defs>
        <linearGradient id={`${id}b`}>
          <stop offset="0" className="edge-stop" />
          <stop offset="0.2" className="acc-stop" />
          <stop offset="0.5" className="core-stop" />
          <stop offset="0.8" className="acc-stop" />
          <stop offset="1" className="edge-stop" />
        </linearGradient>
        <linearGradient id={`${id}d`}>
          <stop offset="0" style={{ stopColor: 'var(--bad)' }} />
          <stop offset="1" style={{ stopColor: 'var(--bad)', stopOpacity: 0 }} />
        </linearGradient>
        <filter id={`${id}f`} x="-10%" y="-300%" width="120%" height="700%">
          <feGaussianBlur stdDeviation="7" />
        </filter>
        <clipPath id={`${id}c`}>
          <rect {...beam} />
        </clipPath>
      </defs>
      {lit && (
        <>
          <rect className="lane-glow" {...beam} filter={`url(#${id}f)`} />
          <rect {...beam} fill={`url(#${id}b)`} />
          {rate !== null && rate > 0 && (
            <g clipPath={`url(#${id}c)`}>
              <rect
                className="lane-flow"
                x="0"
                y={beam.y}
                width="70"
                height={beam.height}
                rx={half}
                style={{ animationDuration: `${(20 / half).toFixed(1)}s` }}
              />
            </g>
          )}
        </>
      )}
      {state === 'bad' && (
        <>
          <rect x="8" y={MID - 1.5} width="96" height="3" rx="1.5" fill={`url(#${id}d)`} />
          <path className="lane-cut" d={`M${W - 104} ${MID}H${W - 8}`} />
        </>
      )}
      {rings.map((i) => (
        <ellipse
          key={i}
          className="lane-ring"
          cx={8 + (i * (W - 16)) / (RINGS - 1)}
          cy={MID}
          rx="5"
          ry="20"
        />
      ))}
    </svg>
  );
}
