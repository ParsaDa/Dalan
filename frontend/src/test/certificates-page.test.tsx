import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

import type { CertificateInfo } from '@/api/queries/useCertificates';
import CertificatePicker from '@/components/cert/CertificatePicker';
import CertificatesPage from '@/pages/certificates/CertificatesPage';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const day = 86_400;
const nowSec = Math.floor(Date.now() / 1000);

function cert(id: number, name: string, extra: Partial<CertificateInfo> = {}): CertificateInfo {
  return {
    id,
    name,
    source: 'upload',
    domains: [name],
    issuer: 'Test CA',
    notBefore: nowSec - 30 * day,
    notAfter: nowSec + 60 * day + 60,
    issuing: false,
    lastError: '',
    certFile: `/etc/x-ui/certs/${name}/fullchain.pem`,
    keyFile: `/etc/x-ui/certs/${name}/privkey.pem`,
    usedBy: [],
    ...extra,
  } as CertificateInfo;
}

let stored: CertificateInfo[];
let answer: Msg<unknown>;
let post: ReturnType<typeof vi.spyOn>;

beforeEach(() => {
  stored = [];
  answer = new Msg(true, 'Saved', {});
  vi.spyOn(HttpUtil, 'get').mockImplementation(async (url) =>
    url === '/panel/api/certificates/list' ? new Msg(true, '', stored) : new Msg(true, '', []),
  );
  post = vi.spyOn(HttpUtil, 'post').mockImplementation(async () => answer);
});

afterEach(() => {
  vi.restoreAllMocks();
});

function openPage() {
  renderWithProviders(
    <MemoryRouter>
      <CertificatesPage />
    </MemoryRouter>,
  );
}

const row = async (name: string) =>
  (await screen.findByText(name, { selector: 'b bdi' })).closest<HTMLElement>('.li')!;

test('issues for every domain typed and keeps the dialog open with the reason when it fails', async () => {
  openPage();
  fireEvent.click(await screen.findByRole('button', { name: 'Get a certificate' }));
  const dialog = await screen.findByRole('dialog');
  const submit = within(dialog).getByRole('button', { name: 'Get a certificate' });
  expect(submit).toHaveProperty('disabled', true);
  fireEvent.change(within(dialog).getByPlaceholderText('panel.example.com, cdn.example.com'), {
    target: { value: 'a.example.com, b.example.com' },
  });
  answer = new Msg(false, 'port 80 is in use', null);
  fireEvent.click(submit);
  expect((await within(dialog).findByRole('alert')).textContent).toBe('port 80 is in use');
  expect(post.mock.calls[0][0]).toBe('/panel/api/certificates/issue');
  expect(post.mock.calls[0][1]).toMatchObject({ domains: ['a.example.com', 'b.example.com'] });

  answer = new Msg(true, 'Issuing', {});
  fireEvent.click(submit);
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
});

test('a certificate in use says where and cannot be deleted, an unused one can', async () => {
  stored = [
    cert(1, 'used.example.com', { usedBy: [{ kind: 'panel', name: '' }] }),
    cert(2, 'free.example.com', { notAfter: nowSec + 3 * day + 60 }),
    cert(3, 'gone.example.com', { notAfter: nowSec - day }),
  ];
  openPage();
  const used = await row('used.example.com');
  expect(used.textContent).toContain('60 days left');
  expect(within(used).getByRole('button', { name: /Delete/ })).toHaveProperty('disabled', true);
  expect((await row('gone.example.com')).textContent).toContain('Expired');
  const free = await row('free.example.com');
  expect(free.querySelector('.warn, .st-warn')?.textContent).toContain('3 days left');
  fireEvent.click(within(free).getByRole('button', { name: /Delete/ }));
  const dialog = await screen.findByRole('dialog');
  fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: 'DELETE' } });
  fireEvent.click(within(dialog).getByRole('button', { name: /^Delete/ }));
  await waitFor(() => expect(post.mock.calls[0]?.[0]).toBe('/panel/api/certificates/del/2'));
});

test('replacing an uploaded certificate keeps its place in the store', async () => {
  stored = [cert(7, 'shop.example.com')];
  openPage();
  fireEvent.click(within(await row('shop.example.com')).getByRole('button', { name: /^Replace/ }));
  const dialog = await screen.findByRole('dialog');
  const [certPem, keyPem] = dialog.querySelectorAll('textarea');
  fireEvent.change(certPem, { target: { value: 'NEW CERT' } });
  fireEvent.change(keyPem, { target: { value: 'NEW KEY' } });
  fireEvent.click(within(dialog).getByRole('button', { name: /^Replace/ }));
  await waitFor(() => expect(post).toHaveBeenCalled());
  expect(post.mock.calls[0].slice(0, 2)).toMatchObject([
    '/panel/api/certificates/upload',
    { id: 7, name: 'shop.example.com', certificate: 'NEW CERT', key: 'NEW KEY' },
  ]);
});

test('lists the certificate that covers the domain first and leaves out one not issued yet', async () => {
  stored = [
    cert(1, 'other.net'),
    cert(2, 'pending.example.com', { certFile: '', keyFile: '' }),
    cert(3, 'wild', { domains: ['*.example.com'] }),
  ];
  const picked = vi.fn();
  renderWithProviders(
    <MemoryRouter>
      <CertificatePicker domain="cdn.example.com" onPick={picked} />
    </MemoryRouter>,
  );
  await waitFor(() => expect(document.querySelector('.ant-select-loading')).toBeNull());
  fireEvent.mouseDown(await screen.findByRole('combobox'));
  await screen.findByTitle(/other\.net/);
  const options = [...document.querySelectorAll('.ant-select-item-option')];
  expect(options).toHaveLength(2);
  expect(options[0].textContent).toContain('wild');
  fireEvent.click(options[0]);
  expect(picked.mock.calls[0][0]).toMatchObject({ id: 3 });
});
