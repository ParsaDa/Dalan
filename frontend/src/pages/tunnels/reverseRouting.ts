import type { XraySettingsValue } from '@/schemas/xray';
import type { RuleObject } from '@/schemas/routing';

const list = (value: unknown): string[] =>
  (Array.isArray(value) ? value : typeof value === 'string' ? value.split(',') : [])
    .map(String)
    .filter(Boolean);

// A rule that only says "these inbounds leave through this tag", which this page may change.
function isPlain(rule: RuleObject, tag: string): boolean {
  if (rule.outboundTag !== tag || rule.enabled === false) return false;
  return Object.entries(rule).every(
    ([key, value]) =>
      ['type', 'inboundTag', 'outboundTag', 'ruleTag', 'comment', 'enabled'].includes(key) ||
      value === undefined ||
      value === '' ||
      (Array.isArray(value) && value.length === 0),
  );
}

export function inboundsThrough(config: XraySettingsValue, tag: string): string[] {
  const rules = (config.routing?.rules ?? []).filter((rule) => isPlain(rule, tag));
  return [...new Set(rules.flatMap((rule) => list(rule.inboundTag)))];
}

// The config with exactly these inbounds leaving through the tag; every other rule stays as it is.
export function routeThrough(
  config: XraySettingsValue,
  tag: string,
  inbounds: readonly string[],
): XraySettingsValue {
  const rules = config.routing?.rules ?? [];
  const first = rules.findIndex((rule) => isPlain(rule, tag) && list(rule.inboundTag).length > 0);
  const next = rules.flatMap((rule, i) => {
    if (i === first) return inbounds.length > 0 ? [{ ...rule, inboundTag: [...inbounds] }] : [];
    // Without inbounds a plain rule catches everything, so it is not one of ours.
    return isPlain(rule, tag) && list(rule.inboundTag).length > 0 ? [] : [rule];
  });
  // A new rule goes first, as those of panel tunnels do, or a catch-all rule would swallow it.
  if (first < 0 && inbounds.length > 0)
    next.unshift({ type: 'field', inboundTag: [...inbounds], outboundTag: tag });
  return { ...config, routing: { ...config.routing, rules: next } };
}

// Follows a renamed tag, or its rules and balancers would point at nothing.
export function renameTag(config: XraySettingsValue, from: string, to: string): XraySettingsValue {
  const { routing } = config;
  if (!routing || from === to) return config;
  return {
    ...config,
    routing: {
      ...routing,
      ...(routing.rules && {
        rules: routing.rules.map((rule) =>
          rule.outboundTag === from ? { ...rule, outboundTag: to } : rule,
        ),
      }),
      ...(routing.balancers && {
        balancers: routing.balancers.map((balancer) => ({
          ...balancer,
          ...(balancer.selector && {
            selector: balancer.selector.map((tag) => (tag === from ? to : tag)),
          }),
          ...(balancer.fallbackTag === from && { fallbackTag: to }),
        })),
      }),
    },
  };
}

// What the other server adds under Outbound so that it dials this one and takes its users.
export function otherServerConfig(outbound: Record<string, unknown>, tag: string) {
  const settings = (outbound.settings ?? {}) as Record<string, unknown>;
  return { ...outbound, tag: `reverse-${tag}`, settings: { ...settings, reverse: { tag } } };
}
