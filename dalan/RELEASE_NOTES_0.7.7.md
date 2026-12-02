# Dalan 0.7.7 — release notes

A C-Tunnel engine with all of its methods, a two-server connection test, and a better speed test card.

## Added

- **C-Tunnel engine.** Tunnels can now run on [C-Tunnel](https://github.com/CIAUB/C-TUNNEL): the port methods (`tcp`, `tcpmux`, `pck`, `ws`, `wsmux`, `wss`, `wssmux`, `udp`, `udpmux`), `game-kcp`, the gaming and stealth methods over an interface (`game-udp`, `game-fec`, `game-dup`, `game-dtls`, `wg-stealth`, `rudp-fec`, `faketcp`, `stealth-tcp`, `stealth-ws`) and `icmp`, 20 methods in all, each in reverse and direct mode. Settings are the dialing end's public IPv4 address, the profile (`eco`, `turbo`, `hyper`) and, for the `ws` family, the server name (SNI). Before a tunnel is made the panel checks root, `ip` and `/dev/net/tun` for the chosen method and says what is missing.
- **Connection test** on the Tunnels page. It runs C-Tunnel's own two-server test: start the responder on the entry server, paste its `ctunnel-test://` link on the exit server, and read which methods work between the two and how fast each is. The routes are `GET /panel/api/tunnels/linktest` and `POST /panel/api/tunnels/linktest/{responder/start,responder/stop,run,stop}`. The responder stops by itself after 30 minutes.

## Changed

- **The speed test card shows overall progress,** draws the rate of the running download or upload as it moves, and marks each finished result with its change from the previous test.

## How C-Tunnel is used

Dalan downloads the official C-Tunnel release, checks it against a pinned SHA-256 and runs it unmodified as a separate process. No C-Tunnel code is part of Dalan. C-Tunnel is AGPL-licensed; credit for its methods, gaming tunnel and connection test belongs to its authors.

## Limits

- A C-Tunnel tunnel has no Xray relay, so the tunnel **Speed test** and **use as outbound** do not apply to it. Its status only says whether its process is running.
- The kernel-only methods (`6to4`, `ipip`, `gre`, `vxlan`, `eoip`, `xgre` and similar) are not offered as C-Tunnel tunnels; **Kernel carriers** already covers GRE, IPIP and VXLAN. The connection test does measure them.
- The MTU of interface methods is fixed at 1380. The connection test needs root on both servers and the ports it prints (from 7711 up) open between them.
