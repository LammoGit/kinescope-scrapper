# Coordinator

Go/Gin service that coordinates scraping workers.

## Run

```bash
cd coordinator
go run ./cmd/coordinator -port 8080
```

Required environment for the default build:

- `JWT_SECRET` - non-empty secret used to sign JWTs
- `JWT_ISSUER` - non-empty token issuer

Optional:
- `LOG_LEVEL` - log verbosity: debug, info, warn or error, defaults to info
- `LOG_FORMAT` - set to json for structured JSON logs, text otherwise
- `ADMIN_USERNAME` - on first start an administrator account is created when this, `ADMIN_EMAIL` and `ADMIN_PASSWORD` are set
- `ADMIN_EMAIL` - email of the bootstrap administrator
- `ADMIN_PASSWORD` - password of the bootstrap administrator
- `ARGON2_MEMORY` - Argon2id memory cost in KiB, defaults to 65536
- `ARGON2_ITERATIONS` - Argon2id time cost, defaults to 3
- `ARGON2_THREADS` - Argon2id parallelism, defaults to 2
- `PASSWORD_HASH_LEN` - password hash length in bytes, defaults to 32
- `SALT_SIZE` - password salt size in bytes, defaults to 16
- `COORDINATOR_PUBLIC_URL` - address agents use to reach the coordinator, defaults to `https://${DOMAIN}:9000`
- `KFARM_AGENT_SOURCE` - path to the canonical `agent/main.py`, Compose mounts the `agent` folder at `/opt/kfarm-agent` and uses `/opt/kfarm-agent/main.py`
- `KFARM_CA_CERT` - coordinator certificate copied to agents for TLS verification, Compose uses `/opt/kfarm-certs/cert.crt`
- `S3_SERVER_URL` - S3 endpoint used to presign upload and download links
- `S3_ACCESS_KEY` - S3 access key
- `S3_SECRET_KEY` - S3 secret key
- `S3_REGION` - S3 region
- `S3_BUCKET` - bucket holding downloaded videos

## Docker Compose

```bash
cd /home/llamo/projects/kinescope-scrapper
docker compose up -d --build
```

The Nginx gateway serves HTTPS on port `9000`. Services: backend (port 8080), PostgreSQL, Garage S3, frontend, and gateway.

## PostgreSQL Backend

```bash
POSTGRES_DSN='postgres://postgres:postgres@localhost:5432/coordinator?sslmode=disable' \
JWT_SECRET=dev-secret JWT_ISSUER=coordinator \
go run -tags postgres ./cmd/coordinator
```

`POSTGRES_DSN` is required by the Postgres build. Embedded migrations in `internal/storage/migrations/` are applied automatically on startup and recorded in `schema_migrations`.

## API

The HTTP API is described by `openapi.yaml` next to this file, a rendered copy lives in `openapi.html`. Live updates for jobs, workers, metrics and events are pushed over server-sent events on `/stream/*`, logs use the structured `slog` format configured by `LOG_LEVEL` and `LOG_FORMAT`.

### Authentication

- Public read endpoints: `GET /jobs`, `GET /jobs/:jobId`, `GET /workers`, `GET /workers/:workerId`, `GET /service/search`, `GET /service/recommended`, `GET /service/video/:videoId`
- Mutating endpoints require an operator or administrator bearer token obtained via `POST /users/login`
- Events, metrics, users and saved views require a bearer token
- Worker endpoints use HTTP Message Signatures (RFC 9421) with ed25519 keys

### Users

- `POST /users/login` - authenticate and get access token
- `POST /users/register` - register new user

### Workers

- `POST /workers/register` - register and provision a worker (requires operator/admin token)
  - Supports `ssh_password` or `ssh_key` authentication
  - Generates the RFC 9421 signing key pair and the managed SSH terminal key
  - Runs Ansible over SSH to install the stdlib Python agent under `/opt/kfarm`
  - Starts `kfarm-agent.service` or a nohup process on hosts without systemd
  - Rolls the worker record back when provisioning fails
- `GET /workers` - list all workers (public)
- `GET /workers/:workerId` - get worker by ID (public)
- `PATCH /workers/:workerId` - patch worker settings
- `POST /workers/:workerId/heartbeat` - heartbeat with metrics and the agent version
- `POST /workers/:workerId/lease` - lease available range
- `POST /workers/:workerId/next` - long-poll for the next work unit
- `POST /workers/:workerId/progress` - report progress metrics
- `POST /workers/:workerId/complete` - notify range completion
- `POST /workers/:workerId/fail` - report failed link
- `POST /workers/:workerId/videos` - register a discovered video
- `POST /workers/:workerId/videos/:videoId/complete` - mark a download as complete
- `POST /workers/:workerId/videos/:videoId/fail` - mark a download as failed
- `POST /workers/:workerId/restart` - restart agent
- `POST /workers/:workerId/upgrade` - upgrade agent
- `DELETE /workers/:workerId` - delete worker
- `GET /workers/:workerId/metrics` - get worker metrics
- `POST /workers/:workerId/upload/:resourceId` - get a presigned upload link

### Jobs

