# Dalan Tunnel: design

Approved by the owner on 2026-12-29 (Persian original: https://claude.ai/artifact/5nmzto9a2j2X2HAsWLVWjC).

**Intent.** Dalan's own tunnel engine: as fast as the line on an open internet, and able to change its way
through by itself when filtering tightens, without cutting users' connections.

**Default behaviour**

1. HTTPS: the server abroad opens several connections to the Iran server's domain and carries everything there.
2. UDP on rotating ports when HTTPS does not connect or its data does not arrive.
3. ICMP echo when UDP is blocked too, kept slow on purpose.
   Better paths are retried and taken back when they open. Upload and download choose separately. This works with
   Smart off. Smart is an option, off by default: it measures the filter's limit and changes connection before it.

**Structure.** User data is cut into numbered chunks that belong to no path. Each server reports what arrived;
what a dead path did not deliver goes again over another. Small packets go over two paths, first arrival wins.
UDP and ICMP use their own encryption and a rate control that does not halve on loss; nothing looks like QUIC.
The engine is a subcommand of Dalan's binary run as a separate process.

**Domain, certificate, port.** The main panel and the domain are on the Iran server; the certificate never
leaves it. A visitor sees an ordinary site. Port order: 443, 8443, 2053, 2083, 2087, 2096; it must be free there
and reachable from abroad. No other service is stopped. Sharing 443 with user configs is out of scope.

**Panel.** Domain, Port, Paths (all on), HTTPS connections (8), Change connection after (off), Smart (off), plus
the connection test, speed test and logs every engine has. The card shows the path of each direction.

**Approaches.** Own engine (picked); adding WatTunnel (depends on an outside project); switching between today's
engines (each switch cuts users).

**Stages, each judged in the tunnel lab**

1. Chunks and HTTPS: at least as fast as the fastest engine today; a download survives losing a connection.
2. Rotating UDP: a download continues within 2 s when HTTPS is blocked under it.
3. ICMP: the same when only ping is open.
4. Panel. 5. Smart. 6. The owner's real servers, only with their OK.
