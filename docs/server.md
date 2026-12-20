# The sync server

`keerelay-server` stores encrypted `.kdbx` revisions for one vault and
sends them to the registered devices. It never gets a master password or
a key file, so it cannot decrypt a revision. Only the devices decrypt and
merge.

## Run the server with Docker

1. Go to the `deploy` directory.
2. Put a TLS certificate and its key in `certs/cert.pem` and
   `certs/key.pem`. The container runs as user 65532. Run
   `sudo chown 65532 certs/key.pem`, so that it can read the key.
3. Make an admin token with 32 or more characters:
   `openssl rand -base64 32 > admin-token.txt`.
4. Change `keerelay.yaml` if necessary.
5. Run `docker compose up -d`.
6. Run `docker compose ps`. The status of `keerelay` is `healthy`.

> [!CAUTION]
> Keep `admin-token.txt` secret. The admin token can register and
> revoke devices.

To use a reverse proxy for TLS, set `tls.behind_proxy: true` and remove
`cert_file` and `key_file`. The server then serves plain HTTP on
`127.0.0.1:8080`. If the proxy runs in another container, set `listen`
to an address on a private Docker network. The server logs a warning
when plain HTTP listens on an address that other hosts can reach. In
the health check of `docker-compose.yml`, use `http://` and remove
`-insecure`.

## Configuration

The server reads the YAML file in `-config` or in `KEERELAY_CONFIG`.
An unknown key is an error.

| Key | Default | Description |
| --- | --- | --- |
| `listen` | `:8443`, or `127.0.0.1:8080` without TLS | The address and port of the server. |
| `data_dir` | `/data` | The directory for revisions and devices. |
| `max_upload_size` | `67108864` | The largest `.kdbx` file, in bytes. |
| `max_storage_size` | `10737418240` | The largest total size of all revisions, in bytes. 0 is no limit. |
| `max_transfers` | `4` | The most uploads and downloads at the same time. |
| `tls.cert_file`, `tls.key_file` | none | The certificate and key for HTTPS. |
| `tls.behind_proxy` | `false` | Serve HTTP for a proxy that terminates TLS. |
| `retention.*` | see below | The retention policy. |

The server needs `tls.cert_file` and `tls.key_file`, or
`tls.behind_proxy: true`. Without one of them, the server does not start.
Only one server can use a data directory. A second server on the same
directory does not start.

The admin token comes from `KEERELAY_ADMIN_TOKEN`, or from the file in
`KEERELAY_ADMIN_TOKEN_FILE`, for example a Docker secret. Without an
admin token, the device endpoints are off.

## Devices

Each device has its own token. The server keeps only the SHA-256 digest
of the token. It shows the token one time, when it registers the device.

The `keerelay` client registers its device with `keerelay init`. See
[client.md](client.md). To register a device without the client:

1. Register a device with the admin token:

   ```sh
   curl -H "Authorization: Bearer $ADMIN" -d '{"name":"laptop"}' \
     https://keerelay.example/v1/devices
   ```

2. Copy the `token` from the response to the device.
3. To revoke a device, send `DELETE /v1/devices/{id}` with the admin
   token. The token stops working at once. Its event streams close.

## Sync rules

The server uses optimistic concurrency control. Each revision has a
strong ETag, for example `"rev-42"`.

- The first upload must send `If-None-Match: *`.
- Each later upload must send `If-Match` with the ETag of the latest
  revision.
- An upload without one of these headers gets `428 Precondition Required`.
- An upload that starts from an old revision gets `412 Precondition Failed`.
  The device must download the latest revision, merge and upload again.
- Each upload must send `Content-Digest: sha-256=:<base64>:` (RFC 9530).
  The server rejects data that does not match with `422`.

The server writes each revision to a temporary file and renames it.
It writes the metadata last. After a crash, the server removes the
temporary files and the data files without metadata. A revision never
changes after the server writes it.

A download sends the `ETag`, the `Content-Digest` and the
`KeeRelay-Revision` headers. The server checks the digest of the stored
data before it sends it. The device must check the digest too.

## Limits

- When an upload takes the revisions over `max_storage_size`, the server
  runs the cleanup first. If the storage is still full, the upload gets
  `507 Insufficient Storage`.
