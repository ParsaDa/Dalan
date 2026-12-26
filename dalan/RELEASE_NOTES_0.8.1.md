# Dalan 0.8.1 — release notes

A cleaner panel, a speed test you can rely on, and a connection test for all three engines. Update every server, nodes included.

## New

- **The connection test covers BackPack, Rakhsh and C-Tunnel.** It asks which engine to test, builds a real tunnel for every method between your two servers, and shows ping, jitter, loss, download and upload for each, with the best one marked. Before, it tested C-Tunnel only.
- **Speed test between the two servers for reverse-tag tunnels** (VLESS reverse configs), on the Tunnels page and in Outbounds.
- **One speed test window everywhere.** It says what the test is doing, can stop it, explains a failure and what to do about it, and lists earlier tests with their dates. Each tunnel's row shows its last result, and **Test all** measures every tunnel in turn.

## Speed test: more exact

- The upload is what the other server really received. Before, a tunnel with large buffers showed more than it carries.
- The ping under load and the data used are shown.
- Through Rakhsh the upload could end with no result although the tunnel worked. Fixed.
- When a test fails halfway, what was measured stays.
- A second test waits in line instead of failing.

## Looks and layout

- Everything the design review of 0.8.0 found is fixed: dialogs that lost their style, buttons too faint to read, the ultra-dark theme, addresses shown mirrored in Persian, cut-off columns in the client list, and more.
- The dashboard puts alerts first and tools last, the Tunnels page puts the tunnels above the engines, long forms always show **Save**, and phones get one main button with a menu.
- The Persian panel uses one word for one thing and one rule for digits.
- "About to expire" means the same on the dashboard and in the client filter: seven days unless you set another number.

## Upgrading

- Update both ends of a tunnel. The connection test and the reverse-tag speed test need 0.8.1 on both servers. No tunnel has to be made again.
- For the connection test, three ports must be open on both servers over TCP and UDP: 7711 to 7713 unless you choose others.

## Not included

- Two Rakhsh methods that work only over IPv6 are skipped by the connection test.
- The new texts of this version are in Persian and English; the other languages show them in English.

## Tested

Automated tests, plus the three real engines between two panels on one machine, where every IPv4 method of each engine connected and was measured. Nothing here has run across a real filtered link yet.
