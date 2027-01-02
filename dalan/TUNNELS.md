# Tunnels

A tunnel joins two Dalan servers. Users connect to the **entry** server; their traffic leaves from the **exit** server. The exit server opens the connection, so nothing has to be reachable on the exit side and no connection is started from the entry server.


## Set one up

Both servers need Dalan.

**On the entry server** (the one users connect to), open **Tunnels → New tunnel**:

| Field | What to enter |
|---|---|
| Name | Up to 64 letters, digits and spaces, in any language: `Germany 1` |
| Address | This server's public IP or domain, as the exit server will reach it |
| Port | A free port on this server; open it in the firewall |
| Engine | BackPack (default) or Rakhsh |
| Transport | How the tunnel looks on the wire; `wssmux` for BackPack, `wss` for Rakhsh |
| Inbounds that leave through this tunnel | The inbounds of this server whose users should exit from the other server |

Then choose **Copy setup link** in the tunnel's menu.

**On the exit server**, open **Tunnels → Import link**, paste the link, and confirm. Leave *Exit outbound* empty to leave directly from that server, or name one of its outbounds (for example a WARP outbound).

The engine starts on each server within 30 seconds and the exit server connects.

## What to know

- The setup link holds the tunnel's secret. Treat it like a password. It does not contain the entry server's own private key.
- A transport such as `tcp` is plain and recognisable. Across a filtered network use a disguised one (`wssmux`, `wss`, `quic`).
- The entry end appears in Xray as an outbound named `tunnel-<name>`. Routing rules and balancers can use that tag.
- For traffic that arrives through a tunnel, the exit server refuses private and loopback destinations. Users cannot reach the exit server's own network.
- Deleting a tunnel on one server does not delete it on the other.

## Two engines

The Xray tunnel engine of earlier versions was removed in 0.6.0; see "Upgrading" below.

**BackPack** is the default, for links that are filtered hard or lose packets. It is a separate program that Dalan installs and runs for you. It appears in Xray as an outbound named `tunnel-<name>` that routing rules, balancers and inbound routes can use. It can also open raw ports on the entry server and carry them to the exit server.

**Rakhsh** is a Rust tunnel core that Dalan installs the same way. It carries several lanes at once over one or more links (each link has its own carrier and address), encrypts every record, can resume a broken session and offers many carriers, from `tcp`, `wss` and `quic` to raw ones. See "A Rakhsh tunnel" below.

### A BackPack tunnel

1. On both servers open **Tunnels**. If a notice says the BackPack engine is not installed, press **Install BackPack**. Dalan downloads the pinned BackPack release (2.1.0), checks it against the checksums published with it, and puts it in the panel's `bin` folder. A server that cannot reach GitHub needs the `backpack` binary copied into that folder by hand.
2. On the **exit** server, create the inbound users will use, for example VLESS on port 2096.
3. On the **entry** server, **New tunnel**, choose **BackPack**:
   - *Transport*: how the tunnel looks on the wire (`wssmux`, `tcpmux`, `quic`, `kcp`, ...). BackPack 2.1.0 adds `stealth`, the cover methods `sudoku`, `ledger`, `tide` and `chameleon`, and the HTTPS methods `vision`, `xhttp` and `native` (TCP only; the panel downloads and checks the helper programs they need). The form sorts the methods by what they are for and says what each one needs.
   - *Fallback transports*: tried in order when the main one is blocked.
   - *Inbounds*: the entry-server inbounds whose traffic leaves through the tunnel.
   - *Forwarded ports* (optional): `443=127.0.0.1:2096` opens 443 on the entry server and delivers it to port 2096 on the exit server as a raw pipe.
4. Copy the setup link and import it on the exit server.

With *Inbounds*, users keep connecting to the entry server and their traffic exits from the exit server. Dalan carries it over a loopback SOCKS relay pair, one port from 63400-64399 on each end, bound to 127.0.0.1 and protected by a password derived from the tunnel token.

With *Forwarded ports*, users connect to the entry server on port 443 and reach the inbound on the exit server; the traffic is not routed, so they get the entry server's address.

Every enabled entry tunnel is listed under **Outbounds** with its status, latency and speed test, and can be chosen in **Routing** and in a balancer.

Dalan keeps one BackPack process per tunnel, restarts it if it exits, and stops it when the tunnel is disabled or deleted. A BackPack tunnel shows **Connected** on both servers, taken from what the engine itself reports; it has no latency figure.

Some BackPack transports need root or raw packets (`pck`, `xdi`) and do not work in containers.

### A Rakhsh tunnel

1. On both servers open **Tunnels**. If a notice says the Rakhsh engine is not installed, press **Install Rakhsh** (the pinned release is `v0.2.0`, checked against the checksums published with it). A server that cannot reach GitHub can use **Download through node** or have the `rakhsh` binary copied into the panel's `bin` folder by hand.
2. On the **entry** server, **New tunnel**, choose **Rakhsh**, pick **Reverse** or **Direct**, a *carrier* and optional *forwarded ports*, then open **Advanced options**.
3. Copy the setup link and import it on the exit server. The link carries the Noise keys and the tunnel secret, so treat it like a password and never post it anywhere.

