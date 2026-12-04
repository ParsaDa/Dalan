export interface ConnRow {
  mode: string;
  method: string;
  latencyMs: number;
  jitterMs: number;
  lossPct: number;
  downloadMbps: number;
  uploadMbps: number;
  maxMbps: number;
  totalMbps: number;
}

export interface ParsedConnTest {
  host: string;
  rows: ConnRow[];
  other: string[];
}

const NUM = '([\\d.]+)';
const ROW = new RegExp(
  `^\\s*(?:\\S+\\s+)?(REVERSE|DIRECT)\\s+(\\S+)\\s+${NUM}\\s*ms\\s*±\\s*${NUM}\\s+${NUM}%` +
    `\\s+${NUM}\\s*Mbps\\s+${NUM}\\s*Mbps\\s+${NUM}\\s*Mbps\\s+${NUM}\\s*Mbps\\s*$`,
  'i',
);

// ctunnel prints the method as "<mode>+<method>", for example rev+wg-stealth.
function methodName(printed: string): string {
  const cut = printed.indexOf('+');
  return cut < 0 ? printed : printed.slice(cut + 1);
}

export function parseConnTest(text: string): ParsedConnTest {
  const parsed: ParsedConnTest = { host: '', rows: [], other: [] };
  for (const line of text.split('\n')) {
    const trimmed = line.trim();
    if (trimmed === '') continue;
    const title = /^CONNECTION TEST\s*[—-]\s*(\S+)/.exec(trimmed);
    if (title) {
      parsed.host = title[1] ?? '';
      continue;
    }
    if (/^MODE\s+METHOD\b/.test(trimmed)) continue;
    const m = ROW.exec(line);
    if (!m) {
      parsed.other.push(trimmed);
      continue;
    }
    parsed.rows.push({
      mode: (m[1] ?? '').toUpperCase(),
      method: methodName(m[2] ?? ''),
      latencyMs: Number(m[3]),
      jitterMs: Number(m[4]),
      lossPct: Number(m[5]),
      downloadMbps: Number(m[6]),
      uploadMbps: Number(m[7]),
      maxMbps: Number(m[8]),
      totalMbps: Number(m[9]),
    });
  }
  return parsed;
}

export function pendingMethods(chosen: string[], rows: ConnRow[]): string[] {
  const done = new Set(rows.map((row) => row.method));
  return chosen.filter((method) => !done.has(method));
}
