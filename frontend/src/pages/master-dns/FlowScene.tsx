import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useNum } from '@/components/dl/numbers';
import type { DNSEngine, DNSResolver } from '@/generated/zod';

import { MAIN, RESTING } from './masterDns';
import { dot, glow, useScene, type Paint } from '@/components/scan/useScene';

const SHOWN = 21;
const NARROW = 600;
const FULL_RATE = 1_000_000;

interface End {
  name: string;
  note: string;
}

interface Spark {
  node: number;
  at: number;
  speed: number;
  up: boolean;
  master: boolean;
}

// Spread over the picture without order, but the same on every paint.
const scatter = (i: number, step: number) => (i * step) % 1;

/** How many sparks run: a few while nothing is sent, more with the traffic. */
function sparksFor(rate: number, narrow: boolean): number {
  const most = narrow ? 60 : 140;
  return Math.round(8 + (most - 8) * Math.min(1, Math.sqrt(rate / FULL_RATE)));
}

// Half an S curve, from a to b.
const curve = (a: number, b: number, t: number, bend: number) => {
  const u = 1 - t;
  return u * u * u * a + 3 * u * u * t * (a + bend) + 3 * u * t * t * (b - bend) + t * t * t * b;
};

function arches(p: Paint, left: number, end: End, works: boolean, late: number) {
  const { g, w, h } = p;
  const narrow = w < NARROW;
  const width = narrow ? 72 : 128;
  const tall = narrow ? 126 : 216;
  const middle = h * 0.5;
  const x = p.x(left);
  const breath = works && !p.still ? 1 + 0.02 * Math.sin(p.now / 760 + late) : 1;
  if (works) glow(p, x, middle + 20, width * 1.7, p.color('--acc'), 0.3);
  for (let i = 0; i < 5; i++) {
    const part = (1 - i * 0.19) * breath;
    const aw = width * part;
    const ah = tall * part;
    const top = middle + tall / 2 - ah;
    g.beginPath();
    g.moveTo(x - aw / 2, top + ah);
    g.lineTo(x - aw / 2, top + aw / 2);
    g.arc(x, top + aw / 2, aw / 2, Math.PI, 0);
    g.lineTo(x + aw / 2, top + ah);
    g.strokeStyle = g.fillStyle = p.color(works ? '--acc' : '--mut');
    g.globalAlpha = works ? 0.4 + i * 0.15 : 0.18;
    if (i === 4) g.fill();
    else {
      g.lineWidth = narrow ? 3 : 5;
      g.stroke();
    }
  }
  g.globalAlpha = 1;
  g.textAlign = 'center';
  g.fillStyle = p.color('--tx');
  g.font = `750 15px ${p.font}`;
  g.fillText(end.name, x, middle + tall / 2 + 22, width * 1.5);
  g.fillStyle = p.color('--mut');
  g.font = `500 12px ${p.font}`;
  g.fillText(end.note, x, middle + tall / 2 + 39, width * 1.5);
}

