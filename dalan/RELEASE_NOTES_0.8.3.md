# Dalan 0.8.3 — release notes

A new Tunnels page, a Dalan Tunnel that passes more kinds of blocking and shares one port between all nodes, a tunnel over DNS for blackouts, and a file manager for every server. Update every server, nodes included.

## New

- **Tunnels, a new page.** The first tab shows every tunnel, reverse tags included, as light that leaves the port it uses; the wider the light, the more traffic runs through it now. The same list can be seen as cards or as a table. Each engine has a tab with its tunnels and their settings, so nothing opens in a window any more. A tab says when one of its tunnels is down.
- **Dalan Tunnel: one port for all nodes.** Every node connects to the same HTTPS port of the Iran server, and each keeps its own tunnel. Domain, port, backup port and the switches are set once for all of them.
- **Dalan Tunnel: more ways through.**
  - **Backup port**: a second HTTPS port, used by itself while the first is blocked. Empty by default.
  - **Connect from both servers**: the Iran server dials out as well, for the days when connections from outside freeze after a few kilobytes.
  - **CDN address**: a domain behind a CDN such as ArvanCloud, used while no direct HTTPS way works. The CDN bills this traffic.
  - UDP changes its ports before a filter that counts packets per connection stops it.
- **Master DNS, a new page, for days when nothing but DNS leaves the country.** It runs MasterDNS and VayDNS side by side over ordinary DNS resolvers. Use it as an outbound, as a SOCKS address with a password, or switch on inbounds that should leave through it, always or only while their usual way is down. A Cloudflare token lets the panel make the domain records. Upload a file of resolvers, up to 100,000 addresses, and Dalan scans them and keeps the best 64. It is slow, and calls and games (UDP) do not pass.
- **Backup tunnels.** Give a Dalan Tunnel an order of others. When it is down for 10 seconds its users move to the first one that is up, and they come back 30 seconds after it recovers.
- **Lower ping while the line is full**, on the Dalan Tunnel.
- **Several nodes in one go.** Choose the nodes and Dalan makes a tunnel for each. If one of them refuses, the others stay and the form says why.
- **Reverse tags as tunnels.** Rename, pause, choose the inbounds that leave through one, make a new one and copy the config for the other server.
- **Names without limits.** A tunnel can be called up to 64 letters, digits and spaces, in any language.
- **Files, under System.** The files of every server in one place: upload with pause and automatic resume, download, folders, zip and unzip, a text editor, permissions, copy between servers and a 30-day trash. A file or folder can be shared with one link and a QR code, with an end time, a download limit and an optional password. System folders are view only until the panel password opens them for 15 minutes.

## Upgrading

- Update both ends of a tunnel. No tunnel has to be made again, and a server with 0.8.2 still connects.
- The backup port, connecting from both servers and the CDN address need 0.8.3 on both servers. A node with an older Dalan refuses them. Files of a node need 0.8.3 there too.
- Open these in the firewall of the server that listens when you use them: the backup port, and on the server abroad the same HTTPS port for connecting from both servers.
- Master DNS needs a domain and a server abroad with 0.8.3 whose port 53, UDP and TCP, is free and open. Make it before you need it: the setup needs a working connection. See "Master DNS" in `dalan/TUNNELS.md`.
- For the CDN way see "Through a CDN" in `dalan/TUNNELS.md`.

## Good to know

- The CDN way was tried with a simulated CDN between two test servers, not yet with ArvanCloud itself. The filtering of these days was simulated in the same way.
- Master DNS was tried between two test servers, not yet on an Iranian network or with a real Cloudflare account.
- An upload that jumps to full speed on a line that loses 3 percent of its packets is slower than in 0.8.2, in exchange for the lower ping.
- The backup of a tunnel only carries a forwarded port that it leads to the same place itself; the settings name the ports it does not.
- Changing the shared port reconnects every Dalan Tunnel once.

## Not included

- The Master DNS page is in Persian and English; the other 12 languages show it in English.
