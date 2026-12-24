import { act, within } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import NodeSummary from '@/pages/nodes/NodeSummary';
import type { NodeRecord } from '@/schemas/node';
import { renderWithProviders } from './test-utils';

const counts = {
  inboundCount: 1,
  clientCount: 2,
  activeCount: 2,
  disabledCount: 0,
  depletedCount: 0,
  onlineCount: 1,
};
it('totals clients and live throughput in the summary, dropping a node once its sample is stale', () => {
  vi.useFakeTimers();
  try {
    const now = Date.now();
    const node = (id: number, name: string, age: number, netDown: number): NodeRecord => ({
      id,
      name,
      enable: true,
      status: 'online',
      telemetry: { sampledAt: now - age, sampleAgeMillis: age, netUp: 0, netDown },
    });
    const nodes = [node(1, 'aging', 29_500, 1024), node(2, 'fresh', 0, 2048)];
    renderWithProviders(
      <NodeSummary
        nodes={nodes}
        fleet={{ ...counts, clientCount: 7100, onlineCount: 210 }}
        nodesUpdatedAt={now}
      />,
    );
    const card = within(document.querySelector('.summary-card') as HTMLElement);
    const tile = (title: string, part: 'value' | 'suffix') =>
      (card.getByText(title).closest('.ant-statistic') as HTMLElement).querySelector(
        '.ant-statistic-content-' + part,
      )?.textContent;
    expect(tile('Clients', 'value')).toBe('7,100');
    expect(card.getByRole('img', { name: '210 Online' }).textContent).toBe('210');
    expect(tile('Network speed', 'value')).toContain('3.00 KB/s');
    act(() => vi.advanceTimersByTime(501));
    expect(tile('Network speed', 'value')).toContain('2.00 KB/s');
  } finally {
    vi.useRealTimers();
  }
});
