# Architecture

KeeRelay uses a hexagonal architecture, also called ports and adapters.
The domain is in the center. It does not know about files, networks or
user interfaces. Adapters connect the domain to the outside world.

## Layers

| Directory | Layer | Contents |
| --- | --- | --- |
| `core/merge` | Domain | The three-way merge, the merge rules and the report data. |
| `app` | Use cases | `Service.MergeFiles` and the ports `Vaults` and `Reports`. |
| `adapter/kdbxfile` | Adapter | `.kdbx` files on disk, with gokeepasslib. Implements `Vaults`. |
| `adapter/reportfile` | Adapter | JSON report files. Implements `Reports`. |
| `adapter/atomicfile` | Adapter | Atomic writes. Refuses an output that is an input. |
| `cmd/keerelay-merge` | Driving adapter | The command line. Connects the adapters to the service. |

## Dependency rule

Dependencies point inward only:

```
cmd  ->  app      ->  core
cmd  ->  adapter  ->  core
```

- `core` imports no other KeeRelay package. It does no I/O.
- `app` imports `core`. It reaches files only through its ports.
- `adapter` imports `core`. It does not call the use cases.
- `cmd` builds the adapters and gives them to `app.Service`.

`depguard` in `.golangci.yml` enforces this rule. `make check` fails
if a package imports a layer that it must not know.

## The KDBX data model

The domain uses the database types of gokeepasslib, for example
`gkp.Entry` and `gkp.Group`, as its data model. These types hold every
KDBX field, and the patched copy also holds unknown XML elements. A
separate domain model would have to copy each field, and a field that
the copy misses would be lost in a merge. The domain does not use the
encoder, the decoder or the files of gokeepasslib. Only
`adapter/kdbxfile` does.

## Tests

- `app` has the end-to-end tests. They run `Service.MergeFiles` with the
  file adapters on test databases in a temporary directory.
- `core/merge` has tests with databases in memory, without adapters.
- Each adapter has tests for its own behavior.
- Tests do not use the network.

## Next milestones

The server, the daemon and the tray client add new adapters, for example
an HTTP client for the server. The merge rules in `core` stay the same.
