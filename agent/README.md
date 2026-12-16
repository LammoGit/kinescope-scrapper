# KFARM worker agent

`main.py` is the canonical worker agent runtime. It uses only the Python
standard library, so Ansible can copy it to a remote host and start it with the
system Python. The Ed25519 signer lives next to it in `kfarm_crypto.py`, which
provisioning installs as `/opt/kfarm/kfarm_crypto.py`.

This directory is the only home of the worker agent. The coordinator has no
embedded or copied agent source, neither in its Go packages nor in its image.
Docker Compose mounts this folder read-only at `/opt/kfarm-agent` and points
`KFARM_AGENT_SOURCE` at `/opt/kfarm-agent/main.py`, so Ansible always deploys
the current `main.py` without rebuilding the backend image.

## Responsibilities

- Authenticate every coordinator call with RFC 9421 HTTP Message Signatures
- Verify coordinator and S3 TLS certificates with the deployed CA when available
- Lease dynamic identifier blocks and download items from the coordinator
- Check Kinescope identifiers with a bounded thread pool
- Register discovered videos exactly once per job and source URL
- Download HLS or direct media with rate limits, retries and resume support
- Upload completed files with a presigned S3 URL
- Report CPU, memory, disk, network and application metrics
- Renew leases and store a range checkpoint on every heartbeat
- Stop gracefully and leave enough state to resume after a restart

## Configuration

The provisioner writes `/opt/kfarm/agent.env`. All values can also be passed
as flags for local testing.

| Variable | Default | Meaning |
| --- | --- | --- |
| `KFARM_COORDINATOR_URL` | `https://localhost:9000` | Coordinator public URL |
| `KFARM_WORKER_ID` | required | Worker identifier assigned by the coordinator |
| `KFARM_WORKER_NAME` | `worker` | Human readable worker name |
| `KFARM_SIGNING_KEY` | required | Hex encoded 32 byte Ed25519 seed |
| `KFARM_STORAGE_PATH` | `/data/videos` | Root for local media and state |
| `KFARM_THREADS` | `4` | Identifier check threads |
| `KFARM_DOWNLOAD_THREADS` | value of `KFARM_THREADS` | Concurrent download threads (one video per thread) |
| `KFARM_PAGE_RPS` | `8` | Global page request limit |
| `KFARM_SERVER_RPS` | `4` | Per host request limit |
| `KFARM_DOWNLOAD_RPS` | `2` | Global download start limit |
| `KFARM_MAX_TRIES` | `4` | Attempts for a transient identifier error |
| `KFARM_REQUEST_TIMEOUT` | `20` | Page request timeout in seconds |
| `KFARM_DOWNLOAD_TIMEOUT` | `900` | Media download timeout in seconds |
| `KFARM_HEARTBEAT_INTERVAL` | `5` | Heartbeat and lease renewal interval |
| `KFARM_MIN_FREE_SPACE_GB` | `1` | Stop leasing new blocks below this free space |
| `KFARM_DOWNLOAD_BYTES_PER_SEC` | `0` | Optional direct download throttle |
| `KFARM_MAX_QUALITY` | empty | Cap HLS rendition height, for example `360` |
| `KFARM_TLS_INSECURE` | `1` | Skip coordinator and S3 certificate checks |
| `KFARM_KINESCOPE_BASE` | `https://kinescope.io` | Source site base URL |

The provisioner can also write `http_proxy`, `https_proxy`, `no_proxy` and their
uppercase variants to `agent.env` from `KFARM_AGENT_HTTP_PROXY` and
`KFARM_AGENT_NO_PROXY`. ffmpeg and the coordinator client inherit them, so a
worker behind a proxy downloads media and still reaches the coordinator
directly through the bypass list.

`KFARM_TLS_INSECURE=1` exists because the lab stand uses a self signed
certificate. The provisioner sets it to `0` and installs `/opt/kfarm/ca.crt`
when the coordinator certificate is available. Production deployments should
use a trusted certificate and set this to `0`.

A parse lease may also carry `limits` with `request_timeout_seconds`,
`max_tries` and `global_rate_limit_rps`. The agent applies these values to the
leased block and keeps the configured defaults for downloads. The heartbeat
reports `version` so the coordinator and interface can show the agent build.

