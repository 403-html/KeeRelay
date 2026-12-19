# Third-party patches

## gokeepasslib

- Upstream: <https://github.com/tobischo/gokeepasslib>
- Version: `v3.7.1` (commit `7b40897fc44c9b7cbbb87ca681582fb1c4a8a85c`)
- License: MIT. See `gokeepasslib/LICENSE.md`.

### Why we use a patched copy

KeeRelay must keep all KDBX 4.1 data in a database. Upstream does not
model `MasterKeyChangeForceOnce`, so a decode and an encode drop it.

### What the patch changes

1. `meta_data.go`: `MetaData` gets the `MasterKeyChangeForceOnce` field,
   a `*w.BoolWrapper` with `omitempty`. A file without the element stays
   without it.
2. `meta_data_test.go`: a test decodes and encodes the field.
3. `CHANGELOG.md`: an entry for the field.

Elements that the library does not model are still dropped. KeePass and
KeePassXC also drop them.

The `examples/` folder and `docker-compose.yml` are removed.

### How to check the patch

```sh
cd third_party/gokeepasslib && go test ./...
```

### Plan

Send the patch upstream. When upstream has it, remove this copy and the
`replace` line in `go.mod`.
