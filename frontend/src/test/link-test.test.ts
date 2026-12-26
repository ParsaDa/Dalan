import { expect, test } from 'vitest';

import type { LinkTestRow } from '@/generated/zod';
import { estimateMinutes, rankRows, readTestLink } from '@/pages/tunnels/linkTest';

const linkOf = (body: unknown) =>
  `dalan-test://${btoa(JSON.stringify(body)).replaceAll('+', '-').replaceAll('/', '_').replaceAll('=', '')}`;

const row = (method: string, over: Partial<LinkTestRow>): LinkTestRow => ({
  mode: 'reverse',
  method,
  status: 'ok',
  step: '',
  pingMs: 50,
  jitterMs: 1,
  lossPct: -1,
  downMbps: 0,
  upMbps: 0,
  mbps: 0,
  bytes: 0,
  code: '',
  detail: '',
  ...over,
});

test('a pasted link names its engine and entry server, and half a link names nothing', () => {
  const link = linkOf({ v: 1, engine: 'rakhsh', host: '203.0.113.10', port: 7711, token: 'ÿ>?' });
  expect(readTestLink(`  ${link}\n`)).toEqual({ engine: 'rakhsh', host: '203.0.113.10' });
  expect(readTestLink(link.slice(0, 40))).toBeNull();
  expect(readTestLink('dalan://tunnel/abc')).toBeNull();
  expect(readTestLink(linkOf({ v: 1 }))).toBeNull();
});

test('the best method is the one whose slower direction is fastest, and what failed goes last', () => {
  const rows = [
    row('timeout', { status: 'failed', pingMs: 0 }),
    row('lopsided', { downMbps: 900, upMbps: 2 }),
    row('even', { downMbps: 80, upMbps: 60 }),
    row('ipv6', { status: 'skipped', pingMs: 0 }),
  ];
  expect(rankRows(rows).map((r) => r.method)).toEqual(['even', 'lopsided', 'timeout', 'ipv6']);
});

test('without speeds the shortest ping is best', () => {
  const rows = [row('slow', { pingMs: 120 }), row('quick', { pingMs: 80 })];
  expect(rankRows(rows)[0].method).toBe('quick');
});

test('the estimate counts the speed phases only when they run', () => {
  expect(estimateMinutes(45, true)).toBe(11);
  expect(estimateMinutes(45, false)).toBe(3);
  expect(estimateMinutes(1, false)).toBe(1);
});
