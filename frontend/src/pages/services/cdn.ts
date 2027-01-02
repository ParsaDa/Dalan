import type { CDNAddress } from '@/generated/zod';

/** How many addresses a tunnel gets: enough to go round when some stop, and few enough to go round quickly. */
const FOR_A_TUNNEL = 8;

const blockOf = (address: string) => address.slice(0, address.lastIndexOf('.'));

/**
 * The addresses a tunnel should try, from a list that has the best first: those that never failed, one from every
 * range before a second one of any, because a filter often closes a whole range at once.
 */
export function pickForTunnel(best: readonly CDNAddress[]): string[] {
  const steady = best.filter((a) => a.passed === a.asked);
  const pool = (steady.length > 0 ? steady : best).map((a) => a.address);
  const blocks = new Set<string>();
  const first = pool.filter((a) => !blocks.has(blockOf(a)) && blocks.add(blockOf(a)));
  return [...first, ...pool.filter((a) => !first.includes(a))].slice(0, FOR_A_TUNNEL);
}
