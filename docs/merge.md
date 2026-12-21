# KDBX merge engine

Milestone 1. The `core/merge` package does a three-way merge of KeePass
databases. The `keerelay-merge` command runs it on files.

```
base.kdbx + home.kdbx + travel.kdbx  ->  merged.kdbx + merge-report.json
```

`base` is the last version that both devices had. `local` is this device
(for example `home`). `remote` is the other device (for example `travel`).

## Use

```sh
export KEERELAY_PASSWORD='...'
go run ./cmd/keerelay-merge \
  -base base.kdbx -local home.kdbx -remote travel.kdbx \
  -out merged.kdbx -report merge-report.json
```

Exit status: `0` for success, `1` for an error, `2` if the merge has
unresolved conflicts. The command writes both files also for status `2`.

To resolve a conflict, run the merge again with a choice:

```sh
go run ./cmd/keerelay-merge ... -resolve <uuid>=remote -resolve meta=local
```

## KDBX library evaluation

| Library | Result |
| --- | --- |
| `github.com/tobischo/gokeepasslib/v3` v3.7.1 | Selected. |
| Own implementation | Rejected. The project must not implement KDBX encryption. |

gokeepasslib is the most used Go KDBX library. It is MIT licensed and has
active releases (v3.7.1, October 2026). It reads and writes KDBX 3.1, 4.0
and 4.1. It supports key files, protected values and attachments. Its
tests use files from KeePass.

It has a gap: it drops XML elements that it does not model. Against
the KDBX 4.1 schema, only `MasterKeyChangeForceOnce` is missing.
KeeRelay uses a patched copy that adds this field. KeePass and KeePassXC
also drop unknown elements, so KeeRelay does not keep them.
See `third_party/PATCHES.md`.

### Encryption settings

KeeRelay opens each combination that KeePass 2, KeePassXC and KeeWeb can
write. A merge keeps the settings of the local database.

| Setting | KeePass 2 | KeePassXC | KeeWeb | KeeRelay |
| --- | --- | --- | --- | --- |
| AES-KDF, both IDs | Yes, one ID | Yes | Yes, one ID | Yes |
| Argon2d | Yes | Yes | Yes | Yes |
| Argon2id | Yes | Yes | Yes | Yes |
| AES-256 | Yes | Yes | Yes | Yes |
| ChaCha20 | Yes | Yes | Yes | Yes |
| Twofish | With a plugin | Yes | No | Yes |

KeeRelay refuses a file with other settings and tells you that they are
not supported. Examples are Argon2 1.0, an Argon2 secret key and a key
derivation of a KeePass plugin. The three programs write only Argon2 1.3
and no secret key. KeeRelay also has limits for the work and the memory
of the key derivation, for example 2 GiB of memory.

## Merge rules

The merge identifies entries and groups by UUID. It never uses titles.
If both sides change one entry, the merge compares it field by field.
A field is one string field (for example `Password` or `otp`), one
attachment (by name), one custom data key, or one property (icon,
colors, tags, expiry, auto-type, override URL).
Access times, the location and the history are not fields.

| Travel (remote) | Home (local) | Result |
| --- | --- | --- |
| Modifies YouTube | Modifies Wikipedia | Auto-merge |
| Modifies YouTube | YouTube unchanged | Auto-merge, travel version |
| Deletes YouTube | YouTube unchanged | Delete |
| Deletes YouTube | Deletes YouTube | Delete |
| Modifies YouTube | Identical modification | Auto-merge |
| Changes YouTube URL | Changes YouTube password | Auto-merge, both fields |
| Changes YouTube password | Changes it differently | Conflict `modify_modify` |
| Deletes YouTube | Modifies YouTube | Conflict `delete_modify` |
| Adds entry | Adds entry | Both added |
| Same UUID added | Different content | Conflict `add_add` |
| Moves entry | Modifies entry | Auto-merge, both changes |
| Moves entry | Moves to another group | Conflict `move_move` |
| Deletes group | Adds entry to group | Conflict `delete_nonempty`, group kept |

The `TestMergeRules` test checks each row of the first table part.

### Unresolved conflicts

An unresolved conflict never loses data:

- `modify_modify` for an entry: the fields without a conflict merge.
  For each conflicting field, the local value stays. The local and the
  remote version both go into the entry history.
- `add_add`: the local version stays. The remote version goes into the
  entry history.
- `delete_modify`: the modified version stays.
- `move_move`: the local location stays.
- `delete_nonempty`: the group stays, because it has kept children.

A choice (`local` or `remote`) applies that side. For `modify_modify`, it
applies to the conflicting fields only. For `delete_modify`, the choice of
the deleting side deletes the entry.

### History

The merged history is the union of the histories of all three sides. It
also gets the base version and the versions that a merge replaced.
Duplicate versions (same modification time and content) appear once.
The order is by modification time.

### Database settings

The settings (`Meta`) merge as one unit. If one side changed them, that
side wins. If both changed them differently, local wins and the report has
a `modify_modify` conflict for `meta`. UI state such as the last selected
group does not count as a change. Custom icons merge as a union. Custom
data merges by key.

### Deletions

Deleted objects get a tombstone in `DeletedObjects`. The merge keeps the
tombstones of all sides. It removes the tombstone of an object that the
merge keeps.

## Report

The report has UUIDs, operations and conflicts only. It never has titles,
user names, passwords, URLs, notes or attachment data.

```json
{
  "version": 1,
  "sides": { "base": "base", "local": "home", "remote": "travel" },
  "plan_hash": "2fbf…",
  "summary": { "added": 0, "modified": 1, "deleted": 0, "moved": 0,
               "conflicts": 1, "unresolved": 1 },
  "changes": [
    { "object": "entry", "uuid": "ab2f…", "op": "modify",
      "source": "remote", "group": "8af6…" }
  ],
  "conflicts": [
    { "object": "entry", "uuid": "ab2f…", "kind": "delete_modify",
      "resolution": "unresolved", "outcome": "kept modified remote" }
  ]
}
```

- `op` is `add`, `modify`, `delete` or `move`, relative to base.
- `source` is `local`, `remote` or `both`.
- The plan is deterministic. The same inputs give the same report and the
  same `plan_hash`. Changes are in UUID order.

## Safety

- The merge reads the inputs only. It refuses an output path that is an
  input path, also through a hard link.
- It writes a temporary file, syncs it and renames it.
- Each write uses a new master seed, encryption IV, KDF salt and inner
  stream key. The merged file uses the header settings and the key of local.
