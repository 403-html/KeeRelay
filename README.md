<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/keerelay-lockup-dark.svg">
    <img src="docs/assets/keerelay-lockup.svg" alt="KeeRelay" width="420">
  </picture>
</p>

<h3 align="center">Self-hosted, offline-first sync for KeePass databases</h3>

<p align="center">
  Every device keeps a full <code>.kdbx</code> database that you can edit.<br>
  A small Go server stores the encrypted file. Your devices do the merge.
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-2348DC" alt="License: AGPL-3.0"></a>
  <img src="https://img.shields.io/badge/server-Go-2348DC" alt="Server: Go">
  <img src="https://img.shields.io/badge/status-early%20development-7D95FF" alt="Status: early development">
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#how-it-works">How it works</a> ·
  <a href="#merges-and-conflicts">Merges and conflicts</a> ·
  <a href="#security-model">Security model</a> ·
  <a href="#status">Status</a>
</p>

---

- **Local-first.** Each device works on its own full database, online or offline.
- **Zero-knowledge.** The server stores only encrypted files. Only your devices decrypt and merge.
- **Three-way merge.** The merge compares each entry with the last shared version. Conflicts are explicit.
- **Safe writes.** The server keeps revision history and blocks concurrent writes.

> [!NOTE]
> KeeRelay is in early development. Do not use it for real passwords yet.

## Quick start

### 1. Start the server

You need Docker on the server. Replace `nas.local` with the host name of
your server.

```sh
git clone https://github.com/403-html/keerelay.git
cd keerelay/deploy

# Make the admin token and a certificate.
openssl rand -base64 32 > admin-token.txt
mkdir certs
openssl req -x509 -newkey rsa:3072 -nodes -days 365 \
  -subj "/CN=nas.local" -addext "subjectAltName=DNS:nas.local" \
  -keyout certs/key.pem -out certs/cert.pem

# The server runs as user 65532 and must read the key.
sudo chown 65532 certs/key.pem

docker compose up -d
docker compose ps     # the status is "healthy"
```

If you have a certificate from a public CA, put it in `certs/` and skip
`openssl req`. See [docs/server.md](docs/server.md) for a reverse proxy
and all settings.

### 2. Connect a device

You need Go on the device. Build the client:

```sh
git clone https://github.com/403-html/keerelay.git
cd keerelay
go build -o keerelay ./cmd/keerelay
```

Copy `deploy/certs/cert.pem` from the server to the device. Then run:

```sh
./keerelay init -server https://nas.local:8443 -ca-file cert.pem ~/vault.kdbx
```

Paste the token from `admin-token.txt` when the command asks for it. With
a certificate from a public CA, you do not need `-ca-file`.

- On the first device, `init` uploads your database.
- On each other device, run the same command. `init` downloads the
  database to the path.

### 3. Sync

```sh
./keerelay sync
```

Run `sync` after you save the database, and before you edit it on another
device. The background daemon is not ready yet. If both devices changed
the same field, `sync` tells you how to select a version. See
[docs/client.md](docs/client.md) for the settings and the conflicts.

## How it works

KeeRelay does not depend on a password manager. Your KeePass app opens
and saves a normal `.kdbx` file. KeeRelay works around that file.

This is the goal. Until the daemon is ready, `keerelay sync` does its work.

1. A background daemon on each device watches the database. When you
   save, the daemon uploads the encrypted file.
2. The Go server runs in Docker on a NAS or a private server. The server
   stores each revision and blocks concurrent writes.
3. When another device saved a new revision, the daemon downloads it.
   The daemon decrypts both files on the device and merges them.

A device without a connection works on its own database. The daemon
syncs the changes when the device is online again.

## Merges and conflicts

The merge is three-way. It compares the local database and the remote
database with `base`, the last version that both devices had.

- The merge identifies entries and groups by UUID. It never uses titles.
- A change on one side goes into the result.
- Changes to different fields of one entry both go into the result.
- Different changes to the same field are a conflict, for example
  `modify_modify` or `delete_modify`.
- An unresolved conflict never loses data. You choose `local` or
  `remote` for each conflict.

Each merge writes a report of all changes and conflicts. See
[docs/merge.md](docs/merge.md) for all rules and the report format.

## Security model

KeeRelay expects that other people can read the server. The design makes
sure that this shows nothing useful.

- The server stores `.kdbx` files as opaque data. It never gets your
  master password, your key file or decrypted data.
- Only client devices decrypt, merge and encrypt the database.
- Each save uses a new master seed, IV, KDF salt and inner stream key.
- A changed file fails the integrity checks of KDBX. The client rejects it
  and does not merge it.
- The server rejects an upload that starts from an old revision. A device
  with old data cannot overwrite newer changes.
- Old revisions stay on the server, so you can restore them.

The server can see when a database changes, the file size and which
devices sync. Run the server on a network that you control, behind TLS.

## Status

Milestone 1, the KDBX merge engine, is a Go library and a command:

```sh
export KEERELAY_PASSWORD='...'
go run ./cmd/keerelay-merge -base base.kdbx -local home.kdbx -remote travel.kdbx
```

Milestone 2, the sync server, stores the encrypted revisions. It runs
in Docker. See [docs/server.md](docs/server.md) for the steps.

Milestone 3, the sync client, is the `keerelay` command. It syncs a local
database and resolves conflicts. See [docs/client.md](docs/client.md).

See [docs/merge.md](docs/merge.md) for the merge rules and the report format,
[docs/server.md](docs/server.md) for the server and its API, and
[docs/architecture.md](docs/architecture.md) for the code layout.

## Development

```sh
make check    # the same checks as CI
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for how to contribute and
[CLAUDE.md](CLAUDE.md) for the project rules.

## License

KeeRelay - self-hosted, offline-first synchronization for KeePass databases.
Copyright (C) 2026  Tymoteusz Stępień <t.stepien@fireside.sh>

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program.  If not, see <https://www.gnu.org/licenses/>.
