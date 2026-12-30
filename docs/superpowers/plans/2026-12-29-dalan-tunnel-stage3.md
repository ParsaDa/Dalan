# Dalan Tunnel, stage 3 (ping) Implementation Plan

**Goal:** when only ping passes, users' connections go on over ICMP echo within 2 seconds.

**Architecture:** The link and the greeting of stage 2 run over anything that can send a packet (`wires`). `pings` is the second one, next to `ports`. The dialling end sends echo requests, the listening end answers with echo replies that repeat the id and number of requests it got, so that NAT and firewalls see an ordinary ping.

**Spec:** `docs/superpowers/specs/2026-12-29-dalan-tunnel-design.md`

## Global Constraints

- As stage 2. No system setting of a server is changed; the kernel's own answers are thrown away.
- `pingMbit` caps the speed of ping at each end, 0 switches ping off. The panel will offer 100.
- Without the right to open a raw socket the tunnel says so and goes on with its other paths.

## Review Focus

- A stranger's ping must not change where replies go and gets no answer from the tunnel.
- The kernel's copy of a request must not be taken for data.
- The cap holds, since fast ping is what filters notice.

### Task 1: `ping.go`, `wires`, `(*link) atMost`

- [ ] `TestPingAlone`, `TestDownloadContinuesOverPing`, `TestSpeedLimitHolds`, `TestStrangersPingChangesNothing`

### Task 2: Lab

- [ ] `icmp` (only ping passes), `normal`, `loss3` and `bad` with ping alone; all three paths in `icmp` and `cutall`.
