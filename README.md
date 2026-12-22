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
  <img src="https://img.shields.io/badge/status-beta%20testing-7D95FF" alt="Status: beta testing">
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#how-it-works">How it works</a> ·
  <a href="#security-model">Security model</a> ·
  <a href="#status">Status</a>
</p>

---

- **Local-first.** Each device works on its own full database, online or offline.
- **Zero-knowledge.** The server stores only encrypted files. Only your devices decrypt and merge.
- **Three-way merge.** The merge compares each entry with the last shared version. Conflicts are explicit.
- **Safe writes.** The server keeps revision history and blocks concurrent writes.
- **Easy setup.** A new device needs only a short code, for example `123-456`. There is no admin token.

> [!NOTE]
> KeeRelay is in beta testing. Keep a separate backup of your database, and
> report problems in the [issues](https://github.com/403-html/KeeRelay/issues).

## Quick start

### 1. Start the server

You need Docker on the server. Replace `nas.local` with the host name or
the IP address that the devices use for the server.

```sh
# Make a certificate. Run it one time.
docker run --rm -v keerelay:/data ghcr.io/403-html/keerelay-server:edge \
  cert -host nas.local

# Start the server.
docker run -d --name keerelay --restart unless-stopped \
  -p 8443:8443 -v keerelay:/data ghcr.io/403-html/keerelay-server:edge

docker ps     # the status of keerelay is "healthy"
```

The certificate stays in the `keerelay` volume. You do not copy it to
the devices, because the setup string checks it.

<details>
<summary>Use Docker Compose, your own certificate or a reverse proxy</summary>

The `deploy` folder has a `docker-compose.yml` and the settings file
`keerelay.yaml`:

```sh
git clone https://github.com/403-html/keerelay.git
cd keerelay/deploy
docker compose run --rm keerelay cert -host nas.local
docker compose up -d
```

For a certificate of a public CA or a reverse proxy, see
[docs/server.md](docs/server.md).

</details>

### 2. Install the client

**Caution:** The edge prerelease is the latest build of `main`. It is not
a tested release.

1. Download the archive for your system from the
   [edge prerelease](https://github.com/403-html/keerelay/releases/tag/edge).
2. Optional: check that GitHub built the archive from this repository.
   You need the [GitHub CLI](https://cli.github.com) 2.49 or later.
   `SHA256SUMS` in the prerelease has the checksums.

   ```sh
   gh attestation verify <archive> -R 403-html/keerelay
   ```

3. Unpack it. On macOS and Windows, use a folder that stays.
4. On Linux, run this in the unpacked folder. You do not need `sudo`:

   ```sh
   ./keerelay install
   ```

   It copies the programs to `~/.local/bin` and adds KeeRelay to the
   application menu. If the directory is not in your `PATH`, it shows the
   line to add.

**To update on Linux,** run `keerelay update -channel edge`. The next time,
`keerelay update` is enough. There is no version yet, only `edge`. The
command checks the checksum and starts an installed daemon again. Then click **Quit** in the tray and open
KeeRelay again. On other systems, download the new archive.
`keerelay version` shows the build.

<details>
<summary>Build the programs yourself</summary>

You need Go and `make`:

```sh
git clone https://github.com/403-html/keerelay.git
cd keerelay
make dist
```

The archive is in `dist/`. On Linux, keep `keerelay-ui` in the same folder
as `keerelay`. It shows the windows of the tray.

</details>

### 3. Connect each device

1. Open KeeRelay from the application menu. On macOS and Windows, open
   `keerelay` with a double click. It starts the daemon, shows an icon in
   the tray and opens the setup.
2. On the server, run this to get a setup string:

   ```sh
   docker exec keerelay /keerelay-server code
   ```

   With Docker Compose, run `docker compose exec keerelay /keerelay-server code`
   in `deploy`.

3. Paste the setup string into the setup window. If you closed the window,
   click the tray icon and then **Set up this device…**. Example:
   `keerelay://nas.local:8443/123-456/K7Q2-M9XD-4HPA-R3TW`.
4. On the first device, select your database. On each other device, select
   **Download it…** and where to save it.
5. Select **Start at login**, so that KeeRelay also runs after a restart.

The first device uploads its database, and each other device downloads
it. A setup string works one time, for 20 minutes. It also has a hash of
the certificate, so a certificate that you made yourself needs no copy. Before you
select **Start at login**, read the caution for
[password managers](docs/daemon.md#password-managers). The tray
client is not tested on macOS and Windows yet.

<details>
<summary>Connect a device in a terminal</summary>

If `keerelay` is in your `PATH`, leave out the `./` in these commands.

To start the tray icon and the daemon from a terminal, run
`nohup ./keerelay tray -daemon >/dev/null 2>&1 &`.

To connect without the tray, run:

```sh
./keerelay init -server 'keerelay://nas.local:8443/123-456/K7Q2-M9XD-4HPA-R3TW' ~/vault.kdbx
./keerelay daemon install
./keerelay status
```

You can also give the address, for example `-server https://nas.local:8443`.
Then `init` asks for the code. For a certificate that you made yourself,
also give `-ca-file cert.pem`. On Windows, start `keerelay daemon` yourself. See
[docs/client.md](docs/client.md).

</details>

## How it works

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/keerelay-flow-dark.svg">
    <img src="docs/assets/keerelay-flow.svg" alt="Two computers each keep a full copy of the database. Each one uploads its changes to the server and downloads the changes of the other. The server keeps encrypted revisions. The daemon on each computer decrypts and merges." width="960">
  </picture>
</p>

Your KeePass app saves a normal `.kdbx` file. The daemon uploads each
save, and downloads the new revisions of other devices. If both sides
changed, it merges them on the device, three-way and entry by entry. A
conflict waits for your choice, so it never loses data. See
[docs/merge.md](docs/merge.md).

- **Devices:** the server owner runs `keerelay-server code`, `devices`
  and `revoke <id>`. A device sees only the number of other devices.
- **Copies:** one computer can sync more copies, for example on a USB
  drive. Click **Settings, Add a copy…** in the tray. An unplugged drive
  shows "File not there" and syncs when it is back. See
  [docs/client.md](docs/client.md#copies).

## Security model

- The server stores only encrypted `.kdbx` files. It never gets your
  master password, your key file or decrypted data.
- A changed file fails the integrity checks, and the client rejects it.
- The server rejects an upload that starts from an old revision. Old
  revisions stay, so you can restore them.
- There is no admin token. A code works one time, for 20 minutes, and
  only a user with access to the server makes it.

The server can see when a database changes, the file size and which
devices sync. Run it on a network that you control, behind TLS.

## Status

| Part | Status | Documentation |
| --- | --- | --- |
| Merge engine | Ready | [docs/merge.md](docs/merge.md) |
| Sync server | Ready | [docs/server.md](docs/server.md) |
| Sync client (CLI) | Ready | [docs/client.md](docs/client.md) |
| Background daemon | Ready | [docs/daemon.md](docs/daemon.md) |
| Codes and copies | Ready | [docs/server.md](docs/server.md#devices), [docs/client.md](docs/client.md#copies) |
| System tray client | Ready on Linux, not tested on macOS and Windows | [docs/tray.md](docs/tray.md) |

See [docs/architecture.md](docs/architecture.md) for the code layout.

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
