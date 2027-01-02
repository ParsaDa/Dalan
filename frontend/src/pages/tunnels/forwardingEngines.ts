import type { ForwardingEngine } from '@/generated/zod';
import type { TunnelMode, TunnelOption } from '@/api/queries/useTunnels';
import { WAY_SWITCH_KEYS } from './waySwitches';

// Engines whose process Dalan runs with a file per end; the engine id is what the tunnel stores.
export const FORWARDER_LABELS = {
  dalan: 'Dalan Tunnel',
  carrier: 'Kernel carriers',
  ctunnel: 'C-Tunnel gaming',
  dns: 'Master DNS',
} as const;

export type ForwarderEngine = keyof typeof FORWARDER_LABELS;

// A DNS tunnel is made and changed on a page of its own; the Tunnels page only lists it.
export const DNS_ENGINE = 'dns';

export const FORWARDER_ENGINES = (Object.keys(FORWARDER_LABELS) as ForwarderEngine[]).filter(
  (id) => id !== DNS_ENGINE,
);

// Engines that are part of the panel itself, so there is nothing to install.
export const BUILT_IN_ENGINES: readonly ForwarderEngine[] = ['dalan', 'carrier'];

// Settings worth seeing without opening the advanced list, though they may stay empty.
const UP_FRONT: Partial<Record<string, string[]>> = {
  dalan: ['domain', 'backupPort', 'cdn', 'bothWays', 'smart'],
};
export const upFrontSettings = (engine: string | undefined) => UP_FRONT[engine ?? ''] ?? [];

// Settings that a control of the engine's own takes care of.
const OWN_CONTROLS: Partial<Record<string, string[]>> = {
  dalan: ['udpPorts', ...WAY_SWITCH_KEYS],
};
export const ownControls = (engine: string | undefined) => OWN_CONTROLS[engine ?? ''] ?? [];

// engineLabel names a tunnel engine the way the panel shows it, for an engine id a tunnel stores.
export function engineLabel(engine: string): string {
  if (engine === 'backpack') return 'BackPack';
  if (engine === 'rakhsh') return 'Rakhsh';
  return isForwarder(engine) ? FORWARDER_LABELS[engine] : engine;
}

export function isBuiltIn(engine: string | undefined): boolean {
  return BUILT_IN_ENGINES.some((id) => id === engine);
}

// Engines kept behind the advanced switch.
export function isAdvanced(engine: string | undefined): boolean {
  return engine === 'carrier';
}

export function isForwarder(engine: string | undefined): engine is ForwarderEngine {
  return engine !== undefined && Object.hasOwn(FORWARDER_LABELS, engine);
}

// The modes an engine can run at least one transport in, reverse first.
export function modesOf(engine: ForwardingEngine): TunnelMode[] {
  const modes: TunnelMode[] = [];
  if (engine.transports.some((tr) => tr.reverse)) modes.push('reverse');
  if (engine.transports.some((tr) => tr.direct)) modes.push('direct');
  return modes;
}

// The mode to use after the engine changed: the one in use when the engine can run it, else its first.
export function modeAfterEngineChange(engine: ForwardingEngine, current: TunnelMode): TunnelMode {
  const modes = modesOf(engine);
  return modes.includes(current) ? current : (modes[0] ?? current);
}

export function transportsFor(
  engine: ForwardingEngine,
  mode: TunnelMode,
): { value: string; label: string }[] {
  return engine.transports
    .filter((tr) => (mode === 'direct' ? tr.direct : tr.reverse))
    .map((tr) => ({ value: tr.id, label: tr.label }));
}

// The transport to keep after the engine or the mode changed: the current one if it still runs, else the first.
export function transportAfterChange(
  engine: ForwardingEngine,
  mode: TunnelMode,
  current: string | undefined,
): string {
  const options = transportsFor(engine, mode);
  return options.some((o) => o.value === current) ? (current as string) : (options[0]?.value ?? '');
}

// An engine's settings in the shape the shared option form reads: a choice with a default, an address to
// type (min 1, so it is required) or free text (min 0, so it may stay empty).
export function settingsAsOptions(engine: ForwardingEngine | undefined): TunnelOption[] {
  return (engine?.options ?? []).map((setting) => ({
    key: setting.key,
    kind: setting.kind === 'ip' || setting.kind === 'text' ? 'text' : 'choice',
    role: 'both',
    mode: 'both',
    group: 'general',
    choices: setting.choices,
    methods: setting.methods,
    min: setting.kind === 'ip' && !setting.optional ? 1 : 0,
    max: 0,
    hintEn: withDefault(setting, setting.label, 'Default'),
    hintFa: withDefault(setting, setting.labelFa || setting.label, 'پیش‌فرض'),
  }));
}

function withDefault(setting: ForwardingEngine['options'][number], hint: string, word: string) {
  return setting.kind === 'ip' || setting.kind === 'text'
    ? hint
    : `${hint}. ${word}: ${setting.default}.`;
}

// The settings a tunnel cannot be made without: an address has no default to fall back on.
export function requiredSettings(options: TunnelOption[]): string[] {
  return options.filter((o) => o.kind === 'text' && o.min > 0).map((o) => o.key);
}
