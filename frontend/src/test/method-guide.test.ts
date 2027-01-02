import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

import { BACKPACK_TRANSPORTS } from '@/pages/tunnels/backpackTransports';
import { groupMethods, guideOf } from '@/pages/tunnels/methodGuide';
import { RAKHSH_CARRIERS, RAKHSH_STREAM_CARRIERS } from '@/pages/tunnels/rakhshCarriers';

const goSource = (path: string) =>
  readFileSync(resolve(process.cwd(), '../internal/tunnel', path), 'utf8');
const quoted = (text: string) => [...text.matchAll(/"([\w-]+)"/g)].map((m) => m[1]);
const values = (choices: { value: string }[]) => choices.map((c) => c.value);
const goList = (path: string, name: string) => {
  const list = goSource(path).match(new RegExp(`${name}\\s*=\\s*\\[\\]string\\{([^}]*)\\}`));
  if (!list) throw new Error(`${name} is not a list in ${path}`);
  return quoted(list[1]);
};

describe('the method guide', () => {
  // The panel's own lists are the reference: a method added there without guidance fails here.
  it('explains every method the engines offer', () => {
    const offered: Record<string, string[]> = {
      backpack: [...values(BACKPACK_TRANSPORTS), 'sni', 'masque', 'awg'],
      rakhsh: goList('rakhsh/options.go', 'Carriers'),
      ctunnel: [...goSource('forwarder/ctunnel.go').matchAll(/\{ID: "([\w-]+)", Label/g)].map(
        (m) => m[1],
      ),
      carrier: ['gre', 'ipip', 'vxlan'],
      dalan: ['auto', 'https', 'udp', 'ping', 'raw'],
    };
    expect(offered.ctunnel).toHaveLength(21);
    const missing = Object.entries(offered).flatMap(([engine, methods]) =>
      methods.filter((m) => !guideOf(engine, m)).map((m) => `${engine} ${m}`),
    );
    expect(missing).toEqual([]);
  });

  it('offers the BackPack transports and Rakhsh carriers the panel accepts', () => {
    expect(values(BACKPACK_TRANSPORTS).slice(0, 16)).toEqual([
      ...goList('backpack/methods.go', 'plainTransports'),
      ...goList('backpack/methods.go', 'coverMethods'),
    ]);
    expect(values(RAKHSH_CARRIERS).sort()).toEqual(goList('rakhsh/options.go', 'Carriers').sort());
  });

  it('never offers a carrier that takes one UDP port for managing a node over TCP', () => {
    expect(values(RAKHSH_STREAM_CARRIERS)).not.toContain('shabdiz-tcp');
  });

  it('keeps a method it has no words for, after the ones it knows', () => {
    const methods = ['later', 'kcp', 'stealth'].map((value) => ({ value, label: value }));
    expect(groupMethods('backpack', methods).map((g) => [g.group, values(g.methods)])).toEqual([
      ['filtered', ['stealth']],
      ['lossy', ['kcp']],
      [undefined, ['later']],
    ]);
  });
});