// The way through DNS as a picture: two corridors, the resolvers between them, and what runs through now.
export function FlowScene({
  from,
  to,
  resolvers,
  engines,
  rate,
  works,
  label,
}: {
  from: End;
  to: End;
  resolvers: readonly DNSResolver[];
  engines: readonly DNSEngine[];
  rate: number;
  works: boolean;
  label: string;
}) {
  const { t } = useTranslation();
  const num = useNum();
  const [pointer, setPointer] = useState<{ x: number; y: number } | null>(null);
  const shown = resolvers.slice(0, SHOWN);
  const count = shown.length || 9; // the server abroad does not know who asks it
  const sparks = useMemo<Spark[]>(
    () =>
      Array.from({ length: 140 }, (_, i) => ({
        node: i,
        at: scatter(i, 0.618),
        speed: 0.00016 + scatter(i, 0.37) * 0.0002,
        up: i % 7 === 3,
        master: false,
      })),
    [],
  );
  const masterRate = engines.find((e) => e.id === 'master' && e.up)?.rate ?? 0;
  const allRate = engines.reduce((sum, e) => sum + (e.up ? e.rate : 0), 0);
  const upIds = engines.filter((e) => e.up).map((e) => e.id);
  const masterShare =
    allRate > 0 ? masterRate / allRate : upIds.length === 1 && upIds[0] === 'master' ? 1 : 0.4;

  const canvas = useScene(
    (w) => (w < NARROW ? 290 : 360),
    (p) => {
      const { g, w, h } = p;
      const narrow = w < NARROW;
      const edge = narrow ? 52 : 120;
      const mouth = narrow ? 30 : 54;
      const a = edge + mouth;
      const b = w - edge - mouth;
      const middle = h * 0.5 + 14;
      const bend = (w / 2 - edge) * 0.42;
      const nodes = Array.from({ length: count }, (_, i) => {
        const side = ((i * 7) % 5) / 4 - 0.5;
        const down = count > 1 ? (i / (count - 1)) * 2 - 1 : 0;
        return {
          r: shown[i],
          side: w / 2 + side * w * 0.17,
          y: h * 0.5 + down * h * 0.35 * Math.cos(side * 0.9),
        };
      });
      const usable = nodes.flatMap((n, i) => (n.r?.state === RESTING ? [] : [i]));
      const carrying = nodes.flatMap((n, i) => (!n.r || n.r.state === MAIN ? [i] : []));
      const lanes = carrying.length > 0 ? carrying : usable;
      const over = pointer
        ? nodes.findIndex((n) => Math.hypot(p.x(n.side) - pointer.x, n.y - pointer.y) < 16)
        : -1;

      arches(p, edge, from, works, 0);
      arches(p, w - edge, to, works, 1.2);

      const turn = p.x(0) === 0 ? 1 : -1;
      for (const i of usable) {
        const n = nodes[i];
        const main = !n.r || n.r.state === MAIN;
        g.strokeStyle = p.color('--acc');
        g.globalAlpha = !works ? 0.06 : i === over ? 0.9 : main ? 0.22 : 0.09;
        g.lineWidth = n.r ? Math.max(1, 4 - n.r.delayMs / 60) : 1.5;
        g.beginPath();
        g.moveTo(p.x(a), middle);
        const k = bend * turn;
        g.bezierCurveTo(p.x(a) + k, middle, p.x(n.side) - k, n.y, p.x(n.side), n.y);
        g.bezierCurveTo(p.x(n.side) + k, n.y, p.x(b) - k, middle, p.x(b), middle);
        g.stroke();
      }
      if (works && lanes.length > 0) {
        const running = sparksFor(rate, narrow);
        sparks.slice(0, running).forEach((s, i) => {
          const n = nodes[lanes[s.node % lanes.length]];
          const way = (s.at + (p.still ? 0 : p.now * s.speed)) % 1;
          g.fillStyle = p.color(s.up ? '--tx' : i < running * masterShare ? '--mint-t' : '--acc');
          for (let tail = 0; tail < 5; tail++) {
            const at = (s.up ? way : 1 - way) + (s.up ? -1 : 1) * tail * 0.007;
            if (at < 0 || at > 1) continue;
            const first = at < 0.5;
            const u = first ? at * 2 : at * 2 - 1;
            const x = first ? curve(a, n.side, u, bend) : curve(n.side, b, u, bend);
            const y = first ? curve(middle, n.y, u, 0) : curve(n.y, middle, u, 0);
            g.globalAlpha = (1 - tail / 5) * 0.95;
            dot(g, p.x(x), y, 2.5 - tail * 0.35);
          }
        });
      }
      nodes.forEach((n, i) => {
        const rests = n.r?.state === RESTING;
        const size = rests ? 4 : !n.r || n.r.state === MAIN ? 7 : 5;
        const lit = works && !rests;
        g.fillStyle = p.color(lit ? '--acc' : '--mut');
        if (lit) {
          g.globalAlpha = 0.16;
          dot(g, p.x(n.side), n.y, size * (2.1 + (p.still ? 0 : 0.35 * Math.sin(p.now / 330 + i))));
        }
        g.globalAlpha = lit ? 1 : 0.45;
        dot(g, p.x(n.side), n.y, i === over ? size + 2 : size);
      });
      g.globalAlpha = 1;
      const tip = nodes[over]?.r;
      if (tip) {
        const text = [
          tip.addr.replace(/:53$/, ''),
          tip.state === RESTING
            ? t('masterDns.resolvers.resting')
            : t('tunnels.ms', { n: num.int(tip.delayMs) }),
        ].join('   ');
        g.font = `700 13px ${p.font}`;
        const width = g.measureText(text).width + 24;
        const x = Math.min(Math.max(p.x(nodes[over].side) - width / 2, 4), w - width - 4);
        g.fillStyle = p.color('--tx');
        g.beginPath();
        g.roundRect(x, nodes[over].y - 46, width, 30, 10);
        g.fill();
        g.fillStyle = p.color('--bg');
        g.textAlign = 'center';
        g.fillText(text, x + width / 2, nodes[over].y - 26);
      }
    },
  );

  return (
    <canvas
      ref={canvas}
      className="mdns-scene"
      role="img"
      aria-label={label}
      onPointerMove={(e) => {
        const box = e.currentTarget.getBoundingClientRect();
        setPointer({ x: e.clientX - box.left, y: e.clientY - box.top });
      }}
      onPointerLeave={() => setPointer(null)}
    />
  );
}
