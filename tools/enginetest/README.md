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

The Iran server must accept, from the other one, the TCP port, the UDP range and ping. The server abroad must accept
the TCP port from Iran for `no-tunnel`, the line without any tunnel. So the port must be free on both servers.

The Dalan Tunnel asks for BBR on its own connections, while BackPack and Backhaul are told to leave the servers'
settings alone. Compare `sysctl net.ipv4.tcp_congestion_control` on both servers before reading much into a lead.
