# Architecture

KeeRelay uses a hexagonal architecture, also called ports and adapters.
The domain is in the center. It does not know about files, networks or
user interfaces. Adapters connect the domain to the outside world.

## Layers

| Directory | Layer | Contents |
| --- | --- | --- |
| `core/merge` | Domain | The three-way merge, the merge rules and the report data. |
| `core/vault` | Domain | Revisions, devices, ETags, preconditions and digests of the server. |
| `core/replica` | Domain | The sync decision, the sync state and the conflicts of a device. |
| `core/status` | Domain | The states of the daemon and the time of the next sync. |
| `core/tray` | Domain | The menu, the icons and the texts of the tray client. |
| `core/retention` | Domain | The GFS retention policy. Selects the revisions to delete. |
| `app` | Use cases | `Service.MergeFiles` and the ports `Vaults` and `Reports`. |
| `app/relay` | Use cases | The server use cases and the ports `Revisions`, `Devices` and `Events`. |
| `app/client` | Use cases | The client use cases and the ports `Remote`, `Files`, `States`, `Databases`, `Tokens`, `Devices` and `Registrar`. |
| `app/daemon` | Use cases | The automatic sync and the ports `Vault`, `Records` and `Log`. It calls `app/client` through `Vault`. |
| `app/tray` | Use cases | The tray client and the ports `Daemon`, `Screen`, `Dialogs` and `Desktop`. |
| `adapter/kdbxfile` | Adapter | `.kdbx` files, with gokeepasslib. Implements `Vaults` and `Databases`. |
| `adapter/reportfile` | Adapter | JSON report files. Implements `Reports`. |
| `adapter/atomicfile` | Adapter | Atomic writes. Refuses an output that is an input. |
| `adapter/fsstore` | Adapter | Revisions and devices in a directory. Implements `Revisions` and `Devices`. |
| `adapter/filelock` | Adapter | A lock, so that only one process uses a directory. |
| `adapter/dbfile` | Adapter | The local database and its backups. Implements `Files`. |
| `adapter/devicestore` | Adapter | The state, the configuration, the snapshots and the daemon report. Implements `States`, `Devices` and `Records`. |
| `adapter/filewatch` | Adapter | Events for changes of the local database. |
| `adapter/ipc` | Driving adapter | The local socket between the commands and the daemon. Its client implements `Daemon`. |
| `adapter/autostart` | Adapter | The systemd service, the launch agent and the start of the tray client at login. |
| `adapter/traymenu` | Adapter | The icon and the menu in the tray. Implements `Screen`. |
| `adapter/trayicon` | Adapter | Draws the icons. |
| `adapter/dialog` | Adapter | The native dialogs. Implements `Dialogs`. |
| `adapter/uihelper` | Adapter | Sends the dialogs to `keerelay-ui` through a pipe. Implements `Dialogs`, with `adapter/dialog` as the fallback. |
| `adapter/gtkui` | Adapter | The GTK windows of `keerelay-ui`. Only `keerelay-ui` uses it, because it loads GTK at the start. |
| `adapter/desktop` | Adapter | Notifications and other programs. Implements `Desktop`. |
| `adapter/coredump` | Adapter | Turns off core dumps. |
| `adapter/tokenstore` | Adapter | The credential store of the operating system. Implements `Tokens`. |
| `adapter/httpclient` | Adapter | The client of the REST API and the event stream. Implements `Remote` and `Registrar`. |
| `adapter/httpapi` | Driving adapter | The REST API and the event hub. The hub implements `Events`. |
| `cmd/keerelay-merge` | Driving adapter | The command line. Connects the adapters to the service. |
| `cmd/keerelay` | Driving adapter | The sync client, the daemon and the tray client. Connects the adapters to the use cases. |
| `cmd/keerelay-ui` | Driving adapter | The helper for the windows of the tray client on Linux. |
| `cmd/keerelay-server` | Driving adapter | The server. Reads the configuration and connects the adapters. |

## Dependency rule

Dependencies point inward only:

```
cmd  ->  app      ->  core
cmd  ->  adapter  ->  core
```

- `core` imports no other KeeRelay package. It does no I/O.
- `app` imports `core`. It reaches files only through its ports.
- `adapter` imports `core`. It does not call the use cases.
- `cmd` builds the adapters and gives them to `app.Service`,
  `relay.Service` and `client.Service`.
- `adapter/httpapi` must not import `app`. It defines its own port,
  `httpapi.Vault`, and `relay.Service` implements it.

`depguard` in `.golangci.yml` enforces this rule. `make check` fails
if a package imports a layer that it must not know.

## The KDBX data model

The domain uses the database types of gokeepasslib, for example
`gkp.Entry` and `gkp.Group`, as its data model. These types hold every
KDBX field. A separate domain model would have to copy each field, and
a field that the copy misses would be lost in a merge. The domain does
not use the encoder, the decoder or the files of gokeepasslib. Only
`adapter/kdbxfile` does.

## Tests

- `app` has the end-to-end tests. They run `Service.MergeFiles` with the
  file adapters on test databases in a temporary directory.
- `cmd/keerelay-server` has the end-to-end tests of the server. They
  call the HTTP handler with the real adapters, without a network.
- `app/client` has the sync tests. Two devices use the real adapters and
  the real server use cases. The tests inject failures and crashes.
- `cmd/keerelay` has the end-to-end tests of the client and the server.
- `app/daemon` has the schedule tests. They use a fake clock.
- `app/tray` has the tests of the menu actions, with fake dialogs.
- `core/merge` has tests with databases in memory, without adapters.
- Each adapter has tests for its own behavior.
- Tests do not use the network.

## Next milestones

The terminal interface talks to the daemon through the socket of
`adapter/ipc`, like the tray client. The rules in `core` stay the same.
