import type { TunnelMode, TunnelOptionValues } from '@/api/queries/useTunnels';

export interface WaySwitch {
  way: string;
  key: string;
  // Opened by the server that otherwise listens, so it goes in the other direction.
  back?: boolean;
}

const WAYS: readonly (WaySwitch & { methods: string[]; needs?: string })[] = [
  { way: 'https', key: 'https', methods: ['auto', 'https'] },
  {
    way: 'back',
    key: 'httpsBack',
    back: true,
    needs: 'bothWays',
    methods: ['auto', 'https'],
  },
  {
    way: 'backup',
    key: 'backupWay',
    needs: 'backupPort',
    methods: ['auto', 'https'],
  },
  { way: 'cdn', key: 'cdnWay', needs: 'cdn', methods: ['auto', 'https'] },
  { way: 'udp', key: 'udp', methods: ['auto'] },
  { way: 'raw', key: 'raw', methods: ['auto'] },
  { way: 'ping', key: 'ping', methods: ['auto'] },
  {
    way: 'pingBack',
    key: 'pingBack',
    back: true,
    needs: 'bothWays',
    methods: ['auto', 'ping'],
  },
];

export const WAY_SWITCH_KEYS = WAYS.map((w) => w.key);

// The ways a tunnel with these settings could take, each with the setting that switches it off.
export function waySwitches(
  method: string | undefined,
  options: TunnelOptionValues | undefined,
): WaySwitch[] {
  return WAYS.filter(
    ({ methods, needs }) =>
      methods.includes(method ?? 'auto') &&
      (!needs || (!!options?.[needs] && options[needs] !== 'off')),
  );
}

// Ping in the other direction follows ping until it has a value of its own.
export function isWayOn(key: string, options: TunnelOptionValues | undefined): boolean {
  const value = options?.[key] || (key === 'pingBack' ? options?.ping : undefined);
  return value !== 'off';
}

export const isTurnedOff = (way: string, options: TunnelOptionValues | undefined): boolean => {
  const found = WAYS.find((w) => w.way === way);
  return !!found && !isWayOn(found.key, options);
};

// What switching one way changes. "On" is left out, since a server with an older Dalan refuses a setting it does
// not know, and ping in the other direction keeps the state it had.
export function switchWay(
  key: string,
  on: boolean,
  options: TunnelOptionValues | undefined,
): TunnelOptionValues {
  const next: TunnelOptionValues = { [key]: on ? undefined : 'off' };
  const ping = key === 'ping' ? on : isWayOn('ping', options);
  const back = key === 'pingBack' ? on : isWayOn('pingBack', options);
  const both = !!options?.bothWays && options.bothWays !== 'off';
  if (both && (key === 'ping' || key === 'pingBack'))
    next.pingBack = back === ping ? undefined : back ? 'on' : 'off';
  return next;
}

export const comesIn = (w: WaySwitch, mode: TunnelMode): boolean => !w.back === (mode !== 'direct');
