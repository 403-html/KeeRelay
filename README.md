# KeeRelay

KeePass + synchronization between multiple database replicas.

KeeRelay is an open-source, self-hosted, offline-first synchronization service
for KeePass (`.kdbx`) databases, independent of the password manager.

Your existing vault. Your preferred password manager. Your own infrastructure.

## Status

Milestone 1, the KDBX merge engine, is a Go library and a command:

```sh
export KEERELAY_PASSWORD='...'
go run ./cmd/keerelay-merge -base base.kdbx -local home.kdbx -remote travel.kdbx
```

See [docs/merge.md](docs/merge.md) for the merge rules and the report format,
and [docs/architecture.md](docs/architecture.md) for the code layout.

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
