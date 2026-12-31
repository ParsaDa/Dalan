import { memo } from 'react';

// The pictures of the kinds of files, drawn on a 200 x 130 field in the panel's own style.
interface Shape {
  d: string;
  fill: string;
  opacity?: number;
  stroke?: string;
  width?: number;
}

const ACC = 'var(--acc)';
const FIELD = 'M0 0H200V130H0Z';
const GRADIENTS: Record<string, [string, string]> = {
  dusk: ['#ff9a5a', '#8a3f86'],
  cine: ['#32164e', '#160a26'],
  sea: ['#9fe0f5', '#3fa9d6'],
  app: ['#a03bc0', '#5a1f78'],
  disc: ['#2f4f8f', '#16233d'],
  box: ['#d9692c', '#8a3412'],
  pdf: ['#7d2530', '#3f121b'],
  text: ['#262c36', '#181c23'],
  door: ['#fff6df', ACC],
};
const WINDOWS = [10, 46, 82, 118, 154, 190];

const fill = (d: string, color: string, opacity = 1): Shape => ({ d, fill: color, opacity });
const line = (d: string, stroke: string, width = 5, opacity = 1): Shape => ({
  d,
  fill: 'none',
  opacity,
  stroke,
  width,
});
const back = (name: string) => fill(FIELD, `url(#fm-${name})`);
const circle = (x: number, y: number, r: number) =>
  `M${x - r} ${y}a${r} ${r} 0 1 0 ${2 * r} 0a${r} ${r} 0 1 0 ${-2 * r} 0Z`;
const box = (x: number, y: number, w: number, h: number, r: number) =>
  `M${x + r} ${y}h${w - 2 * r}a${r} ${r} 0 0 1 ${r} ${r}v${h - 2 * r}a${r} ${r} 0 0 1 ${-r} ${r}h${2 * r - w}a${r} ${r} 0 0 1 ${-r} ${-r}v${2 * r - h}a${r} ${r} 0 0 1 ${r} ${-r}Z`;
const arch = (x: number, r: number, top: number, bottom: number) =>
  `M${x - r} ${bottom}V${top}a${r} ${r} 0 0 1 ${2 * r} 0V${bottom}`;

const PLAY = [fill(circle(100, 65, 21), '#fff', 0.94), fill('M94 54.5L111 65L94 75.5Z', '#17151c')];

function folder(full: boolean, shut: boolean): Shape[] {
  const lit = shut ? 0 : full ? 1 : 0.45;
  const rim = shut ? '#46464f' : ACC;
  const rings = [
    [70, 84],
    [56, 86],
    [43, 89],
    [31, 92],
  ].flatMap(([r, top], i) => [
    fill(`${arch(100, r, top, 116)}Z`, ACC, lit * (0.07 + i * 0.09)),
    line(arch(100, r, top, 116), rim, 1.6, shut ? 0.8 : 0.3 + i * 0.2),
  ]);
  const padlock = [
    fill(box(90, 94, 20, 15, 4), '#afaaa0'),
    line('M94 94v-4a6 6 0 0 1 12 0v4', '#afaaa0', 2.6),
  ];
  return [
    fill(FIELD, '#131318'),
    ...rings,
    fill(
      `${arch(100, 20, 96, 116)}Z`,
      shut ? '#2b2b33' : 'url(#fm-door)',
      shut ? 1 : 0.35 + lit * 0.65,
    ),
    fill('M80 116H120L152 130H48Z', ACC, lit * 0.42),
    line('M0 116H30M170 116H200', '#34343b', 1.6),
    ...(shut ? padlock : []),
  ];
}

