# Direct download on a tunnel card

Status: design approved by the owner on 2026-12-28 (clickable mock: the switch on the tunnel card).

## Why

Datacenters in Iran bill or limit the traffic of the entry server. With XHTTP's split path a user uploads
through the Iran server and the tunnel, and downloads straight from the server abroad, so nearly all bytes skip
the Iran server. Dalan could already carry such a config, but only by hand: an inbound on the node, a forwarded
port, a second address, matching keys. This makes it one switch.

Goals: one switch per tunnel; the owner types remark, port, clients, total flow and duration; Dalan fills XHTTP and
REALITY; the port is tested from outside before any client gets the config; switching off removes everything.

Not goals: a spare config (the owner has them), hiding the foreign address (users must see it), beating filtering.

## How it works

- The inbound is VLESS, XHTTP, REALITY on the node (`NodeID`), on port P, share address = this server.
- The tunnel forwards P here to `127.0.0.1:P` there, so uploads reach the same inbound.
- The link's `downloadSettings` name the node's share address, P and the same REALITY keys.
- XHTTP mode is `auto`: with a download part the core picks stream-up, never stream-one.

`ServerTunnel.direct` (one JSON column, added by AutoMigrate, null when off) holds the inbound id, the port, the
chosen clients, the days, whether the port has answered, and why the last test failed.

## Flow

1. The switch opens the fields. `GET /tunnels/direct/:id` gives a free port, fresh keys, path and short ID.
2. `POST /tunnels/direct/:id` checks everything first (port free here, also against other tunnels' forwards; the
   inbound code checks the node), makes the inbound, then stores the forward and sends the node its end. If the
   node refuses, the inbound is removed again.
3. `POST /tunnels/direct/:id/check` completes a TLS handshake for the REALITY name twice, straight to the node's
   address and through this server's forwarded port. A REALITY listener passes strangers to its target, so a right
   certificate proves the port is open, Xray listens there and the target answers. It retries for 15 seconds and the card asks three times,
   because the node picks the inbound up on its next sync.
4. Only when both ways answered are the chosen clients added. Direct download has no fallback in the core: a closed
   port would leave users with a dead config.
5. `POST /tunnels/direct/:id/off` deletes the inbound and takes the forward out.

A failed test keeps the inbound, says which part failed (port closed, another program answers, the tunnel does not
bring it), and offers "Check again".

## Keeping it right afterwards

- The forward is part of the tunnel: editing the tunnel cannot drop it.
- Saving the inbound anywhere (Inbounds page, REALITY watch) rebuilds the download part from the inbound's own path,
  keys and name. Its port changes only on the card, because the forward must move with it.
- An inbound deleted elsewhere marks the switch off in the same transaction. The tunnel watch job then removes the
  forward and tells the node, and tries again while the node is away. (SQLite reuses ids, so a stale id is unsafe.)
- Deleting the tunnel deletes the inbound.

## Where the switch does not work

Said on the card in place of the switch: the other end was not made from this panel (no node to put the inbound
on); a Rakhsh shabdiz carrier (one UDP forward only); a tunnel that sends a PROXY header (`proxy_protocol`,
`realClientIp`), because direct downloads carry none and one inbound cannot take both.

## Approaches considered

- A dialog with a form, or a route map: shown to the owner, who picked the switch.
- An inbound on the Iran server routed into the tunnel: the download part must end in the same Xray process, so it
  has to be on the node.
- Deriving the forward at render time instead of storing it: the forwarding engines read the list from the setup
  link on both ends, so it has to be in the stored list.
