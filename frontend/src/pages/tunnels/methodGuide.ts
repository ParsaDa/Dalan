// What each tunnel method is good for, shown where the method is picked. The groups follow the question
// a user has: is the path filtered, clean, lossy, or closed to everything but raw packets?
export const METHOD_GROUPS = ['filtered', 'web', 'fast', 'lossy', 'raw'] as const;
export type MethodGroup = (typeof METHOD_GROUPS)[number];

export interface MethodGuide {
  group: MethodGroup;
  en: string;
  fa: string;
}

type EngineGuide = Record<string, MethodGuide>;

const g = (group: MethodGroup, en: string, fa: string): MethodGuide => ({ group, en, fa });

const BACKPACK: EngineGuide = {
  stealth: g(
    'filtered',
    'Encrypted with no recognisable shape. The first thing to try when plain TCP is cut.',
    'رمزشده و بدون هیچ شکل قابل‌شناسایی. وقتی TCP ساده قطع می‌شود اول این را امتحان کنید.',
  ),
  chameleon: g(
    'filtered',
    'Changes its disguise from one connection to the next, so blocking one look does not stop it. Both servers need BackPack 2.1.',
    'در هر اتصال شکل ظاهری‌اش عوض می‌شود، پس بستن یک شکل آن را قطع نمی‌کند. هر دو سرور باید بک‌پک 2.1 داشته باشند.',
  ),
  sudoku: g(
    'filtered',
    'Looks like printable text. For filters that block traffic made of random bytes; uses more bandwidth.',
    'شبیه متن معمولی دیده می‌شود. برای فیلتری که دادهٔ تصادفی را می‌بندد؛ حجم بیشتری مصرف می‌کند.',
  ),
  ledger: g(
    'filtered',
    'Looks like a program sending logs over HTTP. For paths where only HTTP survives.',
    'شبیه برنامه‌ای است که لاگ را با HTTP می‌فرستد. برای مسیری که فقط HTTP در آن زنده می‌ماند.',
  ),
  tide: g(
    'filtered',
    'Ledger with uploads and downloads on separate connections. Try it when Ledger connects but slows down later.',
    'مثل Ledger ولی آپلود و دانلود روی اتصال‌های جدا. وقتی Ledger وصل می‌شود ولی بعد کند می‌شود.',
  ),
  vision: g(
    'filtered',
    'Shows a real website’s handshake to anyone who probes the port (REALITY). Needs no domain. TCP ports only.',
    'هر کس پورت را بررسی کند دست‌دهی یک سایت واقعی را می‌بیند (REALITY). دامنه نمی‌خواهد. فقط پورت‌های TCP.',
  ),
  xhttp: g(
    'web',
    'Ordinary HTTPS requests. Works without a domain; with your own domain choose a stored certificate. TCP ports only.',
    'درخواست‌های معمولی HTTPS. بدون دامنه هم کار می‌کند؛ اگر دامنه دارید سرتیفیکیت ذخیره‌شده را انتخاب کنید. فقط پورت‌های TCP.',
  ),
  native: g(
    'web',
    'HTTP/2 with the fingerprint of a real Chrome. Best with your own domain and certificate. TCP ports only.',
    'HTTP/2 با اثر انگشت کروم واقعی. با دامنه و سرتیفیکیت خودتان بهترین نتیجه را می‌دهد. فقط پورت‌های TCP.',
  ),
  wss: g(
    'web',
    'Looks like a browser on HTTPS and can pass through a CDN (set edge_ip).',
    'شبیه مرورگر روی HTTPS است و از CDN رد می‌شود (edge_ip را تنظیم کنید).',
  ),
  wssmux: g(
    'web',
    'WSS with many users on a few connections. The usual choice behind a CDN.',
    'همان WSS با کاربر زیاد روی چند اتصال. انتخاب معمول پشت CDN.',
  ),
  ws: g(
    'web',
    'WebSocket without TLS, for a CDN that takes plain HTTP. Turn an encryption on.',
    'وب‌سوکت بدون TLS، برای CDN روی HTTP ساده. یکی از رمزنگاری‌ها را روشن کنید.',
  ),
  wsmux: g(
    'web',
    'WS with many users on a few connections. Turn an encryption on.',
    'همان WS با کاربر زیاد روی چند اتصال. یکی از رمزنگاری‌ها را روشن کنید.',
  ),
  tcpmux: g(
    'fast',
    'The best start on a clean path: fast, and many users share a few connections.',
    'بهترین شروع روی مسیر تمیز: سریع، و کاربر زیاد روی چند اتصال.',
  ),
  tcp: g(
    'fast',
    'One connection per user. Fastest for a single big download on a clean path.',
    'برای هر کاربر یک اتصال. روی مسیر تمیز برای یک دانلود بزرگ سریع‌ترین است.',
  ),
  quic: g(
    'fast',
    'Many streams over encrypted UDP. Good where UDP is open and not slowed down.',
    'چند جریان روی UDP رمزشده. جایی خوب است که UDP باز باشد و کند نشود.',
  ),
  udp: g(
    'fast',
    'Carries UDP ports only (games, WireGuard). For TCP ports pick another method.',
    'فقط پورت‌های UDP را رد می‌کند (بازی، وایرگارد). برای پورت TCP روش دیگری انتخاب کنید.',
  ),
  kcp: g(
    'lossy',
    'Repairs lost packets at once. For games and lossy paths where UDP is open.',
    'بستهٔ گم‌شده را فوری جبران می‌کند. برای بازی و مسیر پرافت، وقتی UDP باز است.',
  ),
  pck: g(
    'raw',
    'Packets that look like TCP but are built by hand. For paths that block UDP and slow TCP down. Needs root on both servers.',
    'بسته‌هایی که شبیه TCP هستند ولی دستی ساخته می‌شوند. برای مسیری که UDP بسته و TCP کند است. روی هر دو سرور root می‌خواهد.',
  ),
  xdi: g(
    'raw',
    'Hidden inside ping. The last resort when TCP and UDP are both blocked. Needs root on both servers.',
    'پنهان در پینگ. آخرین راه وقتی TCP و UDP هر دو بسته‌اند. روی هر دو سرور root می‌خواهد.',
  ),
  sni: g(
    'raw',
    'Hand-built packets that open with the TLS name of an allowed site. For paths that let only known names through. Needs root.',
    'بسته‌های دستی که با نام TLS یک سایت مجاز شروع می‌شوند. برای مسیری که فقط نام‌های شناخته‌شده را رد می‌کند. root می‌خواهد.',
  ),
  masque: g(
    'web',
    'A VPN inside HTTP/3, like the one browsers use. Here the entry server listens, and UDP must be open.',
    'VPN داخل HTTP/3، مثل چیزی که مرورگرها دارند. در این روش سرور ورودی گوش می‌دهد و UDP باید باز باشد.',
  ),
  awg: g(
    'fast',
    'AmneziaWG: WireGuard speed with a changed shape. Low ping where UDP is open.',
    'AmneziaWG: سرعت وایرگارد با شکل تغییریافته. پینگ کم، وقتی UDP باز است.',
  ),
};

