import { describe, expect, it } from 'vitest';

import type { XraySettingsValue } from '@/hooks/useXraySetting';
import { inboundsOfBalancer, setBalancerInbounds } from '@/pages/xray/balancers/balancer-helpers';

const settings = (rules: unknown[]) =>
  ({ outbounds: [], routing: { rules, balancers: [] } }) as unknown as XraySettingsValue;
const block = { type: 'field', protocol: ['bittorrent'], outboundTag: 'blocked' };

describe('the inbounds a balancer serves', () => {
  it('adds one rule after the others, changes it in place and removes it again', () => {
    const t = settings([block]);
    setBalancerInbounds(t, 'tunnels', ['in-443']);
    expect(t.routing?.rules).toEqual([
      block,
      { type: 'field', inboundTag: ['in-443'], balancerTag: 'tunnels' },
    ]);
    setBalancerInbounds(t, 'tunnels', ['in-443', 'in-8443']);
    expect(inboundsOfBalancer(t, 'tunnels')).toEqual(['in-443', 'in-8443']);
    expect(t.routing?.rules).toHaveLength(2);
    setBalancerInbounds(t, 'tunnels', []);
    expect(t.routing?.rules).toEqual([block]);
  });

  it('leaves alone a rule with more conditions and the loopback rule of a fallback', () => {
    const own = [
      { type: 'field', inboundTag: ['in-443'], port: '53', balancerTag: 'tunnels' },
      { type: 'field', inboundTag: ['_bl_tunnels'], balancerTag: 'tunnels' },
    ];
    const t = settings(own.map((r) => ({ ...r })));
    expect(inboundsOfBalancer(t, 'tunnels')).toEqual([]);
    setBalancerInbounds(t, 'tunnels', []);
    expect(t.routing?.rules).toEqual(own);
  });
});
