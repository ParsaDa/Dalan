const TOP_PAD = 0.08;

// A line over [0, w] whose height is measured from zero, so a quiet hour does not look like a busy one.
// Heights follow the square root, so one spike does not flatten the rest.
export function smoothPath(values: readonly number[], w: number, h: number): string {
  const top = Math.max(...values, 0) || 1;
  const step = w / (values.length - 1);
  const at = (i: number) =>
    [i * step, h - Math.sqrt(Math.max(0, values[i]) / top) * h * (1 - TOP_PAD) - 2] as const;
  const f = (n: number) => String(Math.round(n * 10) / 10);
  const [x0, y0] = at(0);
  let d = `M${f(x0)} ${f(y0)}`;
  for (let i = 1; i < values.length - 1; i++) {
    const [x, y] = at(i);
    const [nx, ny] = at(i + 1);
    d += `Q${f(x)} ${f(y)} ${f((x + nx) / 2)} ${f((y + ny) / 2)}`;
  }
  const [xe, ye] = at(values.length - 1);
  return `${d}L${f(xe)} ${f(ye)}`;
}