- Each transfer holds one `.kdbx` file in memory. A request waits for a
  free transfer slot.
- 20 failed logins in one minute block the client address for the rest
  of that minute with `429 Too Many Requests`. Behind a proxy, the client
  address is the last `X-Forwarded-For` entry.

## Merge bases

The merge base of a device is the last revision that the device synced.
The device needs it for its next three-way merge. An upload sets the
merge base of the device to the new revision. After a download and a
merge, the device sends `PUT /v1/device/base` with the revision number.

## Retention

The cleanup runs when the server starts and after each
`cleanup_interval`. It uses the Grandfather-Father-Son (GFS) model.

| Tier | Key | Default | Keeps |
| --- | --- | --- | --- |
| Recent | `recent` | 10 | The last 10 revisions. |
| Daily | `daily` | 7 | The newest revision of each of the last 7 days. |
| Weekly | `weekly` | 4 | The newest revision of each of the last 4 weeks. |
| Monthly | `monthly` | 12 | The newest revision of each of the last 12 months. |
| Yearly | `yearly` | 3 | The newest revision of each of the last 3 years. |

- The periods include the current period. A week starts on a Monday.
- `timezone` sets the time zone of the days, weeks, months and years.
- Tiers can keep the same revision. The revision then stays one time.
- The cleanup never deletes the latest revision.
- With `protect_merge_bases: true`, the cleanup never deletes the merge
  base of an active device. The bases of revoked devices are not
  protected.
- With `enabled: false`, the server keeps all revisions.

## Restore

To restore an old revision, send `POST /v1/revisions/{n}/restore` with
`If-Match` of the latest revision. The server copies the old data to a
new revision. The new revision has `restored_from` set to `n`. The old
revisions do not change. The devices then merge the restored revision
like any other new revision.

## API

All endpoints other than `/healthz` need `Authorization: Bearer <token>`.

| Method and path | Token | Description |
| --- | --- | --- |
| `GET /healthz` | none | The health of the server. |
| `GET /v1/vault` | device | The metadata of the latest revision. |
| `GET /v1/vault/kdbx` | device | The data of the latest revision. |
| `PUT /v1/vault/kdbx` | device | Upload a new revision. |
| `GET /v1/revisions` | device | The metadata of all revisions. |
| `GET /v1/revisions/{n}` | device | The metadata of revision `n`. |
| `GET /v1/revisions/{n}/kdbx` | device | The data of revision `n`. |
| `POST /v1/revisions/{n}/restore` | device | Restore revision `n` as a new revision. |
| `GET /v1/device` | device | The device and its merge base. |
| `PUT /v1/device/base` | device | Set the merge base, `{"revision": n}`. |
| `GET /v1/events` | device | Server-Sent Events for new revisions. |
| `GET /v1/devices` | admin | All devices. |
| `POST /v1/devices` | admin | Register a device, `{"name": "laptop"}`. |
| `DELETE /v1/devices/{id}` | admin | Revoke a device. |

A download with `If-None-Match` and the current ETag gets
`304 Not Modified`. An error response is JSON, for example
`{"error": "not found"}`.

## Events

`GET /v1/events` is a stream of Server-Sent Events. The first event is
the latest revision, so a device that connects again misses nothing.
Each new revision sends one event:

```
id: 42
event: revision
data: {"revision":42,"etag":"\"rev-42\"","sha256":"...","mine":false,...}
```

A revision in a response does not name the device that uploaded it.
`mine` is `true` when the device that asks made the revision.

A comment line keeps the stream open every 25 seconds. A revoke closes
the streams of the device. If a device is
slow, the stream sends only the newest revision.

## Logs

The server writes one JSON line for each request to the standard
output. The line has the method, the route, the status, the duration
and the device ID. The server never logs tokens, database data or
request bodies.

## Storage layout

```
/data/
  .lock                             held by the running server
  devices.json                      the devices, with token digests
  revisions/
    00000000000000000042.kdbx       the encrypted data of revision 42
    00000000000000000042.json       the metadata of revision 42
```

To make a backup, stop the server and copy the data directory.