const RAKHSH: EngineGuide = {
  wss: g(
    'web',
    'Looks like a browser on HTTPS and passes a CDN. The safest first choice.',
    'شبیه مرورگر روی HTTPS است و از CDN رد می‌شود. مطمئن‌ترین انتخاب اول.',
  ),
  ws: g(
    'web',
    'WebSocket without TLS, for a CDN that takes plain HTTP.',
    'وب‌سوکت بدون TLS، برای CDN روی HTTP ساده.',
  ),
  tls: g(
    'filtered',
    'TLS with a browser’s fingerprint. tls_split and tls_frag hide the server name when names are filtered.',
    'TLS با اثر انگشت مرورگر. اگر نام سایت فیلتر می‌شود tls_split و tls_frag آن را پنهان می‌کنند.',
  ),
  tcp: g(
    'fast',
    'Plain encrypted TCP. Fastest on a clean path.',
    'TCP رمزشدهٔ ساده. روی مسیر تمیز سریع‌ترین است.',
  ),
  quic: g(
    'fast',
    'Encrypted UDP with many streams. Good where UDP is open.',
    'UDP رمزشده با چند جریان. وقتی UDP باز است خوب است.',
  ),
  quicv2: g(
    'fast',
    'QUIC version 2. Try it when ordinary QUIC is recognised and blocked.',
    'نسخهٔ ۲ کوییک. وقتی QUIC معمولی شناسایی و بسته می‌شود امتحانش کنید.',
  ),
  kcp: g(
    'lossy',
    'Repairs lost packets quickly over UDP. For games and lossy paths.',
    'بستهٔ گم‌شده را روی UDP سریع جبران می‌کند. برای بازی و مسیر پرافت.',
  ),
  faketcp: g(
    'raw',
    'Looks like TCP but behaves like UDP. For paths where UDP is blocked.',
    'شبیه TCP ولی با رفتار UDP. برای مسیری که UDP بسته است.',
  ),
  icmp: g(
    'raw',
    'Hidden inside ping, for when only ping gets through.',
    'پنهان در پینگ، برای وقتی که فقط پینگ رد می‌شود.',
  ),
  spoof: g(
    'raw',
    'Sends from an address that is not the server’s own. Most hosts block this, so test it first.',
    'با آدرسی غیر از آدرس خود سرور می‌فرستد. بیشتر دیتاسنترها این را می‌بندند، اول امتحان کنید.',
  ),
  l2tcp: g(
    'raw',
    'Fake TCP written straight to the network card, past the server’s own firewall.',
    'TCP ساختگی که مستقیم روی کارت شبکه نوشته می‌شود و از فایروال خود سرور رد می‌شود.',
  ),
  'shabdiz-braid': g(
    'raw',
    'Sends over three rare protocols at once; when a filter closes one the others carry on. One UDP port only.',
    'هم‌زمان روی سه پروتکل کم‌استفاده می‌فرستد؛ اگر فیلتر یکی را ببندد بقیه ادامه می‌دهند. فقط یک پورت UDP.',
  ),
  'shabdiz-gre': g(
    'raw',
    'The fastest Shabdiz carrier between two servers. One UDP port only (OpenVPN, WireGuard).',
    'سریع‌ترین حامل شبدیز بین دو سرور. فقط یک پورت UDP (اوپن‌وی‌پی‌ان، وایرگارد).',
  ),
  'shabdiz-gre6': g(
    'raw',
    'GRE over IPv6, for when GRE is blocked on IPv4 only. Both servers need IPv6. One UDP port only.',
    'GRE روی IPv6، وقتی GRE فقط روی IPv4 بسته است. هر دو سرور IPv6 می‌خواهند. فقط یک پورت UDP.',
  ),
  'shabdiz-l2': g(
    'raw',
    'Written straight to the network card; works where GRE does not. One UDP port only.',
    'مستقیم روی کارت شبکه نوشته می‌شود؛ جایی که GRE رد نمی‌شود کار می‌کند. فقط یک پورت UDP.',
  ),
  'shabdiz-esp': g(
    'raw',
    'Looks like an IPsec VPN. One UDP port only.',
    'شبیه VPN از نوع IPsec. فقط یک پورت UDP.',
  ),
  'shabdiz-ipip': g(
    'raw',
    'IP inside IP, for when GRE is blocked. One UDP port only.',
    'IP داخل IP، برای وقتی که GRE بسته است. فقط یک پورت UDP.',
  ),
  'shabdiz-6to4': g(
    'raw',
    'IPv6 inside IPv4 packets, for when GRE is blocked. One UDP port only.',
    'بستهٔ IPv6 داخل IPv4، برای وقتی که GRE بسته است. فقط یک پورت UDP.',
  ),
  'shabdiz-etherip': g(
    'raw',
    'Ethernet inside IP, a rarely filtered protocol. One UDP port only.',
    'اترنت داخل IP، پروتکلی که کمتر فیلتر می‌شود. فقط یک پورت UDP.',
  ),
  'shabdiz-l2tp': g(
    'raw',
    'Looks like L2TPv3 between two routers. One UDP port only.',
    'شبیه L2TPv3 بین دو روتر. فقط یک پورت UDP.',
  ),
  'shabdiz-mpls': g(
    'raw',
    'MPLS inside IP, a rarely filtered protocol. One UDP port only.',
    'MPLS داخل IP، پروتکلی که کمتر فیلتر می‌شود. فقط یک پورت UDP.',
  ),
  'shabdiz-udp': g(
    'fast',
    'Plain UDP without root. Slow on a filtered path. One UDP port only.',
    'UDP ساده بدون نیاز به root. روی مسیر فیلترشده کند است. فقط یک پورت UDP.',
  ),
  'shabdiz-tcp': g(
    'fast',
    'Works everywhere without root, but one lost packet delays the ones after it. One UDP port only.',
    'همه‌جا بدون root کار می‌کند، ولی هر بستهٔ گم‌شده بقیه را معطل می‌کند. فقط یک پورت UDP.',
  ),
};

