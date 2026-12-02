# Running Dalan in a container (Railway, Orbit, AWS)

The image is `ghcr.io/parsada/dalan:<version>` (the `Dockerfile` in the repo root). It runs the same panel as on a server, with one addition for platforms that expose a single HTTP port: the **front door**.

## The front door

When the platform sets `PORT` (Railway, Orbit and most others do), the container opens that port and sends each request to the right place by its path:

| Path | Goes to |
| --- | --- |
| the path of a WebSocket, HTTPUpgrade or XHTTP inbound with security `none` | that inbound |
| the subscription paths (`/sub/`, JSON, Clash) | the subscription server |
| the panel's base path | the panel |
| `/healthz`, and `/` when the panel has its own base path | `200 ok`, for health checks |

The table is read from the panel's own settings and inbounds, so an inbound added in the panel is reachable within about five seconds, with no environment variable to edit. The panel itself moves to an internal port (`XUI_PORT`, 20530 unless set).

What cannot go through one HTTP port: raw TCP inbounds, REALITY, gRPC and anything with its own TLS. Use WebSocket, HTTPUpgrade or XHTTP with security `none`; the platform ends TLS in front of the container. fail2ban is switched off in this mode because the platform does not allow iptables.

## Settings

| Variable | Meaning |
| --- | --- |
| `PORT` | Set by the platform. The front door listens here. `DALAN_FRONT_PORT` does the same and wins when both are set. |
| `DALAN_ADMIN_USER`, `DALAN_ADMIN_PASSWORD` | Panel login, applied at every start. Both are needed. Without them a login is generated once and printed in the log. |
| `DALAN_BASE_PATH` | Panel base path, for example `/dash/`. |
| `DALAN_ENROL` | A `dalan://enrol/...` link from the main panel. The container joins it at its first start and never uses the link twice. |
| `XUI_DB_FOLDER` | Where the database lives (default `/etc/x-ui`). |

Attach a **volume at `/etc/x-ui`**. Without one the database starts empty at every deploy, and a used enrolment link cannot join again.

## A node abroad on Railway

1. In the main panel (Iran): **Nodes → Add node with a command**, choose the tunnel port and create the command. Copy the `dalan://enrol/...` link from it.
2. In Railway: new service from the image `ghcr.io/parsada/dalan:<version>`, add a volume at `/etc/x-ui`, set `DALAN_ADMIN_USER`, `DALAN_ADMIN_PASSWORD`, `DALAN_BASE_PATH` and `DALAN_ENROL`, generate a public domain.
3. Deploy. The node joins the main panel and reaches it through the tunnel; inbounds pushed from the main panel appear on its domain over WebSocket or XHTTP.

The link lives 30 minutes, so create the command right before deploying. If joining fails the container still starts and tries again at the next start with the same link, until it expires.

## Tunnel engines in a container

BackPack and Rakhsh are installed on demand into the panel's `bin` folder, which is inside the container: put a volume under it too, or reinstall the engine after each deploy. Rakhsh's raw carriers (`faketcp`, `icmp`, `spoof`, `l2tcp`, the `shabdiz-*` layer-3 ones) and any layer-3 device need root and raw sockets, which most platforms do not give a container. Use `tcp`, `tls`, `ws`, `wss` or `quic` there; behind a platform that ends TLS, `ws` is the one that fits the front door's single HTTP port.

## Orbit built from git (no Docker)

Orbit's Go builder runs only `go build`, which fails with `pattern all:dist: no matching files found` because `internal/web/dist/` (the built frontend) is gitignored. Point Orbit at the **`orbit`** branch instead: it is `main` plus the committed `dist/`, rebuilt for every release (`scripts/dalan/orbit-branch.sh`).

The binary needs no container script there: `PORT` becomes the front door and the panel moves to `20530` unless `XUI_PORT` is set, and `DALAN_ADMIN_USER` with `DALAN_ADMIN_PASSWORD` become the first login when the database is empty (both or neither; one alone stops the start). Unlike the image, which resets the login at every start, the binary only uses them to create the first user, so changing them later needs the panel's settings.

The panel needs Xray and the geo files in `bin/`: install them once from the panel (Xray page) after the first start, and keep `/etc/x-ui` and `bin/` on a volume if Orbit offers one.

## Orbit and AWS

The same image and variables apply. On AWS (ECS, App Runner, Lightsail containers) set the service port to the one the platform passes as `PORT`, or set `DALAN_FRONT_PORT` yourself, and mount persistent storage at `/etc/x-ui`.
