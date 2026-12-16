# KFARM

<div align="center">

[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
[![Python](https://img.shields.io/badge/Python-3-3776AB?style=flat-square&logo=python&logoColor=white)](https://www.python.org/)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-16-4169E1?style=flat-square&logo=postgresql&logoColor=white)](https://www.postgresql.org/)
[![Docker](https://img.shields.io/badge/Docker-Compose-2496ED?style=flat-square&logo=docker&logoColor=white)](https://docs.docker.com/compose/)
[![License](https://img.shields.io/badge/license-MIT-3DA639?style=flat-square)](LICENSE)

<img src="https://skillicons.dev/icons?i=go,python,postgres,docker,nginx,js&theme=dark" alt="Go, Python, PostgreSQL, Docker, Nginx, JavaScript" />

[GitHub](https://github.com/LammoGit/kinescope-scrapper) | [GitFlic](https://gitflic.ru/project/llamo/kfarm)

</div>

KFARM takes a range of Kinescope numeric identifiers, discovers matching videos, and downloads them through a pool of Linux workers. A Go coordinator tracks jobs, workers, events, and the video library; workers pull signed tasks, download HLS streams with ffmpeg, and upload MP4 files and preview thumbnails to S3-compatible storage. The whole stack runs on Linux with Docker Compose.

## Contents

- [Features](#features)
- [Architecture](#architecture)
- [Quick start on Linux](#quick-start-on-linux)
- [Connect a worker](#connect-a-worker)
- [Using the dashboard](#using-the-dashboard)
- [API and live updates](#api-and-live-updates)
- [Configuration](#configuration)
- [Development and tests](#development-and-tests)
- [Project structure](#project-structure)
- [Project health](#project-health)
- [License](#license)

## Features

| Area | Details |
| --- | --- |
| Range discovery | Runs parse jobs over inclusive Kinescope numeric ranges. `to = 0` or an empty upper bound makes a range open-ended. The coordinator leases bounded blocks, records per-identifier progress and checkpoints in worker heartbeats, and resumes paused or interrupted ranges. |
| Worker pool | Registers Linux workers from the web UI. The backend connects over SSH, runs Ansible, installs the agent, and starts it with systemd or `nohup`. Agents authenticate with Ed25519 HTTP Message Signatures (RFC 9421), send heartbeats and metrics, and can be restarted or opened in the built-in SSH terminal. |
| Automatic downloads | Each discovered video gets its own download job. A worker downloads one video per configured thread while range checks continue. For HLS sources the agent downloads the video and separate audio rendition, then muxes them into MP4 with the bundled static ffmpeg. Direct downloads resume from partial files. Pausing or stopping the auto-download group aborts active transfers; while the group is paused, newly discovered videos are queued as paused. |
| Library and gallery | Videos are deduplicated by source URL. Each completed video keeps a first-frame JPEG preview with an SVG fallback placeholder, and playback streams from S3 through presigned URLs with HTTP range seeking. The library supports search, sorting, filters, and saved views; the gallery has a lightbox with seek, volume, and mute controls. |
| Live updates and monitoring | One multiplexed SSE connection at `/api/stream/updates` drives the browser UI, with keyed DOM updates that leave unchanged rows and controls in place. The event journal filters by job, worker, block, level, result, text, and time. The dashboard reports worker and job metrics and raises alerts for offline hosts, stale heartbeats, low disk, high load, errors, and stalled or slowing jobs. |
| Security and storage | The coordinator uses JWT access tokens with viewer, operator, and administrator roles, Argon2id password hashes, and cross-origin request protection. PostgreSQL 16 stores state and Garage provides S3-compatible storage with presigned upload and download links. The Nginx gateway terminates TLS and creates a self-signed certificate in `certs/` when none is present. |

## Architecture

```mermaid
flowchart LR
    Browser["Browser SPA"] -->|HTTPS 9000| Gateway["Nginx gateway"]
    Gateway -->|/api, SSE, WebSocket| Coordinator["Go coordinator"]
    Gateway -->|static assets| Frontend["Frontend bundle"]
    Gateway -->|/s3| Garage["Garage S3"]
    Coordinator -->|SQL| Postgres["PostgreSQL 16"]
    Coordinator -->|presign| Garage
    Coordinator -->|SSH + Ansible| Worker["Python worker agent"]
    Worker -->|signed HTTP: work, heartbeat, metrics| Coordinator
    Worker -->|ffmpeg| CDN["Kinescope CDN"]
    Worker -->|presigned PUT| Garage
```

- The coordinator in `coordinator/` is a Go/Gin service. It handles authentication, jobs and leases, download queues, worker provisioning through Ansible, event and metrics storage, SSE streams, WebSocket SSH sessions, and S3 presigning. When built with the `postgres` tag, as Compose does, it applies embedded PostgreSQL migrations on startup.
- The worker agent in `agent/main.py` uses only the Python standard library. `agent/kfarm_crypto.py` provides Ed25519 signatures. The agent has no inbound port: it polls the coordinator for range and download work, renews its lease through heartbeats, writes files under its configured storage path, uploads results to S3, and reports metrics. It runs on Linux with system Python or the rootless private runtime deployed by the coordinator.
- The frontend in `frontend/` is a vanilla JavaScript single-page app built with Vite. The Compose `frontend` service builds it once, copies the bundle into the shared `static` volume, and exits. The gateway serves those files and proxies `/api/` to the backend and `/s3/` to Garage.
- PostgreSQL, Garage, worker keys, and the frontend bundle live in named Docker volumes. The backend mounts `agent/` read-only at `/opt/kfarm-agent`, so provisioning always deploys the current agent source without rebuilding the backend image.

## Quick start on Linux

The instructions below assume a Linux host with Docker Engine and Docker Compose v2. The coordinator host runs the full stack; worker hosts only need SSH access and a supported Linux account.

### Requirements

- A Linux host with Docker Engine and the `docker compose` plugin for the coordinator stack. Ubuntu 22.04 and 24.04 are the recommended coordinator and worker distributions.
- Git and network access during the first build. The coordinator image compiles static ffmpeg 9.1 from source and downloads Go modules.
- TCP port `9000` reachable from operator browsers and from every worker host. Compose also publishes backend port `8080` and PostgreSQL port `5432` on the host; block those ports with a firewall on public servers when you do not need direct access.
- Worker hosts reachable over SSH from the backend container, not just from your laptop. Each worker needs a Linux SSH account with root or sudo access, or a non-root Debian/Ubuntu account with `apt-get` and `dpkg-deb` for the rootless installer. Docker is not required on worker hosts.
- For SSH key authentication as a non-root user, passwordless sudo is required for the system install path. Otherwise provisioning uses rootless mode when the host supports it.

### 1. Clone the repository

```bash
git clone https://github.com/LammoGit/kinescope-scrapper.git
cd kinescope-scrapper
```

The GitFlic mirror is available at `https://gitflic.ru/project/llamo/kfarm` and can also be cloned with `git clone https://gitflic.ru/project/llamo/kfarm.git` or `git clone git@gitflic.ru:llamo/kfarm.git`.

### 2. Start the stack

No `.env` file or certificate is required for a first run. Compose has built-in defaults and the gateway generates a self-signed certificate automatically:

```bash
docker compose up -d --build
```

The first build compiles the Go coordinator and the static ffmpeg binary, so it can take several minutes. After startup, the `frontend` service exits with status `0` once it has copied the SPA build into the `static` volume; that is expected. The `db`, `s3`, `backend`, and `gateway` services stay running.

```bash
docker compose ps -a
docker compose logs -f backend gateway
```

With the defaults, the UI is at `https://localhost:9000`, and the bootstrap administrator is `admin@gmail.com` with password `password`. The gateway creates `certs/cert.crt` and `certs/cert.key` on first start if they are missing. Open the address and accept the browser warning for the self-signed certificate.

### 3. Optional configuration for a real deployment

For anything beyond a local test, create `.env` before the first start and set your own values. Compose reads `.env` automatically when it is present:

```bash
cp .env.example .env
```

Set `DOMAIN` to the IP address or DNS name that browsers and workers use to reach the gateway, for example `203.0.113.10`. Replace the default `ADMIN_PASSWORD`, `POSTGRES_PASSWORD`, `JWT_SECRET`, `S3_ACCESS_KEY`, `S3_SECRET_KEY`, and `S3_RPC_SECRET` values. The file is ignored by Git.

Generate fresh hex secrets with `openssl rand -hex 32` for `JWT_SECRET`, `S3_ACCESS_KEY`, `S3_SECRET_KEY`, and `S3_RPC_SECRET`, and choose strong values for `ADMIN_PASSWORD` and `POSTGRES_PASSWORD`.

`DOMAIN=localhost` is useful for a local test on one machine, but remote workers cannot resolve your `localhost`. Use a LAN or public address reachable from the workers and make sure the generated certificate covers it. If worker containers share the Compose network while you open the UI at `localhost`, keep `DOMAIN=localhost` and set `KFARM_AGENT_COORDINATOR_URL=https://gateway` so agents use the internal gateway name.

### 4. TLS certificate and worker CA

The gateway serves HTTPS on port `9000`. On first start, `nginx/entrypoint-cert.sh` creates a self-signed certificate at `certs/cert.crt` and `certs/cert.key` with `DOMAIN`, the hosts from `COORDINATOR_PUBLIC_URL` and `S3_SERVER_URL` when set, `localhost`, `127.0.0.1`, and `gateway` in the subject alternative names. `KFARM_CERT_SANS` replaces that list when you need custom SANs. An existing certificate pair is kept as is; to use a trusted certificate, replace the pair before putting the stack into service. Certificate files in `certs/` are ignored by Git.

The backend mounts `certs/` and copies `certs/cert.crt` to each worker as its CA bundle during provisioning. Finalize the certificate before registering workers; workers provisioned earlier keep the old CA file until it is replaced on the host or the worker is registered again.

Sign in with the `ADMIN_EMAIL` and `ADMIN_PASSWORD` values from `.env`, or the defaults `admin@gmail.com` and `password` when no `.env` is present. The bootstrap administrator is created on first start if the account is not already present.

### 5. Add a worker

Follow [Connect a worker](#connect-a-worker) to register the first Linux worker from the web UI. No repository checkout or Docker installation is needed on the worker host.

### Stop, update, and reset

```bash
docker compose down            # stop the stack; named volumes stay
docker compose up -d --build   # rebuild and start after code or config changes
docker compose logs -f backend # follow backend logs
```

`docker compose down -v` deletes the named volumes `postgres_data`, `garage_data`, `keys`, and `static`. Use it only when you intend to remove all database, S3, and worker key data.

## Connect a worker

Provisioning runs inside the backend container. The worker must be reachable from that container over SSH. The coordinator handles installation, configuration, and startup.

### Prepare the worker host

On a fresh Ubuntu 22.04 or 24.04 host, an administrator can install and start SSH. Python 3 and CA certificates are optional because the playbook installs Python 3 when it is missing:

```bash
sudo apt-get update
sudo apt-get install -y openssh-server python3 ca-certificates
```

Verify that the SSH login works with the password or private key you will enter in the UI. The backend container connects to the worker directly, so the worker address must be reachable from inside the Compose network, not only from your workstation.

### Install paths

The coordinator opens an SSH connection and probes the remote account before running Ansible.

- System install: used when the SSH user is `root` or has usable sudo. Ansible installs the agent under `/opt/kfarm` (`agent.py`, `kfarm_crypto.py`, `agent.env`, plus `bin/ffmpeg` and `ca.crt` when provisioning provides them), creates the storage directory, authorizes the coordinator's managed SSH terminal key, and starts `kfarm-agent.service` as the SSH login user when systemd is available. On hosts without systemd it starts the agent with `nohup`. This path supports Debian/Ubuntu (`apt-get`) and Alpine (`apk`).
- Rootless install: used for a non-root user without usable sudo. The coordinator installs a private Python runtime, the agent, its crypto module, configuration, CA certificate when available, and ffmpeg under `~/.local/kfarm` and starts the agent with `nohup`; no root or systemd is required. If the requested storage path is not writable by the user, it moves the storage directory under the home directory and saves the effective path on the worker. The first rootless install for an OS and architecture caches its runtime in the coordinator `/keys` volume, and later workers reuse that archive. The rootless bootstrap uses `apt-get` and `dpkg-deb`, so on Alpine use an account with sudo or root so the system path is selected.
- ffmpeg: the coordinator image contains a static ffmpeg 9.1 build. Provisioning copies it to the worker when the worker CPU architecture matches the coordinator image (`x86_64` or the architecture the image was built on). For a different architecture it falls back to the distribution ffmpeg package through `apt-get` or `apk`.
- On failure, the coordinator removes the worker record and returns the provisioning error. If a restart fails later, the worker is marked offline instead of staying shown as online.

### Register from the web UI

1. Open the Servers page and press Add server.
2. Enter the worker details:
   - Host: IP address or hostname reachable from the backend container; `host.docker.internal` resolves to the Docker host from inside `backend`.
   - SSH port: usually `22`.
   - SSH user and either the account password or an ED25519 private key in OpenSSH format.
   - Threads: number of concurrent identifier checks and downloads on the worker. One thread handles one video transfer at a time.
   - Storage path: directory for partial and completed media, for example `/var/lib/kfarm` for a system install or `/home/<user>/data/videos` for rootless mode.
   - Minimum free space in GB: the worker stops leasing new identifier blocks below this threshold.
3. Submit the form and wait for the Ansible run to finish. The coordinator generates an HTTP signing key for the worker and a separate managed SSH key for the web terminal, adding the managed public key to the worker account's `~/.ssh/authorized_keys`.
4. The worker becomes `idle` after its first signed heartbeat. Use the restart button to restart the installed agent over the managed SSH key, or open the SSH terminal from the same page.

## Using the dashboard

The web interface uses Russian labels. It has six sections: overview, servers, monitoring, tasks, video database, and gallery.

### Create a parse task

1. Press New task and choose Parse range.
2. Set `From` and `To` to an inclusive range of Kinescope numeric identifiers. Leave `To` empty or set it to `0` for an open-ended range. A range such as `200800100` to `200800120` is handy for a quick check; most clips there are short.
3. Choose the workers or `all`, then adjust block size (default `1000`, range `1` to `100000`), request timeout, retry count, rate limit, consecutive missing limit, time limit, maximum identifiers, and priority when needed.
4. Create the task. It starts immediately for current online workers; with strategy `all`, workers registered later also receive work. Pausing, resuming, and stopping a job update its ranges and checkpoints; a stopped job releases active leases and keeps its stored progress.

### Downloads and the video library

Discovered videos are queued automatically. Each video gets a download job, and download workers run alongside range-check workers so media transfers continue while a search is running. The provisioner sets download threads equal to the worker thread count, so each thread transfers one video.

The auto-download group on the Tasks page controls all download jobs together. Pause stops new claims, asks workers to abort active transfers through the heartbeat response, and queues newly discovered videos as paused. Continue resumes paused download jobs. Stop ends active download jobs and cancels in-flight transfers.

Completed videos appear in the video database and gallery. The agent extracts a first-frame JPEG preview with ffmpeg; cards fall back to an SVG placeholder when a preview is unavailable. Playback uses presigned S3 URLs with HTTP range requests, so seeking works without downloading the full file first. Deleting a job keeps its videos as unassigned library entries, and a later job that finds the same source attaches to the existing video instead of downloading it again.

### Monitoring and terminal

The monitoring page shows worker and job metrics, charts, and alerts. The event journal supports filters for job, worker, block, level, result, text, and time. The SSH terminal opens a WebSocket session through the coordinator and authenticates to workers with the managed SSH key, not the password or key entered during registration. The terminal is limited to administrators. Operators and administrators can change jobs, workers, and videos; new self-registered accounts have the viewer role.

## API and live updates

The coordinator exposes its REST API under `/api`. Full request and response definitions are in [`coordinator/openapi.yaml`](coordinator/openapi.yaml), with a rendered copy in [`coordinator/openapi.html`](coordinator/openapi.html).

| Area | Endpoints |
| --- | --- |
| Users and auth | `POST /api/users/register`, `POST /api/users/login`, `POST /api/users/refresh`, `GET /api/users`, `PATCH /api/users/:userId/role` |
| Jobs | `GET` and `POST /api/jobs`, `GET`, `PATCH`, and `DELETE /api/jobs/:jobId`, `POST /api/jobs/:jobId/start`, `pause`, `resume`, and `stop` |
| Downloads | `POST /api/downloads/action` with `{"action":"pause"}`, `{"action":"resume"}`, or `{"action":"stop"}` |
| Workers | `POST /api/workers/register`, `GET /api/workers`, `GET`, `PATCH`, and `DELETE /api/workers/:workerId`, `POST /api/workers/:workerId/restart` |
| Videos | `GET /api/service/search`, `GET /api/service/recommended`, `GET /api/service/video/:videoId`, `GET /api/service/video/:videoId/thumbnail` |
| Events and metrics | `GET /api/events`, `GET /api/metrics/workers`, `GET /api/metrics/jobs` |
| Saved views | `GET /api/views`, `POST /api/views`, `DELETE /api/views/:viewId` |
| Live updates | `GET /api/stream/updates` for browser SSE, `GET /api/stream/workers/commands` for worker streams, `GET /api/ssh/:workerId?token=<access_token>` for the WebSocket terminal |

Worker registration, restart, and management routes require an operator or administrator bearer token. Agent routes under `/api/workers/:workerId/` (heartbeats, leases, checkpoints, video callbacks, and presigned uploads) use Ed25519 HTTP Message Signatures (RFC 9421) instead of bearer tokens. Browser and operator API calls use `Authorization: Bearer <access_token>`; the WebSocket terminal accepts the token in the query string.

### API example

```bash
BASE="https://localhost:9000"

export TOKEN=$(curl -sk -X POST "$BASE/api/users/login" \
  -H 'Content-Type: application/json' \
  -d '{"email":"<ADMIN_EMAIL>","password":"<ADMIN_PASSWORD>"}' \
  | jq -r .access_token)

curl -sk -X POST "$BASE/api/jobs" \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"name":"range-200800100","type":"parse","range":{"from":200800100,"to":200800120},"strategy":"all","block_size":10,"priority":1}'
```

`POST /api/jobs` creates and starts a job immediately. New user registrations receive the viewer role; an administrator can change roles with `PATCH /api/users/:userId/role`. Worker registration works with either `ssh_password` or `ssh_key` in the JSON payload, matching the fields in the web form.

## Configuration

`.env` is optional: `docker-compose.yml` provides defaults for every listed variable, so `docker compose up -d --build` works in a clean checkout. To customize a deployment, copy `.env.example` to `.env` and edit the values there. Compose also sets internal paths (`KFARM_AGENT_SOURCE`, `KFARM_CA_CERT`, and `KFARM_FFMPEG_SOURCE`) and builds `POSTGRES_DSN` from the database variables; override them only for a custom deployment.

| Variable | Purpose |
| --- | --- |
| `DOMAIN` | Coordinator hostname or IP address reachable by browsers and workers. Compose derives `https://${DOMAIN}:9000` for the public URLs. |
| `ADMIN_USERNAME`, `ADMIN_EMAIL`, `ADMIN_PASSWORD` | Bootstrap administrator account created on first start when missing. |
| `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` | PostgreSQL credentials and database name. Compose connects the backend to the `db` service. |
| `POSTGRES_HOST` | Present in `.env.example`; the Compose stack ignores it and uses the `db` service host. Direct runs use `POSTGRES_DSN` instead. |
| `COORDINATOR_PUBLIC_URL` | Optional coordinator URL written to workers; defaults to `https://${DOMAIN}:9000`. |
| `KFARM_AGENT_COORDINATOR_URL` | Optional override for the coordinator URL in worker `agent.env`; takes precedence over `COORDINATOR_PUBLIC_URL`. Use it when workers reach the coordinator through another name, for example `https://gateway` on the Compose network. |
| `KFARM_AGENT_S3_URL` | Optional S3 endpoint handed to workers for uploads; defaults to `S3_SERVER_URL`. |
| `S3_SERVER_URL` | Optional S3 endpoint used for presigning; defaults to `https://${DOMAIN}:9000/s3`. |
| `S3_ACCESS_KEY`, `S3_SECRET_KEY`, `S3_RPC_SECRET` | Garage access keys and RPC secret. Compose uses the sample values from `.env.example` by default; replace them for a real deployment. |
| `S3_REGION`, `S3_BUCKET` | S3 region and bucket for video and preview objects. |
| `JWT_SECRET`, `JWT_ISSUER` | Signing secret and issuer for user JWT access and refresh tokens. Replace the default secret for a real deployment. |
| `ARGON2_MEMORY`, `ARGON2_ITERATIONS`, `ARGON2_THREADS` | Argon2id cost settings for password hashing. |
| `PASSWORD_HASH_LEN`, `SALT_SIZE` | Password hash and salt sizes in bytes. |
| `LOG_LEVEL`, `LOG_FORMAT` | `debug`, `info`, `warn`, or `error`, and `json` or text logging. |
| `KFARM_AGENT_HTTP_PROXY`, `KFARM_AGENT_NO_PROXY` | Optional proxy settings written to every worker's `agent.env`. Leave empty on hosts with direct internet access. The default bypass list keeps coordinator and storage traffic off the proxy. |
| `KFARM_CERT_SANS` | Optional subject alternative names override for the generated self-signed certificate. |

Worker-specific settings such as `KFARM_THREADS`, `KFARM_DOWNLOAD_THREADS`, `KFARM_STORAGE_PATH`, and `KFARM_MIN_FREE_SPACE_GB` are written from the registration form. The full agent table and local run instructions are in [`agent/README.md`](agent/README.md). See [`coordinator/README.md`](coordinator/README.md) for backend development details.

## Development and tests

Requirements for local development:

- Go 1.27 or newer for the coordinator.
- Python 3 to run the worker agent and its tests.
- Node.js 20 or newer and npm for the frontend build and Playwright checks.

Run the Go checks from `coordinator/`:

```bash
cd coordinator
go vet ./...
go test ./...
go build ./...
```

The default build uses the in-memory storage implementation. The Compose image builds with the `postgres` build tag and runs migrations on startup.

Run the agent tests:

```bash
cd agent
python3 -m unittest discover -s tests -v
```

Build the frontend and run the browser checks:

```bash
cd frontend
npm ci
npm run build
npx playwright install chromium   # once, when no browser is installed
npx playwright test
```

The Playwright suite expects a running stack; it defaults to `https://localhost:9000` and the sample credentials from `.env.example`. Point it at your deployment with `KFARM_BASE_URL`, set `KFARM_EMAIL` and `KFARM_PASSWORD` when your bootstrap account differs, and set `KFARM_CHROMIUM` when Chromium is not in the default Playwright location.

## Project structure

```text
kinescope-scrapper/
|-- agent/                  # worker agent, tests, legacy parser prototype
|-- coordinator/            # Go/Gin coordinator, migrations, OpenAPI spec
|-- frontend/               # vanilla JavaScript SPA, Vite build, Playwright tests
|-- nginx/                  # HTTPS gateway, reverse proxy, certificate bootstrap
|-- garage/                 # Garage S3 configuration
|-- certs/                  # TLS certificate mount point; generated certs are git-ignored
|-- docker-compose.yml      # PostgreSQL, Garage, backend, frontend builder, gateway
|-- .env.example            # deployment configuration template
|-- LICENSE
`-- README.md
```

- `coordinator/internal/api/` contains the Gin handlers and middleware.
- `coordinator/internal/services/` contains job scheduling, worker lifecycle, provisioning, video handling, telemetry, users, and views.
- `coordinator/internal/storage/` contains the in-memory and PostgreSQL stores plus embedded migrations.
- `agent/tests/test_agent.py` covers metadata parsing, HLS command construction, checkpoint recovery, download scheduling, and configuration validation.
- `frontend/src/main.js` contains the router, pages, live update handling, lightbox, and dialogs.

## Project health

| Area | Status | Notes |
| --- | --- | --- |
| Backend tests | Available | Go unit tests cover domain logic, services, and storage. Run `go test ./...` in `coordinator/`. |
| Agent tests | Available | Python `unittest` suite in `agent/tests/`. |
| Browser tests | Available | Playwright suite in `frontend/e2e/` runs against a deployed stack. |
| CI | Not configured | No workflow files are present in the repository; run the commands above locally or in your own pipeline. |
| API documentation | Available | `coordinator/openapi.yaml` and `coordinator/openapi.html`. |

## License

KFARM is distributed under the MIT License. See [`LICENSE`](LICENSE) for details.
