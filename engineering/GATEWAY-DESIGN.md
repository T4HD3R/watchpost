# Managed transfer design notes

## Evidence behind the scope

- A [tus client report about an interrupted chunk](https://github.com/tus/tus-js-client/issues/39) and the [offset protocol](https://tus.io/protocols/resumable-upload.html) motivated committed offsets rather than client guesses. Watchpost does not claim tus wire compatibility.
- A [filebrowser operator's missing download action](https://github.com/filebrowser/filebrowser/issues/5338) illustrates why a recipient page needs a clearly labeled primary download, with checksums and terminal commands kept secondary.
- [MinIO behind a reverse proxy](https://github.com/minio/minio/issues/7857) illustrates the difference between an internal service origin and an externally usable link. Configure the actual recipient HTTPS origin rather than trusting a request header.
- [systemd notification semantics](https://www.freedesktop.org/software/systemd/man/latest/sd_notify.html) distinguish binding a listening socket from passing a database-backed health check; Watchpost tells the supervisor when it is ready, draining, reloading, and healthy for watchdog purposes.

These are examples of reported problems, not a frequency estimate or a competitive benchmark.

## Decisions and limits

One instance owns one SQLite WAL and its CAS volume. A share retains only the digest(s), count and token hash; the operator listing cannot recover bearer URLs. Password validation and creation share a bounded Argon2id slot, separate from streaming buffers. Quick Share previews stream to a hash sink, not the CAS. Password unlock cookies are HttpOnly and scoped to one recipient route and one download route. Capped Range continuations require their transfer lease; ZIP files are generated sequentially, not buffered, and cannot resume. Revocation blocks new requests, not a response already in progress. A download admission counts when content serving starts; it is not proof of receipt.

Upload staging reserves a bounded budget, enforces ownership and authorized target at each operation, syncs the data before committing the offset, and truncates uncommitted bytes after interruption. The 8 MiB chunk is a length cap, not an allocated buffer. Complete verifies length and optional digest. A repeated complete returns the same delivery/share; it does not create a second external effect. Unfinished sessions expire after 24h idle. A maximum-sized transfer can temporarily need both staging and CAS space. A live high-availability shared mount, delta upload, arbitrary remote URL fetch, or shell execution is not part of the design.

GitOps uses names (template keys) and transaction-scoped revision checks; omission does not remove a resource. Secret environment references are restricted to a dedicated prefix and driver-declared secret fields. The operator retains a previous spec for rollback; a database downgrade requires a separately verified offline backup. No secret, bearer URL or password belongs in a ticket, screenshot or CI artifact.

MCP capability profiles never supersede HTTP authentication. A scoped rule token is still scoped. Previewed commands are short-lived within the initialized MCP session. Configuration also uses a server-side hash; storage GC, recipient links and external channel tests are never implicitly available in the default profile.
