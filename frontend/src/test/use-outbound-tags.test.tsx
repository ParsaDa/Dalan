import type { ReactNode } from 'react';
import type { TFunction } from 'i18next';
import { renderHook, waitFor } from '@testing-library/react';
import { QueryClientProvider } from '@tanstack/react-query';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { useExitTags } from '@/api/queries/useOutboundTags';
import { exitOptions } from '@/lib/xray/exit-tags';
import { makeTestQueryClient } from '@/test/test-utils';
import { HttpUtil, Msg } from '@/utils';

afterEach(() => {
  vi.restoreAllMocks();
});

// The core lowercases a protocol id before it resolves the handler, so a
// template that spells the block outbound "Blackhole" still drops traffic.
const BLOCKING = {
  xraySetting: {
    outbounds: [
      { tag: 'direct', protocol: 'freedom' },
      { tag: 'blocked', protocol: 'Blackhole' },
      { tag: 'warp', protocol: 'wireguard' },
    ],
  },
};

function wrapperFor() {
  const queryClient = makeTestQueryClient();
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
}

describe('outbound tag pickers', () => {
  async function offered(payload: object, excludeBlackhole = false) {
    vi.spyOn(HttpUtil, 'post').mockResolvedValue(new Msg(true, '', JSON.stringify(payload)));
    const { result } = renderHook(() => useExitTags({ excludeBlackhole }), {
      wrapper: wrapperFor(),
    });
    await waitFor(() => expect(result.current.data).toBeDefined());
    return result.current.data;
  }

  it('excludes a block outbound whose id is spelled differently', async () => {
    expect((await offered(BLOCKING, true))?.outbounds).toEqual(['direct', 'warp']);
  });

  it('offers every tag when the caller does not exclude blocks', async () => {
    expect((await offered(BLOCKING))?.outbounds).toEqual(['direct', 'blocked', 'warp']);
  });

  it('puts reverse tags next to the tunnels and apart from the other ways out', async () => {
    const payload = {
      xraySetting: {
        outbounds: [{ tag: 'direct', protocol: 'freedom' }],
        routing: { balancers: [{ tag: 'lb', selector: ['direct'] }] },
      },
      subscriptionOutboundTags: ['sub-1'],
      tunnelOutbounds: [{ tag: 'tunnel-de1', name: 'de1', engine: 'backpack' }],
      reverseOutboundTags: ['grday0'],
      torOutbounds: [{ tag: 'tor-de', country: 'de', enable: true }],
    };
    expect(await offered(payload)).toEqual({
      tunnels: ['tunnel-de1', 'grday0'],
      outbounds: ['direct', 'sub-1', 'tor-de'],
      balancers: ['lb'],
    });
  });
});

describe('exit options', () => {
  const t = ((key: string) => key) as unknown as TFunction;

  it('has no headings while there are only plain outbounds', () => {
    expect(exitOptions({ outbounds: ['direct'] }, t)).toEqual([
      { label: 'direct', value: 'direct' },
    ]);
  });

  it('keeps the heading of tunnels even when nothing else is there', () => {
    expect(exitOptions({ tunnels: ['grday0'], outbounds: [] }, t)).toEqual([
      {
        label: 'pages.engineRoute.groupTunnel',
        options: [{ label: 'grday0', value: 'grday0' }],
      },
    ]);
  });
});
