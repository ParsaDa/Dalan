# Dalan 0.8.4 — release notes

## New

- **Raw TCP packets, a new way of the Dalan Tunnel** that works like paqet: the packets belong to no connection, so a filter that waits for one to open sees none. It is on by itself after HTTPS, the CDN and UDP, and can also be chosen alone. It needs no download and no firewall rules, and works in reverse and direct tunnels and behind a NAT. Both servers need 0.8.4 and root.
- **The CDN way tries every server of the CDN** the domain leads to and stays with one that works, and **cdnAddresses** takes IP addresses to try first. Until now one server of the CDN that could not reach yours could keep a tunnel from connecting.
- **A CDN scanner in Services**, for ArvanCloud and Cloudflare. It tries the ranges the CDN publishes, or your own, and shows the addresses and ranges that work. For a Dalan Tunnel an address counts only when it leads to the other end of that tunnel, and **Use the best** has the tunnel try those first. The best are tried with data as well, because the filtering of January 2027 lets a connection open and freezes it after about 1 KB. The scan runs on the server that connects the tunnel. When that is another server whose panel you cannot reach from here, scan in its own panel. With 0.8.3 on the listening server the addresses are found too, but without the test with data. A node needs 0.8.4. It looks like the scanner of Master DNS: a live map of the list, percent done, time left and every step, and it can be paused, ended early or stopped.
- **Every way of a Dalan Tunnel can be turned off**, each direction by itself: for example the direct HTTPS connection of the other server to this one, when it could give a server away. A way that is off is never used or tried, not when the others are blocked and not by Test the ways, and the listening server does not answer it. Both servers need 0.8.4.
- **A Dalan Tunnel that is down says why**, way by way: what the other side answered, connections that begin but never finish, or that no CDN domain is set.
- **Reverse tags count as tunnels wherever a way out is chosen**: the panel's own connection, the connection to each node, MTProto, the download of engines and geodata, a proxy in front of an outbound and the exit of a tunnel. They stand in the group **Tunnels** with the others. Rules a main panel shares with a node may name them too. The card of a node names the way its connection takes.
- **A renamed reverse tag is followed everywhere**, wherever it is renamed: in rules, balancers, the panel's and the nodes' connections and the other places above.
- **Test the ways**, a button on every Dalan Tunnel: HTTPS, HTTPS dialled by the other server, the backup port, the CDN, UDP, raw TCP and ping are tried again at both servers, and each says whether it works, where its data stops or why it does not connect. A way that is not set up says so and leads to the settings. Users stay connected; the tunnel moves to the best way that passes and leaves one whose data stops. Both servers need 0.8.4.
- **Master DNS has a new page**: a live picture of the traffic between both servers, and tabs for Overview, Scanner, Resolvers and Domain. Its new texts are in English and Persian; the other languages show them in English for now.
- **The resolver scanner takes a list of any size** (the limit of 100,000 is gone). It shows percent done and left, time left, each step and the best so far, at a careful, normal or fast pace, and can be paused, ended early or stopped. It runs on the server, so the page can be closed.

## Fixed

- UDP of the Dalan Tunnel never connected when the server that dials is behind a NAT, as in a container.
- With **Connect from both servers** and no address typed, the other server's address is learned over UDP, raw TCP and ping too, no longer over HTTPS only.
- A BackPack tunnel that reconnects again and again, or whose engine stopped, was called connected by the API.
- The reason a tunnel is down was hidden after two failed checks.
- A new Dalan Tunnel starts with the CDN domain of any tunnel on the same port, also when the first one has none.
- The sign-in page showed a square frame and a scrollbar around its door of light since 0.8.3.
- A node whose connection was set to go through a tunnel or outbound was reached directly when the panel first called it before Xray was ready, and stayed so. A reverse tag was always ignored there.
- The port 443 (or 80 for http) is no longer part of the address the panel asks a node for, so a node behind a proxy that refuses `name:443` does not answer 503 any more.
- When a proxy in front of a node sends its own error page, the panel says so in one line instead of showing the page.

## Good to know

- No way helps while nothing at all crosses the border. Then a tunnel connects only through a CDN that still reaches both servers.
- The switches of the ways hold for the tunnel itself. **Find the best method** and **Test ports** still open connections of their own between the two servers when you press them, so leave those alone when a direct connection is what you want to avoid.
- While the other server of a reverse tag is not connected, whatever is set to leave through it waits and does not go out directly. A node reached this way shows as offline until then.
- A reverse tag that is paused or deleted is no way out any more: like with any removed outbound, the panel and nodes that were set to it connect directly.
