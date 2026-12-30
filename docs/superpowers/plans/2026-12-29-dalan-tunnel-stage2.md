# Dalan Tunnel, stage 2 (rotating UDP) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** when HTTPS stops passing data in one direction, that direction goes on over UDP within 2 seconds, and returns when HTTPS proves itself again.

**Architecture:** A `link` carries records over packets: it numbers and encrypts packets, reports arrivals in ranges, repeats lost pieces and sets its own speed. It is one more path of the `Session`, of a lower rank. Under it, `ports` spreads the packets over many address pairs. Stage 3 puts ping under the same link.

**Tech Stack:** Go standard library, `golang.org/x/crypto` (in go.mod already).

**Spec:** `docs/superpowers/specs/2026-12-29-dalan-tunnel-design.md`

## Global Constraints

- As stage 1. No byte on the wire may be constant or recognisable; packets at most 1340 bytes of UDP payload.
- No clock comparison between the servers: their clocks may be wrong.
- `udpPorts` empty switches UDP off. Default range later chosen by the panel; the lab uses 1024 ports.

## Review Focus

- HTTPS that connects and dies again after a few packets must not pull the traffic back each time. (Task 3)
- A port of the range used by another service is skipped at both ends. (Task 2)
- A replayed or foreign first packet gets no answer. (Task 2)
- Heavy loss (8 %) must not collapse the speed. (Task 1)
- Only one direction blocked: the other stays on HTTPS. (Task 3)

### Task 1: The link

**Files:** create `link.go`, `rate.go`; test `link_test.go`.
**Produces:** `newLink(keys linkKeys, send func([]byte), deliver func(kind byte, body []byte), acked func([]*frame)) *link`; `(*link) Write(recs []outgoing) error` (blocks while its queue is full), `Receive(packet []byte) bool` (false: not of this link), `Close() error`; `rate` with `sent`, `acked`, `window()`, `pace()`.

- [ ] `TestLinkDeliversOverABadLine`, `TestLinkSpeedOnALossyLine` (100 Mbit/s, 40 ms, 3 % loss: at least 60 Mbit/s), `TestLinkRefusesForeignPackets`.

### Task 2: Ports and the first packets

**Files:** create `ports.go`, `greeting.go`; test `ports_test.go`.
**Produces:** `openPorts(first, count int) (*ports, error)`, `(*ports) route(peer netip.Addr, open portSet) func([]byte)`, `dialUDP(...)`, `udpListener`. X25519 with the shared secret mixed in; every greeting has a random salt that is taken once.

- [ ] `TestPairsAreNotReused`, `TestBusyPortIsSkipped`, `TestGreetingIsAnsweredOnce`, `TestGreetingNeedsTheSecret`.

### Task 3: Ranks and returning

**Files:** modify `session.go`, `run.go`, `config.go`; tests in `session_test.go`, `run_test.go`.
**Produces:** `(*Session) AttachLink(id uint32, rank int, build func(deliver, acked) *link) *path`; paths have `rank` and `trial`.

- New data goes to the best rank with a usable path. After a rank lost its last one, its next paths carry only test packets until enough arrived; the test doubles after each failure.
- [ ] `TestDownloadContinuesOverUDP`, `TestOneDirectionBlocked`, `TestReturnToHTTPS`, `TestFlappingHTTPSIsNotTrusted`.

### Task 4: Lab

- [ ] `noudp,cutir,cutall,quic,udpslow` and a new `block` scenario; UDP alone in `normal,loss3,bad`. Report real numbers.
