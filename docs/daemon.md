# The sync daemon

The daemon keeps your database and the server in sync without you. You
continue to use your KeePass app. The daemon uses the settings and the
sync rules of the [sync client](client.md).

## Start the daemon

1. Set up the device with `keerelay init`. See [client.md](client.md).
2. Run `keerelay daemon install`. The daemon starts now and at each login.
3. Run `keerelay status`. The daemon shows `synced`.

| System | Service |
| --- | --- |
| Linux | A systemd user service in `~/.config/systemd/user`. |
| macOS | A launch agent in `~/Library/LaunchAgents`. |
| Windows | `install` does not support Windows yet. Use the Task Scheduler to run `keerelay daemon` at login. |

- `keerelay daemon` runs the daemon in the foreground, for example for a
  test.
- If you move the `keerelay` program, run `keerelay daemon install` again.
- On Linux, read the log with `journalctl --user -u keerelay`. Each start,
  each new status and each completed sync has a line.
- If you set `KEERELAY_CONFIG_DIR`, the service gets its own name. So each
  linked vault can have its own daemon.

## When the daemon syncs

The daemon starts a sync after one of these events:

| Event | How the daemon finds it |
| --- | --- |
| The local file changed | It watches the directory of the file. |
| The server has a new revision | It keeps an event stream to the server open. |
| The connection is back | It compares both sides after each reconnect. |
| The device slept | The clock made a jump of more than 30 seconds. |
| Nothing for some time | It compares both sides each 10 minutes, or each minute without an event stream. |

Before a sync, the file must stay the same for 2 seconds. If a program
writes the file for 30 seconds, the status is `waiting`.

The daemon compares SHA-256 digests. So it ignores its own writes and a
save without a change. An event from the server only starts a comparison.
The daemon always asks the server for the latest revision.

| Local file | Server | Action |
| --- | --- | --- |
| No change | No change | None |
| Changed | No change | Upload |
| No change | Changed | Download, if no program uses the file |
| Changed | Changed | Three-way merge, if no program uses the file |
| Conflict | Conflict | Wait for your choice |
| Missing | Available | Stop. Run `keerelay init` to restore the file. |
| Corrupt | Available | Stop. Do not upload. |

If you delete the local file, the daemon never deletes data on the server.

## Extra checks

Nobody looks at a sync of the daemon. So it has more checks than
`keerelay sync`. If a check stops the daemon, the status is `error` or
`locked`. Examine the database, and then run `keerelay sync` to accept the
change.

| Check | Without the password | With the password |
| --- | --- | --- |
| Upload of another database | Not found | Stops |
| Upload of an old revision, for example a copied backup | Stops | Stops |
| Upload of a damaged KDBX 3 file | Stops if the file has less than half of its size | Stops |
| Download of a damaged file or another database | Not found | Stops |
| Download that needs much more work to open | Does not open it | Stops |
| Many downloads | Stops after 3 downloads in 10 minutes or 20 in 24 hours | No limit |

Run `keerelay unlock` for the best protection. It also removes the limit
for downloads. You need this if another device saves the database often.
The daemon always stops for a damaged KDBX 4 file.

After an event of the server, the daemon waits at least 5 seconds after
the last sync. After a failure, events do not make the wait shorter.

## Status

`keerelay status` shows the status and the reason for it.

