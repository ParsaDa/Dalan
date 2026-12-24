# Dalan 0.8.0 — release notes

Certificates in the panel, every tunnel as an outbound, and the newest 3x-ui and tunnel engines. Update every server, nodes included.

## New

- **Certificates page.** Get a free Let's Encrypt certificate by typing a domain name (port 80 must be open and free for a moment), upload one from your CDN, or point at files another program renews on the server. Certificates the panel got itself are renewed automatically.
  - Every TLS form of this server can pick a stored certificate: inbounds, TUIC, panel and subscription settings, BackPack and Rakhsh.
  - The panel and the subscription server serve several domains at once and answer each with the right certificate. The domain settings accept several names separated by a comma.
  - 14 days before a certificate runs out, the panel shows an alert and sends one message to Telegram and the other notifiers.
  - Certificates and private keys are never sent to a node.
- **C-Tunnel and direct tunnels are outbounds.** They can be chosen in Outbounds, Routing and balancers, with the speed test between the two servers through the tunnel.
- **Reverse tunnels made with a config** (VLESS reverse) are found by their reverse tag and shown on the Tunnels page and in Outbounds, with a button to the config.
- **Balancers are on the Routing page**, and a balancer can name the inbounds that use it, so one inbound can use several tunnels without a hand-written rule.
- **The new-tunnel form guides you**: methods are sorted by what they are for, each says when to use it and what it needs, and only the settings it reads are shown.
- **The database is copied before every update** (SQLite; the three newest copies stay in `before-update` next to the database).

## Updated

- 3x-ui 3.13.0.
- BackPack 2.1.0, with its new methods (stealth, sudoku, ledger, tide, chameleon, vision, xhttp, native, and masque and awg for direct tunnels).
- C-Tunnel 2.2.0, with quic-datagram and the new settings.
- Rakhsh 0.2.0.

## Removed

- **How traffic flows** (the traffic map) from the dashboard.
- **Tunnel pools.** A balancer does the same job. If a pool existed, its inbounds move to the tunnel that was carrying them.

## Upgrading

- Update both ends of a tunnel. For a C-Tunnel or direct tunnel made with an older version, copy its setup link again on the entry server and import it on the exit server before you use it as an outbound.

## Not included

- BackPack's address-spoofing carrier; C-Tunnel's failover over several addresses, MikroTik kernel methods and built-in proxy.
- Wildcard certificates can be uploaded, but the panel cannot get one itself (that needs DNS access).

## Tested

Automated tests, plus real engines and a real Xray core on one machine. Getting a certificate was tested against a local certificate authority, not the real Let's Encrypt, and nothing here has run across a real filtered link yet.
