# Taking updates from 3x-ui

Dalan is a fork of [3x-ui](https://github.com/MHSanaei/3x-ui). This is how upstream changes get in.

## When

- Before every Dalan release.
- As soon as upstream ships a security fix.

## How

From a clean checkout of `main`:

```bash
bash scripts/dalan/sync-upstream.sh
make verify
git commit
```

The script fetches upstream `main`, merges it into a new `sync/upstream-<date>` branch, takes upstream's version of the branded files (`install.sh`, `update.sh`, `x-ui.sh`, `.github/workflows/docker.yml`) and re-applies branding with `scripts/dalan/rebrand.sh`. Open a pull request from that branch.

Pass a tag to merge a specific release: `bash scripts/dalan/sync-upstream.sh v3.12.0`.

## When it stops with conflicts

Dalan features live in new files and packages, so a conflict means upstream changed one of the few places Dalan touches:

| Place | What Dalan changed |
|---|---|
| `internal/web/service/panel/panel.go` | release and updater URLs come from `panel_brand.go`; the update check compares `config.GetDalanVersion()` |
| `frontend/src/layouts/AppSidebar.tsx`, `frontend/src/pages/login/LoginPage.tsx` | brand text |
| `frontend/public/manifest.webmanifest` | app name |
| `.github/workflows/claude-issue-analyst.yml`, `claude-pr-review.yml`, `docs-deploy.yml` | skipped outside the upstream repository |
| `README.md`, `README.fa_IR.md` | top section |
| `Makefile` | `brand-check` target in `verify` (also runs `deploy/test/container-prepare.sh`); `node-e2e` also builds an Xray core for the enrolment test |
| `internal/web/service/xray.go` | one block before the final `dropRefusedScript` calls in `GetXrayConfig` injects tunnels |
| `internal/web/controller/api.go` | registers `/tunnels` and `/enrolments` (the latter also adds the public `dalan/enrol` route) |
| `internal/web/controller/node.go` | `del` closes the management tunnel of a deleted node |
| `main.go` | `enrol` and `install-engines` commands (their code is in `enrol_cmd.go` and `engines_cmd.go`) and their help lines |
| `x-ui.sh` | `enrol` case, added by `scripts/dalan/rebrand.sh` |
| sponsors (`internal/web/service/panel/sponsor.go`, `frontend/src/{components/sponsor,pages/sponsors}`, the `/sponsors` routes, their i18n keys) | deleted: the panel must not fetch ads from a third-party repository; if a sync brings them back, delete them again |
| `install.sh` | `install-engines` step and the `XUI_ENROL` step before the final summary, added by `scripts/dalan/rebrand.sh` |
| `Dockerfile`, `DockerEntrypoint.sh` | copy and source `DockerPrepare.sh` (platform `PORT`, `DALAN_*` variables); `main.go` also starts the front door (`internal/frontdoor`) |
| `.github/workflows/ci.yml` | shellcheck list includes `DockerPrepare.sh` and `deploy/test/container-prepare.sh` |
| `internal/web/web.go` | starts BackPack and Rakhsh tunnels after Xray in `startTask`, stops them before Xray in the stop path |
| `internal/database/db.go`, `migrate_data.go` | `ServerTunnel`, `NodeEnrolment` and `Certificate` in the model lists |
| `update.sh` | copies the database aside before the old version is removed (`_backup_database`), added by `scripts/dalan/rebrand.sh` from `scripts/dalan/backup-database.sh` |
| `internal/web/web.go`, `internal/sub/sub.go` | HTTPS uses `certstore.ServerConfig`, which picks a stored certificate by domain and reloads renewed files |
| `internal/web/middleware/domainValidator.go`, `entity/entity.go` | the panel and subscription domain accept a comma-separated list |
| `frontend/src/pages/inbounds/form/security/tls.tsx`, `protocols/tuic.tsx`, `pages/settings/GeneralTab.tsx`, `SubscriptionGeneralTab.tsx` | a stored-certificate list above the certificate paths; never for an inbound of a node |
| `tools/openapigen/main.go` | `ServerTunnel`, `NodeEnrolment` and the `enrolment` package in `StructAllow` |
| `frontend/src/routes/panelRoutes.tsx`, `CommandPalette.tsx` | Tunnels route and its palette keywords |
| `frontend/src/pages/nodes/NodeList.tsx` | `<EnrolNode />` button in the toolbar |
| `frontend/src/pages/api-docs/endpoints.ts` | Tunnels and Node enrolment sections |
| `frontend/src/pages/xray/outbounds/` (`OutboundsTab.tsx`, `useOutboundColumns.tsx`, `OutboundCardList.tsx`, `outbounds-tab-types.ts`, `outbounds-tab-helpers.ts`) | tunnel rows in the outbounds table and cards, read-only, with a Reverse tag |
| `internal/web/service/setting.go`, `xray_setting.go` | the `torBridges` setting and the Tor exits payload of the Xray settings |
| `internal/web/service/xray.go` | the last block before the `dropRefusedScript` calls applies the chosen DNS (`injectServerDNS`) |
| `internal/web/service/xray.go` | a second block injects the Tor exit outbounds (`tor.Apply`) |
| `internal/web/web.go`, `controller/api.go`, `database/db.go`, `migrate_data.go` | start and stop Tor exits with the panel, mount `/tor`, register `TorExit` |
| `frontend/src/pages/xray/XrayPage.tsx`, `hooks/useXraySetting.ts`, `lib/xray/injected-outbound-tags.ts` | Tor window state, Tor status data, `tor-` tags counted as injected outbounds |
| `frontend/src/api/websocketBridge.ts` | the `outbounds` push also refreshes the tunnels' traffic in the query cache |
| `internal/web/service/inbound.go` | `UpdateInboundContext` calls `keepDirectLeg` and `deleteInboundRow` calls `forgetDirectInbound` (direct download) |
| `internal/web/service/inbound_move_driver.go` | refuses to move the inbound of a direct download |
| `frontend/src/pages/clients/` | how long an offline client has been away, next to the name |
| `internal/web/web.go`, `internal/sub/sub.go` | file transfers skip gzip and are mounted on the subscription server under `/f/`; the daily clean-up job |
| `internal/web/service/panel/user.go` | `CheckPassword`, used again when system folders are opened |
| `internal/web/mcp/tools.go` | `call_api` never reaches `/files` |
| `frontend/src/api/http-init.ts` | a `Blob` body is sent as it is |
| `internal/web/translation/*.json` | `menu.tunnels`, `pages.tunnels`, `pages.enrolments` and `pages.tor` |

Keep upstream's change and re-apply the Dalan line on top.

## Rules that keep this cheap

- New Dalan code goes in new files and new packages.
- Never rename the Go module path, the `x-ui` binary, `/etc/x-ui`, `XUI_*` variables or the service units.
- Never edit `internal/config/version`; it is the 3x-ui version Dalan is built on, and nodes are checked against it before newer protocols are pushed to them. Dalan's own version is `internal/config/dalan_version`.
- Never hand-edit a URL in a root `*.sh` file; change `scripts/dalan/rebrand.sh` and re-run it.
