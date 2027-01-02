import type {
  ServerTunnel,
  TunnelEditValues,
  TunnelOption,
  TunnelOptionValues,
} from '@/api/queries/useTunnels';

import { submittedOptions } from './TunnelOptionFields';

// What the Dalan tunnels that listen on this server have in common.
export const SHARED_OPTIONS = ['domain', 'backupPort', 'cdn', 'udpPorts', 'bothWays', 'smart'];

export interface SharedValues {
  port?: number;
  options: TunnelOptionValues;
}

// The value every tunnel has, or none where they differ. Defaults count, so "off" and unset are the same.
export function sharedValues(tunnels: readonly ServerTunnel[]): {
  values: SharedValues;
  differs: string[];
} {
  const values: SharedValues = { options: {} };
  const differs: string[] = [];
  const common = (key: string, all: unknown[]) => {
    if (all.every((v) => v === all[0])) return all[0];
    differs.push(key);
    return undefined;
  };
  values.port = common(
    'port',
    tunnels.map((t) => t.port),
  ) as number | undefined;
  for (const key of SHARED_OPTIONS) {
    const unset = key === 'bothWays' || key === 'smart' ? 'off' : '';
    const value = common(
      key,
      tunnels.map((t) => t.options?.[key] || unset),
    );
    if (value) values.options[key] = value;
  }
  return { values, differs };
}

// The door a new tunnel starts on. A CDN leads to the port and not to one tunnel, so the domain of any tunnel on
// that port serves the new one too.
export function doorOfFirst(
  tunnels: readonly ServerTunnel[],
): (SharedValues & { address: string }) | undefined {
  const [first] = tunnels;
  if (!first) return undefined;
  const { port, options } = sharedValues([first]).values;
  const behindCDN = tunnels.find((t) => t.port === first.port && t.options?.cdn);
  for (const key of ['cdn', 'cdnAddresses']) {
    const value = behindCDN?.options?.[key];
    if (value) options[key] = value;
  }
  return { address: first.address, port, options };
}

// The whole edit of one tunnel with only the changed fields replaced, because an update sends every setting.
export function withShared(
  tunnel: ServerTunnel,
  changed: SharedValues,
  catalog: TunnelOption[],
): TunnelEditValues {
  return {
    address: tunnel.address,
    port: changed.port ?? tunnel.port,
    transport: tunnel.transport,
    forwardPorts: tunnel.forwardPorts,
    routeInbounds: tunnel.routeInbounds,
    options: submittedOptions(
      { ...tunnel.options, ...changed.options },
      catalog,
      'reverse',
      tunnel.transport,
    ),
  };
}
