# Files: a file manager for the servers

Status: design approved by the owner on 2026-12-31 (clickable mock), built for 0.8.3.

## Why

The owner keeps files for users (apps, guides, videos) on the servers and had to use SSH for every one of them. The
page covers the whole round: put a file on any server, manage it there, and give it away with one link.

Goals: upload, download, share with a link; every server of the panel, not only the main one; large files over lines that
break. Not goals: a sync client, accounts for guests, video previews (they would need ffmpeg on every server).

## Decisions

- System folders are view and download only, and open for changes for 15 minutes with the panel password (owner's pick).
- The panel's database, keys and certificates can never be shared, and its own folders never change from here.
- A link lives on the subscription address, never the panel's. The guest page names no panel. Every kind of dead link
  gives the same Not found.
- Link choices: 1 hour, 1 day (default), 7 days or no end; no limit, once or 5 downloads; a password made by the panel,
  shown once. Five wrong tries lock the link for 10 minutes. One guest counts once for 24 hours, so resuming is free.
- A file on a node goes through the main server by default, which opens inside Iran, or straight from the node.
- Deleting moves to a trash for 30 days and stops the links of the file; moving and renaming keep them.

## Approaches

Upload in resumable parts of our own was chosen over one long request, which the 30 s limits of both servers and
filtered lines break, and over tus, whose library brings a second store and its own locks for what is three endpoints.
System folders are changed by a short `systemd-run` unit instead of widening the unit of the panel, which would remove
its protection for everything else it runs.

How the parts fit together: `docs/architecture.md`, section 5.7.4.
