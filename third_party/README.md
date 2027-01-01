# Third-party source

Two DNS tunnel programs that Dalan builds into its own binary, so that a server needs no download during a
blackout. They are separate Go modules, wired in by `replace` in the root `go.mod`.

| Folder | From | Commit | License |
| --- | --- | --- | --- |
| `masterdns` | https://github.com/masterking32/MasterDnsVPN | `f6432df54cbc6f4c3a3ee30591f0ea663c67f7d4` | MIT, `masterdns/LICENSE` |
| `vaydns` | https://github.com/net2share/vaydns | `b457f136eb92adcbb1b6f2589c95624d6f1acb1a` | CC0, `vaydns/COPYING` |

What Dalan changed:

- `masterdns`: left out `cmd`, tests, scripts, docs and assets. Added `embed/` (both ends as functions) and
  `internal/udpserver/embedded.go` (the server without its own socket).
- `vaydns`: left out the client program, tests, docs and man pages. `vaydns-server` became the package `server`:
  its `main` with the command line and key files went, `server/serve.go` came.

To update one, copy the new commit over the folder, make the same changes and run `go test ./internal/tunnel/dnstunnel`.
