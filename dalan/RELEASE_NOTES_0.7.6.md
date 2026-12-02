# Dalan 0.7.6 — release notes

Two tunnel engines, a clearer speed test, and a port checker.

## Removed

- **The six extra tunnel engines (GOST, Rathole, Backhaul, Kariz, sing-box, Xray-core) and Compare methods.** They did not work reliably. BackPack and Rakhsh are the tunnel engines; kernel carriers (GRE, IPIP, VXLAN) stay behind **Advanced engines**. On the first start after the upgrade every tunnel of a removed engine is deleted, with the management tunnels that rode on it and its places in spare pools, and a node that joined through one is marked **must be enrolled again** (press **Enrol again** and run the new command on the node). Tunnels named `dalan-bench-*` left by an older Compare run are not touched; delete them by hand.

## Added

- **Port checker** on the Inbounds page. It checks the ports Cloudflare proxies (HTTP 80, 8080, 8880, 2052, 2082, 2086, 2095; HTTPS 443, 2053, 2083, 2087, 2096, 8443) on this server and says which are free, which an inbound, the panel or the subscription server holds, and which another program holds (its name and pid; the pid needs the panel to run as root). A port an inbound reserves but nothing listens on is shown as **Reserved**. Inbounds placed on a node are not covered. The route is `GET /panel/api/server/portCheck`.

## Changed

- **The dashboard's Connected nodes section is above Alerts.**
- **The speed test shows what it is doing.** A list of stages (finding servers, choosing one, ping, download, upload) marks the current one and the finished ones; the chosen server and its distance appear as soon as it is known, the ping when it is measured, and the download result stays on screen while the upload runs.
- **The speed under a client's usage no longer moves the row.** In the Clients table the live upload and download rates are now in the Online column, in a fixed-width cell, so rows keep their height while a client is in use.
