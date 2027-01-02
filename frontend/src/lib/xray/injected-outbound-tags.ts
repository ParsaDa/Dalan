interface InjectedOutbounds {
  subscriptionOutboundTags?: unknown;
  tunnelOutbounds?: unknown;
  reverseOutboundTags?: unknown;
  torOutbounds?: unknown;
}

const strings = (list: unknown): string[] =>
  (Array.isArray(list) ? list : []).filter((v): v is string => typeof v === 'string' && v !== '');

const tagsOf = (list: unknown): string[] =>
  strings((Array.isArray(list) ? list : []).map((o: { tag?: unknown } | null) => o?.tag));

// Every tunnel traffic can leave through: those of the Tunnels page and the Xray reverse tags.
export function tunnelTags(payload: InjectedOutbounds): string[] {
  return [...tagsOf(payload.tunnelOutbounds), ...strings(payload.reverseOutboundTags)];
}

// Outbounds the panel or the core adds at runtime; not stored in the template.
export function injectedOutboundTags(payload: InjectedOutbounds): string[] {
  return [
    ...strings(payload.subscriptionOutboundTags),
    ...tunnelTags(payload),
    ...tagsOf(payload.torOutbounds),
  ];
}
