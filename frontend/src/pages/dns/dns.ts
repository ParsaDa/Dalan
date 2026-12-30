import type { Choice, Provider, Speed } from '@/generated/zod';

export const KINDS = ['none', 'ads', 'family', 'security'] as const;

const FILTERS = new Set(['ads', 'family', 'security']);

/** Xray asks the backup about every name the main DNS blocks, so a weaker one would open it. */
export function canBackUp(main: Provider | undefined, backup: Provider): boolean {
  if (!main || main.id === backup.id) return false;
  return !FILTERS.has(main.kind) || main.kind === backup.kind;
}

export function ownProvider(address: string): Provider {
  const https = address.startsWith('https://');
  return {
    id: address,
    name: address,
    kind: 'own',
    plain: https ? [] : [address],
    doh: https ? address : '',
  };
}

export function asksOverHttps(p: Provider, doh: boolean): boolean {
  return p.doh !== '' && (doh || p.plain.length === 0);
}

/** How long users wait for this DNS the way it is asked; Infinity when it cannot be used. */
export function waitOf(p: Provider, speed: Speed | undefined, doh: boolean): number {
  if (!speed) return Infinity;
  const ms = asksOverHttps(p, doh) ? speed.dohMs : speed.plainMs;
  return ms > 0 ? ms : Infinity;
}

export function sameChoice(a: Choice, b: Choice): boolean {
  return (
    a.main === b.main &&
    (a.main === '' || (a.backup === b.backup && a.doh === b.doh && a.answer === b.answer))
  );
}

export function withMain(
  choice: Choice,
  main: Provider,
  providers: readonly Provider[],
  speed?: Speed,
): Choice {
  const backup = providers.find((p) => p.id === choice.backup);
  // The toggles of a server without a choice are off only because nothing was ever chosen there.
  const fresh = choice.main === '' ? { doh: speed?.dohMs !== 0, answer: true } : {};
  return {
    ...choice,
    ...fresh,
    main: main.id,
    backup: backup && canBackUp(main, backup) ? backup.id : '',
  };
}
