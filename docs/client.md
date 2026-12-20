# The sync client

`keerelay` syncs one local `.kdbx` database with a KeeRelay server. It
runs on Linux, Windows and macOS.

## Set up a device

Run `init` with the server address and the path of your database:

```sh
keerelay init -server https://keerelay.example:8443 ~/vault.kdbx
```

`init` does these steps:

1. It writes the settings to `config.yaml`.
2. It asks for a token. With the admin token of the server, it registers
   this device. With the token of a registered device, it uses that device.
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
ca_file: ca.pem          # optional, for a private CA
```

- A relative path starts at the directory of `config.yaml`.
- An unknown key is an error.
- If you move the database, change `database`. If the old file still
  exists and the new file is different, the client stops.
- If you change `server`, run `keerelay init`. The client never sends the
  token to the new address. It asks for a token and checks that the server
  has the same vault.
- `init` with a flag or a path writes the file again, without comments.

The client always validates the TLS certificate. No setting turns this
off.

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
  backups in the `backups` directory.
- It writes a temporary file, syncs it and renames it.
- It reads the local file again directly before the rename. If another
  program changed the file, the client keeps the file and starts again.
  A very short time between this check and the rename remains.
- It never uploads a file that is not a complete KDBX 3 or 4 file. It
  never replaces the local file with such a revision.
- A missing local file is an error, not a deletion. To get the file back,
  run `keerelay init`.
- If the server has an older vault than the last sync, the client stops.

The check without a password finds a wrong format, a changed KDBX 4
header and a truncated file. Only a decryption finds all other damage.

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
needs. If both devices change the key in different ways, the client stops.
Set the same key on both devices, and sync again.

## Secrets

| Secret | Location |
| --- | --- |
| Device token | The credential store: Secret Service, macOS Keychain or Windows Credential Manager. |
| Admin token | Not stored. `init` asks for it or reads `KEERELAY_ADMIN_TOKEN`. |
| Master password | Not stored. The client asks for it or reads `KEERELAY_PASSWORD`. |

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
  .lock          held by the running command
  config.yaml    the settings, you can edit this file
  device.json    the server address and the device ID
  state.json     the path, digests, conflict UUIDs and choices
  snapshots/     the encrypted common ancestor and conflict revision
  backups/       the last 10 replaced databases, encrypted
```

Only the user can read these files.

## Commands

| Command | Description |
| --- | --- |
| `init [file]` | Set up this device and do the first sync. |
| `sync` | Upload, download or merge the changes. |
| `status` | Show the settings and the conflicts, without the server. |
| `conflicts` | Show both versions of each conflict. |
| `resolve <id>=local` | Select a version for a conflict. |
| `reset` | Delete the token and the sync state. The database, the backups and `config.yaml` stay. |

After a `reset`, ask the admin to revoke the device on the server.