## Check statuses

Every checked identifier is written to `.kfarm/items.jsonl` with one of these
statuses:

- `pending` before the first request
- `found` when media metadata was parsed and registered
- `not_found` for HTTP 404
- `forbidden` for HTTP 401 or 403
- `rate_limited` when HTTP 429 remains after all retries
- `retry_wait` while a transient error is waiting for the next attempt
- `skipped` for a 200 response without media metadata
- `failed` for other permanent or exhausted transient errors
- `cancelled` when shutdown interrupts the check

A terminal status counts as processed and advances the checkpoint. Cancelled
work does not advance it.

## Range checkpoint and recovery

The coordinator leases inclusive blocks and stores `next_id`. The agent sends
`next_id` inside heartbeat metrics. The coordinator accepts the checkpoint only
from the worker that owns the lease, only forward, and only inside the block.

On restart the agent reads `.kfarm/state.json` and resumes the same range at
the stored checkpoint. If the coordinator already reassigned or completed the
range, the final completion call is rejected and the stale local state is
dropped. Lease expiry and reissue use the coordinator checkpoint as well.

## Storage layout

Completed media is kept under the configured storage root:

```
{storage_path}/{id-prefix}/{external-id}/metadata.json
{storage_path}/{id-prefix}/{external-id}/video.mp4
{storage_path}/{id-prefix}/{external-id}/video.mp4.part
```

`external-id` is the last path element of the source URL and `id-prefix` is
that number divided by 1000, zero padded to four digits. `metadata.json` holds
the title, source URL, media URL, status, size and SHA-256 checksum. It never
contains the signing key or any other secret.

## Download behaviour

HLS playlists are fetched with `ffmpeg` into `video.mp4.part` and moved with an
atomic rename after a non empty result. A damaged or interrupted HLS part is
deleted and safely restarted.

Direct media uses an HTTP `Range` request when a part file exists. A `206`
response appends to the part, a `200` response restarts it, and a `416` or size
mismatch deletes the part and retries from zero. The final file is fsynced,
hashed and moved with `os.replace`.

Uploads stream the final file to the presigned URL and retry transient S3
errors. The completion call records size, MIME type, checksum and local path.
After a successful download the agent also extracts the first video frame with
`ffmpeg` into `thumb.jpg`, uploads it and records the preview key. A thumbnail
failure is logged and does not fail the download.

## Rate limits and retries

Page checks use a global token bucket plus a bucket per host. Downloads have a
separate global bucket. HTTP 429 halves the affected bucket, honours
`Retry-After`, and otherwise uses exponential backoff with jitter. HTTP 5xx and
transport errors use the same backoff. Successful responses slowly restore the
bucket.

## Graceful stop

`SIGTERM` and `SIGINT` set a stop flag. The agent stops leasing new work,
flushes the range checkpoint, sends a final heartbeat, terminates an active
ffmpeg process and leaves partial files in place. A download interrupted by a
stop is not marked as a final error.

## Metrics

The heartbeat carries technical metrics such as CPU, memory, disk, network,
open files, active connections and uptime. Application metrics include checks
per second, request and status counters, found materials, active downloads,
bytes per second, average check and download speed, queue size, retry count,
final errors and the age of the oldest queued download.

## Security notes

- The signing key is read from the environment and never logged
- Requests are signed with the exact body bytes that are sent
- Local paths come from the configured storage root, not from coordinator input
- The agent does not expose an inbound port
- The coordinator terminal key is installed by Ansible, not by the agent

## Local run

```sh
KFARM_WORKER_ID=3 \
KFARM_WORKER_NAME=worker-3 \
KFARM_SIGNING_KEY=... \
KFARM_COORDINATOR_URL=https://localhost:9000 \
KFARM_STORAGE_PATH=/tmp/kfarm-worker \
python3 main.py
```

## Tests

```sh
python3 -m unittest discover -s tests -v
```

## Legacy files

`legacy/` keeps the previous standalone parser prototype. It is not used by
provisioning and does not implement the coordinator protocol.
