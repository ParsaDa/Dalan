const PANE = 54;
const LEAD = 4;
const ROWS = 17;
const COLUMNS = 22;
const HALF_REPEAT = 5;
const TINTS = 6;
const CLEAR = 0;

// Each square holds four kites whose tints mirror every ten columns, which draws eight-point stars.
function buildPanes(): string[] {
  const paths = Array.from({ length: TINTS }, () => '');
  for (let row = 0; row < ROWS; row++) {
    for (let col = 0; col < COLUMNS; col++) {
      const x = col * PANE;
      const y = row * PANE;
      const step = col % (HALF_REPEAT * 2);
      const mirrored = step < HALF_REPEAT ? step : HALF_REPEAT * 2 - 1 - step;
      const mid = PANE / 2;
      const far = PANE - LEAD;
      const thin = LEAD / 2;
      const kites = [
        `M${x + LEAD} ${y + thin}H${x + far}L${x + mid} ${y + mid - LEAD}Z`,
        `M${x + LEAD} ${y + PANE - thin}H${x + far}L${x + mid} ${y + mid + LEAD}Z`,
        `M${x + thin} ${y + LEAD}V${y + far}L${x + mid - LEAD} ${y + mid}Z`,
        `M${x + PANE - thin} ${y + LEAD}V${y + far}L${x + mid + LEAD} ${y + mid}Z`,
      ];
      kites.forEach((kite, k) => {
        const seat = (mirrored * 3 + row * 2 + k * 2 + (row % 3) * mirrored) % 8;
        paths[seat < 3 ? CLEAR : 1 + ((seat + mirrored) % (TINTS - 1))] += kite;
      });
    }
  }
  return paths;
}

export const OROSI_PANES: readonly string[] = buildPanes();
