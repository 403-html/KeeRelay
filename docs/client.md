# The sync client

`keerelay` syncs one local `.kdbx` database with a KeeRelay server. It
runs on Linux, Windows and macOS. For an automatic sync, use the
[daemon](daemon.md).

## Set up a device

Run `init` with the server address and the path of your database:

```sh
keerelay init -server https://keerelay.example:8443 ~/vault.kdbx
```

`init` does these steps:

1. It writes the settings to `config.yaml`.
2. It asks for a [code](server.md#devices) and registers this device with
   it. If the server accepts the stored token, it asks for nothing.
3. It links the database and syncs it:

| Local file | Vault on the server | Result |
| --- | --- | --- |
| Exists | Empty | Uploads the first revision. |
| Missing | Has revisions | Downloads the vault to the path. |
| Copy of a revision | Has revisions | Links the file and syncs it. |
| Other database | Has revisions | Stops. There is no common ancestor. |
| Missing | Empty | Stops. |

`init` never replaces a file that is not a copy of a revision. It is safe
to run `init` again. It does only what is missing.

`-name` sets the name of the device on the server. The default is the host
name.

## Settings

The settings are in `config.yaml`. You can write this file before you run
`keerelay init`, and change it at any time. `keerelay status` shows its
path.

```yaml
server: https://keerelay.example:8443
database: ~/vault.kdbx
key_file: ~/vault.keyx   # optional
old_key_file: old.keyx   # optional, after a change of the key file
ca_file: ca.pem          # optional, for a private CA
channel: edge            # optional, for updates: latest or edge
```

- A relative path starts at the directory of `config.yaml`.
- An unknown key is an error.
- If you move the database, change `database`. If the old file still
  exists and the new file is different, the client stops. If the old file
  is gone and the new file is different, the client asks for the master
  password. It makes sure that both files are the same database.
- If you change `server`, run `keerelay init`. The client never sends the
  token to the new address. It asks for a code and checks that the server
  has the same vault.
- `init` with a flag or a path, and `update` with `-channel`, write the
  file again, without comments.

The client always validates the TLS certificate. No setting turns this
off.

`keerelay init -server` also takes the setup string of
`keerelay-server code`. Then `init` does not ask for the code. Before it
sends the code, it compares the certificate of the server with the hash
in the setup string. If the system does not trust the certificate, the
client saves it as `server.pem` next to `config.yaml`, and sets
`ca_file` to it. If you make a new certificate for the server, run
`init` again with a new setup string.

## Sync

Run `keerelay sync`. The client compares the local file, the latest
revision and the common ancestor.

| Local changes | Remote changes | Operation |
| --- | --- | --- |
| No | No | None |
| Yes | No | Upload |
| No | Yes | Download |
| Yes | Yes | Three-way merge, then upload |

- The client finds local changes with the SHA-256 digest of the file. It
  finds remote changes with the revision number and the digest.
- An upload and a download need no master password. Only a merge and
  `keerelay conflicts` ask for it.
- `keerelay sync -dry-run` shows the operation and changes nothing. If it
  finds changes on both sides, it asks for the password to find conflicts.
- A sync has a maximum of 6 steps. The client waits after a failure. The
  wait starts at 250 ms and doubles each time.

Exit status: `0` for success, `1` for an error, `2` if conflicts need a
choice.

## Resolve conflicts

A merge with a conflict changes neither the local file nor the server.
The client stores the conflict, also for the next start.

1. Run `keerelay conflicts`. It shows both versions of each conflict. It
   hides each value that can be a secret. The title, the user name and the
   URL are visible. `-show-secrets` shows all values.
2. Select a version for each conflict. The start of the ID is enough:

   ```sh
   keerelay resolve ab2f=local 8af6=remote
   keerelay resolve -all local
   ```

   `resolve` accepts a choice only after `conflicts` showed you the current
   conflicts. If they changed in the meantime, run `conflicts` again.

3. Run `keerelay sync`. It merges with your choices and uploads the result.

The rejected version goes into the history of the entry. If you select
the deletion of an entry, the entry and its history are gone from the
database. The old revisions on the server still have them. See
[merge.md](merge.md) for the merge rules.

If the local file or the remote revision changes before step 3, the client
drops all choices and looks for conflicts again.

A deleted group stays if the other device added an entry to it. This
conflict needs no choice, and the client reports it.

## Protection of the local file

- The client makes a backup before each replacement. It keeps the last 10
  backups in the `backups` directory. It also keeps the first backup of
  each day, for the last 30 days with a backup. The name of a downloaded
  version ends with `-received`. These versions have their own limit of the
  last 50, so they do not push out the versions that you made.
- If a replacement fails, the next try does not make the same backup again.
- It writes a temporary file, syncs it and renames it.
- It reads the local file again directly before the rename. If another
  program changed the file, the client keeps the file and starts again.
  A very short time between this check and the rename remains.
- It never uploads a file that is not a complete KDBX 4 file. It never
  replaces the local file with such a revision. For KDBX 3, it finds only
  some truncated files without the password.
- A missing local file is an error, not a deletion. To get the file back,
  run `keerelay init`. It restores the file from the last sync and then
  syncs it.
- If the server has an older vault than the last sync, the client stops.
- If the server sends old data as a new revision, the client stops. See
  [Hostile server](#hostile-server).
- A database has a maximum of 256 MiB.

The check without a password finds a wrong format, a changed KDBX 4
header, a truncated file and extreme settings of the key derivation. The
limits are 2 GiB of memory, 64 threads, 2^30 AES rounds, and 64 GiB for
the memory multiplied by the iterations. Only a decryption finds all
other damage.

## Hostile server

A server cannot read the database, but it can send a wrong file. The
client has these protections:

- It remembers the digests of the last 10000 synced revisions. If one of
  them comes back as a new revision, the client stops. After a planned
  restore on the server, run `keerelay sync -accept-revision <number>`.
- It also remembers uploads that the server said had failed. If one of them
  comes back after a newer upload, the client stops.
- It accepts a new master key from the server in a merge only with
  `keerelay sync -accept-key`.
- It checks the header of a KDBX 3 file with the digest in the encrypted
  data. KDBX 4 has a stronger protection. Use KDBX 4 if you can.

These risks remain:

- A download has no password check. A hostile server can replace the local
  file with an unrelated file or with an old file that this device did not
  have. Before the replacement, the client makes a backup.
- If the database does not open after a sync, do not type an old password.
  Restore a file from `backups` and examine the server.

## Common ancestor and recovery

The common ancestor is the last remote revision whose changes are all in
the local file. The client keeps it as an encrypted snapshot.

A merge has these steps:

1. Record the digest of the result in the state.
2. Replace the local file.
3. Set the merged remote revision as the common ancestor.
4. Upload the result like any other local change.

After a crash, the record tells the next sync if step 2 is complete. The
client also records each upload before it starts. If the response is lost,
the next sync finds the revision on the server.

After each sync, the client tells the server its common ancestor. The
retention of the server then keeps this revision.

## Master key

If one device changes the master password or the key file, the merged
database uses the new key. The client asks for each password that it
needs. If the new key comes from the server, run `keerelay sync
-accept-key`. Use this flag only if you changed the key on another device.

If you change the key file, set `key_file` to the new file and
`old_key_file` to the old file. The client tries the password with each
file and without a file. After all devices are in sync, remove
`old_key_file`.

If both devices change the key in different ways, the client stops.
Set the same key on both devices, and sync again.

## Secrets

| Secret | Location |
| --- | --- |
| Device token | The credential store: Secret Service, macOS Keychain or Windows Credential Manager. |
| Code | Not stored. It works one time, for 20 minutes. |
| Master password | Not stored. The client asks for it or reads `KEERELAY_PASSWORD`. The daemon keeps it in memory after `unlock`. |

- A token is never a flag or an argument.
- If the standard input is not a terminal, the client reads one line for
  each secret.
- On Linux, the client needs a Secret Service, for example GNOME Keyring
  or KWallet. A system without one cannot store the token.
- A key file stays in its place. The state has only its path.
- The client decrypts and merges in memory. It never writes a plaintext
  database.

## Files

The directory is `keerelay` in the configuration directory of the user,
for example `~/.config/keerelay`. `KEERELAY_CONFIG_DIR` selects another
directory. Use one directory for each linked vault.

```
keerelay/
  .lock          held by the running command or sync
  config.yaml    the settings, you can edit this file
  device.json    the server address and the device ID
  state.json     the path, digests, conflict UUIDs and choices
  snapshots/     the encrypted common ancestor and conflict revision
  backups/       the replaced databases, encrypted
  daemon.json    the last status of the daemon
  daemon/        the lock and the socket of the daemon
```

Only the user can read these files. If other users can write to the
directory, the client stops.

## Commands

| Command | Description |
| --- | --- |
| `init [file]` | Set up this device and do the first sync. |
| `sync` | Upload, download or merge the changes. |
| `status` | Show the settings and the conflicts, without the server. |
| `conflicts` | Show both versions of each conflict. |
| `resolve <id>=local` | Select a version for a conflict. |
| `install` | On Linux, copy the programs to `~/.local/bin` and add the application menu entry. Run it again for an update. |
| `update` | On Linux, download the newest release and install it. `-channel` selects `latest` or `edge`. See [Updates](#updates). |
| `version` | Show the commit and the date of the build. |
| `daemon`, `pause`, `resume`, `unlock`, `lock` | Control the automatic sync. See [daemon.md](daemon.md). |
| `reset` | Revoke this device on the server, and delete the token and the sync state. The database, the backups and `config.yaml` stay. For a copy, `reset` also deletes its settings. |

If `reset` cannot reach the server, revoke the device on the server with
`keerelay-server revoke <id>`.

## Updates

`keerelay update` works on Linux, after `keerelay install`.

| Channel | What you get |
| --- | --- |
| `latest` | The newest version, for example `v0.1.0`. This is the default. |
| `edge` | The latest build of `main`. It is not a tested release. |

There is no version yet, only `edge`. Run `keerelay update -channel edge`. KeeRelay
keeps the channel in `config.yaml`, and the next update uses it too.

**Caution:** A change from `edge` to `latest` can install an older build.

The command has these steps:

1. It downloads the archive and `SHA256SUMS` of the release from GitHub.
   If the checksum is wrong, it installs nothing.
2. If you already have this build, it changes nothing.
3. The new program runs its `install`. This also starts the daemon again,
   if the daemon starts at login.

KeeRelay connects to GitHub only when you run this command.

**Caution:** The checksum finds a damaged download. It comes from the same
place as the archive, so it does not protect you if somebody controls the
release. For this, download the archive and run `gh attestation verify`
before the installation.

## Copies

One computer can have up to 8 copies of the vault, for example one on its
disk and one on a USB drive. Each copy is a device on the server, with
its own code, token and merge base.

1. Run `keerelay-server code` on the server.
2. Run `keerelay -copy usb init /media/usb/vault.kdbx`. Type the code.

`-copy <name>` comes before the command and works with each command, for
example `keerelay -copy usb status`. A name has 1 to 32 lowercase letters,
digits and hyphens. The settings of a copy are in `copies/<name>` in the
settings directory. The device name on the server is the computer name
and the copy name, for example `laptop-usb`.

- Two copies cannot use the same database file.
- The token of a copy is in the credential store of this computer. On
  another computer, the drive needs its own code.
- When the file of a copy is not there, the status is `away`. The sync
  starts again when the file is back.
- To remove a copy, run `keerelay -copy usb reset`. The database file stays.

The daemon and the tray client show all copies. See
[daemon.md](daemon.md#copies) and [tray.md](tray.md#menu).