- *Carrier*: `tcp`, `tls`, `ws`, `wss`, `quic`, `quicv2`, `kcp` and the `shabdiz-udp`/`shabdiz-tcp` carriers work as normal sockets. `faketcp`, `icmp`, `spoof`, `l2tcp` and the other raw carriers forge or wrap packets: they need root on **both** servers, do not work in most containers, and need `peer_ip` (the panel makes the field required when you pick one): enter the address of the server that dials, that is the exit server in a reverse tunnel and the entry server in a direct one. The dialling end is given the listening server's address by itself, the exit end swaps `spoof_src_ip` and `spoof_peer_src`, and `bind` stays on the server where you set it.
- *Forwarded ports*: `listen=target`, for example `443=127.0.0.1:2096`; add `/udp` after the target for UDP. A bare `443` is refused. Traffic of whole inbounds uses *Inbounds* instead, as with BackPack.
- *Reverse* (default): the exit server dials the entry server. *Direct*: the entry server dials the exit server; set `l3_addr` to also get a routed layer-3 device (needs root).
- *Links*: each entry has its own carrier, address and, if wanted, settings only that link overrides (`sni`, `ws_path`, `edge_ip` and similar). Links are tried in the order given, so a blocked carrier can fall back to the next. `link_policy` chooses failover or spread.
- *Advanced options*: every setting the panel can write, grouped as Rakhsh groups them (encryption and resume, tunnel, links, pacing, raw carriers, layer 3, limits). Settings that only make sense on the entry end (`limit_*`, `quota_*`) are hidden when you edit an exit end.

A Rakhsh tunnel shows **Connected** with how many of its lanes are up (`3 of 4 lanes`) and the loss the engine measures, both read from the engine's own status socket. When no lane is up the **Down** tag shows the engine's reason on hover.