const CTUNNEL: EngineGuide = {
  'game-udp': g(
    'lossy',
    'The lowest ping. For games on a path where UDP is open.',
    'کمترین پینگ. برای بازی وقتی UDP باز است.',
  ),
  'game-fec': g(
    'lossy',
    'Game UDP that rebuilds a lost packet without waiting. For games on a lossy path.',
    'مثل Game UDP ولی بستهٔ گم‌شده را بدون انتظار می‌سازد. برای بازی روی مسیر پرافت.',
  ),
  'game-dup': g(
    'lossy',
    'Sends small packets twice. Steadier ping for shooters, a little more bandwidth.',
    'بسته‌های کوچک را دو بار می‌فرستد. پینگ یکنواخت‌تر برای بازی‌های تیراندازی، کمی مصرف بیشتر.',
  ),
  'game-kcp': g(
    'lossy',
    'Game ports without a network interface, so it also runs in a container.',
    'پورت‌های بازی بدون کارت شبکه، پس در کانتینر هم کار می‌کند.',
  ),
  'rudp-fec': g(
    'lossy',
    'Resends and repairs lost packets. For an unstable path that is not only for games.',
    'بستهٔ گم‌شده را دوباره می‌فرستد و جبران می‌کند. برای مسیر ناپایدار، نه فقط بازی.',
  ),
  udp: g(
    'lossy',
    'Forwarded ports over UDP that survive packet loss. UDP must be open.',
    'پورت‌های فوروارد روی UDP که افت بسته را تحمل می‌کنند. UDP باید باز باشد.',
  ),
  udpmux: g(
    'lossy',
    'UDP with many users on a few sessions.',
    'همان UDP با کاربر زیاد روی چند نشست.',
  ),
  'game-dtls': g(
    'filtered',
    'Low ping, and looks like a video call (DTLS). For paths that slow unknown UDP down.',
    'پینگ کم و شبیه تماس تصویری (DTLS). برای مسیری که UDP ناشناس را کند می‌کند.',
  ),
  'wg-stealth': g(
    'filtered',
    'Encrypted UDP with a random header, for when WireGuard is recognised and blocked.',
    'UDP رمزشده با سربرگ تصادفی، برای وقتی که وایرگارد شناسایی و بسته می‌شود.',
  ),
  'stealth-tcp': g(
    'filtered',
    'Several TCP connections that look like TLS. For when UDP is blocked and TCP passes.',
    'چند اتصال TCP شبیه TLS. وقتی UDP بسته است و TCP رد می‌شود.',
  ),
  'quic-datagram': g(
    'fast',
    'TCP and UDP ports in one encrypted connection. A good all-rounder where UDP is open.',
    'پورت‌های TCP و UDP در یک اتصال رمزشده. وقتی UDP باز است انتخاب همه‌کاره است.',
  ),
  tcp: g(
    'fast',
    'The fastest for forwarded TCP ports. Turn encrypt on if the path is watched.',
    'سریع‌ترین برای پورت‌های TCP. اگر مسیر زیر نظر است encrypt را روشن کنید.',
  ),
  tcpmux: g(
    'fast',
    'TCP with many users on a few connections. Turn encrypt on if the path is watched.',
    'همان TCP با کاربر زیاد روی چند اتصال. اگر مسیر زیر نظر است encrypt را روشن کنید.',
  ),
  ws: g(
    'web',
    'WebSocket, for paths that let only web traffic through. Turn encrypt on.',
    'وب‌سوکت، برای مسیری که فقط ترافیک وب رد می‌شود. encrypt را روشن کنید.',
  ),
  wsmux: g(
    'web',
    'WebSocket with many users on a few connections. Turn encrypt on.',
    'وب‌سوکت با کاربر زیاد روی چند اتصال. encrypt را روشن کنید.',
  ),
  wss: g(
    'web',
    'WebSocket over TLS. Can go through a CDN: turn encrypt on and set edge.',
    'وب‌سوکت روی TLS. از CDN هم رد می‌شود: encrypt را روشن و edge را پر کنید.',
  ),
  wssmux: g(
    'web',
    'WSS with many users on a few connections. Can go through a CDN too.',
    'همان WSS با کاربر زیاد روی چند اتصال. از CDN هم رد می‌شود.',
  ),
  'stealth-ws': g(
    'web',
    'Encrypted WebSocket on a secret path; a stranger gets a 404 page.',
    'وب‌سوکت رمزشده روی مسیر مخفی؛ غریبه صفحهٔ 404 می‌بیند.',
  ),
  faketcp: g(
    'raw',
    'UDP speed inside packets that look like TCP. For when UDP is blocked or slowed.',
    'سرعت UDP در بسته‌هایی شبیه TCP. وقتی UDP بسته یا کند است.',
  ),
  pck: g(
    'raw',
    'Forwarded ports in hand-built TCP packets, with no network interface.',
    'پورت‌های فوروارد در بسته‌های TCP دستی، بدون کارت شبکه.',
  ),
  icmp: g(
    'raw',
    'Hidden inside ping, for when only ping gets through.',
    'پنهان در پینگ، برای وقتی که فقط پینگ رد می‌شود.',
  ),
};

