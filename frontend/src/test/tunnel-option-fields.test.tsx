import { screen } from '@testing-library/react';
import { Form } from 'antd';
import { expect, test } from 'vitest';

import type { TunnelOption } from '@/api/queries/useTunnels';
import TunnelOptionFields from '@/pages/tunnels/TunnelOptionFields';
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