- `GET /jobs` - list all jobs (public)
- `POST /jobs` - create new job (requires operator/admin token), `block_size` sets identifiers per lease, `strategy` is `all`, `auto` or a worker id, `time_limit_seconds` stops a job after the given time and `max_identifiers` caps the processed range
- `GET /jobs/:jobId` - get job by ID (public)
- `PATCH /jobs/:jobId` - patch job (requires operator/admin token)
- `DELETE /jobs/:jobId` - delete job (requires operator/admin token)
- `POST /jobs/:jobId/start` - start job (requires operator/admin token)
- `POST /jobs/:jobId/pause` - pause job (requires operator/admin token)
- `POST /jobs/:jobId/resume` - resume job (requires operator/admin token)
- `POST /jobs/:jobId/stop` - stop job immediately, active leases are released and checkpoints stay in the database (requires operator/admin token)
- `GET /jobs/:jobId/items` - get downloaded video IDs for job
- `GET /jobs/:jobId/events` - get events for job (requires a bearer token)

### Service

- `GET /service/search?q=:query&limit=:limit&offset=:offset` - search videos
- `GET /service/recommended?limit=:limit&offset=:offset` - list videos available for download
- `GET /service/video/:videoId` - get video metadata and a presigned stream URL
- `GET /service/video/:videoId/recommended?limit=:limit&offset=:offset` - get recommendations for a video
- `DELETE /service/video/:videoId` - delete a video (requires operator/admin token)
- `POST /service/videos/delete` - delete multiple videos (requires operator/admin token)

### Views

- `GET /views` - list saved views (requires a bearer token)
- `POST /views` - save a view (requires operator/admin token)
- `DELETE /views/:viewId` - delete a saved view (requires operator/admin token)

### Events

All event endpoints require a bearer token. `GET /events` accepts `limit`,
`job_id`, `worker_id`, `range_id`, `resource_id`, `level`, `component`, `result`,
`q`, `from` and `to` filters.

- `GET /events` - list events
- `GET /events?job_id=:jobId&worker_id=:workerId` - events for a job and worker
- `GET /events?level=Error&q=timeout&from=2026-01-01T00:00:00Z` - level, text and time filters

### Metrics

All metrics endpoints require a bearer token.

- `GET /metrics/jobs` - get job metrics
- `GET /metrics/workers` - get worker metrics
- `GET /metrics/jobs/:jobId` - get job metrics by ID
- `GET /metrics/workers/:workerId` - get worker metrics by ID

## Job ranges

A job processes an inclusive range of numeric identifiers. A range with `to = 0` is open-ended and keeps working without an upper bound. Workers are always leased bounded blocks carved from the job range on demand, `block_size` defaults to 1000 and can be set from 1 to 100000. Open jobs are not completed automatically: stop them by hand, or set `time_limit_seconds` or `max_identifiers`.

```json
{"range": {"from": 0, "to": 0}}
```

An empty `to` in the create form means the same thing. Finite ranges are completed automatically when every identifier is processed.

## Worker Provisioning

### SSH Authentication

When registering a worker, you can provide either:

1. **Password:** `ssh_password` field with the SSH user's password
2. **ED25519 Key:** `ssh_key` field with the private key string (for example `-----BEGIN OPENSSH PRIVATE KEY-----...`)

The coordinator generates two separate key pairs:

- HTTP signing key used by the agent for RFC 9421 request signatures
- Managed SSH key used by the web terminal, its public half is added to the login user's `~/.ssh/authorized_keys`

The agent itself is a single-file Python program that only uses the standard library.

### Ansible-Based Remote Deployment (from UI)

The coordinator frontend includes an "Add server" button that triggers Ansible-based remote deployment:

1. Enter the host or IP, SSH port, login and password or private key
2. Press "Add server"
3. The backend runs `ansible-playbook` against the target host and:
   - installs Python 3 when missing and copies the minimal static ffmpeg bundled in the coordinator image (falling back to the distro package when the worker architecture differs)
   - copies the canonical `agent/main.py` to `/opt/kfarm/agent.py`
   - writes `/opt/kfarm/agent.env` with the coordinator URL, worker ID and signing seed
   - creates the storage directory and runs the systemd unit under the SSH login user instead of root
   - authorizes the managed SSH terminal key
   - starts `kfarm-agent.service`, or a nohup process when systemd is unavailable
4. The worker appears online after its first signed heartbeat

Docker is not required on agent hosts. The Ansible and sshpass binaries are installed inside the coordinator backend image.

### Worker Statuses

- `idle` - worker is online but not processing
- `working` - worker is actively processing ranges
- `upgrading` - worker is being updated/provisioned
- `off` - worker is offline

## Storage

The default build uses an in-memory store and loses all data on restart. PostgreSQL backend is available using the `postgres` build tag:

```bash
POSTGRES_DSN='postgres://postgres:postgres@localhost:5432/coordinator?sslmode=disable' \
JWT_SECRET=dev-secret JWT_ISSUER=coordinator \
go run -tags postgres ./cmd/coordinator
```

`POSTGRES_DSN` is required by the Postgres build. Embedded migrations in `internal/storage/migrations/` are applied automatically on startup and recorded in `schema_migrations`.