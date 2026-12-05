# Dalan 0.7.9 — release notes

Fixes from a full test of 0.7.8 on two real servers: about 150 tunnels across every engine, mode and transport, with real traffic through each.

## Fixed

- **Every C-Tunnel tunnel and every Tor exit failed to start.** The panel's bin folder was a relative path, and engines run in their own folders, so C-Tunnel's kernel helper ("no such file or directory") and Tor's libraries were looked up in the wrong place. The bin folder is now absolute.
- **Raw-packet methods failed** (BackPack pck and sni, Rakhsh l2tcp, C-Tunnel pck, faketcp, icmp, the game and stealth methods) with "address family not supported by protocol": the systemd unit did not allow AF_PACKET. It does now, and the C-Tunnel connection test no longer reports those methods as blocked.
- **BackPack did not install on a fresh server.** The pinned v1.9.0 was never published. Dalan now pins v2.0.0. BackPack 2 removed the udp and quic carriers of a direct tunnel, so the form offers pck, sni and xdi, and stored direct tunnels on udp or quic move to pck on both ends.
- **Tor could not be installed**: the Tor Project had removed the pinned 16.0.1. The pin is 16.0.3, and once a pinned bundle is gone the panel installs the newest stable one. The Tor card no longer offers an older bundle as an update.
- **C-Tunnel was not installed by the installer**, and a missing engine was reported without the reason. Both fixed.
- **`dalan enrol` said "joined" while the node's tunnel engine was missing.** Joining now installs the engine, and says plainly when it cannot.
- **Rakhsh shabdiz carriers restarted forever.** A shabdiz tunnel now carries exactly one UDP forward on both ends and no Xray relay; anything else is refused when it is created.
- **C-Tunnel interface methods stalled on large transfers** (MTU 1380 over paths that carry about 1330). The MTU defaults to 1280 and can be chosen per tunnel.
- **The tunnel speed test never answered** for BackPack and Rakhsh: the exit's direct outbound blocks private addresses, which included its own speed-test responder.
- **Engine start/stop/restart showed "The engine could not be controlled" after it worked.**
- **The panel showed 3.11.0** (the 3x-ui version it is built on) instead of Dalan's, and node cards said "Update available" even right after updating. The status, node heartbeat, `x-ui -v` and the UI now use Dalan's version.
- **Fonts never loaded** under the panel's secret path, so the Persian font was missing.
- **Nodes had no flag**: the country a node chose in its own setup now reaches the main panel.
- **C-Tunnel tunnels were listed as Xray outbounds** although they carry forwarded ports only.
- **The Logs page showed terminal colour codes** from BackPack.
- **The connection test repeated each method five to ten times while running**; its live table now updates in place.
- **Traffic map**: each node is drawn once, management tunnels are left out, clients attached from the Clients page are counted, engines have their names, an unmeasured ping shows nothing and this server shows its flag. The Tunnels card no longer probes management tunnels (which filled the log) or labels C-Tunnel as BackPack.
- **Texts**: "Create tunnel" after creating one, "last seen just now ago", "1 tunnels", the raw `tunnels.blurb.ctunnel` key, the add-to-group text, and mixed Persian spellings of tunnel.
- **`install.sh v0.7.8` was refused** with 3x-ui's "at least v2.3.5".

## Changed

- The dashboard's engine controls show whether each engine is running, stopped, idle or not installed, and are disabled for a missing engine.
- A tunnel made on a node fills in the dialling server's address (Rakhsh peer_ip, C-Tunnel dialerIp) when the form leaves it empty.
- The new-tunnel and add-node forms start on this server's saved public address and a port no tunnel uses yet; a new Rakhsh tunnel starts on wss.

## Upgrading

The update installs the new systemd unit with AF_PACKET. Nodes table gains a dalan_version column (automatic). Direct BackPack tunnels on udp or quic move to pck on both servers.
