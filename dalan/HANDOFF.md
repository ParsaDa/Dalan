# Dalan — handoff

Written 2026-11-15, updated 2026-11-19 for 0.5.3, for whoever continues this work (a person or a coding agent). Read this first, then `CLAUDE.md` (upstream's rules, all still binding), `dalan/UPSTREAM.md`, `dalan/TUNNELS.md` and `dalan/TOR.md`.

## What Dalan is

A fork of [3x-ui](https://github.com/MHSanaei/3x-ui) (`ParsaDa/dalan`, GPL-3.0, open source) that adds managed tunnels between servers. Owner: Parsa (`ParsaDa`). He works in Persian; write to him in Persian, plainly, without assuming deep Go knowledge.

Why it exists: during internet shutdowns in Iran only connections opened from outside toward Iran survive. Existing panels do not manage tunnels, so operators wire them by hand with separate scripts on both servers.

## Decisions already made (do not reopen without the owner)

| Decision | By |
|---|---|
| Fork 3x-ui and build tunnels into it, rather than a separate panel or a rewrite | owner |
| Users always connect to the Iran server; traffic exits from servers abroad | owner |
| **The main panel runs on the Iran server.** Servers abroad are nodes and must dial in | owner |
| Tunnels are reverse by default (exit server dials the entry server); direct tunnels also wanted | owner |
| Name: Dalan. Terminal command `dalan` (alias of `x-ui`) | owner |
| Two engines for tunnels: BackPack and Rakhsh (Rakhsh added in 0.5.0). The Xray VLESS-reverse engine of 0.1-0.5 was removed in 0.6.0 The six forwarding engines of 0.7.0 (GOST, Rathole, Backhaul, Kariz, sing-box, Xray-core) and Compare methods were removed in 0.7.6; the framework and the kernel carriers stay | owner |
| A node chosen by the operator is a backup server: encrypted data store only, no automatic takeover | owner |
| UI redesign comes after tunnels work, and starts with a brainstorm with the owner | owner |
| Internal names stay unchanged (Go module path, `x-ui` binary, `/etc/x-ui`, `XUI_*`, unit names) so upstream keeps merging | Claude, accepted |
| Dalan's own version (`internal/config/dalan_version`) is used only by the update check; `internal/config/version` stays the 3x-ui version, because a master compares a node's reported panel version against upstream release numbers before pushing newer protocols (`internal/web/service/inbound_protocol.go`) | Claude |
| BackPack runs as its own unmodified binary (AGPL, trademarked name); its code is never copied | Claude |
| C-Tunnel (AGPL) runs as its own unmodified official release binary, pinned by SHA-256; none of its code is copied (0.7.7). Porting its code would need a NOTICE, attribution and a different product name; do that only if the owner asks | Claude, owner to confirm |
| PasarGuard code (Python, AGPL) and nx-panel (closed source) are not used; only ideas | Claude |

Design documents live in the claude.ai Project "VPN and Networking": `design/2026-11-15-panel-design.md` and `design/2026-11-15-addendum-xray-reverse.md` (Persian). Section 7.2 of the first describes the reverse management channel (built in 0.3.1).

## State of the repository

**0.8.3** is the version in the making; its list is in `dalan/RELEASE_NOTES_0.8.3.md`. What a maintainer needs beyond that:

- One `x-ui dalan` process runs every Dalan tunnel of a server (`Hub`), so tunnels share ports. A tunnel's secret tells it apart at the door. An older node refuses settings it does not know (`checkOptions`), so the panel must not add any on its own.
- The ways and their order are `ranks` in `internal/tunnel/dalan/`. The CDN way has its own encryption because the CDN opens the TLS. It was tried with a simulated CDN only.
- Backup tunnels: a job every 5 s swaps the relay of a tunnel that is down (`StandIn`); routing does not change.
- The Tunnels page: `frontend/src/pages/tunnels/TunnelsPage.tsx` is the shell with the tabs, `FlowView` the picture, `DalanHall` the arches. The arches breathe while a node is online and are not tied to speed, at the owner's word. A reverse tag is a VLESS client, so its changes go through the clients and Xray endpoints (`useReverse.ts`).
- Master DNS: engine `internal/tunnel/dnstunnel/`, page `frontend/src/pages/master-dns/`. MasterDNS and VayDNS are kept as source in `third_party/` with their licences (`third_party/README.md`).
- Files: `System > Files`, `internal/files/`, explained in `docs/architecture.md` 5.7.4. Large transfers have their own deadlines and give up the database lock. The MCP `call_api` tool may not use the file routes.

**0.8.2** came before it; its list is in `dalan/RELEASE_NOTES_0.8.2.md`. What a maintainer needs beyond that:

- Dalan Tunnel: `internal/tunnel/dalan/`, design in `docs/superpowers/specs/2026-12-29-dalan-tunnel-design.md`. It runs as a child process, `x-ui dalan <file>`, so there is nothing to install. Smart is off by default at the owner's word. A connection found crawling hands what it holds to the others at once, at the end that found it: the word to let it go crawls along on that same connection.
- Direct download: `service/tunnel_direct*.go`, design in `docs/superpowers/specs/2026-12-30-direct-download-design.md`. The inbound can be edited on the Inbounds page; `keepDirectLeg` then keeps its download part and `forgetDirectInbound` switches the tunnel's switch off when it is deleted. It cannot be moved to another node.
- Match servers: `internal/sitecheck/match.go`, addresses captured from real play. They can change, and the user adds their own under My addresses.
- Game test: `internal/gametest/`. **Owner's rule: only the five-minute test**, no "worst hours of the day".
- DNS: `internal/dnspick/`. Xray asks the backup about every name the main DNS blocks, so a backup must block the same kind of things (`Choice.Validate`). A main DNS that does not answer from the server is refused. Nothing changes until somebody chooses. The choice is per server, because Xray has one DNS; blocking for one inbound has to come from routing lists, which is the next stage.
- UDP through tunnels: the relay of the exit end is VLESS, with the older SOCKS relay behind it as its fallback on `127.0.0.2` (`tunnelroute/apply.go`), so older entry ends and the panel's own tests keep working. An entry end asks the exit every 30 s which one it has (`tunnelroute.ProbeRelay`, `followRelay`) and stores it in `ServerTunnel.RelayUDP`; it goes back to SOCKS only after three contradicting answers. UDP rides in a stream; sending it as datagrams over the Dalan Tunnel's UDP way is open work. UDP 443 is refused at the exit on purpose.
- Not verified: direct download and the Dalan Tunnel's Smart mode across a real filtered link. Direct download ran over a Dalan Tunnel between two panels, not over the other three engines.
- The site report of 0.8.1 was removed at the owner's word; the upgrade deletes its data (`migrateRemoveSiteReport`, `removeSiteReportFiles`). Do not bring it back.

**0.8.1** came before it; its list is in `dalan/RELEASE_NOTES_0.8.1.md`. What a maintainer needs beyond that:

- Connection test: `internal/tunnel/linktest/`. The exit server dials the entry server over TLS pinned to the link's token, and each method is a real tunnel made with the panel's own `tunnel.NewPortal` and `tunnel.SetupLink`, so a new engine method is covered without extra code. The picture above the results is `frontend/src/pages/tunnels/WayOut.tsx`; it is drawn from the same rows as the table, on both servers. Carriers that move only datagrams are measured over QUIC. `pck` and `faketcp` run on the third port because they cannot take one in TIME_WAIT.
- Speed test: `internal/speedtest/` (`link.go` is the protocol between two servers; `U` is the counted upload, `u` the one older servers know). Reverse-tag tunnels are reached through `internal/tunnel/tunnelroute/reverse_speedtest.go`.
- Look: `<body>` carries `lk-<look>` and, in Day and night, `hr-<part>`; `hooks/useTheme.tsx` sets them and `styles/dalan/looks.css` redefines the tokens for each. A new look needs an id in `lib/theme/look.ts`, a token block for dark and light, and a preview in `themes-page.css`. The look is kept in localStorage and the photo in IndexedDB (`lib/theme/photo.ts`), never on the server.
- Tunnel card speed: `api/tunnelRates.ts` turns two websocket `outbounds` pushes into Mbit/s, so only an entry with a relay has one.
- **Owner's rule: color follows the server being viewed**, so tunnel cards never take the color of the server at the other end.
- Real tunnel test: `internal/tunnel/watch.go` and `service/tunnel_watch.go`, every 30 s from the entry server. Two misses in a row raise the alert. **Owner's rule: it never changes a route by itself.**
- Services page: `internal/sitecheck/` holds the list (`catalog.go`) and the ping. Connect time through a tunnel is not a ping, because the relay answers before the exit dials; the ping is an HTTP/2 PING, or the time to the refusal of a request without a host name.
- A busy port is explained by `internal/portcheck/inuse.go`; use `portcheck.Explain` for any new listener.
- Not verified: either test across a real filtered link, and the service list against the real sites (the build machine cannot reach them; stand-ins were used).

**0.8.0** (3x-ui 3.13.0) came before it; its list is in `dalan/RELEASE_NOTES_0.8.0.md`. What a maintainer needs beyond that:

- Certificates: `internal/certstore/` (check, store, serve, ACME over port 80), `internal/web/service/certificate.go`, page `frontend/src/pages/certificates/`. The database holds the PEM, `<db folder>/certs/` the files. **Owner's rule: a certificate or private key never goes to a node**; `refuseStoredCertificate` enforces it.
- Tunnel pools and the dashboard's traffic map are gone. A balancer over `tunnel-<name>` outbounds replaces a pool.
- C-Tunnel and direct tunnels have a relay now (`internal/tunnel/carrier/doors.go`), so every entry tunnel but Rakhsh `shabdiz` is an Xray outbound.
- Not verified: a certificate from the real Let's Encrypt (tested against a local ACME server), and the new engine methods across a real filtered link.

The rest of this section describes older versions.

`main` is at Dalan **0.5.2** (PR #17 merged); branch `fix/dalan-0.5.3` carries **0.5.3**. `v0.3.1` has working binaries but its Docker image never built (the Dockerfile compiled `main.go` alone and missed `enrol_cmd.go`); `v0.3.2` fixes that. Releases so far: `v0.1.0`, `v0.2.0`, plus the rolling `dev-latest` pre-release built on every push to `main`.

| PR | What |
|---|---|
| #1 | Foundation: updater and install scripts point at this repo, own version, `dalan` command, brand in UI and README, `scripts/dalan/rebrand.sh` + `check-brand.sh`, upstream sync script and runbook, upstream-only workflows skipped |
| #2 | Container images go to GHCR only (upstream's Docker Hub target removed by the rebrand script) |
| #3 | Reverse tunnels (first on Xray VLESS reverse, removed in 0.6.0; now BackPack and Rakhsh), setup link, `/panel/api/tunnels/*`, Tunnels page |
| #4 | 0.2.0 |
| #5 | Tunnel status: real request through the tunnel, latency and exit location |
| #6 | BackPack engine: config rendering, process supervisor, verified installer, status, UI |
| #7 | 0.3.0 |
| #13 | 0.4.0: tunnels as outbounds, spare-tunnel pools, route test, engine update through a node, container front door |
| #14 | 0.4.5: reverse/direct label, direct layer-3 tunnels, all BackPack 1.9.0 options, edit in place, live tunnel traffic |
| #15 | 0.5.0: the Rakhsh engine (third engine, all its options) |
| #16 | 0.5.1: Tor exits by country |

Merged in PR #9 (0.3.1): reverse node enrolment and the management channel, item 1 of the list below. Design: `dalan/plans/2026-11-15-node-enrolment-design.md`. Operator guide: "Nodes that dial in" in `dalan/TUNNELS.md`.

### What 0.5.3 fixes

- The Tor engine install failed from the panel with `invalid character 'r' looking for beginning of value`: 0.5.2 sent its body (with the download route) as a form, the server reads JSON. `useTor.ts` now sends the JSON header; `tor-modal.test.tsx` asserts it.

### What 0.5.2 adds (merged as PR #17, released as `v0.5.2`)

- **Engines on a fresh install**: `x-ui install-engines` (`engines_cmd.go`, `internal/web/service/engine_preinstall.go`) puts BackPack, Rakhsh and Tor in place at their pinned versions, each with its own 2-minute limit; the hook in `install.sh` is generated by `scripts/dalan/rebrand.sh` and never fails the install. A missing engine is only reported ("Some engines were not installed (...)"). `XUI_ENGINE_PROXY` sends those downloads through a proxy address or share link.
- **Download route** (`internal/web/service/engine_route.go`): `EngineRoute{via, value}` with `panel`, `direct`, `outbound` (tag of an outbound of the running core, tunnels and Tor exits included) and `link` (socks5/http address, or a share link run in a short-lived core by `OutboundService.OpenProxy`). `TunnelService.InstallEngine/UpdateEngine` and `TorService.InstallEngine` take the route; `GET /panel/api/tunnels/engine/routes` lists the choices. UI: `components/engine/EngineRoutePicker.tsx` in the engine bar and the Tor window (hidden when a node does the download). Operator text: "Download route" in `dalan/TUNNELS.md`.
- Not done on purpose: a route for engine downloads that a node serves to its main panel (the node still uses its own panel setting), saving a route, packet-loss switching, a fourth engine.

### What 0.5.1 adds (merged as PR #16, released as `v0.5.1`)

- **Tor exits by country**, run on the panel server itself (`internal/tor/`, `internal/web/service/tor.go`, `internal/web/controller/tor.go`, model `TorExit`). One managed Tor per enabled country (`ExitNodes {cc}`, `StrictNodes 1`, loopback SOCKS5 on 62700-62789, at most 10 enabled), injected into the Xray config as outbound `tor-<cc>` and shown in Outbounds with a status chip (connected only after a real request through it). Install = Tor Expert Bundle 16.0.1, checksummed; global `torBridges` setting (obfs4, snowflake, webtunnel, meek_lite). A throwaway Tor tests a country (`Trial`, one at a time, 90 s). Operator guide: `dalan/TOR.md`.
- **Panel**: the Tor window (`pages/xray/overrides/TorModal.tsx`, opened from the Outbounds menu): every assigned ISO country with flag and English name only, Test/Add/Remove, engine install card, bridges under Advanced. `GET/POST /panel/api/tor/*`.
- Not done on purpose: a rollback button (the API exists), UDP (Tor is TCP only), packet-loss switching, a fourth engine.

### What 0.5.0 adds

- **Rakhsh** (`CluvexStudio/rakhsh`, AGPL Rust core, run as its own unmodified binary like BackPack). Engine id `rakhsh`; `internal/tunnel/rakhsh/` has `RenderConfig`, `Catalog`/`ValidateOptions` (options.go), `Supervisor` (a thin `engine.Supervisor`, shared with BackPack in `internal/tunnel/engine/`), `Install` (pinned `v0.1.0`, verified against the release checksums), `GenerateKeyPair`/`BridgeSecret` (X25519 keys; the bridge key is derived from the portal's and the tunnel UUID) and `ReadStatus` (`rakhsh status --socket S --json`: lanes up, loss, latency).
- **Setup link version 4** carries `rakhshSecret`/`rakhshPeer`; the link is a secret. `ServerTunnel` gained `rakhsh_secret` and `rakhsh_peer_public` (plain string columns, added by AutoMigrate like the BackPack ones; no hand-written migration was needed).
- **Per-engine install, update, release** in `tunnel_engine.go` (`externalEngine` table); `POST .../engine/install|update|release` and `GET .../options|engine` take `engine` (default `backpack`, so old clients keep working). `TunnelService.ReconcileEngines`/`StopEngines` run both external engines; `checkLinkAddressesFree` refuses a link address that another tunnel already listens on.
- **Panel**: Rakhsh in the engine picker, carriers, forwards (`listen=target[/udp]`), a links field (carrier, address, per-link overrides), every catalog option filtered by role and mode, raw carriers warn and require `peer_ip`, one install/update bar per engine (`TunnelEngineBar.tsx`), lanes and loss in the status cell. `GET /panel/api/tunnels/options?engine=` serves the catalog.
- Not done on purpose: loss-aware carrier switching (the owner wants to talk about it later), Rakhsh's router sections, a fourth engine.

### What 0.4.5 adds

- **Reverse / direct label** on every tunnel (`ServerTunnel.Mode`, empty reads as reverse) in the Tunnels page and the outbounds table.
- **Direct layer-3 tunnels** (BackPack `[l3]`): `backpack.renderDirect`, link version 3 (`tunnel.setupLinkBackpackOptions`) mirrors the `local_ip`/`peer_ip` pair for the exit end; `listensOnPort` decides which end opens its port (the exit end of a direct tunnel); status is the link interface `dl<id>` (`TunnelService.directStatus`); no relay port, so it is never an Xray outbound (`tunnelroute.Routable`).
- **All reverse options of BackPack 1.9.0**: `backpack.Catalog` (`internal/tunnel/backpack/options.go`), served by `GET /panel/api/tunnels/options`, validated by `ValidateOptions`/`RenderConfig`, stored in `ServerTunnel.Options`, shown by `TunnelOptionFields.tsx`. Pin moved to `v1.9.0`.
- **Edit in place**: `TunnelService.Update` (`tunnel_edit.go`), `POST /panel/api/tunnels/update/:id`; an entry end made for a node pushes the new link first (`pushToNode`); `Import` of a link whose name is already a dialing end updates it (`updateDialingEnd`).
- **Live traffic**: the websocket `outbounds` push also patches the tunnels query (`withLiveTraffic`); **tunnels in the Outbounds table** (read-only rows, no separate tunnel list there).

### What 0.4.0 adds (PR #13)

- **Tunnels as Xray outbounds.** An entry tunnel is the outbound `tunnel-<name>`; an inbound or routing rule can choose it. A management tunnel (`ManagePort > 0`) is never offered. `tunnelroute.Routable` says which tunnels count.
- **Node management over the existing tunnel**, BackPack engine log lines in the panel log, per-tunnel traffic totals (Apply switches outbound stats on for entry tunnels in the generated config).
- **One-panel tunnel creation**: *New tunnel → Create the other end on a node*; enrolling a node can also create its data tunnel (`withTunnel`, default on); deleting removes both ends, with "remove this end only" when the node is unreachable. `refuseWhileInUse` stops deleting a tunnel a node still uses.
- **Route test**: `internal/tunnel/dial.go`, `Remote.DialPorts`, `TunnelService.RouteTest` — this server listens, the node dials, a port counts only if the connection arrived here.
- **Engine delivery and update**: `backpack.Fetch/Place/Rollback/LatestVersion`, `TunnelService.UpdateEngine` (rolls back when connected tunnels do not return within 75 s), the node serves a release in 512 KiB parts (`EngineReleaseChunk`, `Remote.FetchEngineRelease`) because every node call has a 10 s limit. A stopped engine's status file is deleted so it cannot read as connected.
- **Install and enrol in one command**: the enrolment dialog shows `XUI_ENROL='<link>' bash <(curl … install.sh)`. The hook in `install.sh` is added by `scripts/dalan/rebrand.sh` (`add_enrol_on_install`) so upstream syncs keep it.
- **Container**: `internal/frontdoor` (path routing from the panel's own inbounds/settings, `FlushInterval -1` for XHTTP, upgrades pass), `service.FrontDoorService`, `DockerPrepare.sh` (PORT → `DALAN_FRONT_PORT`, panel to `XUI_PORT=20530`, `DALAN_ADMIN_*`, one-time `DALAN_ENROL`). Guide: `dalan/CONTAINER.md`.

### Where the tunnel code is

- `internal/database/model/server_tunnel.go` — `ServerTunnel`, one end of a tunnel. Roles `portal` (entry, listens) and `bridge` (exit, dials). Engines `xray`, `backpack`, `rakhsh`.
- `internal/tunnel/setup.go` — `NewPortal`, `SetupLink`, `ParseSetupLink`. Link format `dalan://tunnel/<base64url JSON>`; version 2 = BackPack, version 3 = BackPack with options or direct mode, version 4 = Rakhsh; a version 1 (Xray) link is refused. A Rakhsh link leaves `bind` out because it names an address of one server.
- `internal/tunnel/tunnelroute/apply.go` — injects the relay outbound/inbound and routing rules of enabled BackPack and Rakhsh entry tunnels into the *generated* Xray config (never the stored template). It replaced `xrayreverse`, whose Xray portal/bridge/probe/management inbounds were removed in 0.6.0.
- `internal/tunnel/probe.go` — one GET through a SOCKS address (`ProbeVia`); reports latency, exit IP and country (Cloudflare trace). Tor exits use it; tunnels report their own engine status.
- `internal/tunnel/rakhsh/` — see "What 0.5.0 adds"; the engine-neutral supervisor, installer and management forward live in `internal/tunnel/engine/`.
- `internal/tunnel/backpack/` — `RenderConfig` (TOML), `Supervisor` (one process per tunnel, restart on change or crash, config file 0600 and removed with the tunnel), `ReadSnapshot` (`<name>.metrics.json`), `Install` (pinned `v1.9.0`, verified against the release's `SHA256SUMS`), `Catalog`/`ValidateOptions` (options.go), `renderDirect` and `DirectInterface` (config.go).
- `ServerTunnel.ManagePort` marks a management tunnel (a rider with `ParentId` = its parent tunnel). `engine.WithManagement` adds the loopback forward `127.0.0.1:<ManagePort>=127.0.0.1:<ManageTarget>` to the parent's forwarded ports, so the node's panel is reachable through the tunnel. `internal/web/service/tunnel_management.go` creates and deletes riders; the ordinary tunnel routes refuse to delete or test them.
- `internal/tunnel/enrol/` — the enrolment link (`dalan://enrol/...`), the sealed request and reply (X25519 + HKDF + AES-GCM, key in the link) and the node's HTTP client.
- `internal/web/service/enrolment/` — `Create`, `Redeem`, `Delete`, `NodeDeleted` on the main panel and `Join` on the node. It is its own package because `service/panel` imports `service`. `internal/database/model/node_enrolment.go` is its table. Routes in `internal/web/controller/enrolment.go`: `/panel/api/enrolments/*` and the public `POST <base path>dalan/enrol`. CLI: `enrol_cmd.go` (`x-ui enrol <link>`); `x-ui.sh` gets its `enrol` case from `scripts/dalan/rebrand.sh` and restarts the service afterwards. Enrolment now creates the node's own BackPack/Rakhsh tunnel `<name>` plus rider `node-<name>`, link version 2 grants only that tunnel (`Grant.DataTunnel`), and `NeedsReenrol` flags nodes whose Xray tunnel the `migrateRemoveXrayTunnels` migration removed (their node record is kept and re-pointed by `storeNode`). Design: `dalan/plans/2026-11-20-node-link-on-engines-design.md`.
- `frontend/src/pages/nodes/EnrolNode.tsx`, `frontend/src/api/queries/useEnrolments.ts`, tests in `frontend/src/test/enrol-node.test.tsx`.
- `internal/web/service/tunnel.go`, `internal/web/controller/tunnel.go` — service and routes. The hook into config generation is one block in `XrayService.GetXrayConfig` (`internal/web/service/xray.go`); BackPack engines start in `startTask` and stop in the stop path of `internal/web/web.go`.
- `frontend/src/pages/tunnels/TunnelsPage.tsx`, `frontend/src/api/queries/useTunnels.ts`, tests in `frontend/src/test/tunnels-page.test.tsx`.
- Engine files at runtime: binary `<bin folder>/backpack` (normally `/usr/local/x-ui/bin/backpack`), configs and status in `<db folder>/tunnels/` (normally `/etc/x-ui/tunnels/`).

Every place Dalan touches upstream code is listed in `dalan/UPSTREAM.md`. Keep that table current; new features go in new files and packages.

## What is verified and what is not

Verified by automated tests that run in CI:
- Two real panel processes with real Xray cores (`make node-e2e`, which builds the core from go.mod; it also needs `XUI_NODE_E2E_BACKPACK` pointing at a BackPack binary and is skipped without it): a node enrols over a BackPack tunnel with the CLI, goes online through its tunnel, receives an inbound pushed over it, and the link cannot be used twice.
- Service, controller and page behaviour; installer against a local release server (good checksum, wrong checksum, missing checksum, failed download keeps the current engine); supervisor with a stand-in engine.

Verified once by hand, not in CI:
- A real Rakhsh binary built from `CluvexStudio/rakhsh` (target/release) accepts every config the renderer writes (reverse and direct, both ends, `rakhsh check -c`) and carries a forwarded TCP port over `tcp` and `wss` between two supervised processes on loopback: `DALAN_RAKHSH_E2E_BINARY=/path/to/rakhsh go test ./internal/tunnel/rakhsh/`.
- A real BackPack v1.8.5 binary (built from that tag with `CGO_ENABLED=0`, not repeated for v1.9.0) on both ends carries a forwarded TCP port: `DALAN_BACKPACK_E2E_BINARY=/path/to/backpack go test ./internal/tunnel/backpack/`.
- A real install of v0.1.0 on a server by the owner: panel came up, `dalan` command works.

**Not verified — waiting on the owner's tests:**
- Everything Tor on real servers: the install button (the bundle URL `dist.torproject.org/torbrowser/16.0.1/`, archive layout, checksum file and aarch64 availability were not reachable from the sandbox), a country test, adding an exit and routing through it, bridges. A fake `tor` shell script drives the supervisor, trial and progress tests; a real Tor run is gated behind `internal/tor/e2e_test.go`.
- Everything Rakhsh on real servers: a pair across the real internet, `quic`/`kcp`/`ws` behind a CDN, any raw carrier or layer-3 device (needs root; only `tcp` and `wss` ran on loopback), a link failing over to the next carrier, the install button (whether the `v0.1.0` release assets and checksums are named the way `rakhsh.Install` expects was not checked against GitHub), editing a node-made Rakhsh tunnel, and the option catalog beyond what `rakhsh check` accepts.
- Everything new in 0.4.5 on real servers: a direct tunnel (needs root and `/dev/net/tun`; no real v1.9.0 binary was run), reverse `ws`/`wss` behind a CDN with `edge_ip`, editing a node-made tunnel, the option catalog against the real engine (it was written from the v1.9.0 source and config reference, not from a running engine). Whether the `v1.9.0` GitHub release carries `backpack_linux_<arch>.tar.gz` and `SHA256SUMS` was not checked (the tag exists); if the install button answers 404, that is why.
- Node enrolment over BackPack/Rakhsh between two real servers: the automated tests run both panels on one host (and the node e2e needs `XUI_NODE_E2E_BACKPACK`, unset in CI). `dalan enrol` through the real `x-ui.sh` (systemd, Alpine and Docker restart paths) has not been run.
- Tunnel status against a real tunnel.
- The BackPack install button on a real server. The installer itself was run once against the real GitHub release of v1.8.5 (download, checksum, unpack). Dalan 0.3.0 pinned v2.0.0, which BackPack has not published, so its install button always answers 404.
- BackPack transports other than `tcpmux`; anything across a filtered link.
- The conflict path of `scripts/dalan/sync-upstream.sh` (upstream had not moved since the fork).
- Whether the Docker image workflow succeeds on a tag after PR #2 (it failed on `v0.1.0`; not rechecked for `v0.2.0`).

## Known gaps and rough edges

- Translations: only English and Persian are translated; the other 12 locale files carry the English text for every `pages.tunnels.*` key.
- The panel still shows the 3x-ui version number (3.11.0) as its version; Dalan's version appears only in the update dialog.
- Traffic totals are shown for entry tunnels that are Xray outbounds; direct tunnels show none.
- BackPack: forwarded-port conflicts with local inbounds are not checked; `skip_optz` is left at the engine default, so BackPack applies its own TCP tuning to the host.
- Deleting a tunnel on one server leaves the other end in place. The same holds for an enrolled node: deleting it on the main panel leaves the bridge `node-<name>` and the main panel's API token on the node.
- Enrolment: a node whose panel listens on one specific IP is refused (the bridge delivers to 127.0.0.1); each node takes its own tunnel port on the main panel; an https node is registered with certificate verification off, because the hop is loopback through the tunnel; a management tunnel has no status of its own in the Tunnels page (the node's status is its health); a Join that imports the data tunnel after the management tunnel has no rollback; joining a second main panel with the same data-tunnel name clashes.
- `docs/content/docs/en/reference/api/meta.json` lists neither `tunnels` nor `node-enrolment`, so those generated pages are not in the docs site navigation.
- A data race inside xray-core's VLESS reverse monitor (`proxy/vless/outbound`, handler read while `New` is still writing it) makes the two-core traffic test unusable under `-race`; the file carries `//go:build !race`. Worth reporting upstream.
- `node-e2e` in CI failed once with `bind: address already in use` in upstream's harness and passed on re-run. Treat one such failure as a flake, a second as real.

## What is left, in order

1. **Real-server tests of 0.4.0, 0.4.5, 0.5.0, 0.5.1 and 0.5.2** (owner): tunnels as outbounds, pools, route test, engine update through a node, install-and-enrol, and the Docker image on Railway. Nothing here has run on real servers; the Docker image was not built in the sandbox (no daemon), CI builds it on the tag.
2. **Direct tunnel gaps**: not an Xray outbound, cannot cross a CDN (UDP/raw/ICMP carriers), the `spoof` carrier and BackPack's Naive/Xray helper sections are not offered. The **backup server** (design §7.7) is cancelled for now.
3. **One shared port for all management tunnels.**
4. **Node tabs**: the owner's idea — each enrolled node gets a tab in the main panel that shows that node's whole management panel (the main panel already has the node's API token and a path to it through the management tunnel; needs request forwarding plus a node-scoped UI). Fits the UI redesign.
5. **UI redesign** — the owner wants a detailed design discussion after 0.5.1, then a brief for a separate design chat.
6. Later: loss-aware switching, a fourth engine or an own tunnel, more engines (Arange-tun; C-Tunnel is the planned next one, its analysis is in the Project doc `research/2026-12-02-c-tunnel-analysis.md`), user-management ideas from PasarGuard, an optional SmartDNS module (idea from hyperdns).

## How to work in this repo

- Follow `CLAUDE.md`: TDD with tests that can fail, comments ≤ 2 lines, conventional commits with a body, one focused diff per PR.
- A new route needs, in the same PR: an entry in `frontend/src/pages/api-docs/endpoints.ts`, `make gen`, copy `frontend/public/openapi.json` to `docs/public/openapi.json`, and `cd docs && pnpm gen:api`. A new struct in a response needs `StructAllow` in `tools/openapigen/main.go`.
- A new i18n key goes in all 14 files under `internal/web/translation/` and must be used in the same commit (`frontend/src/test/i18n-dead-keys.test.ts`).
- A new model goes in both `internal/database/db.go` (AutoMigrate list) and `internal/database/migrate_data.go` (`migrationModels`).
- Go imports: standard library, third party, then this module, each as its own group (goimports with a local prefix). Requests need a context (`noctx`), including `exec.CommandContext`.
- Local gate: `make verify` (needs Go 1.27, Node 26, `npm ci` in `frontend/`, Playwright Chromium). CI additionally runs `make race`, `make vulncheck`, live Postgres and `make node-e2e`.
- `make brand-check` must stay green. Never hand-edit a URL in a root `*.sh` file; change `scripts/dalan/rebrand.sh` and re-run it.
- Upstream updates: `bash scripts/dalan/sync-upstream.sh`, then `make verify`. See `dalan/UPSTREAM.md`.

## Releasing

1. Create the release on GitHub with a new tag `vX.Y.Z` on `main`, marked latest. `release.yml` writes the tag into `internal/config/dalan_version` before it builds, so the binary reports the tag it was released as (the Docker image gets the same through the `DALAN_TAG` build argument); the file in the repo does not need to move first.
2. `release.yml` uploads the build to that release as a pre-release upload; afterwards confirm the release is still marked **Latest**. The installer and the in-panel update only see the latest release.
3. A tag must be exactly `vX.Y.Z`; the build fails on anything else, e.g. `v1.2.3-rc1`.

## Reference projects that were reviewed

3x-ui (base), PasarGuard panel (ideas for user management), nx-panel (closed source, unusable), BackPack (engine, proved itself in the long shutdown per the owner), Arange-tun, C-Tunnel, Gost-Tunnel-Manager (candidate engines), veilway (alpha, not a server-to-server tunnel), hyperdns (SmartDNS/SNI proxy, not a tunnel), and the owner's `ParsaDa/flxui` (single-port launcher for 3x-ui on PaaS).
