// Protocols whose inbounds hold many clients, so a client can be attached to them.
export const MULTI_USER_PROTOCOLS = new Set([
  'vmess',
  'vless',
  'trojan',
  'hysteria',
  'shadowsocks',
  'wireguard',
  'mtproto',
  'amneziawg',
  'tuic',
  'masque',
]);
