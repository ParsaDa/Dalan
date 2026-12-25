import i18next from 'i18next';
import { expect, test } from 'vitest';

import { INTERPOLATION } from '@/i18n/react';

const KEY = 'line';

async function translate(lng: string, values: Record<string, unknown>) {
  await i18next.init({
    lng,
    resources: { [lng]: { translation: { [KEY]: '{n} / {name}' } } },
    interpolation: INTERPOLATION,
  });
  return i18next.t(KEY, values);
}

test('a number in a Persian sentence gets Persian digits; names and versions stay as typed', async () => {
  expect(await translate('fa-IR', { n: 1250, name: 'v26.12 <b>' })).toBe('۱٬۲۵۰ / v26.12 <b>');
  expect(await translate('fa-IR', { n: 2.5, name: 'x' })).toBe('۲٫۵ / x');
  expect(await translate('ru-RU', { n: 1250, name: 'x' })).toBe('1250 / x');
});
