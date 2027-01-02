import { useEffect, useRef } from 'react';

export interface Paint {
  g: CanvasRenderingContext2D;
  w: number;
  h: number;
  now: number;
  /** No motion: effects are off, or the person asked their system for less of it. */
  still: boolean;
  font: string;
  color: (token: '--acc' | '--mint-t' | '--tx' | '--mut' | '--bg') => string;
  /** Where x lies in the reading direction. */
  x: (left: number) => number;
}

const COLORS_EVERY = 500;

// A canvas that is painted while it is in sight, in the colours of the theme that is on.
export function useScene(heightOf: (width: number) => number, paint: (p: Paint) => void) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const latest = useRef({ heightOf, paint });
  const redraw = useRef<() => void>(() => {});
  useEffect(() => {
    latest.current = { heightOf, paint };
    redraw.current();
  });
  useEffect(() => {
    const el = canvas.current;
    const g = el?.getContext('2d');
    if (!el || !g) return;
    let w = 0;
    let h = 0;
    let frame = 0;
    let inSight = true;
    let colors = new Map<string, string>();
    let colorsAt = -COLORS_EVERY;
    const still = () => document.body.dataset.effects === 'off';
    const draw = (now: number) => {
      if (w === 0) return;
      if (now - colorsAt > COLORS_EVERY || still()) {
        colors = new Map();
        colorsAt = now;
      }
      const style = getComputedStyle(el);
      const rtl = style.direction === 'rtl';
      g.clearRect(0, 0, w, h);
      g.globalAlpha = 1;
      latest.current.paint({
        g,
        w,
        h,
        now,
        still: still(),
        font: style.fontFamily,
        x: (left) => (rtl ? w - left : left),
        color: (token) => {
          if (!colors.has(token)) colors.set(token, style.getPropertyValue(token).trim());
          return colors.get(token)!;
        },
      });
    };
    const loop = (now: number) => {
      frame = 0;
      draw(now);
      if (!still() && inSight && !document.hidden) frame = requestAnimationFrame(loop);
    };
    const wake = () => {
      if (!frame) frame = requestAnimationFrame(loop);
    };
    redraw.current = wake;
    const size = new ResizeObserver(() => {
      w = el.clientWidth;
      h = latest.current.heightOf(w);
      const density = Math.min(window.devicePixelRatio || 1, 2);
      el.style.height = `${h}px`;
      el.width = w * density;
      el.height = h * density;
      g.setTransform(density, 0, 0, density, 0, 0);
      wake();
    });
    size.observe(el);
    const sight = new IntersectionObserver(([entry]) => {
      inSight = !!entry?.isIntersecting;
      if (inSight) wake();
    });
    sight.observe(el);
    // Without motion nothing else would repaint it in the colours of a new theme.
    const theme = new MutationObserver(wake);
    theme.observe(document.body, { attributes: true });
    theme.observe(document.documentElement, { attributes: true });
    document.addEventListener('visibilitychange', wake);
    return () => {
      cancelAnimationFrame(frame);
      size.disconnect();
      sight.disconnect();
      theme.disconnect();
      document.removeEventListener('visibilitychange', wake);
    };
  }, []);
  return canvas;
}

export function dot(g: CanvasRenderingContext2D, x: number, y: number, r: number) {
  g.beginPath();
  g.arc(x, y, r, 0, Math.PI * 2);
  g.fill();
}

export function glow(p: Paint, x: number, y: number, r: number, color: string, strength: number) {
  const fade = p.g.createRadialGradient(x, y, 0, x, y, r);
  fade.addColorStop(0, color);
  // The canvas gives a colour back as #rrggbb. Plain 'transparent' is black and would grey a light page.
  p.g.fillStyle = color;
  fade.addColorStop(1, `${p.g.fillStyle}00`);
  p.g.globalAlpha = strength;
  p.g.fillStyle = fade;
  p.g.fillRect(x - r, y - r, 2 * r, 2 * r);
  p.g.globalAlpha = 1;
}
