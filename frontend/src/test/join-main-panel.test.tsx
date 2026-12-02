import { fireEvent, screen, waitFor } from '@testing-library/react';
import { QueryClient } from '@tanstack/react-query';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

import { JoinMainPanelDialog } from '@/pages/nodes/JoinMainPanel';
import { TUNNELS_KEY } from '@/api/queries/useTunnels';
import { HttpUtil, Msg } from '@/utils';
import { makeTestQueryClient, renderWithProviders } from './test-utils';

const command = "dalan enrol 'dalan://enrol/abc_-1'";
let reply: Msg;

beforeEach(() => {
  reply = new Msg(true, 'Join a main panel', null);
  vi.spyOn(HttpUtil, 'post').mockImplementation(async () => reply);
});

afterEach(() => {
  vi.restoreAllMocks();
});

function openDialog(onClose = vi.fn(), queryClient?: QueryClient) {
  renderWithProviders(<JoinMainPanelDialog open onClose={onClose} />, { queryClient });
  return screen.getByRole('textbox');
}

test('the join button stays off until the pasted text holds an enrolment link', () => {
  const box = openDialog();
  const join = screen.getByRole('button', { name: 'Join' });
  expect((join as HTMLButtonElement).disabled).toBe(true);

  fireEvent.change(box, { target: { value: 'dalan enrol' } });
  expect((join as HTMLButtonElement).disabled).toBe(true);

  fireEvent.change(box, { target: { value: `  ${command}\n` } });
  expect((join as HTMLButtonElement).disabled).toBe(false);
});

test('joining sends the pasted command, then closes and refreshes the tunnels it brought in', async () => {
  const onClose = vi.fn();
  const queryClient = makeTestQueryClient();
  const invalidate = vi.spyOn(queryClient, 'invalidateQueries');
  fireEvent.change(openDialog(onClose, queryClient), { target: { value: command } });
  fireEvent.click(screen.getByRole('button', { name: 'Join' }));

  await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
  expect(HttpUtil.post).toHaveBeenCalledWith(
    '/panel/api/enrolments/join',
    { link: command },
    { headers: { 'Content-Type': 'application/json' } },
  );
  expect(invalidate).toHaveBeenCalledWith({ queryKey: TUNNELS_KEY });
});

test('a refusal from the main panel keeps the dialog open with the text still there', async () => {
  reply = new Msg(false, 'this enrolment link has expired', null);
  const onClose = vi.fn();
  const box = openDialog(onClose);
  fireEvent.change(box, { target: { value: command } });
  fireEvent.click(screen.getByRole('button', { name: 'Join' }));

  await waitFor(() => expect(HttpUtil.post).toHaveBeenCalledTimes(1));
  await waitFor(() =>
    expect((screen.getByRole('button', { name: 'Join' }) as HTMLButtonElement).disabled).toBe(
      false,
    ),
  );
  expect(onClose).not.toHaveBeenCalled();
  expect((box as HTMLTextAreaElement).value).toBe(command);
});
