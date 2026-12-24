import type { OpenVPNStatus } from '@/schemas/xray';

export interface OutboundRow {
  key: number;
  testKey: string;
  tag?: string;
  protocol?: string;
  streamSettings?: { network?: string; security?: string };
  settings?: Record<string, unknown>;
  // Set on a tunnel's row: it is read-only here and managed on the Tunnels page.
  tunnelEngine?: string;
  // Set on a Tor exit's row: it is read-only here and managed in the Tor dialog.
  torCountry?: string;
  openvpnStatus?: OpenVPNStatus | { state: 'disabled' | 'notApplied'; error?: undefined };
}
