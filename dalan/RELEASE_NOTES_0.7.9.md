# Dalan 0.7.9 — release notes

C-Tunnel installs the system tools it needs by itself.

## Fixed

- **Creating a C-Tunnel tunnel failed** with "C-Tunnel needs iptables on this server" on a server without `iptables` (often a node abroad on a fresh image), and the main panel then showed "the node did not take its end of tunnel". Now the server that lacks `iptables`, `ip` or `bash` installs it with its own package manager (`apt-get`, `dnf`, `yum` or `apk`), on the main panel and on a node alike. An install that is still running after a few seconds finishes in the background and the panel asks you to try again in a minute. If the install fails, for example on a server with no internet and no reachable package mirror, the error gives the package manager's reason and the command to run by hand.

## Upgrading

Nothing to migrate. The node needs 0.7.9 too, since the install runs on whichever server lacks the tool.
