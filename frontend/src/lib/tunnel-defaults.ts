// Defaults for the tunnel and add-node forms: what the panel knows about itself beats what the browser used.

export function freeTunnelPort(tunnels: readonly { port: number }[], start = 8443): number {
  const used = new Set(tunnels.map((t) => t.port));
  let port = start;
  while (used.has(port)) port++;
  return port;
}

export function publicHost(saved: string | undefined, browserHost: string): string {
  return saved?.trim() || browserHost;
}

// panelUrlAt is the panel's address on the saved host, with the scheme and port the browser reached it on.
export function panelUrlAt(saved: string | undefined, origin: string, basePath: string): string {
  const url = new URL(origin);
  const host = saved?.trim();
  if (host) url.hostname = host.includes(':') ? `[${host}]` : host;
  return `${url.protocol}//${url.host}${basePath}`;
}
