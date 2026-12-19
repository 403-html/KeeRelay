# Architecture

KeeRelay uses a hexagonal architecture, also called ports and adapters.
The domain is in the center. It does not know about files, networks or
user interfaces. Adapters connect the domain to the outside world.

## Layers

| Directory | Layer | Contents |
| --- | --- | --- |
| `core/merge` | Domain | The three-way merge, the merge rules and the report data. |
| `core/vault` | Domain | Revisions, devices, ETags, preconditions and digests of the server. |
| `core/retention` | Domain | The GFS retention policy. Selects the revisions to delete. |
| `app` | Use cases | `Service.MergeFiles` and the ports `Vaults` and `Reports`. |
| `app/relay` | Use cases | The server use cases and the ports `Revisions`, `Devices` and `Events`. |
| `adapter/kdbxfile` | Adapter | `.kdbx` files on disk, with gokeepasslib. Implements `Vaults`. |
| `adapter/reportfile` | Adapter | JSON report files. Implements `Reports`. |
| `adapter/atomicfile` | Adapter | Atomic writes. Refuses an output that is an input. |
| `adapter/fsstore` | Adapter | Revisions and devices in a directory. Implements `Revisions` and `Devices`. |
| `adapter/httpapi` | Driving adapter | The REST API and the event hub. The hub implements `Events`. |
| `cmd/keerelay-merge` | Driving adapter | The command line. Connects the adapters to the service. |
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
- `cmd` builds the adapters and gives them to `app.Service` and
  `relay.Service`.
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
- `core/merge` has tests with databases in memory, without adapters.
- Each adapter has tests for its own behavior.
- Tests do not use the network.

## Next milestones

The daemon and the tray client add new adapters, for example an HTTP
client for the server. The merge rules in `core` stay the same.
