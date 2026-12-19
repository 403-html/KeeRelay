# Third-party patches

## gokeepasslib

- Upstream: <https://github.com/tobischo/gokeepasslib>
- Version: `v3.7.1` (commit `7b40897fc44c9b7cbbb87ca681582fb1c4a8a85c`)
- License: MIT. See `gokeepasslib/LICENSE.md`.

### Why we use a patched copy

KeeRelay must keep all data in a database, also data that it does not
know. Upstream skips XML elements that it does not model. A merge with
upstream can drop data that other KeePass clients wrote.

### What the patch changes

1. `unknown.go` (new): the `UnknownElement` type. It keeps an element
   verbatim: name, attributes and inner XML.
2. `Entry`, `Group`, `MetaData`, `RootData` and `DBContent` get an
   `Unknown []UnknownElement` field with the `xml:",any"` tag.
   The decoder keeps unknown children there. The encoder writes them back.
3. `Group` decoding: before, the decoder read the children of an unknown
   element as children of the group. Now it keeps the unknown element.
4. If an unknown element has a `Protected="True"` value, decoding fails with
   `ErrProtectedUnknownElement`. The inner random stream must stay in order.
   The library cannot do this for values it does not model.
5. `entry_test.go`: the test now expects the unknown element to stay.

The `examples/` folder and `docker-compose.yml` are removed.

### How to check the patch

```sh
cd third_party/gokeepasslib && go test ./...
```

### Plan

Send the patch upstream. When upstream has it, remove this copy and the
`replace` line in `go.mod`.
