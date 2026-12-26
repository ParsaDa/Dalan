import { fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

import { ToastProvider } from '@/components/dl/overlays';
import ThemesPage from '@/pages/themes/ThemesPage';
import { renderWithProviders } from './test-utils';

const open = () =>
  renderWithProviders(
    <ToastProvider>
      <ThemesPage />
    </ToastProvider>,
  );
const pick = (file: File) =>
  fireEvent.change(document.querySelector('input[type=file]') as HTMLInputElement, {
    target: { files: [file] },
  });

beforeEach(() => localStorage.clear());
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  localStorage.clear();
});

test('choosing a look applies it to the panel at once and marks it as in use', () => {
  open();
  expect(screen.getAllByRole('radio').map((r) => r.getAttribute('aria-label'))).toEqual([
    'Original',
    'Day and night',
    'Color glow',
    'Orosi',
    'Your photo',
  ]);
  fireEvent.click(screen.getByRole('radio', { name: 'Orosi' }));
  expect(document.body.classList.contains('lk-orosi')).toBe(true);
  expect((screen.getByRole('radio', { name: 'Orosi' }) as HTMLInputElement).checked).toBe(true);
  expect(screen.getAllByText('In use')).toHaveLength(1);
});

test('the photo look waits for a picture, and an unreadable file changes nothing', async () => {
  const asked = vi.spyOn(HTMLInputElement.prototype, 'click').mockImplementation(() => {});
  vi.stubGlobal('createImageBitmap', async () => {
    throw new Error('not a picture');
  });
  open();
  fireEvent.click(screen.getByRole('button', { name: 'Choose photo' }));
  expect(asked).toHaveBeenCalledTimes(1);

  pick(new File(['text'], 'notes.txt'));
  await screen.findByText(/could not|can.t|cannot/i);
  expect(document.body.classList.contains('lk-original')).toBe(true);
});

test('a picked picture turns the photo look on, scaled down to fit', async () => {
  let drawn: [number, number] = [0, 0];
  vi.stubGlobal('createImageBitmap', async () => ({ width: 4400, height: 2200, close() {} }));
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null);
  vi.spyOn(HTMLCanvasElement.prototype, 'toBlob').mockImplementation(function (
    this: HTMLCanvasElement,
    done,
  ) {
    drawn = [this.width, this.height];
    done(new Blob(['jpeg']));
  });
  URL.createObjectURL = () => 'blob:picked';
  open();
  pick(new File(['raw'], 'sea.jpg', { type: 'image/jpeg' }));
  await waitFor(() => expect(document.body.classList.contains('lk-photo')).toBe(true));
  expect(drawn).toEqual([2200, 1100]);
  expect((document.querySelector('.mini-photo') as HTMLElement).style.backgroundImage).toContain(
    'blob:picked',
  );
  expect(screen.getByRole('button', { name: 'Change photo' })).toBeTruthy();
});
