import { describe, expect, test } from 'vitest';

import type { ServerTunnel, TunnelOption } from '@/api/queries/useTunnels';
import { lostPorts, moveBackup } from '@/pages/tunnels/backups';
import { NAME_PATTERN, nameFor } from '@/pages/tunnels/names';
import { inboundsThrough, otherServerConfig, routeThrough } from '@/pages/tunnels/reverseRouting';
import { doorOfFirst, sharedValues, withShared } from '@/pages/tunnels/sharedDoor';
import type { XraySettingsValue } from '@/schemas/xray';

const tunnel = (over: Partial<ServerTunnel>) =>
  ({
    id: 1,
    name: 'Germany',
    role: 'portal',
    engine: 'dalan',
    mode: 'reverse',
    address: 'ir.example.com',
    port: 2083,
    transport: 'auto',
    forwardPorts: ['8090=2096'],
    routeInbounds: ['in-443'],
    options: {},
    backups: [],
    ...over,
  }) as unknown as ServerTunnel;

describe('tunnel names', () => {
  test.each([
    ['Germany 1', true],
    ['آلمان\u200cها ۲', true],
    ['a'.repeat(64), true],
    ['a'.repeat(65), false],
    ['ends with a space ', false],
    ['.hidden', false],
    ['a/b', false],
    ['a>>>b', false],
  ])('%s', (name, valid) => {
    expect(NAME_PATTERN.test(name)).toBe(valid);
  });

  test('a node whose name is taken gets the next free number, whatever the case', () => {
    expect(nameFor('Germany', ['germany', 'Germany 2'])).toBe('Germany 3');
  });

  test('a node name that a tunnel cannot have becomes one it can', () => {
    const name = nameFor(`🇩🇪 de/frankfurt ${'x'.repeat(80)}`, []);
    expect(name.startsWith('de-frankfurt x')).toBe(true);
    expect(NAME_PATTERN.test(name)).toBe(true);
    expect(nameFor('🇩🇪', [])).toBe('node');
  });
});

test('a forwarded port is lost while the backup does not lead to the same place', () => {
  const backup = tunnel({ forwardPorts: ['9000=127.0.0.1:2096'] });
  // 8090=2096 means that server's own 2096, which the backup reaches through another entry port.
  expect(lostPorts(['8090=2096', '443=127.0.0.1:8443'], backup)).toEqual(['443=127.0.0.1:8443']);
});

test('the order of the backups moves one place and stops at the ends', () => {
  expect(moveBackup([1, 2, 3], 2, -1)).toEqual([1, 3, 2]);
  expect(moveBackup([1, 2, 3], 0, -1)).toEqual([1, 2, 3]);
});

describe('settings shared by the Dalan tunnels', () => {
  test('an unset switch and one that is off are the same, and a difference is named', () => {
    const { values, differs } = sharedValues([
      tunnel({ options: { domain: 'a.example', smart: 'off' } }),
      tunnel({ options: { domain: 'b.example' } }),
    ]);
    expect(values).toEqual({ port: 2083, options: { bothWays: 'off', smart: 'off' } });
    expect(differs).toEqual(['domain']);
  });

  test('a new tunnel gets the CDN domain of any tunnel on its port', () => {
    const door = (options: Record<string, unknown>, port: number) =>
      doorOfFirst([
        tunnel({ name: 'Turkey', options: { domain: 'a.example', smart: 'on' } }),
        tunnel({ options, port }),
      ])?.options;
    const cdn = { cdn: 'cdn.example', cdnAddresses: '192.0.2.1' };
    const own = { domain: 'a.example', bothWays: 'off', smart: 'on' };
    expect(door({ ...cdn, domain: 'b.example' }, 2083)).toEqual({ ...own, ...cdn });
    expect(door(cdn, 8443)).toEqual(own);
  });

  test('a changed port leaves every other setting of the tunnel as it was', () => {
    const catalog = ['domain', 'backupPort'].map(
      (key) => ({ key, kind: 'text', role: 'both', mode: 'both', methods: [] }) as unknown,
    ) as TunnelOption[];
    const one = tunnel({ options: { domain: 'a.example', backupPort: '8443' } });
    expect(withShared(one, { port: 443, options: { backupPort: '' } }, catalog)).toEqual({
      address: 'ir.example.com',
      port: 443,
      transport: 'auto',
      forwardPorts: ['8090=2096'],
      routeInbounds: ['in-443'],
      options: { domain: 'a.example' },
    });
  });
});

describe('inbounds that leave through a reverse tag', () => {
  const block = { type: 'field' as const, ip: ['geoip:private'], outboundTag: 'blocked' };
  const some = { type: 'field' as const, domain: ['x.com'], outboundTag: 'r-de' };
  const mine = { type: 'field' as const, inboundTag: ['in-1'], outboundTag: 'r-de', comment: 'x' };
  const config = (...rules: object[]) => ({ routing: { rules } }) as XraySettingsValue;

  test('only the rule that says nothing else is changed, and it keeps its place', () => {
    const before = config(block, some, mine);
    expect(inboundsThrough(before, 'r-de')).toEqual(['in-1']);
    expect(routeThrough(before, 'r-de', ['in-1', 'in-2']).routing?.rules).toEqual([
      block,
      some,
      { ...mine, inboundTag: ['in-1', 'in-2'] },
    ]);
    expect(routeThrough(before, 'r-de', []).routing?.rules).toEqual([block, some]);
  });

  test('a new rule goes before a catch-all', () => {
    const all = { type: 'field' as const, network: 'tcp,udp', outboundTag: 'direct' };
    expect(routeThrough(config(all), 'r-de', ['in-1']).routing?.rules).toEqual([
      { type: 'field', inboundTag: ['in-1'], outboundTag: 'r-de' },
      all,
    ]);
  });

  test('the other server gets the outbound of the link with the tag in its settings', () => {
    const outbound = { protocol: 'vless', tag: 'x', settings: { address: 'cdn.ir', id: 'u' } };
    expect(otherServerConfig(outbound, 'r-de')).toEqual({
      protocol: 'vless',
      tag: 'reverse-r-de',
      settings: { address: 'cdn.ir', id: 'u', reverse: { tag: 'r-de' } },
    });
  });
});
