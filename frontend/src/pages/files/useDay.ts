import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';

/** The hour for today, the day for this year, and the whole date before that. */
export function useDay() {
  const { i18n } = useTranslation();
  const lang = i18n.language || 'en-US';
  return useCallback(
    (sec: number) => {
      const at = new Date(sec * 1000);
      const now = new Date();
      const options: Intl.DateTimeFormatOptions =
        at.toDateString() === now.toDateString()
          ? { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }
          : at.getFullYear() === now.getFullYear()
            ? { day: 'numeric', month: 'short' }
            : { day: 'numeric', month: 'short', year: 'numeric' };
      return new Intl.DateTimeFormat(lang, options).format(at);
    },
    [lang],
  );
}