| Status | Description | What you do |
| --- | --- | --- |
| `synced` | Both sides have the same revision. | Nothing. |
| `synchronizing` | A transfer or a merge is in progress. | Nothing. |
| `pending` | A sync starts soon. | Nothing. |
| `offline` | The server is not available. Continue to work on the local file. | Nothing. |
| `waiting` | Another program uses the file. | Close the database in the KeePass app. |
| `away` | The database file is not there, for example on a drive that is not connected. The daemon never makes the file again. | Connect the drive. To download the file again, run `keerelay init`. |
| `locked` | A merge or a [check of a local change](#password-managers) needs the master password. | Run `keerelay unlock` or `keerelay sync`. |
| `conflict` | Both sides changed the same data. | Select a version. See [client.md](client.md#resolve-conflicts). |
| `paused` | You stopped the automatic sync. | Run `keerelay resume`. |
| `error` | The sync failed, or an [extra check](#extra-checks) stopped it. | Read the reason. |

After a failure, the daemon tries again. The wait starts at 5 seconds and
doubles each time, up to 5 minutes. In the status `locked`, the daemon
waits for `unlock` or a change, and tries again each 10 minutes.

The status, a pause and the conflicts stay after a restart.

## Copies

The main daemon also runs a daemon for each other
[copy](client.md#copies) on this computer. Each copy has its own socket,
status, password and sync. The lines of a copy in the log have its name,
for example `copy=usb`. If the main daemon runs, `keerelay -copy usb init`
starts the daemon of the new copy at once.

## Master password

A download needs no password. A merge needs it. An upload after a
download or a merge also needs it, see [Password managers](#password-managers).
The daemon never stores the password on the disk.

1. Run `keerelay unlock`. The daemon checks the password with your
   database and keeps it in memory.
2. Run `keerelay lock` to remove the password. A restart also removes it.

If the key is only a key file, run `keerelay unlock` and leave the password
empty.

The daemon turns off core dumps on Linux and macOS. But the operating
system can write memory to the swap space or to the hibernation file. Go
also cannot erase the password from memory at once. Encrypt the disk, or
use `unlock` only for a merge.

If you change the master key on any device, the status becomes `locked` or
`error`. This also applies to the device where you changed it, if the daemon
has the password. Do these steps:

1. Run `keerelay sync` in a terminal. It asks for each password that it
   needs.
2. Run `keerelay unlock` with the new password.

## Password managers

**Caution:** Let your KeePass app load the database again when the file
changes. An app that does not do this can save old data over a downloaded
revision.

The sync keeps a record of each replacement of the local file. It keeps
the data before and after the replacement. Before the next upload, it
compares each entry and each group of the local file with both versions:

- The local file has the old version of an item that the sync changed.
  Then an app saved old data. The sync merges it with the old data as the
  common ancestor. Your edit and the downloaded changes both stay.
- Otherwise, the app loaded the new data. The sync uploads the file.
- An app deletes an item with a deletion record or into the recycle bin.
  An app without these makes a deleted item look like old data. Then the
  item comes back after the merge.

The check needs the master password. Without it, the status is `locked`
and the daemon does not upload. Run `keerelay unlock` or `keerelay sync`.

- KeePassXC: keep "Automatically reload the database when modified
  externally" on.
- KeePass: if it asks at a save, select "Synchronize".
- The daemon does not replace the file while there is a lock file, for
  example `vault.kdbx.lock` or `.vault.kdbx.lock`. Not all apps make one.
  It looks again directly before it replaces the file. A very short time
  remains.
- A lock file can stay after a crash of the app. The status shows its
  path. Make sure that the app is closed, and then delete the lock file.
- `keerelay sync` does not look at the lock file, because you start it.

## Commands

| Command | Description |
| --- | --- |
| `daemon` | Run the daemon in the foreground. `-no-time` leaves out the time in the log. |
| `daemon install` | Start the daemon now and at each login. |
| `daemon uninstall` | Stop the daemon and remove the service. |
| `daemon stop` | Stop the daemon until the next login. |
| `pause`, `resume` | Stop or start the automatic sync. |
| `unlock`, `lock` | Give the daemon the master password, or remove it. |

All commands of the sync client also work while the daemon runs. Only one
process at a time changes the sync state. A command waits up to 30 seconds
for a sync of the daemon. After the command, the daemon looks at the new
state. While a command asks for a password or a code, the daemon and the
tray client can work.

## Local connection

The commands talk to the daemon through a Unix socket, also on Windows.
The [tray client](tray.md) uses the same socket. The path is `daemon/daemon.sock` in the
[configuration directory](client.md#files).

- Only the user can open the directory and the socket.
- On Linux and macOS, both sides also check the user of the other side.
- **Caution:** On Windows, there is no such check. Keep the configuration
  directory in your user profile. If `KEERELAY_CONFIG_DIR` is a directory
  that other users can change, they can get the password from `unlock`.
- A connection has one request and one response. Each is one line of JSON:

```
{"version":1,"command":"status"}
{"version":1,"report":{"state":"synced","paused":false,"revision":42,"conflicts":0,"checked":"2026-12-20T10:00:00Z"}}
```

| Command | Fields of the request | Fields of the response |
| --- | --- | --- |
| `status`, `sync`, `pause`, `resume`, `lock`, `stop` | | |
| `sync_now` | | |
| `unlock` | `password` | |
| `wait` | `after` | `number` |
| `health` | | `health` |
| `conflicts` | | `conflicts` |
| `resolve` | `choices` | |
| `revisions` | | `revisions` |
| `restore` | `revision`, `sha256` | |
| `others` | | `others` |
| `connect` | `server`, `database`, `code`, `ca_file` | |
| `leave` | | `warning` |
| `copies` | `copy`, `remove` | `copies` |

- Each response has the `report` and its `number`. `wait` answers when the
  number is not `after`. So a program gets each change without polling.
- A failed command has an `error`. `code` is `locked`, `credentials`,
  `token`, `unauthorized`, `not_a_code`, `certificate` or `unresolved` if a program can handle the error.
- `sync` does nothing during a pause. `sync_now` does one sync and stays
  paused.
- `restore` fails if the revision does not have the digest in `sha256`.
- `others` is the number of other active devices on the server.
- `leave` revokes the copy on the server and forgets it. A `warning` tells
  if the server did not revoke it. The settings of the main copy stay
  without a server and a database.
- `copies` lists the other copies. With `copy`, it makes that copy and
  starts its daemon. With `copy` and `remove`, it stops the daemon of the
  copy and deletes its settings. A copy must leave first. Only the main
  daemon has this command.
- `connect` does the steps of `keerelay init`, with the
  [extra checks](#extra-checks) of the daemon.

Other programs of the same user can control the daemon. They can also read
the memory and the files of the user, so the socket is not a protection
against them. No response has the password or the value of a secret field.
`conflicts` works only after `unlock`. Its response has the titles, the
groups and the values that are not secret, for example user names.
