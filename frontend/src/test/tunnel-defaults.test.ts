import { describe, expect, it } from 'vitest';

import { freeTunnelPort, panelUrlAt, publicHost } from '@/lib/tunnel-defaults';

describe('tunnel form defaults', () => {
  it('suggests the first port from 8443 that no tunnel on this server uses yet', () => {
    expect(freeTunnelPort([])).toBe(8443);
    expect(freeTunnelPort([{ port: 8443 }, { port: 8444 }, { port: 9000 }])).toBe(8445);
  });

  it('takes the public address saved in setup over the address the browser used', () => {
    expect(publicHost(' 194.110.210.143 ', 'localhost')).toBe('194.110.210.143');
    expect(publicHost('', 'panel.example.com')).toBe('panel.example.com');
  });

  it('builds the panel URL a node dials from the saved address, keeping scheme, port and base path', () => {
    expect(panelUrlAt('194.110.210.143', 'http://localhost:60855/', '/ka6o8Pj0/')).toBe(
      'http://194.110.210.143:60855/ka6o8Pj0/',
    );
    expect(panelUrlAt('2001:db8::1', 'https://localhost/', '/p/')).toBe('https://[2001:db8::1]/p/');
    expect(panelUrlAt('', 'http://panel.example.com:2053/', '/p/')).toBe(
      'http://panel.example.com:2053/p/',
    );
  });
});
