export interface FlowItem {
  // Neighbours with the same door leave from one point.
  door: string;
  // Another group of doors stands a little apart.
  group: number;
  lit: boolean;
  mbps: number;
}

export interface Ribbon {
  area: string;
  middle: string;
  width: number;
}

export interface Flow {
  height: number;
  // The gap above each row.
  gaps: number[];
  doors: { first: number; count: number; middle: number }[];
  ribbons: Ribbon[];
}

export const FLOW_ROW = 70;
export const FLOW_GAP = 26;
export const FLOW_WIDTH = 400;
const BEND = 190;
const BETWEEN = 3;
const DARK = 1.5;
const WIDEST = FLOW_ROW - 14;

// As wide as the speed now. The root keeps 5 Mbit/s visible and lets 700 fill a row.
export function ribbonWidth(lit: boolean, mbps: number): number {
  return lit ? Math.min(WIDEST, BETWEEN + 2 * Math.sqrt(Math.max(0, mbps))) : DARK;
}

// layFlow places a row for each tunnel and a ribbon to it from its door; ribbons of one door leave side by side.
export function layFlow(items: readonly FlowItem[]): Flow {
  const flow: Flow = { height: 0, gaps: items.map(() => 0), doors: [], ribbons: [] };
  for (let first = 0; first < items.length;) {
    let count = 1;
    while (items[first + count]?.door === items[first].door) count++;
    if (first > 0 && items[first - 1].group !== items[first].group) {
      flow.gaps[first] = FLOW_GAP;
      flow.height += FLOW_GAP;
    }
    const middle = flow.height + (count * FLOW_ROW) / 2;
    flow.doors.push({ first, count, middle });
    const widths = items.slice(first, first + count).map((i) => ribbonWidth(i.lit, i.mbps));
    let from = middle - widths.reduce((sum, w) => sum + w + BETWEEN, -BETWEEN) / 2;
    widths.forEach((width, k) => {
      const to = flow.height + k * FLOW_ROW + FLOW_ROW / 2 - width / 2;
      const curve = (a: number, b: number) => `${a}C${BEND} ${a} ${BEND} ${b} ${FLOW_WIDTH} ${b}`;
      flow.ribbons.push({
        width,
        area: `M0 ${curve(from, to)}V${to + width}C${BEND} ${to + width} ${BEND} ${from + width} 0 ${from + width}Z`,
        middle: `M0 ${curve(from + width / 2, to + width / 2)}`,
      });
      from += width + BETWEEN;
    });
    flow.height += count * FLOW_ROW;
    first += count;
  }
  return flow;
}
