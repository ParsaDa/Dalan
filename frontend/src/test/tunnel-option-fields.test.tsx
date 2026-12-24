import { fireEvent, screen, waitFor } from '@testing-library/react';
import { Form } from 'antd';
import { MemoryRouter } from 'react-router';
import { afterEach, expect, test, vi } from 'vitest';

import type { TunnelOption } from '@/api/queries/useTunnels';
import TunnelOptionFields from '@/pages/tunnels/TunnelOptionFields';
import { HttpUtil, Msg } from '@/utils';
import { renderWithProviders } from './test-utils';

const dialerIp: TunnelOption = {
  key: 'dialerIp',
  kind: 'text',
  role: 'both',
  mode: 'both',
  group: 'general',
  choices: [],
  min: 1,
  max: 0,
  hintEn: 'Public IPv4 address of the end that dials',
  hintFa: 'Public IPv4 address of the end that dials',
};

function renderFields(filled: boolean) {
  renderWithProviders(
    <Form>
      <TunnelOptionFields
        options={[dialerIp]}
        mode="reverse"
        pinned={['dialerIp']}
        pinnedFilledByPanel={filled}
      />
    </Form>,
  );
}

test('a pinned dialling address stops being required once a node is chosen and says the panel fills it', () => {
  renderFields(true);
  expect(screen.getByText(/the panel fills in the dialling server's address/)).toBeTruthy();
  expect(document.querySelector('.ant-form-item-required')).toBeNull();
});

test('without a node the dialling address stays required', () => {
  renderFields(false);
  expect(document.querySelector('.ant-form-item-required')).not.toBeNull();
});

const option = (key: string, kind = 'text'): TunnelOption => ({ ...dialerIp, key, kind });

afterEach(() => {
  vi.restoreAllMocks();
});

function renderWithStore(
  options: TunnelOption[],
  mode: 'reverse' | 'direct',
  forRole?: 'portal' | 'bridge',
  values: Record<string, unknown> = {},
) {
  vi.spyOn(HttpUtil, 'get').mockImplementation(
    async () =>
      new Msg(true, '', [
        {
          id: 4,
          name: 'cdn',
          source: 'upload',
          domains: ['*.example.com', 'example.com'],
          issuer: 'Test CA',
          notBefore: 1,
          notAfter: 4_000_000_000,
          issuing: false,
          lastError: '',
          certFile: '/certs/cdn/fullchain.pem',
          keyFile: '/certs/cdn/privkey.pem',
          usedBy: [],
        },
      ]),
  );
  renderWithProviders(
    <MemoryRouter>
      <Form initialValues={{ options: values }}>
        <TunnelOptionFields options={options} mode={mode} forRole={forRole} />
      </Form>
    </MemoryRouter>,
  );
  fireEvent.click(screen.getByText('Advanced options'));
}

const input = (key: string) => document.getElementById(`options_${key}`) as HTMLInputElement | null;

async function pickCdn() {
  const select = await waitFor(() => {
    const found = document.querySelector('[aria-label="Choose a stored certificate"]');
    expect(found).not.toBeNull();
    return found!;
  });
  fireEvent.mouseDown(select);
  fireEvent.click(await screen.findByTitle(/^cdn/));
}

test('a stored certificate fills in the name the exit end checks unless it already covers it', async () => {
  const fields = [option('certificate', 'certificate'), option('tls_name')];
  renderWithStore(fields, 'reverse', undefined, { tls_name: 'old.net' });
  await pickCdn();
  await waitFor(() => expect(input('tls_name')?.value).toBe('example.com'));
});

test('a covered name typed by the user survives picking the certificate', async () => {
  const fields = [option('certificate', 'certificate'), option('tls_name')];
  renderWithStore(fields, 'reverse', undefined, { tls_name: 'vpn.example.com' });
  await pickCdn();
  await waitFor(() => expect(document.body.textContent).toContain('cdn · '));
  expect(input('tls_name')?.value).toBe('vpn.example.com');
});

test('an engine that reads files gets both paths of the stored certificate on the end that listens', async () => {
  renderWithStore([option('cert_path'), option('key_path')], 'direct', 'bridge');
  await pickCdn();
  await waitFor(() => expect(input('key_path')?.value).toBe('/certs/cdn/privkey.pem'));
  expect(input('cert_path')?.value).toBe('/certs/cdn/fullchain.pem');
});

test('the dialling end offers neither a stored certificate nor paths it never reads', async () => {
  renderWithStore([option('cert_path'), option('sni')], 'reverse', 'bridge');
  await waitFor(() => expect(input('sni')).not.toBeNull());
  expect(input('cert_path')).toBeNull();
});
