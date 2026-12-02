# Dalan 0.7.8 — release notes

Joining a main panel from a button.

## Added

- **Join a main panel** on the Nodes page. Paste the command the main panel showed under **Add node with a command**, or just its `dalan://enrol/` link, and this server becomes a node of that panel, exactly as `dalan enrol` does. It is for servers with no shell, such as a git-only host, where the command could not be run. The route is `POST /panel/api/enrolments/join`; the link works once and expires 30 minutes after the main panel made it.

## Limits

- The tunnel engine (BackPack or Rakhsh) must already be installed on the joining server, and the main panel's web address in the command must be reachable from it.
