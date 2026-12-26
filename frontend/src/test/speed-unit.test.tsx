import { act, fireEvent, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { setSpeedUnit } from '@/hooks/useSpeedUnit';
import AppearanceSettings from '@/pages/settings/AppearanceSettings';
import NodeSummary from '@/pages/nodes/NodeSummary';
import { NetworkSpeedValues } from '@/pages/nodes/NodeNetworkSpeed';
import { renderWithProviders } from './test-utils';

describe('speed unit preference', () => {
  it('keeps the selection for the tab when browser storage throws', () => {
    // Only the unit's key throws: the theme provider around it reads storage unguarded.
    for (const method of ['getItem', 'setItem'] as const) {
      const real = Storage.prototype[method] as (...args: string[]) => string | null;
      vi.spyOn(Storage.prototype, method).mockImplementation(function (
        this: Storage,
        ...args: string[]
      ) {
        if (args[0] === 'speedUnit') throw new DOMException('blocked', 'SecurityError');
        return real.apply(this, args) as never;
      });
    }
    const first = renderWithProviders(<NetworkSpeedValues up={125_000} down={0} />);

    act(() => setSpeedUnit('bits'));
    expect(screen.getByRole('img', { name: /1\.00 Mbit\/s/ })).toBeTruthy();

    first.unmount();
    renderWithProviders(<NetworkSpeedValues up={125_000} down={0} />);
    expect(screen.getByRole('img', { name: /1\.00 Mbit\/s/ })).toBeTruthy();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    act(() => setSpeedUnit('bytes'));
  });

  it('shows rates in bytes by default and switches from the Appearance settings', () => {
    renderWithProviders(
      <MemoryRouter>
        <AppearanceSettings />
        <NetworkSpeedValues up={125_000} down={250_000} />
      </MemoryRouter>,
    );
    expect(screen.getByRole('img', { name: /122\.07 KB\/s/ })).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'bit/s' }));
    expect(screen.getByRole('img', { name: 'Upload 1.00 Mbit/s' })).toBeTruthy();
    expect(localStorage.getItem('speedUnit')).toBe('bits');
  });

  it('applies the preference to node network speeds', () => {
    renderWithProviders(<NetworkSpeedValues up={125_000} down={0} />);
    act(() => setSpeedUnit('bits'));
    expect(screen.getByRole('img', { name: /1\.00 Mbit\/s/ })).toBeTruthy();
  });

  it('applies the preference to the node fleet total', () => {
    const nodes = [
      {
        id: 1,
        enable: true,
        status: 'online',
        telemetry: { sampledAt: Date.now(), netUp: 125_000, netDown: 0 },
      },
    ] as unknown as Parameters<typeof NodeSummary>[0]['nodes'];
    renderWithProviders(<NodeSummary nodes={nodes} />);
    act(() => setSpeedUnit('bits'));
    expect(screen.getByText(/1\.00 Mbit\/s/)).toBeTruthy();
  });
});
