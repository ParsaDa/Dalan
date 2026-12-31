import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';

import type { ConfigReverseTunnel } from '@/api/queries/useTunnels';
import type { MenuAction } from '@/components/dl/MoreMenu';
import { useToast } from '@/components/dl/overlays';
import { SpeedtestModal } from '@/components/speedtest/SpeedtestModal';
import { reverseBlock } from '@/components/speedtest/target';
import type { SpeedtestOverview } from '@/schemas/speedtest';
import { ClipboardManager } from '@/utils';

import type { TunnelState } from './TunnelParts';
import { fetchOtherServerConfig, useReverseMutations } from './useReverse';

export interface ReverseProps {
  tunnel: ConfigReverseTunnel;
  state: TunnelState;
  nodes: readonly { id: number; name: string }[];
  // Opens the tunnel in its own tab.
  onOpen: () => void;
  speedtest?: SpeedtestOverview;
}

// Where the tunnel is made: its inbound and client, or the outbound that dials.
export function madeIn(tunnel: ConfigReverseTunnel, nodes: ReverseProps['nodes']): string {
  if (tunnel.role === 'bridge') return `${tunnel.outboundTag} · ${tunnel.address}`;
  const node = tunnel.nodeId ? nodes.find((n) => n.id === tunnel.nodeId)?.name : '';
  return [node, tunnel.inboundRemark || tunnel.inboundTag, tunnel.clientEmail]
    .filter(Boolean)
    .join(' · ');
}

export const configPath = (tunnel: ConfigReverseTunnel): string =>
  tunnel.role === 'portal'
    ? `/clients?search=${encodeURIComponent(tunnel.clientEmail)}`
    : '/outbound';

// What can be done with a reverse tag from any view of it.
export function useReverseActions({ tunnel, onOpen }: ReverseProps): {
  menu: MenuAction[];
  dialog: ReactNode;
  toggle: (on: boolean) => void;
  copy: () => void;
  speed: () => void;
} {
  const { t } = useTranslation();
  const toast = useToast();
  const navigate = useNavigate();
  const { setEnable } = useReverseMutations();
  const [speedtest, setSpeedtest] = useState(false);
  const portal = tunnel.role === 'portal';
  const speed = () => setSpeedtest(true);
  const copy = async () => {
    try {
      const config = await fetchOtherServerConfig(tunnel.clientEmail, tunnel.tag);
      if (await ClipboardManager.copyText(config)) toast(t('tunnels.reverse.copied'));
    } catch (e) {
      toast((e as Error).message || t('tunnels.reverse.noLink'), 'bad');
    }
  };
  const toggle = async (on: boolean) => {
    const msg = await setEnable({ email: tunnel.clientEmail, enable: on });
    if (!msg?.success) toast(msg?.msg || t('somethingWentWrong'), 'bad');
  };
  const menu: MenuAction[] = [
    { key: 'edit', label: t('edit'), icon: 'edit', onSelect: onOpen },
    { key: 'speed', label: t('tunnels.speedtest.open'), icon: 'bolt', onSelect: speed },
    ...(portal
      ? [{ key: 'copy', label: t('tunnels.reverse.copy'), icon: 'copy' as const, onSelect: copy }]
      : []),
    {
      key: 'config',
      label: t('tunnels.reverse.openConfig'),
      icon: 'link',
      onSelect: () => void navigate(configPath(tunnel)),
    },
  ];
  const dialog = (
    <SpeedtestModal
      target={speedtest ? { kind: 'reverse', tag: tunnel.tag } : null}
      block={reverseBlock(tunnel)}
      onClose={() => setSpeedtest(false)}
    />
  );
  return { menu, dialog, toggle, copy, speed };
}
