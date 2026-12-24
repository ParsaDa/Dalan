const choices = (names: string[]) => names.map((value) => ({ value, label: value }));

const PLAIN = [
  'tcp',
  'tcpmux',
  'stealth',
  'ws',
  'wss',
  'wsmux',
  'wssmux',
  'kcp',
  'quic',
  'udp',
  'xdi',
  'pck',
];
const COVERS = ['sudoku', 'ledger', 'tide', 'chameleon'];
const HTTPS = ['vision', 'xhttp', 'native'];

// Mirrors the BackPack transports the panel accepts.
export const BACKPACK_TRANSPORTS = choices([...PLAIN, ...COVERS, ...HTTPS]);

// Only plain transports can stand in for each other when one is blocked.
export const BACKPACK_FALLBACKS = choices(PLAIN);

// The panel is reached over TCP, which the udp transport does not carry.
export const BACKPACK_MANAGEMENT_TRANSPORTS = choices([
  ...PLAIN.filter((name) => name !== 'udp'),
  ...COVERS,
]);

export const takesFallbacks = (transport: string | undefined) =>
  transport !== undefined && PLAIN.includes(transport);

export const carriesUdp = (transport: string | undefined) =>
  transport === undefined || !HTTPS.includes(transport);

// MASQUE is the one direct carrier whose entry server listens, because the certificate is there.
export const entryListens = (mode: string, carrier: unknown) =>
  mode !== 'direct' || carrier === 'masque';
