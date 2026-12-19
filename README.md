<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/keerelay-lockup-dark.svg">
    <img src="docs/assets/keerelay-lockup.svg" alt="KeeRelay" width="420">
  </picture>
</p>

<h3 align="center">Self-hosted, offline-first sync for KeePass databases</h3>

<p align="center">
  Every device keeps a full, editable copy of your <code>.kdbx</code>.<br>
  A small Go server relays the encrypted file, and your devices do the merging, entry by entry.
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-2348DC" alt="License: AGPL-3.0"></a>
  <img src="https://img.shields.io/badge/server-Go-2348DC" alt="Server: Go">
  <img src="https://img.shields.io/badge/status-early%20development-7D95FF" alt="Status: early development">
</p>

<p align="center">
  <a href="#how-it-works">How it works</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#merging-and-conflicts">Merging and conflicts</a> ·
  <a href="#security-model">Security model</a>
</p>

---

- **Local-first.** Each device works on its own complete database, online or not.
- **Zero-knowledge.** The server only ever stores encrypted files. Decryption and merging happen on your devices.
- **Three-way merge.** Changes are merged per entry against the last common version, and real conflicts are shown to you instead of being silently overwritten.
- **Safe writes.** Revision history and concurrent-write protection mean a bad sync can always be rolled back.

> [!NOTE]
> KeeRelay is in early development and not ready for real passwords yet. Keep your usual backups.

## How it works

KeeRelay is independent of the password manager you use. Your KeePass app keeps opening and saving a normal `.kdbx` file, and KeeRelay works around it:

1. **On each device**, a background daemon watches your database. When you save, it uploads the new encrypted file. When another device has saved, it downloads that version.
2. **On your server**, a small Go service (one Docker container on a NAS or private server) stores each revision of the encrypted file and makes sure two devices can't overwrite each other's upload.
3. **Back on the device**, the daemon unlocks both copies locally, merges them entry by entry, and writes the result back to your database.

If a device is offline, it keeps working on its own copy and syncs the next time it can reach the server.

## Quick start

There is no release yet. Setup instructions for the server (Docker) and the client (daemon, CLI and tray app) will be added here with the first release.

## Merging and conflicts

KeeRelay does a three-way merge: it compares your copy and the other device's copy against the last version both of them had.

- An entry changed on only one side takes that change.
- Different entries changed on each side are both kept.
- An entry added or deleted on one side is added or deleted in the result.
- The same field of the same entry changed differently on both sides is a **conflict**. KeeRelay never picks a winner silently. It keeps both versions and asks you which one to keep.

Every merge produces a report of what changed, and every revision stays on the server, so a merge can be undone.

## Security model

KeeRelay assumes the server can be read by someone else, and is built so that this reveals nothing useful.

- **The server only sees encrypted files.** It stores and serves `.kdbx` files as opaque blobs. It never receives your master password, key file or any decrypted data.
- **All decryption and merging happen on your devices.** Your credentials stay with the client, which unlocks the database locally to merge it.
- **The server can't change your passwords.** A tampered file fails KeePass's own integrity checks when a client opens it, so it is rejected instead of merged.
- **Writes are checked against the revision the client last saw.** An upload based on an old revision is refused, so a stale or racing device can't wipe out newer changes.
- **Nothing is lost on a bad sync.** Earlier revisions stay on the server and can be restored.

What the server *can* see: when a database changes, how big it is, and which devices sync it. If that matters to you, run the server on a network you control and put it behind TLS.

## License

KeeRelay is licensed under the [GNU Affero General Public License v3.0](LICENSE).
