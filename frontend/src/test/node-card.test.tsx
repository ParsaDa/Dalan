import { screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { NodeCard } from '@/pages/nodes/NodesPage';
import { NodeRecordSchema } from '@/schemas/node';
import type { NodeRecord } from '@/schemas/node';
import { renderWithProviders } from './test-utils';

const noop = () => {};
function renderCard(node: NodeRecord, behind: NodeRecord[] = [], latest = '') {
  renderWithProviders(
    <NodeCard
      node={node}
      behind={behind}
      traffic={0}
      latest={latest}
      onOpen={noop}
      onEdit={noop}
      onProbe={noop}
      onUpdate={noop}
      onHistory={noop}
      onRestart={noop}
      restarting={false}
      receivedAt={Date.now()}
      onToggle={noop}
      onDelete={noop}
    />,
  );
}
const base = {
  id: 1,
  name: 'edge',
  status: 'online',
  enable: true,
  cpuPct: 0,
  memPct: 44.4,
  uptimeSecs: 0,
};

describe('node card', () => {
  it('shows the Dalan version and offers no update to a node already on the latest release', () => {
    renderCard(
      NodeRecordSchema.parse({ ...base, panelVersion: '3.11.0', dalanVersion: '0.7.9' }),
      [],
      '0.7.9',
    );
    expect(screen.getByText('v0.7.9')).toBeTruthy();
    expect(screen.queryByText('3.11.0')).toBeNull();
    expect(screen.queryByText('Update available')).toBeNull();
  });

  it('offers an update to a node behind the latest Dalan release', () => {
    renderCard(
      NodeRecordSchema.parse({ ...base, panelVersion: '3.11.0', dalanVersion: '0.7.8' }),
      [],
      '0.7.9',
    );
    expect(screen.getByText('Update available')).toBeTruthy();
  });

  it('does not present an unavailable CPU as a measured zero', () => {
    renderCard(NodeRecordSchema.parse({ ...base, unavailableMetrics: ['cpu', 'uptime'] }));
    expect(screen.queryByText('0%')).toBeNull();
    expect(screen.getAllByText('–').length).toBeGreaterThanOrEqual(2);
  });

  it('keeps a measured zero CPU', () => {
    renderCard(NodeRecordSchema.parse(base));
    expect(screen.getByText('0%')).toBeTruthy();
  });

  it('shows the Xray error the node reported', () => {
    renderCard(
      NodeRecordSchema.parse({ ...base, xrayState: 'error', xrayError: 'config: bad port' }),
    );
    expect(screen.getByText('config: bad port')).toBeTruthy();
  });

  it('says why the node refused the shared routing rules', () => {
    renderCard(NodeRecordSchema.parse({ ...base, routingError: 'forbidden' }));
    expect(
      screen.getByText(
        "The node's API token may not manage routing. Use an Administrator or Node administrator token.",
      ),
    ).toBeTruthy();
  });

  it('names the chained node, not the parent it is reached through', () => {
    const parent = NodeRecordSchema.parse({ ...base, guid: 'p1' });
    const child = NodeRecordSchema.parse({
      ...base,
      id: 0,
      name: 'helsinki',
      guid: 'c1',
      parentGuid: 'p1',
      transitive: true,
    });
    renderCard(parent, [child]);
    expect(screen.getByText('helsinki')).toBeTruthy();
  });
});
