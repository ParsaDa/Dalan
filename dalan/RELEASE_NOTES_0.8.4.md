# Dalan 0.8.4 — release notes (draft)

## New

- **Reverse tags count as tunnels wherever a way out is chosen**: the panel's own connection, the connection to each node, MTProto, the download of engines and geodata, a proxy in front of an outbound and the exit of a tunnel. They stand in the group **Tunnels** with the others. Rules a main panel shares with a node may name them too. The card of a node names the way its connection takes.
- **A renamed reverse tag is followed everywhere**, wherever it is renamed: in rules, balancers, the panel's and the nodes' connections and the other places above.
- **Test the ways**, a button on every Dalan Tunnel: HTTPS, HTTPS dialled by the other server, the backup port, the CDN, UDP and ping are tried again at both servers, and each says whether it works, where its data stops or why it does not connect. A way that is not set up says so and leads to the settings. Users stay connected; the tunnel moves to the best way that passes and leaves one whose data stops. Both servers need 0.8.4.
- **Master DNS has a new page**: a live picture of the traffic between both servers, and tabs for Overview, Scanner, Resolvers and Domain. Its new texts are in English and Persian; the other languages show them in English for now.
- **The resolver scanner takes a list of any size** (the limit of 100,000 is gone). It shows percent done and left, time left, each step and the best so far, at a careful, normal or fast pace, and can be paused, ended early or stopped. It runs on the server, so the page can be closed.

## Fixed

- The sign-in page showed a square frame and a scrollbar around its door of light since 0.8.3.

- A node whose connection was set to go through a tunnel or outbound was reached directly when the panel first called it before Xray was ready, and stayed so. A reverse tag was always ignored there.
- The port 443 (or 80 for http) is no longer part of the address the panel asks a node for, so a node behind a proxy that refuses `name:443` does not answer 503 any more.
- When a proxy in front of a node sends its own error page, the panel says so in one line instead of showing the page.

## Good to know

- While the other server of a reverse tag is not connected, whatever is set to leave through it waits and does not go out directly. A node reached this way shows as offline until then.
- A reverse tag that is paused or deleted is no way out any more: like with any removed outbound, the panel and nodes that were set to it connect directly.
