# Dalan Tunnel, stage 1 (chunks and HTTPS) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `x-ui dalan <file>` carries TCP and UDP ports between two servers over several HTTPS connections, and a user's connection survives the loss of any of them.

**Architecture:** A `Session` holds streams and datagrams and hands records to whichever path asks next. Each path is an ordered connection whose peer reports how many records it received, so whatever a dead or stalled path did not deliver is known exactly and goes over another. Stream data carries offsets, so a record that arrives twice is harmless.

**Tech Stack:** Go standard library, `refraction-networking/utls`, `golang.org/x/sys` (all in go.mod already).

**Spec:** `docs/superpowers/specs/2026-12-29-dalan-tunnel-design.md`

## Global Constraints

- Comments: 2 lines at most per block. Tests: stdlib `testing`, each must be able to fail.
- No new dependency. Builds on Windows and macOS too; Linux socket options sit in `_linux.go` files.
- The panel, setup link and database are stage 4; this stage touches none of them.
- Default 8 connections; rotation off (`rotateMB` 0).

## Review Focus

- The far end restarts: the old session must end and users' next connection must work. (Task 3)
- A target that refuses: the user's connection closes at once, it does not hang. (Task 3)
- A slow reader on one stream must not stop the others. (Task 1)
- A visitor or a wrong secret gets the site, never a tunnel answer. (Task 2)
- A connection that stays open but passes nothing (silent drop, no RST) is noticed and replaced. (Task 1, 3)

### Task 1: Session

**Files:** create `internal/tunnel/dalan/record.go`, `session.go`, `stream.go`, `datagram.go`; test `session_test.go`.
**Produces:**

- `newSession(id [16]byte, onStream func(*Stream), onDatagram func(flow uint32, forward uint16, p []byte)) *Session`
- `(*Session) Attach(id uint32, conn io.ReadWriteCloser) *path`, `Open(forward uint16) (*Stream, error)`, `SendDatagram(flow uint32, forward uint16, p []byte)`, `Close()`, `Done() <-chan struct{}`
- `*Stream`: `Read`, `Write`, `CloseWrite`, `Close`, `Reset`, field `Forward uint16`
- [ ] Tests over in-memory/loopback pairs: `TestDataSurvivesACutPath` (cut each path in turn during 20 MB both ways, SHA-256 equal), `TestSilentPathIsLeft` (path swallows bytes without closing; transfer still finishes), `TestSlowReaderDoesNotBlockOthers`, `TestHalfClose`, `TestSmallDatagramArrivesOnceOverTwoPaths`. Watch them fail, implement, pass, commit.

### Task 2: HTTPS paths

**Files:** create `https.go`, `site.go`, `sockopt_linux.go`, `sockopt_other.go`; test `https_test.go`.
**Produces:** `type hello struct{ Session [16]byte; Path uint32; First bool }`, `dialHTTPS(ctx, addr, domain, secret string, h hello) (net.Conn, error)` (`errSessionGone` when the far end no longer knows the session), `newHTTPSServer(secret string, cert func(*tls.ClientHelloInfo) (*tls.Certificate, error), join func(hello, net.Conn) bool) *http.Server`.

- Chrome ClientHello from utls with ALPN `http/1.1`; a WebSocket upgrade whose token is an HMAC of the secret over the TLS exporter, so it is useless on any other connection. The answer proves the secret the same way.
- [ ] Tests: `TestHTTPSJoin`, `TestWrongSecretSeesTheSite`, `TestTokenFromAnotherConnectionIsRefused`. Red, implement, green, commit.

### Task 3: The process

**Files:** create `config.go`, `run.go`, `forward.go`, `dalan_cmd.go` (repo root); modify `main.go`; test `run_test.go`.
**Produces:** `Load(path string) (Config, error)`, `Run(ctx context.Context, c Config) error`.

- [ ] Tests on loopback: `TestTunnelCarriesTCPAndUDP`, `TestUserConnectionSurvivesCutConnections` (proxy between the ends resets every connection twice), `TestFarEndRestart`, `TestRefusedTargetClosesTheUser`, `TestRotation`, `TestConfigRejects`. Red, implement, green, `-race`, lint, commit.

### Task 4: Tunnel lab

- [ ] Add engine `dalan` to `lab.py`; run `near,normal,loss3,bad,events,mtu,noudp,allow,bigflow,cutir,rst` beside BackPack wssmux, C-Tunnel stealth-ws and Backhaul wssmux. Pass: speed at least the best of them in `near` and `normal`, and the long connection survives `rst`. Fix what falls short; report real numbers.
