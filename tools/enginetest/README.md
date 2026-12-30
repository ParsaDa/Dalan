# enginetest

Compares tunnel engines between two real servers without a panel. It lives in one folder, installs nothing, opens
its ports only while it runs and changes neither the firewall nor the servers' network settings.

Build it on an amd64 Linux machine with Go 1.27 (`openssl` is needed for `init`; the servers must be amd64 too).
`init` copies the program itself into the kit, so on a Mac do both steps in a Linux container:

    CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o enginetest ./tools/enginetest
    ./enginetest init -iran IP -abroad IP -domain NAME -port 8443 -udp 20480-21503 -dir kit

`init` downloads the other engines (checksums are pinned) and writes a new secret and a test certificate into `kit`.
Copy the whole folder to both servers, then on each of them, as root and with its own side:

    ./enginetest check -side iran
    ./enginetest run -side iran -start 2026-12-29T19:30:00Z -rounds 3

Both ends follow the clock, so `-start` must be the same and the clocks within 2 seconds. Every engine gets 65
seconds. `./enginetest report results-iran.jsonl` prints the table. `plan.json` and the certificate hold secrets.

## What the route lets through

`probe` maps the filter instead of comparing engines. Every kind of connection is opened from both servers, three
times, with data in both directions, and the report says whether it passed, was cut after so many packets or MB, was
slowed or never connected:

    ./enginetest probe -side iran -start 2026-12-30T01:00:00Z -rounds 6 -every 4h
    ./enginetest report probe-iran.jsonl probe-abroad.jsonl

It runs `tls`, `udp` and `ping`, the ways the Dalan Tunnel takes: about 4 minutes and 200 MB a round. The kinds
`random` (TCP that looks like nothing known), `quic` and `http` draw more attention, so they run only when named
with `-kinds`. No probe is free of that risk: use a server abroad that carries no users if you can. The domain is
named only in connections to the Iran server, which it belongs to. `probe` uses the first port of the UDP range.

A single "NOTHING ARRIVED" is chance; the same place in all three tries is a rule. `quic` has no BBR, so for it
only "slow" is said.

## Ports and settings

The Iran server must accept, from the other one, the TCP port, the UDP range and ping. The server abroad must accept
the TCP port from Iran for `no-tunnel`, the line without any tunnel, and for `probe` also the first UDP port and
ping. So the port must be free on both servers.

The Dalan Tunnel asks for BBR on its own connections, while BackPack and Backhaul are told to leave the servers'
settings alone. So compare its lead with `no-tunnel-bbr`, the bare line with BBR; `check` prints what each server uses.
