# Dalan 0.7.8 — release notes

Groups that keep their inbounds, a live connection test, a traffic map on the dashboard, and engine controls in System tools.

## Added

- **Group inbounds.** A group now has a list of inbounds (**Group inbounds…** in the group's menu). Saving a new list puts every client of the group on the inbounds that joined it and takes them off the ones that left it. Before anything changes the panel shows the clients each inbound would be added to or removed from, and waits for **Apply**. A client that is created in a group, edited into it, bulk-created in it or added with **Add clients…** gets the group's inbounds automatically; a client that keeps its group is left alone, so an inbound you detached by hand stays detached. The list is stored only when every change applied, so a failed save can be repeated. Routes: `POST /panel/api/clients/groups/inboundsPreview` and `POST /panel/api/clients/groups/setInbounds`; `GET /panel/api/clients/groups` returns each group's `inboundIds`.
- **Traffic map** on the dashboard (replaces the **How traffic flows** card there; hidden on phones). Clients sit left of this server, with lines through the inbounds; each tunnel shows its ping, whether it is reverse or direct, its name and its engine, and each node its flag and ping.
- **Join a main panel** on the Nodes page. Paste the command the main panel showed under **Add node with a command**, or just its `dalan://enrol/` link, and this server becomes a node of that panel, exactly as `dalan enrol` does. It is for servers with no shell, such as a git-only host. The route is `POST /panel/api/enrolments/join`; the link works once and expires 30 minutes after the main panel made it.
- **Start, stop and restart** for C-Tunnel, Rakhsh and BackPack, in **System tools**. A stop lasts until the next start or the next change to a stored tunnel; the confirmation names how many tunnels the engine runs. Route: `POST /panel/api/tunnels/engine/control`.
- **CPU, memory and disk numbers** on the dashboard: CPU cores and threads, memory used of total, disk used of total.

## Changed

- **The connection test shows its stages live,** one table row per method as C-Tunnel finishes it, and its result opens in a wider dialog.
- **The Speed test card is on the Tunnels page,** not the dashboard, and **Install another engine** is gone from it.
- **Xray's restart and core controls moved to System tools.**

## Fixed

- **Saving settings failed** with "request body failed validation" on a panel whose traffic reset day had never been set: the settings form dropped `trafficResetDay`, `trafficCapGB`, `tgBotProxy` and `warpUpdateInterval`, so every save sent them as absent. The error toast now lists the fields the server refused.

## Upgrading

Adds a column to the client groups table; the first start migrates it and no group changes. A group's inbound list starts empty, so nothing is attached or detached until you save one.

## Limits

- The tunnel engine (BackPack or Rakhsh) must already be installed on a server that joins a main panel, and the main panel's web address in the command must be reachable from it.
- A group's inbound list holds inbounds that take many clients; the others are not offered. An inbound that is deleted drops out of the list by itself.
