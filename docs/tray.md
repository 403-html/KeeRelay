# The system tray client

`keerelay tray` shows the status of the [daemon](daemon.md) in the system
tray. It also has a menu for the usual tasks. It never syncs. It sends each
command to the daemon through the [local connection](daemon.md#local-connection).

## Start the tray client

1. Unpack the archive of the
   [edge prerelease](https://github.com/403-html/keerelay/releases/tag/edge),
   or run `make dist`. Keep `keerelay` and `keerelay-ui` in one directory.
2. On Linux, run `./keerelay install` in the unpacked folder. Then open
   KeeRelay from the application menu.
3. On other systems, open `keerelay` with a double click. Without a
   command and without a terminal, it runs `keerelay tray -daemon`. In a
   terminal, run `keerelay tray`.
4. If the menu shows **Start the daemon**, click it.
5. On a new device, the setup opens. If you closed it, click **Set up
   this device…** in the menu. The dialogs ask for the server address, a
   code and the database. To get a code, see [Devices](server.md#devices).
6. Select **Start at login** on the last page. Without the icon, you get
   no notifications. You can change this later under **Settings**.

If the desktop shows no tray icons, KeeRelay tells you in a window. If it
already runs and you open it again, a window tells you that too.

The question for the database depends on the server:

- If the server is empty, select the database to upload.
- If the server has a database, click **Download it…**. If the device
  already has a copy of it, click **I have a copy…**.
- If the file is another database, the dialog tells you and asks again. The
  file does not change. To keep its entries, download the database to a new
  file. Then merge the old file into it with your KeePass app.

| System | Requirements |
| --- | --- |
| Linux | A tray with support for StatusNotifierItem. GNOME needs the AppIndicator extension. Ubuntu has it. For the windows, GTK 4.10 and libadwaita 1.4 or newer, or the program `zenity`. |
| macOS | The archive has the tray. To build it yourself, run `make dist` on a Mac, because the tray needs cgo. |
| Windows | When `keerelay tray` starts at login, its console window closes at once. |

**Caution:** The automatic tests run on Linux only. For macOS and Windows,
`make check` only checks that the code compiles.

## Dialog windows

On Linux, `keerelay-ui` shows the dialogs of one task in one window. For
example, the setup shows the server, the database and the certificate as
pages of the same window. An error of a task also shows in its window.

- `keerelay tray` uses the `keerelay-ui` program next to `keerelay`, or the one
  in the `PATH`.
- `keerelay-ui` needs GTK 4.10 and libadwaita 1.4 or newer. It loads them
  when it starts, and it does not need cgo.
- Without `keerelay-ui`, or if it does not start, the tray client uses
  `zenity`. macOS and Windows always use the dialogs of the system.

If you set `KEERELAY_CONFIG_DIR`, the tray client shows the daemon of that
directory. So each linked vault can have its own icon.

## Icons

The icon is the KeeRelay mark in one color, white on a dark panel and
dark on a light panel. A colored badge shows only when the status needs
you.

<img src="assets/tray-icons.png" width="314" alt="The tray icons in the order of the table, on a dark and a light panel, at 32, 22 and 16 pixels.">

| Icon | Status |
| --- | --- |
| Mark | `synced` |
| Mark with a "…" badge | `synchronizing`, `pending` or `waiting`. The icon also shows this right after you click **Sync now**. |
| Faded mark | `offline`, `away` (shown as "File not there"), or the device is not set up. |
| Faded mark with a pause badge | `paused` |
| Faded mark with an amber "!" badge | The daemon does not run. |
| Mark with an amber "!" badge | `locked` or `conflict` |
| Mark with a red "✕" badge | `error` |

The tray client guesses the color of the panel:

- GNOME: dark, because the top bar is dark in each style.
- KDE: the color scheme in `kdeglobals`.
- Windows: the style of the taskbar.
- macOS: the system colors the icon. A badge keeps its color.
- Other desktops: dark.

If the guess is wrong, set `KEERELAY_TRAY_PANEL` to `light` or `dark`.

See [daemon.md](daemon.md#status) for a description of each status.

## Menu

The first line shows the status, for example "Synced · checked 10:42".
Click it to see the diagnostics. If the status needs you, the next line
has the one action for it:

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
| Sync now | Start one sync now, also while the automatic sync is off. It is off while a sync runs. |
| Open database | Open the file with the default program for `.kdbx`. |
| History… | Show the old revisions and restore one. |
| Settings, Automatic sync | The mark shows that the automatic sync is on. Click it to stop or start the automatic sync. |
| Settings, Server connection… | Paste a setup string, or change the server address and connect with a code. If the system does not trust the certificate of the server, the tray shows its hash. Compare it with the output of `keerelay-server code`, or select the file of the certificate, for example `cert.pem`. |
| Settings, Edit the settings file | Open `config.yaml`, for example for a key file. |
| Settings, Forget the password | Remove the master password from the daemon. |
| Settings, Add a copy… | Add another copy of the vault on this computer, for example on a USB drive. It asks for the file and a code. |
| Settings, Remove this copy… | Revoke the selected copy on the server and forget its settings. The database file stays. |
| Settings, Diagnostics… | Show the full status, with the version and the number of other devices on the server. You can copy the text. |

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

The dialog shows both versions of one conflict and a table of the fields
that differ. It hides each value that can be a secret. Click **Keep this
device** or **Keep the server**. The Enter key selects **Later**.

- Each choice counts at once. Click **Later** to stop and continue at
  another time.
- After the last choice, the daemon merges and uploads the result.
- To see the hidden values, run `keerelay conflicts -show-secrets`.

## Restore a revision

1. Click **History…**.
2. Select a revision. In the window of `keerelay-ui`, click its row. With
   `zenity`, select it and click **Restore…**.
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
- `keerelay-ui` gets all dialogs through a pipe and has no arguments. It
  sends the answers back through a pipe. It also turns off core dumps.
- `keerelay-ui` shows each text as plain text, never as markup.

## Remove the programs on Linux

1. Run `keerelay daemon uninstall`.
2. Click **Settings**, turn off **Show this icon at login**, and click
   **Quit**.
3. Delete these files:

   ```
   ~/.local/bin/keerelay
   ~/.local/bin/keerelay-ui
   ~/.local/share/applications/keerelay.desktop
   ~/.local/share/icons/hicolor/scalable/apps/keerelay.svg
   ```

Your database and the settings in `~/.config/keerelay` stay.
