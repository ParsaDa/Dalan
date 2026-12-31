import type { ServerTunnel } from '@/api/queries/useTunnels';

// What a forwarded port leads to on the other server; "443=2096" means that server's own port 2096.
export function targetOf(forward: string): string {
  const target = forward.slice(forward.indexOf('=') + 1).trim();
  return target.includes(':') ? target : `127.0.0.1:${target}`;
}

// The tunnels that can stand in for one: Dalan entries of this panel, itself left out.
export function backupChoices(tunnel: ServerTunnel, all: readonly ServerTunnel[]): ServerTunnel[] {
  return all.filter(
    (t) => t.id !== tunnel.id && t.engine === 'dalan' && t.role === 'portal' && !t.managePort,
  );
}

// The forwarded ports that stop while a backup stands in, because it does not carry their target.
export function lostPorts(forwards: readonly string[], backup: ServerTunnel): string[] {
  const carried = new Set(backup.forwardPorts.map(targetOf));
  return forwards.filter((f) => !carried.has(targetOf(f)));
}

// moveBackup shifts one place up or down in the order; past an end it stays.
export function moveBackup(ids: readonly number[], at: number, by: 1 | -1): number[] {
  const next = [...ids];
  const to = at + by;
  if (to < 0 || to >= next.length) return next;
  [next[at], next[to]] = [next[to], next[at]];
  return next;
}