const DRAWINGS: Record<string, () => Shape[]> = {
  film: () => [
    back('cine'),
    fill('M26 14H174V82H26Z', '#ffe9c4', 0.95),
    fill('M26 82V60L62 36L92 62L118 44L174 80V82Z', '#c9553a'),
    fill('M26 82V72L70 58L120 76L174 64V82Z', '#5c2340'),
    ...WINDOWS.map((x) => fill(circle(x, 116, 17), '#0d0716')),
    ...PLAY,
  ],
  scene: () => [
    back('dusk'),
    fill(circle(142, 50, 17), '#ffe2a0'),
    fill('M0 98L44 52L78 88L112 60L200 112V130H0Z', '#7a2d5c'),
    fill('M0 116L58 84L104 112L150 92L200 118V130H0Z', '#341638'),
    ...PLAY,
  ],
  photo: () => [
    back('sea'),
    fill(circle(56, 40, 15), '#fff3cf'),
    fill('M0 78C30 66 52 88 84 76S150 66 200 80V130H0Z', '#1c7fae'),
    fill('M0 98C38 84 66 108 104 96S168 88 200 100V130H0Z', '#0c5479'),
    line('M116 74L150 28V74M150 34L172 74', '#fff', 3),
    fill('M106 78H182L170 91H120Z', '#fff'),
  ],
  program: () => [
    back('app'),
    fill(box(40, 24, 120, 82, 10), '#fff', 0.96),
    fill('M50 24H150a10 10 0 0 1 10 10V42H40V34a10 10 0 0 1 10-10Z', '#3a1446'),
    ...[52, 62, 72].map((x) => fill(circle(x, 33, 2.8), '#fff')),
    fill(box(83, 54, 34, 34, 10), '#d43fa8'),
    line('M100 61V79M92 72L100 80L108 72', '#fff', 4),
  ],
  app: () => [
    back('app'),
    fill(box(72, 10, 56, 126, 12), '#1c0d24'),
    fill(box(76, 14, 48, 118, 9), '#fff', 0.96),
    fill(box(85, 40, 30, 30, 9), '#d43fa8'),
    line('M92 57L99 63L109 49', '#fff', 4),
    line('M86 84H114M91 94H109', '#cbbdd2', 5),
  ],
  disc: () => [
    back('disc'),
    fill(circle(100, 65, 47), '#dfe7f5'),
    fill('M100 65L146 54A47 47 0 0 0 124 25Z', '#fff'),
    fill('M100 65L54 76A47 47 0 0 0 76 105Z', '#fff'),
    line(circle(100, 65, 31), '#8fa3c7', 1.6),
    fill(circle(100, 65, 14), '#7d92b8'),
    fill(circle(100, 65, 6), '#16233d'),
  ],
  data: () => [
    back('disc'),
    ...[26, 48, 36, 70, 56, 80].map((h, i) =>
      fill(box(34 + i * 24, 104 - h, 14, h, 5), i === 5 ? ACC : '#dfe7f5'),
    ),
  ],
  database: () => [
    back('disc'),
    ...[78, 56, 34].flatMap((y) => [
      fill(`M58 ${y}v16a42 11 0 0 0 84 0v-16Z`, '#7d92b8'),
      fill(`M58 ${y}a42 11 0 0 1 84 0a42 11 0 0 1-84 0Z`, '#dfe7f5'),
    ]),
  ],
  archive: () => [
    back('box'),
    fill('M50 46H150V112H50Z', '#ffd9a8'),
    fill('M42 26H158V50H42Z', '#fff0da'),
    fill('M92 26H108V84H92Z', '#8a3d14'),
    ...[32, 44, 56, 68].flatMap((y) => [
      fill(`M94 ${y}h6v5h-6Z`, '#ffd9a8'),
      fill(`M100 ${y + 6}h6v5h-6Z`, '#ffd9a8'),
    ]),
    fill(box(93, 80, 14, 19, 4), '#fff0da'),
  ],
  pdf: () => [
    back('pdf'),
    fill(box(56, 16, 88, 130, 6), '#fff'),
    fill(box(66, 28, 68, 32, 4), '#e2483d'),
    fill('M66 60V52L84 40L98 52L112 44L134 60Z', '#a02a2c'),
    line('M68 74H132M68 86H126M68 98H132M68 110H112', '#c9c5be', 5),
  ],
};

const BY_EXT: Record<string, string> = {
  exe: 'program',
  msi: 'program',
  dmg: 'program',
  pkg: 'program',
  iso: 'disc',
  img: 'disc',
  bin: 'data',
  dat: 'data',
  db: 'database',
  sql: 'database',
  pdf: 'pdf',
};
const BY_KIND: Record<string, string> = { photos: 'photo', apps: 'app', archives: 'archive' };

function text(seed: number): Shape[] {
  const rows = [22, 40, 58, 76, 94, 112];
  return [
    back('text'),
    ...rows.map((y, i) =>
      line(
        `M34 ${y}H${70 + ((seed >> (i * 3)) % 90)}`,
        i === 0 ? ACC : i % 3 === 2 ? '#7fd6b4' : '#aab3c2',
        6,
      ),
    ),
    ...rows.map((y) => line(`M18 ${y}h5`, '#5b6472', 6)),
  ];
}

export interface Pictured {
  name: string;
  kind: string;
  dir?: boolean;
  count?: number;
}

function drawing(of: Pictured, shut: boolean): Shape[] {
  if (of.dir) return folder((of.count ?? 1) > 0, shut);
  const seed = [...of.name].reduce((a, c) => (a * 31 + c.charCodeAt(0)) >>> 0, 7);
  if (of.kind === 'video')
    return DRAWINGS[
      /movie|film|night|s\d+e\d+/i.test(of.name) || seed % 5 === 0 ? 'film' : 'scene'
    ]();
  const ext = of.name.slice(of.name.lastIndexOf('.') + 1).toLowerCase();
  const name = BY_EXT[ext] ?? BY_KIND[of.kind];
  return name ? DRAWINGS[name]() : text(seed);
}

/** The colours the drawings share. Once on the page is enough for all of them. */
export function ArtColors() {
  return (
    <svg aria-hidden width="0" height="0" style={{ position: 'absolute' }}>
      <defs>
        {Object.entries(GRADIENTS).map(([name, [from, to]]) => (
          <linearGradient key={name} id={`fm-${name}`} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" stopColor={from} />
            <stop offset="1" stopColor={to} />
          </linearGradient>
        ))}
      </defs>
    </svg>
  );
}

export const Art = memo(function Art({
  name,
  kind,
  dir,
  count,
  shut = false,
  className = '',
}: Pictured & { shut?: boolean; className?: string }) {
  return (
    <svg
      aria-hidden
      className={`fm-art ${className}`}
      viewBox="0 0 200 130"
      preserveAspectRatio="xMidYMid slice"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      {drawing({ name, kind, dir, count }, shut).map((s, i) => (
        <path
          key={i}
          d={s.d}
          fill={s.fill}
          opacity={s.opacity}
          stroke={s.stroke}
          strokeWidth={s.width}
        />
      ))}
    </svg>
  );
});
