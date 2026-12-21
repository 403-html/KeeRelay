# The sync server

`keerelay-server` stores encrypted `.kdbx` revisions for one vault and
sends them to the registered devices. It never gets a master password or
a key file, so it cannot decrypt a revision. Only the devices decrypt and
merge.

## Run the server with Docker

The image is `ghcr.io/403-html/keerelay-server:edge`. Each push to
`main` updates it, for `linux/amd64` and `linux/arm64`. It has the
settings of [`deploy/keerelay.yaml`](../deploy/keerelay.yaml).

1. Make a certificate one time. Give each name and IP address that the
   devices use, with commas:

   ```sh
   docker run --rm -v keerelay:/data ghcr.io/403-html/keerelay-server:edge \
     cert -host nas.local,192.168.1.5
   ```

2. Start the server:

   ```sh
   docker run -d --name keerelay --restart unless-stopped \
     -p 8443:8443 -v keerelay:/data ghcr.io/403-html/keerelay-server:edge
   ```

3. Run `docker ps`. The status of `keerelay` is `healthy`.
4. Get a setup string for the first device. See [Devices](#devices).

With Docker Compose, go to the `deploy` directory. Run
`docker compose run --rm keerelay cert -host nas.local`, then
`docker compose up -d`. To change the settings, change `keerelay.yaml`.

To use a reverse proxy for TLS, set `tls.behind_proxy: true` and remove
`cert_file` and `key_file`. The server then serves plain HTTP on
`127.0.0.1:8080`. If the proxy runs in another container, set `listen`
to an address on a private Docker network. The server logs a warning
when plain HTTP listens on an address that other hosts can reach. The
health check of the image uses `https://127.0.0.1:8443`. Behind a proxy,
add a `healthcheck` with `http://` and the address of `listen`, without
`-insecure`, to `docker-compose.yml`.

## Certificate

`keerelay-server cert -host <names>` makes a self-signed certificate and
its key, at `tls.cert_file` and `tls.key_file`.

- The key is ECDSA P-256. Only the user of the server can read the files.
- The certificate is valid for 10 years. Change it with `-days`.
- `cert` does not replace a certificate. A new certificate needs a new
  setup string on each device. Use `-force` to replace it.
- The setup string has a hash of the certificate, so you do not copy
  the certificate to the devices. See [Setup string](#setup-string).
- The server does not make a certificate by itself. Without the file at
  `tls.cert_file`, it does not start, and it tells you to run `cert`.
- The key is in the data directory. Protect backups of it as you protect
  the key.

For a certificate of a public CA, mount it into the container, for
example at `/certs`. Then set `tls.cert_file` and `tls.key_file` to its
files. The container runs as user 65532, so run
`sudo chown 65532 key.pem`.

## Configuration

The server reads the YAML file in `-config` or in `KEERELAY_CONFIG`.
An unknown key is an error.

| Key | Default | Description |
| --- | --- | --- |
| `listen` | `:8443`, or `127.0.0.1:8080` without TLS | The address and port of the server. |
| `public_url` | none | The address of the server for the devices, for example `https://nas.local:8443`. The setup string uses it. |
| `data_dir` | `/data` | The directory for revisions and devices. |
| `max_upload_size` | `67108864` | The largest `.kdbx` file, in bytes. |
| `max_storage_size` | `10737418240` | The largest total size of all revisions, in bytes. 0 is no limit. |
| `max_transfers` | `4` | The most uploads and downloads at the same time. |
| `tls.cert_file`, `tls.key_file` | none, `/data/cert.pem` and `/data/key.pem` in the image | The certificate and key for HTTPS. |
| `tls.behind_proxy` | `false` | Serve HTTP for a proxy that terminates TLS. |
| `retention.*` | see below | The retention policy. |

The server needs `tls.cert_file` and `tls.key_file`, or
`tls.behind_proxy: true`. Without one of them, the server does not start.
Only one server can use a data directory. A second server on the same
directory does not start.

## Devices

Each device has its own token. The server keeps only the SHA-256 digest
of the token. It shows the token one time, when it registers the device.

Only the owner of the server manages the devices. Run these commands on
the server, as the user of the server. With Docker, run
`docker exec keerelay /keerelay-server <command>`, or
`docker compose exec keerelay /keerelay-server <command>` in `deploy`.

| Command | Description |
| --- | --- |
| `keerelay-server code` | Make a code, for example `123-456`, for one new device, and its setup string. See [Setup string](#setup-string). |
| `keerelay-server devices` | List the devices, with the ID, the name, the date of the registration and the date of the revoke. |
| `keerelay-server revoke <id>` | Revoke a device. Its token stops working at once, and its event streams close. The device keeps its copy of the database. |

The commands use the socket `control/code.sock` in the data directory. They
need no token, because only the user of the server can open the socket.
There is no admin token. So nothing on the network can add or revoke a
device. A device only gets the number of other active devices, not their
names.

- A code works one time, for 20 minutes.
- Each client network has 5 tries for a code. For IPv6, the network is
  the /64 of the address. After 30 wrong tries in all, the code stops, and
  the log has a warning.
- There is only one open code. If you ask again, you get the same code.
  A restart of the server ends the code.
- The log shows each new code and each added device. It never shows a
  code.

A device can also revoke itself with `DELETE /v1/device`. `keerelay reset`
does this.


## Setup string

`keerelay-server code` also shows a setup string, for example:

```text
Code:         123-456
Valid until:  2026-12-21 12:20 UTC, for one device
Certificate:  K7Q2-M9XD-4HPA-R3TW

Setup string, paste it into the tray of the device:
keerelay://nas.local:8443/123-456/K7Q2-M9XD-4HPA-R3TW
```

- The setup string has the address of the server, the code and a hash of
  the certificate. The hash is the start of the SHA-256 digest of the
  certificate, 80 bits.
- The device compares the hash with the certificate of the server before
  it sends the code. Another hash stops the setup.
- The address comes from `public_url`. Without it, the address is the
  first name of the certificate and the port of `listen`. If Docker
  maps another port of the host, for example `-p 443:8443`, set
  `public_url`.
- Behind a proxy, the setup string has no hash, because the proxy has
  the certificate. Set `public_url` to get a setup string.
- Anybody with the setup string can add a device while the code works.
  Keep it as secret as the code.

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
- After 20 failed logins in one minute, each bad token and each new code
  from the client address gets `429 Too Many Requests` for the rest of
  that minute. A device with a good token can still sync. Behind a proxy,
  the client address is the last `X-Forwarded-For` entry.
- When the server stops, it waits up to 15 s for open transfers. Docker
  waits only 10 s by default. The Compose file sets 20 s.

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
| `GET /v1/device` | device | The device, its merge base and the number of other active devices (`others`). |
| `DELETE /v1/device` | device | Revoke this device. |
| `PUT /v1/device/base` | device | Set the merge base, `{"revision": n}`. |
| `GET /v1/events` | device | Server-Sent Events for new revisions. |
| `POST /v1/devices` | code | Register a device, `{"name": "laptop"}`. The code is the bearer token. |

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
and the device ID. The server never logs tokens, codes, database data or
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
