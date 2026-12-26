import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { ThemeProvider, useTheme } from '@/hooks/useTheme';

const mount = () => renderHook(() => useTheme(), { wrapper: ThemeProvider }).result;
const at = (hour: number) => vi.setSystemTime(new Date(2026, 11, 26, hour, 0));
const lookClasses = () => [...document.body.classList].filter((c) => /^(lk|hr)-/.test(c));

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] });
  localStorage.clear();
});
afterEach(() => {
  vi.useRealTimers();
  localStorage.clear();
});

describe('the look of the panel', () => {
  it('is put on the page and is still there on the next visit', () => {
    const theme = mount();
    expect(lookClasses()).toEqual(['lk-original']);
    act(() => theme.current.setLook('orosi'));
    expect(lookClasses()).toEqual(['lk-orosi']);
    expect(mount().current.look).toBe('orosi');
  });

  it('falls back to the original look when the stored one is unknown', () => {
    localStorage.setItem('dalan-look', 'neon');
    expect(mount().current.look).toBe('original');
  });

  it.each([
    [4, 'night', true],
    [5, 'dawn', false],
    [10, 'noon', false],
    [17, 'dusk', true],
    [21, 'night', true],
  ])('at %i:00 day and night shows %s', (hour, part, dark) => {
    at(hour);
    localStorage.setItem('dalan-look', 'daynight');
    const theme = mount();
    expect(lookClasses()).toEqual(['lk-daynight', `hr-${part}`]);
    expect(theme.current.isDark).toBe(dark);
  });

  it('day and night follows the clock while the panel stays open', () => {
    at(16);
    localStorage.setItem('dalan-look', 'daynight');
    const theme = mount();
    at(17);
    act(() => vi.advanceTimersByTime(60_000));
    expect(lookClasses()).toEqual(['lk-daynight', 'hr-dusk']);
    expect(theme.current.isDark).toBe(true);
  });

  it('day and night leaves the chosen light or dark alone, and it returns with another look', () => {
    at(12);
    localStorage.setItem('theme-mode', 'light');
    localStorage.setItem('dalan-look', 'daynight');
    const theme = mount();
    act(() => theme.current.toggleTheme());
    act(() => theme.current.cycleTheme());
    act(() => theme.current.setLook('glow'));
    expect(theme.current.isDark).toBe(false);
    expect(localStorage.getItem('theme-mode')).toBe('light');
  });
});
