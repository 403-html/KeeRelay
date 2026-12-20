# The system tray client

`keerelay-tray` shows the status of the [daemon](daemon.md) in the system
tray. It also has a menu for the usual tasks. It never syncs. It sends each
command to the daemon through the [local connection](daemon.md#local-connection).

## Start the tray client

1. Build the programs into one directory:

   ```sh
   go build -o bin/ ./cmd/keerelay ./cmd/keerelay-tray
   ```

2. Start `keerelay-tray`.
3. If the menu shows **Start the daemon**, click it.
4. If the menu shows **Set up this device…**, click it. The dialogs ask for
   the server address, a code and the database. To get a code, see
   [Devices](server.md#devices).
5. To see the icon after each login, click **Settings** and then **Show
   this icon at login**.

| System | Requirements |
| --- | --- |
| Linux | A tray with support for StatusNotifierItem, and the program `zenity`. GNOME needs the AppIndicator extension. Ubuntu has it. |
| macOS | Build with `CGO_ENABLED=1` on a Mac. |
| Windows | Build with `-ldflags -H=windowsgui`, so that there is no console window. |

**Caution:** The automatic tests run on Linux only. For macOS and Windows,
`make check` only checks that the code compiles.

If you set `KEERELAY_CONFIG_DIR`, the tray client shows the daemon of that
directory. So each linked vault can have its own icon.

## Icons

Each status has its own glyph. The color is only an addition.

| Glyph | Color | Status |
| --- | --- | --- |
| ✓ | Blue | `synced` |
| ↻ | Blue | `synchronizing` or `pending` |
| … | Blue | `waiting` |
| – | Gray | `offline`, `away` (shown as "File not there"), or the device is not set up. |
| ‖ | Gray | `paused` |
| ■ | Gray | The daemon does not run. |
| Padlock | Amber | `locked` |
| ! | Amber | `conflict` |
| ✕ | Red | `error` |

See [daemon.md](daemon.md#status) for a description of each status.

## Menu

The first two lines show the status and its reason. If the status needs
you, the next line has the one action for it:

| Action | When |
| --- | --- |
| Start the daemon | The daemon does not run. On Linux and macOS, this also starts it at each login. |
| Set up this device… | The device has no link to a server. |
| Connect again… | The server does not accept the device. |
| Unlock… | A merge needs the master password. |
| Review conflicts… | Both sides changed the same data. |
| Accept the restored revision… | Another device restored an old revision. |

| Item | Description |
| --- | --- |
| Sync now | Start one sync now, also while the automatic sync is off. |
| Automatic sync | The mark shows that the automatic sync is on. Click it to stop or start the automatic sync. |
| Open database | Open the file with the default program for `.kdbx`. |
| History… | Show the old revisions and restore one. |
| Settings, Server connection… | Change the server address, or connect with a code. If the system does not trust the certificate of the server, the form asks for its file, for example `cert.pem`. |
| Settings, Edit the settings file | Open `config.yaml`, for example for a key file. |
| Settings, Forget the password | Remove the master password from the daemon. |
| Settings, Add a copy… | Add another copy of the vault on this computer, for example on a USB drive. It asks for the file and a code. |
| Settings, Remove this copy… | Revoke the selected copy on the server and forget its settings. The database file stays. |
| Diagnostics… | Show the full status, with the number of other devices on the server. You can copy the text. |

While the menu shows **Set up this device…**, the settings show only
**Diagnostics…** and the items for the login. The items that need a
server are off.

With more than one [copy](client.md#copies), the menu starts with one line
for each copy, for example "usb: File not there". Click a line to select
the copy. The other items act on the selected copy. The icon shows the
copy that needs you most, and a notification starts with the name of the
copy. The main settings have no line after you remove their copy.

For an [extra check](daemon.md#extra-checks) that stopped the sync, the
menu has no action. Read the reason in the diagnostics. To accept the
change, run `keerelay sync` in a terminal.

## Conflicts

The dialog shows both versions of one conflict. It hides each value that
can be a secret. Click **Keep this device** or **Keep the server**.

- Each choice counts at once. Click **Later** to stop and continue at
  another time.
- After the last choice, the daemon merges and uploads the result.
- To see the hidden values, run `keerelay conflicts -show-secrets`.

## Restore a revision

1. Click **History…**.
2. Select a revision and click **Restore…**.
3. Confirm the question.

The daemon first syncs your local changes. Then the server makes a new
revision with the old data, and the daemon downloads it. So no revision is
lost. If a step fails, do the steps again.

The [extra checks](daemon.md#extra-checks) stay on. The daemon also refuses
a server that sends other data than the revision that you selected.

Close the database in the KeePass app before you restore. Your other
devices stop with an error, because old data from a server can also be an
attack. Click **Accept the restored revision…** on each one.

## Notifications

A routine sync only changes the icon. There is a notification only for
these events:

- There is an unresolved conflict.
- A merge needs the master password.
- The server does not accept the device.
- A check stopped the sync to protect the database.
- There was no complete sync for a long time. This is 15 minutes for an
  error, and 24 hours for `offline` and `waiting`.
- A restoration from this menu is complete.

Each notification comes one time. It can come again after the next complete
sync. A notification has no name and no path.

## Security

- The dialogs give the master password and the code to the tray client.
  It sends them to the daemon and never writes them to the disk. It
  turns off core dumps on Linux and macOS.
- On Linux, other users can read the arguments of each process. So the
  text of a conflict, an error or the diagnostics goes to `zenity` through
  a pipe. The arguments can
  have the server address, the device names and the list of revisions.
