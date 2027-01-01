import type { TFunction } from 'i18next';

import { isOutboundProtocol } from '@/schemas/primitives';
import { injectedOutboundTags, tunnelTags } from './injected-outbound-tags';

export interface ExitTags {
  tunnels: string[];
  outbounds: string[];
  balancers: string[];
}

interface Tagged {
  tag?: unknown;
  protocol?: unknown;
}

const tagged = (list: unknown): { tag: string; protocol?: unknown }[] =>
  (Array.isArray(list) ? list : []).filter(
    (o: Tagged | null): o is { tag: string } => typeof o?.tag === 'string' && o.tag !== '',
  );

// Every way out the panel's Xray config payload names, each tag once.
export function exitTags(
  payload: Record<string, unknown>,
  opts?: { excludeBlackhole?: boolean },
): ExitTags {
  const template = (payload.xraySetting ?? {}) as Record<string, unknown>;
  const tunnels = new Set(tunnelTags(payload));
  const outbounds = new Set<string>();
  for (const o of tagged(template.outbounds)) {
    if (opts?.excludeBlackhole && isOutboundProtocol(o, 'blackhole')) continue;
    outbounds.add(o.tag);
  }
  for (const tag of injectedOutboundTags(payload)) if (!tunnels.has(tag)) outbounds.add(tag);
  for (const tag of outbounds) tunnels.delete(tag);
  const routing = (template.routing ?? {}) as Record<string, unknown>;
  const balancers = new Set(tagged(routing.balancers).map((b) => b.tag));
  for (const tag of [...tunnels, ...outbounds]) balancers.delete(tag);
  return {
    tunnels: [...tunnels],
    outbounds: [...outbounds],
    balancers: [...balancers],
  };
}

interface ExitOption {
  label: string;
  value: string;
}
type ExitOptions = (ExitOption | { label: string; options: ExitOption[] })[];

// Options of a picker: tunnels first, and no heading while there is nothing but plain outbounds.
export function exitOptions(tags: Partial<ExitTags> | undefined, t: TFunction): ExitOptions {
  const options = (list: string[] = []) => list.map((tag) => ({ label: tag, value: tag }));
  const groups = [
    {
      label: t('pages.engineRoute.groupTunnel'),
      options: options(tags?.tunnels),
    },
    { label: t('pages.xray.Outbounds'), options: options(tags?.outbounds) },
    { label: t('pages.xray.Balancers'), options: options(tags?.balancers) },
  ].filter((group) => group.options.length > 0);
  return groups.length === 1 && tags?.outbounds?.length ? groups[0].options : groups;
}