const CARRIER: EngineGuide = {
  gre: g(
    'fast',
    'Kernel speed with almost no CPU. Not encrypted; the path must let GRE through.',
    'سرعت هستهٔ لینوکس با کمترین پردازنده. رمز ندارد و مسیر باید GRE را رد کند.',
  ),
  ipip: g(
    'fast',
    'The smallest overhead. Not encrypted; try it when GRE is blocked.',
    'کمترین سربار. رمز ندارد؛ وقتی GRE بسته است امتحانش کنید.',
  ),
  vxlan: g(
    'fast',
    'Kernel tunnel over a UDP port, so it passes networks that drop GRE and IPIP. Not encrypted.',
    'تانل هسته روی یک پورت UDP، پس از شبکه‌ای که GRE و IPIP را می‌بندد رد می‌شود. رمز ندارد.',
  ),
};

const DALAN: EngineGuide = {
  auto: g(
    'filtered',
    'The one to start with: full speed over HTTPS, then a CDN, UDP and raw TCP packets when that is blocked, ping as the last way. Users keep their connections through the change.',
    'با این شروع کنید: سرعت کامل روی HTTPS، اگر بسته شد CDN، UDP و بسته‌های خام TCP و در آخر پینگ. موقع عوض شدن راه، اتصال کاربرها قطع نمی‌شود.',
  ),
  https: g(
    'web',
    'Looks like a browser on an ordinary site. Best with your own domain and its certificate.',
    'شبیه مرورگری است که یک سایت معمولی را باز کرده. با دامنه و سرتیفیکیت خودتان بهترین نتیجه را می‌دهد.',
  ),
  udp: g(
    'lossy',
    'Moves to another pair of ports every few packets and keeps its speed when packets are lost.',
    'بعد از هر چند بسته روی یک جفت پورت دیگر می‌رود و وقتی بسته گم می‌شود سرعتش را نگه می‌دارد.',
  ),
  ping: g(
    'raw',
    'Hidden inside ping, for when only ping gets through. Slower, and capped on purpose.',
    'پنهان در پینگ، برای وقتی که فقط پینگ رد می‌شود. کندتر است و عمداً سقف سرعت دارد.',
  ),
  raw: g(
    'raw',
    'Like paqet: TCP packets that belong to no connection, so a filter that watches connections sees none open. Needs root on both servers.',
    'مثل paqet: بسته‌های TCP که مال هیچ اتصالی نیستند، پس فیلتری که اتصال‌ها را می‌پاید باز شدن هیچ اتصالی را نمی‌بیند. روی هر دو سرور دسترسی root لازم دارد.',
  ),
};

const GUIDES: Record<string, EngineGuide> = {
  dalan: DALAN,
  backpack: BACKPACK,
  rakhsh: RAKHSH,
  ctunnel: CTUNNEL,
  carrier: CARRIER,
};

export function guideOf(engine: string, method: string | undefined): MethodGuide | undefined {
  const guide = GUIDES[engine];
  return guide && method !== undefined && Object.hasOwn(guide, method) ? guide[method] : undefined;
}

export interface MethodChoice {
  value: string;
  label: string;
}

// groupMethods sorts the methods under the situation each is for, in a fixed order; one the guide does not
// know goes last, so an engine's new method is never lost.
export function groupMethods(engine: string, methods: MethodChoice[]) {
  const known = METHOD_GROUPS.map((group) => ({
    group: group as MethodGroup | undefined,
    methods: methods.filter((m) => guideOf(engine, m.value)?.group === group),
  }));
  const rest = methods.filter((m) => !guideOf(engine, m.value));
  return [...known, { group: undefined, methods: rest }].filter((g) => g.methods.length > 0);
}
