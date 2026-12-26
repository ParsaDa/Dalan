export const LOOKS = ['original', 'daynight', 'glow', 'orosi', 'photo'] as const;
export type Look = (typeof LOOKS)[number];

export type DayPart = 'dawn' | 'noon' | 'dusk' | 'night';

export function parseLook(value: string | null): Look {
  return LOOKS.find((look) => look === value) ?? 'original';
}

export function dayPart(hour: number): DayPart {
  if (hour >= 5 && hour < 10) return 'dawn';
  if (hour >= 10 && hour < 17) return 'noon';
  if (hour >= 17 && hour < 21) return 'dusk';
  return 'night';
}

export function isDarkPart(part: DayPart): boolean {
  return part === 'dusk' || part === 'night';
}
