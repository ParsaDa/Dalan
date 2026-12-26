# Dalan 0.8.1 — release notes

A new look with themes, a speed test you can rely on, and a connection test for all three engines. Update every server, nodes included.

## A new look

- **Calmer color.** Your panel color now marks what matters: the main button, the selected item and live traffic. The rest steps back.
- **The dashboard opens with one big card:** users online, speed now, tunnels up and the ping to a node, with the live chart starting right beside them.
- **Tunnels are small cards, three in a row,** each with a lit beam in the color of the server you are viewing. The beam gets thicker as more traffic passes, for BackPack, Rakhsh and C-Tunnel, and breaks when the tunnel is down. The table is one click away.
- **The sign-in page opens like a corridor.** The arches light one by one from the outside in. Devices set to reduced motion skip it.
- **Themes, a new page under Certificates:** Original, Day and night (the light follows the hour), Color glow, Orosi (stained glass in your panel color) and your own photo behind glass cards. The theme and the photo are kept on that device only and are never sent to the server.

## New

- **The connection test covers BackPack, Rakhsh and C-Tunnel.** It asks which engine to test, builds a real tunnel for every method between your two servers, and shows ping, jitter, loss, download and upload for each, with the best one marked. Before, it tested C-Tunnel only.
- **The connection test draws the ways between your two servers.** Every method is a line from one server to the other: it moves while it is tested, turns red halfway when it is blocked, and turns green when it arrives. The best one ends up thick, and the full table stays below.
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
- The dashboard puts alerts right after the live figures and tools last, the Tunnels page puts the tunnels above the engines, long forms always show **Save**, and phones get one main button with a menu.
- The Persian panel uses one word for one thing and one rule for digits.
- "About to expire" means the same on the dashboard and in the client filter: seven days unless you set another number.

## Upgrading

- Update both ends of a tunnel. The connection test and the reverse-tag speed test need 0.8.1 on both servers. No tunnel has to be made again.
- For the connection test, three ports must be open on both servers over TCP and UDP: 7711 to 7713 unless you choose others.

## Not included

- The live speed on a tunnel card shows on its entry server, where Xray counts the traffic. The exit end, and a tunnel that only forwards ports, show the ping or "Connected" instead.
- Two Rakhsh methods that work only over IPv6 are skipped by the connection test.
- The new texts of this version are in Persian and English; the other languages show them in English.

## Tested

Automated tests, plus the three real engines between two panels on one machine, where every IPv4 method of each engine connected and was measured. Nothing here has run across a real filtered link yet.
