import { useEffect, useRef } from 'react';

import { dot, glow, useScene } from './useScene';

const GOLDEN = 2.39996;
const FULL = 1400;
const FLASH = 900;
const [WAITING, SILENT, ALIVE, REACHES, CHOSEN] = '01234';

// The list as a sunflower that fills from the middle: a dot for each part, in the colour of the best in it.
export function ScanMap({
  cells,
  percent,
  over,
  label,
}: {
  cells: string;
  percent: number;
  over: boolean;
  label: string;
}) {
  const before = useRef({ cells: '', lit: new Float64Array(FULL) });
  useEffect(() => {
    const old = before.current;
    const now = performance.now();
    // News comes once a second; each new dot lights at its own moment of the next one.
    if (old.cells.length === cells.length)
      for (let i = 0; i < cells.length; i++)
        if (cells[i] !== old.cells[i]) old.lit[i] = now + ((i * 0.618) % 1) * FLASH;
    old.cells = cells;
  }, [cells]);

  const canvas = useScene(
    (w) => Math.min(w, 430),
    (p) => {
      const { g, w, h } = p;
      const x = w / 2;
      const y = h / 2;
      const outer = Math.min(w, h) / 2 - 10;
      const inner = outer * 0.5;
      const scale = Math.min(3, Math.sqrt(FULL / Math.max(cells.length, 1)));
      const turn = p.still ? 0 : p.now / 60_000;
      glow(p, x, y, outer, p.color('--acc'), 0.16);
      for (let i = 0; i < cells.length; i++) {
        const r = Math.sqrt(
          inner * inner + ((outer * outer - inner * inner) * (i + 0.5)) / cells.length,
        );
        const px = x + r * Math.cos(i * GOLDEN + turn);
        const py = y + r * Math.sin(i * GOLDEN + turn);
        const age = p.still ? FLASH : p.now - before.current.lit[i];
        const cell = age < 0 ? WAITING : cells[i];
        const found = cell === REACHES || cell === CHOSEN;
        const fresh = cell !== WAITING && age < FLASH;
        g.fillStyle = p.color(
          cell === CHOSEN
            ? '--mint-t'
            : found || fresh
              ? '--acc'
              : cell === ALIVE
                ? '--tx'
                : '--mut',
        );
        if (found) {
          g.globalAlpha = 0.18;
          dot(g, px, py, scale * 3.4 * (2.2 + (p.still ? 0 : 0.5 * Math.sin(p.now / 400 + i))));
        }
        g.globalAlpha = cell === WAITING ? 0.2 : cell === SILENT && !fresh ? 0.5 : 1;
        const size = cell === CHOSEN ? 4.2 : found ? 3.4 : cell === ALIVE ? 2.4 : 1.9;
        dot(g, px, py, scale * (fresh ? Math.max(size, 3.4 - age / 600) : size));
      }
      g.lineWidth = 7;
      g.lineCap = 'round';
      g.strokeStyle = p.color('--mut');
      g.globalAlpha = 0.2;
      g.beginPath();
      g.arc(x, y, inner - 14, 0, Math.PI * 2);
      g.stroke();
      g.globalAlpha = 1;
      if (percent <= 0) return;
      g.strokeStyle = p.color(over ? '--mint-t' : '--acc');
      g.beginPath();
      g.arc(
        x,
        y,
        inner - 14,
        -Math.PI / 2,
        -Math.PI / 2 + Math.min(percent / 100, 0.99999) * Math.PI * 2,
      );
      g.stroke();
    },
  );
  return <canvas ref={canvas} className="mdns-scene" role="img" aria-label={label} />;
}
