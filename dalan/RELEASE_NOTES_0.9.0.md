# Dalan 0.9.0 — release notes

Dalan's own tunnel, downloads that skip the Iran server, a five-minute game test against real match servers, and how long each client has been away. Update every server, nodes included.

## New

- **Dalan Tunnel, our own engine.** It carries traffic over HTTPS, over UDP on ports that keep changing, and over ping. When one way is blocked it moves to the next without dropping users. There is nothing to install: it is part of Dalan. **Smart**, off by default, learns where a line starts to slow each connection down and changes connections before that. The form shows which ports are free and what holds the busy ones.
- **Direct download, a switch on the tunnel's card.** Uploads go through the tunnel and downloads come straight from the server abroad, so they use none of the Iran server's traffic. Dalan makes the inbound, fills in XHTTP and REALITY, tests the port both ways, and only then gives it to the clients you chose.
- **Game test, in Services.** Five minutes, ten pings a second, against a server that real Call of Duty Mobile matches ran on, over every path at once: from this server, from each node and through each tunnel. It shows ping, lost packets, swing, spikes, the longest cut, a chart and a plain verdict, with the nearest game country of every path.
- **Ping of real match servers** in the opening test, one row per country in 15 countries. An IP address you add under **My addresses** is pinged the same way.
- **How long a client has been away,** next to the name: hours up to a day, after that the date and time of the last visit, in Tehran time.

- **Games and calls through a tunnel.** Tunnels now carry the UDP of users, on every engine. Before, a tunnel that works as an outbound turned it away, so a match could not run through it. Each tunnel switches by itself within a minute after both servers run 0.9.0, and its open connections reconnect once.

- **DNS, a page of its own.** Choose the DNS each server uses to open sites: 20 known ones, among them no-ads, family and anti-malware, or an address of your own, with a backup. Every server measures them itself, over plain DNS and over HTTPS, and shows which are closed there. It can also answer the DNS that users' phones send to any address. A DNS that does not answer from a server is refused, so nobody loses internet. Until you choose one, nothing changes.

## Fixed

- **Making a direct tunnel** could be refused for no reason, because the panel sometimes picked link addresses that another tunnel already had. It now picks free ones.

## Removed

- **The report of the sites each client opened.** The upgrade deletes the records it kept.

## Upgrading

- Update both ends of a tunnel. No tunnel has to be made again.
- Open these on the listening server's firewall when you use them: the UDP range of a Dalan Tunnel, and the port of a direct download on the server abroad.

## Good to know

- With direct download, users see the address of the server abroad.
- UDP inside a tunnel travels in a reliable stream, so a packet lost on the way shows up as a short delay, not as a loss. On a bad line a direct route can still feel better in a match; the game test compares them.
- QUIC (UDP port 443) is still turned away at the exit server, so browsers use TCP, which is faster inside a tunnel.
- A match can run on an address that is not in the list. The list comes from matches we recorded.
- Changing the DNS restarts Xray on that server, so open connections drop for a moment.

## Not included

- The new texts of this version are in Persian and English; the other languages show them in English, except on the DNS page, which has all 14.

## Tested

Automated tests, plus two real panels on a simulated line between two servers: the Dalan Tunnel, a direct download of 50 MB with a real client, its port closed and opened again, the game test, and a DNS chosen for the server abroad from the main panel. The engine of the Dalan Tunnel also ran on two real servers. Direct download has not run across a real filtered link yet.
