## Table of Contents

- [Features](#features)
- [Tech Stack](#tech-stack)
- [Architecture](#architecture)
- [Getting Started](#getting-started)
- [Configuration](#configuration)
- [Usage](#usage)
- [Testing](#testing)
- [Project Structure](#project-structure)
- [License](#license)

## Features

- User management with role-based access (viewer, operator, and administrator).
- JWT user authentication with refresh tokens.
- Worker provisioning via SSH (password or ed25519 key).
- Ansible-based remote deployment of agents from the coordinator frontend.
- Job scheduling by leasing ranges based on telemetry sent by workers.
- Real-time updates via SSE.
- Video storage using S3-compatible storage Garage.
- Interactive web-based SSH terminal.
- Video upload via presigned S3 URLs.
- Worker metrics collection via heartbeat.
- Password hashing with Argon2id.
- CSRF protection via Sec-Fetch-Site.
- Infinite job range support (open-ended ranges with `to = 0`).
- HTTP Message Signatures (RFC 9421) for worker authentication.
- Theme selection (dark, light, auto) persisted in localStorage.
- Worker version reporting and monitoring alerts for offline hosts, stale heartbeats, low disk, high load, errors, stalled and slowing jobs.
- Searchable event journal with job, worker, block, level, result, text and time filters.
- Configurable lease block size, request timeout, retries, rate limit, time limit and identifier cap.

## Tech Stack

- **Languages:** Go (coordinator), Python (agent)
- **HTTP framework:** Gin
- **Database driver:** pgx/v5
- **Storage:** S3 (Garage)
- **Auth:** JWT, HTTP Message Signatures (RFC 9421), Argon2id
- **Real-time:** SSE, WebSockets (gorilla/websocket)
- **Infrastructure:** Docker, Nginx, Ansible

## Architecture

```mermaid
flowchart TD
    Client -->|HTTPS| Gateway[Nginx Gateway]
    Gateway -->|REST / SSE| Coordinator
    Gateway -->|video| S3[(S3 / Garage)]
    Coordinator -->|SQL| Postgres[(PostgreSQL)]
    Coordinator -->|SSH / Ansible| Worker
    Coordinator -->|presigned URL| Worker
    Worker -->|upload| S3
    Worker -->|heartbeat / metrics| Coordinator
```

- **Coordinator** - REST API, manages users, workers, jobs, videos. Distributes identifier ranges to workers via leases. Supports Ansible-driven remote deployment.
- **Worker** - remote agent, receives ranges, downloads videos, uploads to S3, reports metrics.
- **S3 / Garage** - video storage with presigned URLs for upload and download.

## Getting Started

### Prerequisites

- Docker and Docker Compose on the coordinator host
- Git
- Ubuntu 22.04 or 24.04 on the coordinator and on every agent host
- SSH access to agent hosts, either a password or an ed25519 private key
- Python 3 on agent hosts, Ansible installs it when missing
- ffmpeg on agent hosts for HLS downloads; the coordinator image builds a minimal static ffmpeg and Ansible copies it during provisioning, falling back to the distro package only when the worker architecture differs
- A coordinator address reachable from agent hosts, configured through `DOMAIN`
- S3-compatible storage, Garage is included in the compose stack

Ansible and sshpass are already installed inside the coordinator backend image, the host does not need them.

### Installation

```bash
git clone https://github.com/LammoGit/kinescope-scrapper.git
cd kinescope-scrapper
cp .env.example .env
# Set DOMAIN to the address agents can reach, for example 203.0.113.10
docker compose up -d --build
```

The gateway creates a self-signed certificate in `./certs` on first start with
`DOMAIN`, `COORDINATOR_PUBLIC_URL`, `S3_SERVER_URL`, `localhost` and `gateway`
in its SAN list. Replace `certs/cert.crt` and `certs/cert.key` with a trusted
certificate for production. Agents copy `certs/cert.crt` and verify the
coordinator and presigned S3 TLS connections against it.

The Nginx gateway serves HTTPS on port `9000`. The frontend service builds the SPA, copies the files into the shared static volume and exits, the gateway serves them. By default the compose file derives `COORDINATOR_PUBLIC_URL` and `S3_SERVER_URL` from `DOMAIN`, so the same address is used by the browser, the worker agents and presigned S3 links. Set the two variables only when the browser and the agents must use different addresses, for example when testing through an internal Docker name.

If `DOMAIN=localhost`, the browser and coordinator host work, but agents on other machines cannot reach the coordinator or the presigned S3 links. Set `DOMAIN` to a LAN or public address reachable from every agent.

When workers run as containers on the Compose network while the browser uses
`localhost`, keep `DOMAIN=localhost` and set
`KFARM_AGENT_COORDINATOR_URL=https://gateway`. The provisioning playbook writes
this value to `/opt/kfarm/agent.env`, so a restarted agent keeps using the
correct coordinator address.

### Ubuntu VM Setup for Remote Agent Testing

Provision 3 Ubuntu 22.04+ VMs, or any SSH-enabled Linux hosts, and note their addresses. Each host only needs:

```bash
# Python 3 is installed by Ansible when missing; the coordinator copies its bundled static ffmpeg
sudo apt-get update
sudo apt-get install -y python3 ca-certificates
# Verify SSH access from the coordinator host
ssh admin@<vm-ip> "echo SSH OK"
```

### Coordinator Deployment

After `docker compose up -d --build`:

1. Access the web UI at `https://<DOMAIN>:9000`
2. Log in with the bootstrap administrator from `.env`
3. Open `Servers` and press `Add server`
4. Enter the agent host address, SSH port, login, either a password or a private key, threads, storage path and minimum free space
5. The coordinator runs Ansible, installs the agent under `/opt/kfarm` (or under `~/.local/kfarm` with a private Python runtime and the bundled static ffmpeg when the SSH user has no root or sudo), creates its storage directory and starts it under the SSH login user. When the SSH user cannot write the requested storage path, the rootless install relocates it under the user's home directory and stores the effective path on the worker. The first rootless install of an OS/architecture pair caches its Python runtime in the coordinator `/keys` volume, and later rootless workers receive that archive and the static ffmpeg over SSH instead of downloading ffmpeg packages again
6. The worker appears online after its first signed heartbeat

When 3 VMs are not available, three SSH-enabled containers on the same Docker network can be used to exercise the same Ansible path. They must provide `sshd` and `python3` (or `apt-get` for the rootless Python runtime); `ffmpeg` is optional because the coordinator copies its bundled binary.

## Configuration

Copy `.env.example` to `.env` and fill in the values.

| Variable | Description |
|----------|-------------|
| `DOMAIN` | Coordinator address reachable by browsers and agents, for example `203.0.113.10` |
| `ADMIN_USERNAME` | Bootstrap administrator username |
| `ADMIN_EMAIL` | Bootstrap administrator email |
| `ADMIN_PASSWORD` | Bootstrap administrator password |
| `POSTGRES_USER` | PostgreSQL user |
| `POSTGRES_PASSWORD` | PostgreSQL password |
| `POSTGRES_DB` | PostgreSQL database name |
| `POSTGRES_HOST` | PostgreSQL host (internal Docker hostname) |
| `COORDINATOR_PUBLIC_URL` | Optional agent-facing coordinator URL, defaults to `https://${DOMAIN}:9000` |
| `KFARM_AGENT_COORDINATOR_URL` | Optional URL written to every worker's `agent.env`; takes precedence over `COORDINATOR_PUBLIC_URL`. Use it when workers must reach the coordinator through another name, for example `https://gateway` for containers on the Compose network |
| `KFARM_AGENT_HTTP_PROXY` | Optional HTTP proxy written to every worker's `agent.env`, used by media downloads and metadata requests. Leave empty on hosts with direct internet access |
| `KFARM_AGENT_NO_PROXY` | Optional comma-separated bypass list for the worker proxy. Defaults to `localhost`, `127.0.0.1`, the coordinator host and the Compose service names |
| `KFARM_AGENT_S3_URL` | Optional S3 endpoint handed to workers for uploads, defaults to `S3_SERVER_URL`. Use it when workers must upload through a different hostname than browsers use for playback |
| `S3_SERVER_URL` | Optional S3 endpoint used for presigning, defaults to `https://${DOMAIN}:9000/s3` |
| `S3_ACCESS_KEY` | S3 access key |
| `S3_SECRET_KEY` | S3 secret key |
| `S3_BUCKET` | S3 bucket name for videos |
| `S3_REGION` | S3 region (e.g., garage) |
| `S3_RPC_SECRET` | Secret for Garage RPC authentication |
| `JWT_SECRET` | JWT signing secret |
| `JWT_ISSUER` | JWT token issuer |
| `LOG_LEVEL` | log verbosity: debug, info, warn or error, defaults to info |
| `LOG_FORMAT` | set to json for structured JSON logs, text otherwise |
| `ARGON2_MEMORY` | Argon2id memory cost in KiB, defaults to 65536 |
| `ARGON2_ITERATIONS` | Argon2id time cost, defaults to 3 |
| `ARGON2_THREADS` | Argon2id parallelism, defaults to 2 |
| `PASSWORD_HASH_LEN` | password hash length in bytes, defaults to 32 |
| `SALT_SIZE` | password salt size in bytes, defaults to 16 |

### Agent SSH Credentials

When registering a worker, provide SSH access credentials:

- **Password auth:** `ssh_password` field in registration payload
- **Key auth:** `ssh_key` field in registration payload, contains the ed25519 private key itself

The coordinator generates two separate key pairs for every worker:

- **HTTP signing key** used by the agent for RFC 9421 request signatures
- **Managed SSH key** used by the web terminal, its public half is written to the login user's `~/.ssh/authorized_keys`

Ansible then copies a single-file standard-library Python agent to `/opt/kfarm/agent.py`, writes `/opt/kfarm/agent.env` with the worker identifier and signing seed, and starts `kfarm-agent.service`. Hosts without systemd get a nohup process instead. Docker is not required on agent hosts.

## Usage

### Register and log in

Open the coordinator address, press `Register` under the login form, fill in a
username, email and password, and the new account signs in immediately. New
accounts get the regular user role; the bootstrap administrator from `.env`
keeps access to administrative actions.

The same flow over the API:

```bash
curl -k -X POST https://localhost:9000/api/users/register \
  -H 'Content-Type: application/json' \
  -d '{"username":"username","email":"email@example.com","password":"password"}'

export TOKEN=$(curl -sk https://localhost:9000/api/users/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"email@example.com","password":"password"}' \
  | jq -r .access_token)
```

### Register a worker (via API)

```bash
curl -k -X POST https://localhost:9000/api/workers/register \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"name":"worker-1","host":"192.168.1.10","ssh_port":22,"ssh_user":"admin","ssh_password":"password","threads":4,"storage_path":"/var/lib/worker","min_free_space_gb":10}'
```

### Register a worker (via key auth)

```bash
KEY=$(jq -Rs . < ~/.ssh/id_ed25519)
curl -k -X POST https://localhost:9000/api/workers/register \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d "{\"name\":\"worker-2\",\"host\":\"192.168.1.11\",\"ssh_port\":22,\"ssh_user\":\"admin\",\"ssh_key\":$KEY,\"threads\":4,\"storage_path\":\"/var/lib/worker2\",\"min_free_space_gb\":10}"
```

### Load a video from a range

A range is an inclusive interval of Kinescope numeric identifiers. Open the UI,
press `New task`, choose `Parse range`, fill `From` and `To`, pick the workers
and press `Create task`. The job starts immediately for the current online
workers and also for workers that register later, because `all` is not frozen
into a worker snapshot.

`To = 0` means an open-ended range. The coordinator carves the interval into
blocks, leases a block to each free worker and stores the checkpoint after every
identifier, so a paused or failed range resumes where it stopped.

The same job through the API:

```bash
curl -k -X POST https://localhost:9000/api/jobs \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"name":"range-200576340","type":"parse","range":{"from":200576340,"to":200576360},"strategy":"all","block_size":10,"priority":1}'

curl -k -X POST https://localhost:9000/api/jobs/<job_id>/start \
  -H "Authorization: Bearer $TOKEN"
```

Every video discovered by a parse job creates and starts its own download job
(`download video <id>`) without operator action. Download concurrency follows
the worker thread count: each thread transfers one video, so a worker with four
threads downloads four videos at once. The agent muxes the separate HLS audio
rendition into the saved MP4, so playback has sound, and the player exposes
volume and mute controls. Live progress appears in the video table and in the
`Auto-download` card. The `Pause` and `Stop` buttons on that card apply to every
active download job.

Deleting a job removes the task and its ranges but keeps every downloaded
video. The videos become unassigned library entries, and a later job that
discovers the same source reattaches them instead of downloading the file
again. A successful download also stores a JPEG preview made from the first
video frame; the gallery and video cards show it and fall back to the generated
placeholder when a preview is not available.

A range with many short clips, useful for a quick end-to-end check, is
`200800100`-`200800120` (most files are under four minutes). The agent downloads
the media, uploads it to S3 and records the object key. Watch progress under `Tasks` and
play finished media under `Videos` or `Gallery`; the player uses the presigned
S3 object and supports HTTP range requests, so seeking works without downloading
the whole file first.

### Subscribe to real-time updates

```bash
curl -k -N https://localhost:9000/api/stream/workers/updates \
  -H "Authorization: Bearer $TOKEN"
```

### Add a server (Ansible-based remote deployment)

From the coordinator frontend UI, open `Servers` and press `Add server`. The form accepts the host address, SSH port, login, either a password or a private key, thread count, storage path and minimum free space. The coordinator then:

1. Creates the worker record and its signing key pair
2. Runs `ansible-playbook` inside the backend container against the target host
3. Installs Python 3 when missing, copies the bundled static ffmpeg (or installs the distro ffmpeg when the worker architecture differs), copies the stdlib agent and its crypto module to `/opt/kfarm`
4. Writes the worker identifier, coordinator URL and signing seed to `/opt/kfarm/agent.env`
5. Creates the storage directory, authorizes the managed SSH key and starts the agent under systemd or nohup. A rootless worker whose requested storage path is not writable gets a path under its home directory instead
6. Runs the systemd unit as the SSH login user, not root
7. Rolls the worker record back when provisioning fails
8. Restarting a server restarts the installed agent over SSH; a failed restart leaves the worker offline instead of faking an online status

The worker becomes `idle` after its first signed heartbeat. No agent process runs on the coordinator host.

### SSH Terminal

The web terminal opens a WebSocket to the worker through the coordinator. The browser uses the access token in the query string because WebSocket clients cannot always set an Authorization header:

```text
wss://<DOMAIN>:9000/api/ssh/<workerId>?token=<access_token>
```

The terminal connects with the managed SSH key, not with the password or private key entered during registration.

## Testing

```bash
cd coordinator
go build ./...
go vet ./...
go test ./...
```

Storage integration tests:

```bash
TEST_DATABASE_URL='postgres://postgres:postgres@localhost:5432/coordinator_test?sslmode=disable' \
  go test -tags postgres ./internal/storage
```

Browser tests run against a deployed stack and expect the bootstrap account from
`.env`. They cover login, the absence of the previous recursion error, the live
uptime chip, navigation and the task dialog.

```bash
cd frontend
npm install
npx playwright install chromium   # once, when no browser is available
npx playwright test
```

Point the suite at another stack with `KFARM_BASE_URL`, and at an existing
Chromium binary with `KFARM_CHROMIUM`:

## Project Structure

```
coordinator/cmd/coordinator/        - coordinator entry point
coordinator/internal/api/           - HTTP handlers, middleware
coordinator/internal/services/      - business logic and remote provisioning service
coordinator/internal/domain/        - domain models
coordinator/internal/storage/       - in-memory and PostgreSQL storage
coordinator/internal/utility/       - shared utilities (errors, patch)
coordinator/pkg/sse/                - SSE pub/sub hub
agent/                              - standalone Python worker agent and its tests
frontend/                           - vanilla JavaScript SPA served by the gateway
nginx/                              - HTTPS gateway and reverse proxy configuration
docker-compose.yml                  - full stack deployment
```

## License

Distributed under the MIT License. See LICENSE for more information.