What it does not do: Dalan does not switch carriers by measured packet loss (the engine's own link policy is all there is), the engine's router sections (`rules`, `fleet`, the OpenVPN helper) are not exposed, and Dalan has not yet run Rakhsh on real servers or across a filtered link. Its own tests ran real pairs on one machine only.

### Reverse and direct

Every tunnel is labelled **Reverse** or **Direct** in the Tunnels page and in the Outbounds table.

- **Reverse** (the default): the exit server dials the entry server, so the entry server never needs to reach the exit server. It passes filtering that only blocks inbound connections, works with CDN transports (`ws`, `wss`) and carries Xray traffic.
- **Direct** (BackPack layer 3): the entry server dials the exit server and they exchange IP packets through an encrypted GRE link. It is for games and anything that needs the lowest ping, because the packets are not wrapped in a TCP stream. Choose **BackPack**, then **Direct**, then a *carrier* (`pck`, `sni`, `xdi`, and from BackPack 2.1.0 `masque` and `awg`) and the ports to forward (`27015`, or `27015=10.10.7.2:27015`, with *Accept UDP* for UDP games). The panel picks a private `/30` in `10.10.0.0/16` for the link and shows nothing about it; the two ends get mirrored addresses.

A direct tunnel needs root and `/dev/net/tun` on **both** servers, so it does not work in most containers. Its carriers are UDP, raw packets or QUIC, which a CDN does not pass: for a CDN use a reverse tunnel with `ws`/`wss`. From 0.8.0 a direct tunnel is also an Xray outbound: the entry server dials the exit's address inside the link, and the exit opens a door there that leads to its loopback relay only. It shows **Connected** when its link interface (`dl<id>`) is up; the exit server must be reachable on the tunnel's port.

### Options

**Advanced options** in the form lists every BackPack setting the panel can write, grouped as BackPack groups them: logging, limits, performance (`nodelay`, `keepalive_period`, ...), multiplexing, failover, CDN (`edge_ip` and friends, for `ws`/`wss` behind a CDN), and for direct tunnels the carrier and link-quality settings (`mtu`, `fec_data`, `fec_parity`, `bandwidth_mbps`, ...). A field left empty is not written, so the engine keeps its default. The setting travels in the setup link, and each end writes the ones that apply to its role. A few BackPack keys are not offered: the monitor page and spoofed source addresses (`spoof` carrier).

### Editing

A tunnel's settings are in the tab of its engine; clicking its name opens them. They change it without deleting it. On an entry end you can change the address, port, transport, forwarded ports, options and routed inbounds; the name, secrets, engine and mode stay. When this panel made the other end on a node, the change is sent to the node first and nothing changes if the node refuses. On an exit end only the exit outbound and the options can change; to change a shared setting of a tunnel made by pasting a link, edit the entry end and import its new link on the exit server, which then updates that end instead of failing. A tunnel that carries a node's management cannot have its address, port or transport changed.

## Forwarding engines (removed in 0.7.6)

Version 0.7.0 added six more engines: GOST, Rathole, Backhaul, Kariz, sing-box and Xray-core. They were removed in 0.7.6 because they did not work reliably; BackPack and Rakhsh are the tunnel engines. The framework that ran them stays: the kernel carriers below use it, and a later engine can be added to it.

## Kernel carriers

The **Kernel carriers** engine builds the link in the Linux kernel instead of running a proxy program: a **GRE**, **IPIP** or **VXLAN** interface between the two servers, with a private /30 link in 10.222.0.0/16 chosen from the relay port, and a TCP relay on that link carrying the forwarded ports. There is nothing to download: the panel's own binary runs it (`x-ui carrier <config>`).

It is behind the **Advanced engines** switch on the Tunnels page, because it changes the server's network. It stays visible while any carrier tunnel exists.

- Both servers need **root**, **Linux** and the `ip` command (iproute2). A tunnel is refused with that reason when they are missing, when it is made and when its link is imported.
- Fill in **Public IPv4 address of the end that dials**: the exit's address in a reverse tunnel, the entry's address in a direct one. A tunnel cannot be made without it.
- Open the protocol in the firewall of both servers: IP protocol 47 for GRE, IP protocol 4 for IPIP, and the tunnel's port (UDP) for VXLAN.
- GRE and IPIP have no encryption or authentication of their own, and many hosting networks drop them or cannot NAT them. Prefer a server with a public IPv4 address and test with **Speed test** before relying on it. A Xray relay is protected by a SOCKS login; a carrier link is not.

## C-Tunnel

The **C-Tunnel** engine runs the official, unmodified release of [C-Tunnel](https://github.com/CIAUB/C-TUNNEL) as a managed process, one per tunnel end, and adds nothing to it. Dalan installs the pinned release (checked against a fixed SHA-256) next to the panel; no C-Tunnel code is part of Dalan. Credit for the methods and the gaming tunnel belongs to its authors.

Methods (every one works in reverse and direct mode):

- **Port methods**: `tcp`, `tcpmux`, `pck`, `ws`, `wsmux`, `wss`, `wssmux`, `udp`, `udpmux`, `quic-datagram` and `game-kcp`.
- **Gaming and stealth over an interface**: `game-udp` (lowest delay), `game-fec`, `game-dup`, `game-dtls`, `wg-stealth`, `rudp-fec`, `faketcp`, `stealth-tcp` and `stealth-ws`.
- **`icmp`** hides the traffic in ping packets and has no port.

The methods that use a TUN interface take an address block from the relay port and an MTU of 1280 unless you choose another.

Settings: **Public IPv4 address of the end that dials**, **Profile** (`eco`, `turbo` or `hyper`) and the settings the chosen method reads, such as the server name and edge address of the `ws` family, or congestion control and obfuscation of `quic-datagram`. The form shows only those.

- The panel must run as **root** on Linux. Before a tunnel is made or its link imported, the panel checks root, the `ip` command and `/dev/net/tun` for the chosen method and refuses with that reason.
- Open the ports of the method in the firewall of both servers. From 0.8.0 a C-Tunnel tunnel is an Xray outbound like the others, with the speed test between the two servers. Both servers need Dalan 0.8.0; for a tunnel made with an older version, copy the setup link again and import it on the exit server. Its own status is only whether its process is running.
- The methods that need only the kernel (`6to4`, `ipip`, `gre`, `vxlan`, `eoip`, `xgre` and similar) are not offered as C-Tunnel tunnels, because Dalan needs a long-running process to supervise; the **Kernel carriers** engine already covers GRE, IPIP and VXLAN.

## Dalan Tunnel

Dalan's own engine; it is part of the panel, so nothing has to be installed. One process on each server carries all its Dalan tunnels. **Automatic** uses the best way that passes and moves to the next when it is blocked, without dropping users; you can also hold a tunnel to one way. The ways, best first:

1. **HTTPS** to the port of the server that listens.
2. **HTTPS dialled from here**, with **Connect from both servers** on: the listening server dials the other one, for a filter that stops only what comes from outside.
3. **Backup HTTPS**, on the **Backup port**.
4. **CDN**, over the **CDN address**.
5. **UDP** on ports that keep changing. It also reaches a server behind a NAT, such as a container, when both servers have 0.8.4.
6. **Raw TCP packets**, as paqet sends them: see below.
7. **Ping**. It needs root on both servers and is capped at the speed you set.

- **One port for every node.** Dalan tunnels that listen on one server can share its HTTPS port, backup port and UDP range; the secret of each tells them apart. The form suggests the shared port, shows which others are free and what holds the busy ones. **Shared by all Dalan tunnels** in the Dalan tab changes the port, domain and switches of all of them.
- **Firewall**: open the HTTPS port, the backup port, the UDP range and the TCP ports of the raw packets on the server that listens. The raw packets are read before the server's own firewall, so only a firewall of the provider can stop them. **Connect from both servers** needs the same HTTPS port open on the other server.
- **Smart** is off by default. Switch it on for a line that slows each connection down after a few megabytes: the tunnel learns the limit and changes connections before reaching it. The tunnel shows the limit it found.
- **If a tunnel goes down**, its users can move to others: put them in order in its settings. It has to be down for 10 seconds, and its users come back 30 seconds after it recovers. A backup carries a forwarded port only when it leads to the same place itself.
- **Several nodes at once**: choose them in **Add nodes**. Each gets its own tunnel, named after the node.

### Turn a way off

**Ways this tunnel may take**, in the settings of a Dalan Tunnel, has a switch for each way that is set up. HTTPS and ping have one for each direction when **Connect from both servers** is on. A way that is off is never used or tried, not when every other way is blocked and not by **Test the ways**, and the server that listens does not answer it.

- To hide a direct connection from the exit server to an Iran server, turn off **HTTPS** with "The other server connects to this one" and keep the CDN. UDP, raw TCP and ping also go straight between the two addresses, so turn them off too if nothing direct may be seen.
- The HTTPS port stays open while a CDN domain is set, because the CDN connects to it. A visitor who is not the CDN way gets an ordinary page.
- At least one way has to stay on. Both servers need Dalan 0.8.4.
- **Find the best method** and **Test ports** still make connections of their own when you press them.

### Test the ways

The tunnel tries every way by itself all the time and goes back to a better one after it has proven itself, which takes up to a minute. **Test the ways** asks for it now, from either server. Each way gets one more connection, and about 300 KB go over it in both directions, since a filter often lets the first few KB pass. A way that passes carries the users at once if it is the best one; one whose data stops is left for another. **Not set up** means the tunnel has no such way: a CDN address, a backup port and dialling from both servers are settings of the tunnel. When the tunnel has no way through at all nothing can be tested, because the other server cannot be asked. Both servers need Dalan 0.8.4.

### Raw TCP packets

[paqet](https://github.com/hanselime/paqet) gets through some filters because it sends TCP packets that belong to no connection: a filter that waits for a connection to open never sees one. The Dalan Tunnel has the same way built in, so paqet does not have to be installed. It carries reverse and direct tunnels, works from behind a NAT, needs no firewall rules and hands over to the other ways by itself. Both servers need Dalan 0.8.4, Linux and root; a container without the right to raw sockets leaves this way out and uses the others.

- The ports are the first 16 numbers of the tunnel's UDP range, over TCP. **rawPorts** sets others.
- **rawFlags** are the TCP flags: `PA` looks like data, `A` like plain answers, `mixed` is half of each. Try another when one gets through badly.
- It cannot help when no packet at all crosses the border. Then only a CDN that still reaches both servers can.

### Through a CDN

The CDN way looks like a WebSocket of an ordinary site, with the tunnel's own encryption inside, because the CDN opens the outer one. For ArvanCloud:

1. Make a subdomain that points to the server that listens, with the cloud on.
2. Let the CDN reach the server over HTTPS on the tunnel's HTTPS port, and turn WebSocket on.
3. Write the subdomain in **CDN address**. Add a port (`t.example.ir:8443`) only when visitors use another one than 443; the CDN decides which ports it answers on.

A CDN has many servers, and while the internet is cut some of them may not reach yours. The tunnel tries all addresses the domain leads to, one after the other, and stays with one that works. **cdnAddresses** adds IP addresses of the CDN to try first.

**Services → CDN scanner** finds such addresses. Open it on the panel of the server that connects the tunnel (the one abroad for a reverse tunnel; a main panel can also scan from its nodes), pick the CDN the domain is on and the tunnel, and start. An address counts only when it leads to the other end of the tunnel, and the best have to carry 64 KB each way too. **Use the best** then writes up to eight of them, from different ranges, to that server. They stay there when the other server changes its settings, unless it names addresses itself. All of ArvanCloud's addresses are tried; of Cloudflare's 1.5 million one out of every 256, and more where that one works. On Cloudflare every address leads to the same place, so another one helps only when the first is blocked.

The CDN sees that a lot of traffic goes to this domain and bills it, so the tunnel uses this way only while no direct HTTPS way works. Whether the terms of a CDN allow it is for you to check.

### What a filter of January 2027 was seen to do

An outside report ([filternet](https://github.com/v7lthronyx1/filternet), one Iranian data centre, not checked by us) found that connections over IPv4 open and freeze after about 1.2 KB, most UDP is lost, and IPv6 and ping pass. What that means here:

- A connection that opens proves nothing. **Test the ways** and the CDN scanner send real data.
- When both servers have IPv6, give the tunnel the IPv6 address of the server that listens, or a domain with an AAAA record. HTTPS then goes over IPv6; UDP, raw TCP and ping use IPv4 only.
- Ping is a way of the tunnel. When it is slow or draws attention, lower **pingMbit**.
- On Cloudflare the same report saw the filter judge the domain, not the address: then no scan helps, and another domain or ArvanCloud may.
- With `net.ipv4.tcp_mtu_probing = 1`, which some tuning scripts set, Linux shrinks the packets of a frozen connection to 48 bytes. `sysctl net.ipv4.tcp_mtu_probing` shows it; 0 turns it off. Dalan does not set it.

### When a tunnel does not connect

Open the tunnel: under its name stands why each way is closed, as far as that server knows. The server that dials knows most, so look there too.

- **Connections to port … began but never finished**: a CDN or the other server knocks, but what this server answers does not get back. The way to that place is cut; try other **cdnAddresses**.
- **The CDN answers, but it gets no answer from the server behind it**: the same seen from the other side, or the domain leads to another address or port.
- **This tunnel has no CDN domain**: during a cut of the international internet that is often the only way left. Set it, copy the setup link again and import it on the other server. An edit is refused while a node cannot be reached, because both ends have to change together.

## Master DNS

For days when nothing but DNS leaves the country. The page **Master DNS** in the left menu carries users inside ordinary DNS
queries, with two engines side by side: MasterDNS (fast while resolvers are open) and VayDNS (better on slow or limited ones,
and it still passes where TXT records are blocked). Both are part of Dalan, so there is nothing to install. It is slow, about
enough for messages and light pages, and carries no UDP: calls and games do not pass.

1. You need a domain and a server abroad (Dalan 0.8.3 or newer) whose port 53, UDP and TCP, is free and open in its firewall.
2. On the main panel open Master DNS, choose the server abroad and give its public IP.
3. With the domain on Cloudflare, save an API token that has **DNS Write** and **Zone Read** for that one domain and press
   **Set up in Cloudflare**. Dalan makes the records `n` (A), `m` and `v` (NS), marks them as its own and never changes one that
   somebody else made. Without Cloudflare, make the tunnel first and then add the records it shows at your DNS provider.
4. Switch on the inbounds that should leave there, always or only while their usual tunnel is down. The tunnel is also an
   outbound (`tunnel-<name>`) for Routing and balancers, and can open a SOCKS door with a password on this server's loopback.
   Xray takes such a change within half a minute.

**Resolvers.** Dalan tests a built-in list of about 1,260 from the entry server and uses the best 32. On the tab
**Scanner** you can drop your own file (lines, CSV, JSON or networks such as `10.0.0.0/24`, any number of addresses) and pick a
pace: careful, normal or fast, 200, 1,000 or 3,000 addresses a second. The page shows the percent done and left, the time left,
each step and the best so far; the scan runs on the server, so the page can be closed. **Pause** holds it, **Use what it found**
ends the search early and **Stop** drops it. Every address has to prove that it reaches your server abroad; the best 64 are
then kept, in place of those of the last scan. The tab **Resolvers** shows all that are in use.
**Use only my own** leaves the built-in list out.

Make the tunnel before you need it: new records and the setup of the server abroad need a working connection. Everything on
the page except the domain can be changed while the server abroad cannot be reached.

The token is stored encrypted on the main panel only and can be forgotten at any time; the tunnel goes on without it.

## Direct download

The switch **Direct download** on a tunnel's card makes one inbound on the server abroad. Users upload through the tunnel and download straight from that server, so the download uses none of the Iran server's traffic.

1. Turn the switch on. Type the remark, port, clients, total flow and duration, or leave them as they are. Dalan fills in the rest.
2. Dalan makes the inbound, sends its port through the tunnel and tests it both ways from this server. Clients get the config only after both answer.
3. When the test fails, the card says what to do, and Dalan keeps trying by itself.

- The port must be open on the server abroad. Users see that server's address.
- The tunnel reconnects once when the port changes.
- It shows only on a tunnel that ends on a node of this panel and can forward ports.
- Turning it off, or deleting the tunnel, removes the inbound.

## Connection test

**Connection test** on the Tunnels page finds which methods get through between two servers, and how good each one is, before you make a tunnel. It asks which engine to test: **BackPack**, **Rakhsh** or **C-Tunnel** (before 0.8.1 it tested C-Tunnel only). For every method it builds a real tunnel with that engine, measures through it, removes it and goes on to the next. It changes none of your tunnels.

1. On the **entry server** open **Connection test**, choose the engine, type this server's public IPv4 address and press **Make the test link**. The link works for 30 minutes.
2. On the **exit server** open **Connection test → Exit server** and paste the link. Choose one direction or both, and some methods or all of them, then press **Run the test**.

Both servers show the same table, filled in method by method: ping and jitter, packet loss, download and upload. The fastest method is marked **Best**; a method that failed says why, with the engine's own words under **Technical details**.

- Both servers need Dalan 0.8.1 and the chosen engine installed. The panel must run as root for the methods that use raw packets or a TUN interface.
- Three ports, the one in the form (7711 unless you change it) and the two after it, must be open over TCP and UDP. Between networks with a strict firewall, protocols without ports (ICMP, GRE and the like) must be allowed too for their methods to pass.
- Measuring speed fills the line for about 10 seconds per method, so a full test takes around ten minutes and uses a lot of data; the form shows the estimate. Turn **Measure speed too** off to see only what connects, with ping and loss.
- A dash under loss means the method sends lost packets again by itself, so there is no loss to show.
- Methods that work only between IPv6 addresses are skipped.
- One link and one test at a time per panel, and a panel cannot be both ends.

## Status

The Tunnels page shows the state each engine reports for every enabled tunnel, on both servers: **Connected** (BackPack has no latency figure; Rakhsh shows how many lanes are up) or **Down**, with the engine's reason on hover. A node's management tunnel is not tested on its own; its state is the node's status in the node list.

## Speed test

The speed test button (the lightning bolt) on a tunnel's row measures the tunnel itself: ping, jitter, ping under load, download and upload between this server and the exit server, through the tunnel. Nothing goes to speedtest.net and the exit server needs no internet access for it. The window says what the test is doing, can stop it, and lists the last 20 results of that tunnel. **Test all** measures every tunnel that can be tested, one after another. The same button is in Outbounds.

How it works: every exit end of a tunnel answers speed tests on a loopback port of its own (the tunnel's relay port plus 1000, in 64400-65399). The entry end sends and receives bytes there through the relay, so the numbers are what the tunnel carries. The upload is what the exit server says it received, not what this server managed to send into a buffer; an exit server older than 0.8.1 cannot say that, and is measured the old way.

- **Tunnels made with a reverse tag** (VLESS reverse configs) have the same test from 0.8.1, on the server that holds the portal. Both servers need Dalan 0.8.1, because the exit server's panel is what answers.
- An exit end, a paused tunnel, a management tunnel and a Rakhsh `shabdiz` tunnel (one UDP port and nothing else) cannot be tested; the window says which of these it is.
- A tunnel that was just made is not ready on the exit end at once (its Xray picks up the relay on its next restart pass, up to 30 seconds), so the test keeps trying for 45 seconds before it reports that nothing answers.
- One test runs at a time on a panel. Others wait in line.
- When a test fails halfway, what was already measured is kept, and the window says what went wrong and what to do.
- **Server speed test** on the Tunnels page measures this server against speedtest.net and does not go through any tunnel.

## Nodes that dial in

A server abroad that the main panel cannot reach can still be one of its nodes: the node opens a tunnel to the main panel and is managed through it. The main panel never opens a connection toward the node.

Both servers need Dalan.

1. On the main panel open **Nodes → Add node with a command**.

   | Field | What to enter |
   |---|---|
   | Node name | Short, lower-case: `de1` |
   | This panel's address | The panel as the new node can reach it, with its path: `https://panel.example.com:2053/secret/` |
   | Address | This server's public IP or domain, as the node will dial the tunnel |
   | Port | A free port on this server for this node's tunnel; open it in the firewall |
   | Engine | BackPack (default) or Rakhsh |
   | Transport | `wssmux` for BackPack, `wss` for Rakhsh unless you pick another |

   **How should it connect?** A new tunnel for this node (the default) makes an entry tunnel named after the node, on its own port. Its management rides on that tunnel as a loopback forward to the node's panel port, so one port serves both, and the tunnel can be picked as an exit in Outbounds, Routing and the inbound form as soon as the node has joined. Deleting that tunnel removes the node's end of it too; it cannot be deleted while the node exists.

   Instead you can pick an existing entry tunnel (the one users ride is marked). The node is then managed over that tunnel, with the same engine, address, port and disguise and nothing new to open; the node must already have its end of that tunnel. A tunnel that carries a node cannot be deleted until that node is removed; if it goes down, the node's management goes down with it.

2. Press **Create command** and copy the command. It is shown once, works once and expires after 30 minutes.
3. On the node, run it:

   ```bash
   dalan enrol 'dalan://enrol/...'
   ```

   The node starts its tunnel and appears online in the main panel's node list within a minute.

What to know:

- The node is listed with the address `127.0.0.1` and a port between 61000 and 61999. That port exists only on the main panel's loopback and leads through the tunnel to the node's panel.
- On the node, whatever arrives through this tunnel can reach the node's own panel port and nothing else.
- On a server without Dalan, run the second command of the dialog (`XUI_ENROL='dalan://enrol/…' bash <(curl -Ls …/install.sh)`): it installs Dalan and then joins this panel. If joining fails the install still finishes, and `x-ui enrol '<link>'` can be run again until the command expires.
- The enrolment itself needs the main panel's web port to be reachable from the node, once. Afterwards only the tunnel port is used. The exchange is encrypted with a key inside the command, so it is safe even when the panel is served over plain HTTP.
- The command gives the main panel an API token of the node. Treat the command like a password until it is used.
- A node with its own tunnel needs its own tunnel port on the main panel; a node carried by an existing tunnel needs none.
- Deleting the node in the main panel closes its tunnel there. On the node, the tunnel `node-<name>` stays until it is deleted in the node's Tunnels page or the node joins another main panel.
- Running `dalan enrol` again with a new command moves the node to that main panel; the earlier panel's token stops working.
- If the node's panel is set to listen on one specific IP, clear that setting first: the tunnel delivers to `127.0.0.1`.
- A waiting enrolment can be cancelled in the same dialog.
- **A server without a shell** (a git-only host such as Orbit) cannot run `dalan enrol`. Open its own panel, go to Nodes, press **Join a main panel** and paste the command, or only the `dalan://enrol/` link, from the main panel. The panel does what `dalan enrol` does. It needs the BackPack or Rakhsh binary of the tunnel, so install the engines first (Tunnels page, or `x-ui install-engines`); the launcher in `dalan.orbit` does that on its first start.

## Making both ends from one panel

In **Tunnels → New tunnel**, **Create the other end on a node** picks one of the panel's nodes. The panel stores its entry end, then asks the node (through the management channel) to store the dialling end, so nothing is copied or pasted. If the node cannot take its end, nothing is left behind. Deleting the tunnel removes both ends; when the node cannot be reached, the panel offers to remove only its own end.

## Which port passes: Test ports

In **Tunnels → New tunnel**, after choosing a node under **Create the other end on a node** and typing this server's address, **Test ports** tries 443, 8443, 2053, 2083, 2087, 2096, 8080 and 80. This server listens on each port, the node dials it from abroad, and a port counts as open only when the connection really arrived here. Click an open port to use it. A port this server already uses is reported as such. The node needs this Dalan version; the test checks TCP only, not whether a disguise survives deep inspection.

## Spare tunnels

Tunnel pools were removed in 0.8.0. A balancer does the same job for any outbound: in **Routing → Balancers**, pick two or more `tunnel-<name>` outbounds and the inbounds that should use them. If an older version had a pool, its inbounds now leave through the tunnel that was carrying them.

## Reverse tunnels made with a config

A reverse tunnel you build yourself from a VLESS config is found by its *reverse tag* and listed with the other tunnels, in **Outbounds** and in the tab **Reverse tags**. The panel asks the running Xray whether the other server is connected.

In its tab you can rename the tag (everything on this server that uses it follows: rules, balancers, the connection of the panel and of nodes), pause it, choose the inbounds that leave through it and copy the config for the other server, which goes under Outbound there as JSON. **New reverse tag** makes a VLESS client with the tag on an inbound you choose. Everything else is changed in the config itself, and it is deleted there.

A reverse tag is a way out like any tunnel. From 0.8.4 it stands in the group **Tunnels** in every list that asks for one: **Settings > General > Panel Traffic Outbound**, the connection outbound of a node, MTProto, engine and geodata downloads, the proxy of another outbound and the exit outbound of a tunnel. Only tags whose client is on an inbound of this server and is switched on are offered. While the other server is not connected, this traffic waits instead of going out directly.

## Certificates of a tunnel

A method that presents a TLS certificate can use one from the **Certificates** page. The entry end reads it from this panel; when it is renewed the engine restarts with the new one. Choosing one also fills in the name the exit server checks. The certificate and its key are never put in the setup link and never sent to a node. Without one, the two ends use a private certificate derived from the tunnel's secret.

## Traffic per tunnel

The **Traffic** column of an entry tunnel shows what has passed through it, up and down, since Xray last started. The panel switches Xray's outbound statistics on for the generated config by itself; nothing needs changing in the Xray settings. Raw forwarded ports are not counted; the column shows what the tunnel's outbound carried.

## Installing and updating the engines

On the Tunnels page, **Install BackPack**, **Install Rakhsh** and each engine's **Update engine** fetch the newest release of that engine (**Install** the one this Dalan version pins: BackPack 2.1.0, Rakhsh 0.2.0). The page shows one bar per engine that a tunnel on it uses. The release is checked against the checksums published with it before it replaces the engine, and the engine it replaces is kept. After an update, tunnels that were connected must reconnect within about 75 seconds; if they do not, the earlier engine is put back and the update fails with that reason.

## Starting and stopping an engine

**System tools** has a start, stop and restart button for each of C-Tunnel, Rakhsh and BackPack, and the confirmation names how many tunnels run on that engine. A **stop** ends every process of the engine and lasts until the next **start** or the next change to a stored tunnel, which reconciles every engine again. A **restart** replaces every process, so connections drop for a moment. Xray's own restart and core controls are in the same place.

## Download route

Every install and update button on this server (Tunnels, and the Tor window) has a **Download route** menu beside it. It decides how the release travels from the release server to this panel:

- **As the panel is set** (default): through the panel's own outbound setting, direct when none is set.
- **Direct from this server**: no proxy, whatever the panel setting says.
- **An outbound of the panel**: any outbound of the running Xray, listed by its tag. Tunnels (`tunnel-<name>`) and Tor exits (`tor-<cc>`) are in the list, so a server in Iran can download through a tunnel to a server abroad. The panel starts a short-lived copy of that outbound for the download and stops it afterwards.
- **A proxy address or share link**: type `socks5://host:port` or `http://host:port`, or paste a `vless://`, `vmess://`, `trojan://` or `ss://` link. A share link runs in a short-lived core for the download only; it is not saved anywhere.

The install button waits until a link is typed. **Download through node** (Tunnels only) is a separate way and hides the menu, because the node downloads as its own panel is set.

The fresh-install step `x-ui install-engines` reads the environment variable `XUI_ENGINE_PROXY` (a proxy address or share link) for a server that cannot reach GitHub: `XUI_ENGINE_PROXY=socks5://127.0.0.1:1080 x-ui install-engines`.

A temporary core needs Xray to be installed on the panel server; an outbound that is only in the saved template is used when Xray is not running.

A server in Iran usually cannot reach GitHub. Pick **Download through node** (or a route above) first: the node abroad downloads the release and sends it to this panel through the management tunnel in 512 KiB parts, so nothing depends on GitHub being reachable from here. The node needs this Dalan version. The checksums come from the same node, so this protects against a damaged download, not against a node that is itself compromised.

## Engine output

Everything a BackPack or Rakhsh process prints goes to the panel log as `BackPack <tunnel>: ...` or `Rakhsh <tunnel>: ...`; when it exits, the last lines are repeated with the restart notice.

## Not built yet

- Loss-aware switching between carriers or tunnels (planned for a later version).
- Rakhsh's router sections.
- A direct tunnel through a CDN (not possible with a layer-3 link).
- BackPack's `spoof` carrier.
- C-Tunnel's failover over several addresses, its MikroTik kernel methods and its built-in proxy.
- One shared port for the management tunnels of all nodes.

## Upgrading from a version with Xray tunnels

Version 0.6.0 removes the Xray tunnel engine. On the first start after the upgrade Dalan deletes every Xray tunnel, the management tunnels that rode on them and their places in spare pools; traffic that went through them stops until you make a BackPack or Rakhsh tunnel. A node that joined through an Xray tunnel stays in the node list with a notice, **must be enrolled again**. Press **Enrol again**, run the new command on the node, and the same node record (its inbounds and history) is pointed at the new tunnel. The node's engine binary has to be installed first (`x-ui install-engines`).

## Upgrading to 0.7.6

Version 0.7.6 removes the six forwarding engines and **Compare methods**. On the first start after the upgrade Dalan deletes every GOST, Rathole, Backhaul, Kariz, sing-box and Xray-core tunnel, the management tunnels that rode on them and their places in spare pools, and marks a node that joined through one as **must be enrolled again**, as in the upgrade above. Make a BackPack or Rakhsh tunnel in their place. Tunnels named `dalan-bench-*` that an older version left behind are not touched; delete them by hand.

## Upgrading to 0.7.7

Version 0.7.7 adds the C-Tunnel engine and the connection test. Nothing is removed and no existing tunnel changes. The Speed test card shows overall progress, a live trace of the rate and the change since the last test.

## Upgrading to 0.7.8

Version 0.7.8 changes where things are: the Speed test card is on the Tunnels page, **Install another engine** is gone, **How traffic flows** became the traffic map on the dashboard, and the engine controls are in **System tools**. Nothing is removed from tunnels and no existing tunnel changes.

## Upgrading to 0.8.0

Update **both** servers. Version 0.8.0 removes tunnel pools and the dashboard's traffic map, and moves balancers from the Xray settings to **Routing**. Existing tunnels keep working. To use a C-Tunnel or direct tunnel that an older version made as an outbound, copy its setup link again on the entry server and import it on the exit server.

## Upgrading to 0.8.3

Update **both** servers. No tunnel has to be made again, and a server with 0.8.2 still connects. The backup port, connecting from both servers and the CDN address need 0.8.3 on both; an older node refuses a tunnel that uses them.

## Upgrading to 0.8.4

Update **both** servers. No tunnel has to be made again, and a server with 0.8.3 still connects. Raw TCP packets, UDP to a server behind a NAT and **Test the ways** need 0.8.4 on both. A node with 0.8.3 refuses a tunnel whose `raw`, `rawPorts`, `rawFlags` or `cdnAddresses` was changed, or that has a way turned off which 0.8.3 cannot turn off.

## Upgrading to 0.8.1

Update **both** servers: the new connection test and the speed test of reverse-tag tunnels need 0.8.1 on both, and the upload figure is exact only then. No tunnel changes and nothing has to be made again. A connection test link from an older version does not work any more; make a new one.

## Upgrading to 0.8.2

Update **both** servers. A tunnel carries the UDP of users (games, calls, DNS) once both ends run 0.8.2; it switches by itself within a minute and its open connections reconnect once. QUIC on port 443 is turned away, so browsers use TCP. The Dalan Tunnel, direct download and the ping of match servers through a tunnel need 0.8.2 on both. No tunnel changes and nothing has to be made again.
