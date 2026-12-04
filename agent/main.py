#!/usr/bin/env python3
"""KFARM worker agent

The coordinator owns job state, leases identifier blocks and hands out
download items. This agent signs every coordinator call with RFC 9421
HTTP Message Signatures, checks identifiers with bounded parallelism,
downloads media with resume support and reports live metrics.

The file is self contained and depends only on the Python standard library
so Ansible can deploy it as a single file.
"""

import argparse
import base64
import email.utils
import hashlib
import http.client
import json
import logging
import os
import queue
import random
import re
import shutil
import signal
import ssl
import subprocess
import sys
import threading
import time
import traceback
import urllib.error
import urllib.parse
import urllib.request
from concurrent.futures import FIRST_COMPLETED, ThreadPoolExecutor, wait
from pathlib import Path

# ---------------------------------------------------------------------------
# Minimal RFC 8032 Ed25519 implementation
# ---------------------------------------------------------------------------

P = 2**255 - 19
L = 2**252 + 27742317777372353535851937790883648493
D = -121665 * pow(121666, P - 2, P) % P
I = pow(2, (P - 1) // 4, P)


def _sha512(data):
    return hashlib.sha512(data).digest()


def _sha512_mod_l(data):
    return int.from_bytes(_sha512(data), "little") % L


def _recover_x(y, sign):
    if y >= P:
        return None
    x2 = (y * y - 1) * pow(D * y * y + 1, P - 2, P)
    if x2 == 0:
        return None if sign else 0
    x = pow(x2, (P + 3) // 8, P)
    if (x * x - x2) % P != 0:
        x = x * I % P
    if (x * x - x2) % P != 0:
        return None
    if (x & 1) != sign:
        x = P - x
    return x


def _point_add(a, b):
    x1, y1, z1, t1 = a
    x2, y2, z2, t2 = b
    aa = (y1 - x1) * (y2 - x2) % P
    bb = (y1 + x1) * (y2 + x2) % P
    cc = 2 * t1 * t2 * D % P
    dd = 2 * z1 * z2 % P
    e = bb - aa
    f = dd - cc
    g = dd + cc
    h = bb + aa
    return (e * f % P, g * h % P, f * g % P, e * h % P)


def _point_mul(scalar, point):
    result = (0, 1, 1, 0)
    while scalar > 0:
        if scalar & 1:
            result = _point_add(result, point)
        point = _point_add(point, point)
        scalar >>= 1
    return result


def _point_compress(point):
    x, y, z, _ = point
    zinv = pow(z, P - 2, P)
    x = x * zinv % P
    y = y * zinv % P
    return int.to_bytes(y | ((x & 1) << 255), 32, "little")


_GY = 4 * pow(5, P - 2, P) % P
_GX = _recover_x(_GY, 0)
_G = (_GX, _GY, 1, _GX * _GY % P)


def _secret_expand(seed):
    digest = _sha512(seed)
    scalar = int.from_bytes(digest[:32], "little")
    scalar &= (1 << 254) - 8
    scalar |= 1 << 254
    return scalar, digest[32:]


def ed25519_public(seed):
    scalar, _ = _secret_expand(seed)
    return _point_compress(_point_mul(scalar, _G))


def ed25519_sign(seed, message):
    scalar, prefix = _secret_expand(seed)
    public = _point_compress(_point_mul(scalar, _G))
    nonce = _sha512_mod_l(prefix + message)
    encoded_r = _point_compress(_point_mul(nonce, _G))
    challenge = _sha512_mod_l(encoded_r + public + message)
    signature = (nonce + challenge * scalar) % L
    return encoded_r + int.to_bytes(signature, 32, "little")


# ---------------------------------------------------------------------------
# Configuration
# ---------------------------------------------------------------------------

SIGNED_COMPONENTS = '("@method" "@target-uri" "content-digest" "content-type")'
USER_AGENT = "Mozilla/5.0 (X11; Linux x86_64) KFARM-Agent/2.0"
AGENT_VERSION = "2.0.0"

TERMINAL_STATUSES = frozenset({
    "found", "not_found", "skipped", "forbidden", "failed", "rate_limited",
})


def _env_int(name, default):
    try:
        return int(os.getenv(name, str(default)))
    except (TypeError, ValueError):
        return default


def _env_float(name, default):
    try:
        return float(os.getenv(name, str(default)))
    except (TypeError, ValueError):
        return default


def _env_bool(name, default):
    value = os.getenv(name)
    if value is None:
        return default
    return value.strip().lower() in ("1", "true", "yes", "on")


class Config:
    def __init__(self):
        self.coordinator_url = os.getenv("KFARM_COORDINATOR_URL", "https://localhost:9000")
        self.worker_id = _env_int("KFARM_WORKER_ID", 0)
        self.worker_name = os.getenv("KFARM_WORKER_NAME", "worker")
        self.signing_key = os.getenv("KFARM_SIGNING_KEY", "")
        self.kinescope_base = os.getenv("KFARM_KINESCOPE_BASE", "https://kinescope.io")
        self.storage_path = Path(os.getenv("KFARM_STORAGE_PATH", "/data/videos")).expanduser()
        self.threads = max(1, _env_int("KFARM_THREADS", 4))
        self.download_threads = max(1, _env_int("KFARM_DOWNLOAD_THREADS", 2))
        self.page_rps = max(0.1, _env_float("KFARM_PAGE_RPS", 8.0))
        self.server_rps = max(0.1, _env_float("KFARM_SERVER_RPS", 4.0))
        self.download_rps = max(0.1, _env_float("KFARM_DOWNLOAD_RPS", 2.0))
        self.max_tries = max(1, _env_int("KFARM_MAX_TRIES", 4))
        self.request_timeout = max(1.0, _env_float("KFARM_REQUEST_TIMEOUT", 20.0))
        self.download_timeout = max(30.0, _env_float("KFARM_DOWNLOAD_TIMEOUT", 900.0))
        self.heartbeat_interval = max(1.0, _env_float("KFARM_HEARTBEAT_INTERVAL", 5.0))
        self.min_free_bytes = max(0, _env_int("KFARM_MIN_FREE_SPACE_GB", 1)) * (1 << 30)
        self.tls_insecure = _env_bool("KFARM_TLS_INSECURE", True)
        self.download_bytes_per_sec = max(0, _env_int("KFARM_DOWNLOAD_BYTES_PER_SEC", 0))
        self.poll_interval = max(0.2, _env_float("KFARM_POLL_INTERVAL", 1.0))
        self.state_dir = self.storage_path / ".kfarm"
        self.state_path = self.state_dir / "state.json"
        self.journal_path = self.state_dir / "items.jsonl"

    def validate(self):
        if self.worker_id <= 0:
            raise ValueError("KFARM_WORKER_ID must be a positive integer")
        try:
            seed = bytes.fromhex(self.signing_key)
        except ValueError as error:
            raise ValueError("KFARM_SIGNING_KEY must be a hex encoded 32 byte seed") from error
        if len(seed) != 32:
            raise ValueError("KFARM_SIGNING_KEY must be a 32 byte hex encoded seed")
        parsed = urllib.parse.urlsplit(self.coordinator_url)
        if parsed.scheme not in ("http", "https") or not parsed.netloc:
            raise ValueError("KFARM_COORDINATOR_URL must be an absolute http or https url")
        if not self.worker_name:
            raise ValueError("KFARM_WORKER_NAME must not be empty")

    def sign_seed(self):
        return bytes.fromhex(self.signing_key)


# ---------------------------------------------------------------------------
# Small building blocks
# ---------------------------------------------------------------------------

def json_bytes(value):
    return json.dumps(value, separators=(",", ":"), ensure_ascii=False).encode()


def parse_retry_after(value):
    if not value:
        return None
    value = value.strip()
    if value.isdigit():
        return float(value)
    try:
        parsed = email.utils.parsedate_to_datetime(value)
    except Exception:
        return None
    if parsed is None:
        return None
    return max(0.0, parsed.timestamp() - time.time())


def retry_delay(attempt, base=1.0, cap=30.0):
    delay = min(cap, base * (2 ** max(0, attempt - 1)))
    return delay * random.uniform(0.5, 1.5)


class RateLimiter:
    """Token bucket with an adaptive factor for 429 pressure"""

    def __init__(self, rate, burst=None):
        self.base_rate = max(0.01, float(rate))
        self.factor = 1.0
        self.capacity = max(1.0, float(burst if burst is not None else min(8.0, max(1.0, rate))))
        self.tokens = self.capacity
        self.updated = time.monotonic()
        self.lock = threading.Lock()

    @property
    def effective_rate(self):
        return max(0.01, self.base_rate * self.factor)

    def acquire(self, stop_event=None):
        while True:
            with self.lock:
                now = time.monotonic()
                self.tokens = min(
                    self.capacity,
                    self.tokens + (now - self.updated) * self.effective_rate,
                )
                self.updated = now
                if self.tokens >= 1.0:
                    self.tokens -= 1.0
                    return True
                wait_for = (1.0 - self.tokens) / self.effective_rate
            wait_for = min(max(wait_for, 0.01), 0.5)
            if stop_event is not None:
                if stop_event.wait(wait_for):
                    return False
            else:
                time.sleep(wait_for)

    def penalize(self):
        with self.lock:
            self.factor = max(0.05, self.factor * 0.5)

    def reward(self):
        with self.lock:
            self.factor = min(1.0, self.factor * 1.02)


class Outcome:
    def __init__(self, status, data=None, error="", headers=None):
        self.status = status
        self.data = data
        self.error = error
        self.headers = headers or {}

    @property
    def ok(self):
        return 200 <= self.status < 300


class Coordinator:
    def __init__(self, config):
        self.config = config
        self.base = config.coordinator_url.rstrip("/")
        self.seed = config.sign_seed()
        self.log = logging.getLogger("coordinator")
        if config.tls_insecure:
            self.ssl_context = ssl._create_unverified_context()
        else:
            self.ssl_context = ssl.create_default_context()

    def _signature_headers(self, method, path, body):
        target = self.base + path
        created = int(time.time())
        digest = base64.b64encode(hashlib.sha256(body).digest()).decode("ascii")
        content_digest = "sha-256=:" + digest + ":"
        signature_base = "\n".join([
            '"@method": ' + method,
            '"@target-uri": ' + target,
            '"content-digest": ' + content_digest,
            '"content-type": application/json',
            '"@signature-params": ' + SIGNED_COMPONENTS + ";created=" + str(created),
        ])
        signature = ed25519_sign(self.seed, signature_base.encode())
        return {
            "Content-Type": "application/json",
            "Content-Digest": content_digest,
            "Signature-Input": "sig1=" + SIGNED_COMPONENTS + ";created=" + str(created),
            "Signature": "sig1=:" + base64.b64encode(signature).decode("ascii") + ":",
            "User-Agent": USER_AGENT,
        }

    def post(self, path, payload=None, retries=2, timeout=30.0):
        body = json_bytes(payload if payload is not None else {})
        for attempt in range(0, retries + 1):
            request = urllib.request.Request(self.base + path, data=body, method="POST")
            for name, value in self._signature_headers("POST", path, body).items():
                request.add_header(name, value)
            try:
                with urllib.request.urlopen(request, timeout=timeout, context=self.ssl_context) as response:
                    raw = response.read()
                    data = None
                    if raw:
                        try:
                            data = json.loads(raw.decode("utf-8"))
                        except ValueError:
                            data = raw.decode("utf-8", "replace")
                    return Outcome(response.status, data)
            except urllib.error.HTTPError as error:
                detail = ""
                try:
                    detail = error.read(4096).decode("utf-8", "replace")
                except Exception:
                    detail = ""
                retryable = error.code == 429 or 500 <= error.code < 600
                if retryable and attempt < retries:
                    delay = parse_retry_after(error.headers.get("Retry-After"))
                    if delay is None:
                        delay = retry_delay(attempt + 1)
                    time.sleep(min(delay, 30.0))
                    continue
                self.log.warning("POST %s failed with %s %s", path, error.code, detail[:300])
                return Outcome(error.code, None, detail, dict(error.headers))
            except Exception as error:
                if attempt < retries:
                    time.sleep(retry_delay(attempt + 1))
                    continue
                self.log.warning("POST %s failed: %s", path, error)
                return Outcome(0, None, str(error))
        return Outcome(0, None, "request failed")


class StateStore:
    """Atomic persistent state used for checkpoint and restart recovery"""

    def __init__(self, path):
        self.path = Path(path)
        self.lock = threading.RLock()
        self.data = self._load()

    def _load(self):
        try:
            with open(self.path, "r", encoding="utf-8") as stream:
                data = json.load(stream)
            if isinstance(data, dict):
                data.setdefault("range", None)
                data.setdefault("downloads", {})
                return data
        except Exception:
            pass
        return {"version": 1, "range": None, "downloads": {}}

    def _save(self):
        self.path.parent.mkdir(parents=True, exist_ok=True)
        temp = self.path.with_name(self.path.name + ".tmp")
        with open(temp, "w", encoding="utf-8") as stream:
            json.dump(self.data, stream, ensure_ascii=False, sort_keys=True)
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(temp, self.path)

    def set_range(self, block, next_id):
        with self.lock:
            self.data["range"] = {
                "job_id": int(block.get("job_id") or 0),
                "range_id": int(block.get("id") or block.get("range_id") or 0),
                "range_start": int(block.get("range_start") or 0),
                "range_end": int(block.get("range_end") or 0),
                "next_id": int(next_id),
                "updated_at": time.time(),
            }
            self._save()

    def checkpoint(self, range_id, next_id):
        with self.lock:
            current = self.data.get("range")
            if not current or int(current.get("range_id") or 0) != int(range_id):
                return
            if int(next_id) < int(current.get("next_id") or 0):
                return
            current["next_id"] = int(next_id)
            current["updated_at"] = time.time()
            self._save()

    def get_range(self):
        with self.lock:
            current = self.data.get("range")
            return dict(current) if current else None

    def clear_range(self, range_id=None):
        with self.lock:
            current = self.data.get("range")
            if range_id is not None and current and int(current.get("range_id") or 0) != int(range_id):
                return
            self.data["range"] = None
            self._save()

    def record_download(self, video_id, values):
        with self.lock:
            downloads = self.data.setdefault("downloads", {})
            entry = dict(downloads.get(str(video_id), {}))
            entry.update(values)
            entry["updated_at"] = time.time()
            downloads[str(video_id)] = entry
            self._save()

    def clear_download(self, video_id):
        with self.lock:
            downloads = self.data.setdefault("downloads", {})
            if downloads.pop(str(video_id), None) is not None:
                self._save()


class EventJournal:
    def __init__(self, path):
        self.path = Path(path)
        self.lock = threading.Lock()

    def write(self, **fields):
        fields["time"] = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
        line = json.dumps(fields, ensure_ascii=False, sort_keys=True) + "\n"
        with self.lock:
            try:
                self.path.parent.mkdir(parents=True, exist_ok=True)
                with open(self.path, "a", encoding="utf-8") as stream:
                    stream.write(line)
                    stream.flush()
            except Exception:
                pass


# ---------------------------------------------------------------------------
# Host telemetry
# ---------------------------------------------------------------------------

def read_cpu_load(previous):
    try:
        with open("/proc/stat") as stream:
            values = [int(part) for part in stream.readline().split()[1:]]
        idle = values[3] + (values[4] if len(values) > 4 else 0)
        total = sum(values)
        load = 0.0
        if previous is not None:
            delta_total = total - previous[0]
            delta_idle = idle - previous[1]
            if delta_total > 0:
                load = max(0.0, min(1.0, 1.0 - float(delta_idle) / delta_total))
        return load, (total, idle)
    except Exception:
        try:
            return max(0.0, min(1.0, os.getloadavg()[0] / (os.cpu_count() or 1))), previous
        except Exception:
            return 0.0, previous


def read_memory_load():
    try:
        info = {}
        with open("/proc/meminfo") as stream:
            for line in stream:
                key, value = line.split(":", 1)
                info[key] = int(value.strip().split()[0])
        total = info.get("MemTotal", 0)
        available = info.get("MemAvailable", info.get("MemFree", 0))
        if total <= 0:
            return 0.0
        return max(0.0, min(1.0, float(total - available) / total))
    except Exception:
        return 0.0


def read_storage(path):
    try:
        stat = os.statvfs(str(path))
        total = stat.f_blocks * stat.f_frsize
        free = stat.f_bavail * stat.f_frsize
        used = 0.0 if total <= 0 else max(0.0, min(1.0, float(total - free) / total))
        return used, int(free)
    except Exception:
        return 0.0, 0


def read_network(previous):
    try:
        received = 0
        sent = 0
        with open("/proc/net/dev") as stream:
            for line in stream:
                if ":" not in line:
                    continue
                name, rest = line.split(":", 1)
                if name.strip() == "lo":
                    continue
                fields = rest.split()
                received += int(fields[0])
                sent += int(fields[8])
        now = time.monotonic()
        total = received + sent
        load = 0.0
        if previous is not None:
            elapsed = now - previous[0]
            delta = total - previous[1]
            if elapsed > 0 and delta >= 0:
                load = max(0.0, min(1.0, (delta / elapsed) / 125000000.0))
        return load, (now, total)
    except Exception:
        return 0.0, previous


def read_opened_files():
    try:
        return len(os.listdir("/proc/self/fd"))
    except Exception:
        return 0


def read_connections():
    count = 0
    for path in ("/proc/net/tcp", "/proc/net/tcp6"):
        try:
            with open(path) as stream:
                for line in stream.readlines()[1:]:
                    fields = line.split()
                    if len(fields) > 3 and fields[3] == "01":
                        count += 1
        except Exception:
            continue
    return count


class MetricsCollector:
    def __init__(self, storage_path):
        self.storage_path = Path(storage_path)
        self.started = time.monotonic()
        self.lock = threading.Lock()
        self.cpu_previous = None
        self.network_previous = None
        self.last_sample = time.monotonic()
        self.last_checks = 0
        self.last_bytes = 0
        self.requests = 0
        self.checks_done = 0
        self.found = 0
        self.repeated_attempts = 0
        self.final_errors = 0
        self.bytes_downloaded = 0
        self.check_seconds = 0.0
        self.download_seconds = 0.0

    def record_request(self, status_code, elapsed):
        with self.lock:
            self.requests += 1
            self.check_seconds += max(0.0, elapsed)
            if status_code == 429 or 500 <= status_code < 600:
                self.repeated_attempts += 1

    def record_check(self, status):
        with self.lock:
            self.checks_done += 1
            if status == "found":
                self.found += 1
            if status == "failed":
                self.final_errors += 1

    def record_final_error(self):
        with self.lock:
            self.final_errors += 1

    def record_bytes(self, count):
        with self.lock:
            self.bytes_downloaded += max(0, count)

    def record_download_time(self, seconds):
        with self.lock:
            self.download_seconds += max(0.0, seconds)

    def snapshot(self, job_id=0, range_id=0, next_id=0, active_downloads=0, queue_size=0, oldest_in_queue=0):
        with self.lock:
            now = time.monotonic()
            elapsed = max(0.001, now - self.last_sample)
            check_delta = self.checks_done - self.last_checks
            byte_delta = self.bytes_downloaded - self.last_bytes
            check_rate = check_delta / elapsed
            byte_rate = int(byte_delta / elapsed)
            avg_check = (self.check_seconds / self.checks_done) if self.checks_done else 0.0
            avg_download = (self.bytes_downloaded / self.download_seconds) if self.download_seconds else 0.0
            self.last_sample = now
            self.last_checks = self.checks_done
            self.last_bytes = self.bytes_downloaded
            requests = self.requests
            found = self.found
            repeated = self.repeated_attempts
            errors = self.final_errors
            bytes_total = self.bytes_downloaded
            uptime = now - self.started
            cpu, self.cpu_previous = read_cpu_load(self.cpu_previous)
            memory = read_memory_load()
            disk, free_space = read_storage(self.storage_path)
            network, self.network_previous = read_network(self.network_previous)

        return {
            "range_id": int(range_id),
            "job_id": int(job_id),
            "worker_id": 0,
            "next_id": int(next_id),
            "cpu_load": cpu,
            "memory_load": memory,
            "disk_load": disk,
            "network_load": network,
            "free_space_bytes": free_space,
            "opened_files": read_opened_files(),
            "active_connections": read_connections(),
            "worker_uptime": float(uptime),
            "identifiers_per_second": check_rate,
            "requests": int(requests),
            "found_materials": int(found),
            "active_downloads": int(active_downloads),
            "bytes_per_second": int(byte_rate),
            "avg_check_speed": float(avg_check),
            "avg_download_speed": float(avg_download),
            "download_queue_size": int(queue_size),
            "repeated_attempts": int(repeated),
            "final_errors": int(errors),
            "oldest_in_queue": int(oldest_in_queue),
            "bytes_downloaded": int(bytes_total),
        }


# ---------------------------------------------------------------------------
# Range checkpoint
# ---------------------------------------------------------------------------

class RangeProgress:
    def __init__(self, start, end):
        self.start = int(start)
        self.end = int(end)
        self.next_id = int(start)
        self.done = set()
        self.lock = threading.Lock()

    def mark(self, identifier):
        with self.lock:
            if identifier < self.next_id:
                return self.next_id
            self.done.add(identifier)
            while self.next_id in self.done:
                self.done.remove(self.next_id)
                self.next_id += 1
            return self.next_id

    def checkpoint(self):
        with self.lock:
            return self.next_id


# ---------------------------------------------------------------------------
# Agent
# ---------------------------------------------------------------------------

class Agent:
    def __init__(self, config):
        self.config = config
        self.log = logging.getLogger("agent")
        self.coordinator = Coordinator(config)
        self.metrics = MetricsCollector(config.storage_path)
        self.state = StateStore(config.state_path)
        self.journal = EventJournal(config.journal_path)
        self.stop_event = threading.Event()
        self.range_cancel = threading.Event()
        self.page_limiter = RateLimiter(config.page_rps)
        self.download_limiter = RateLimiter(config.download_rps)
        self.job_limiter = None
        self.job_limits = {}
        self.host_limiters = {}
        self.host_lock = threading.Lock()
        self.range_lock = threading.RLock()
        self.active_range = None
        self.last_checkpoint_write = 0.0
        self.download_queue = queue.Queue(maxsize=max(4, config.download_threads * 2))
        self.download_active = set()
        self.download_active_lock = threading.Lock()
        self.download_threads = []
        self.heartbeat_thread = None
        self.queue_oldest = 0.0
        self.recovered_range = None
        self.page_ssl = ssl.create_default_context()
        self.config.storage_path.mkdir(parents=True, exist_ok=True)
        self.config.state_dir.mkdir(parents=True, exist_ok=True)
        self.current_download_job_id = 0

    # -- lifecycle ---------------------------------------------------------

    def run(self):
        self.log.info(
            "started worker=%s id=%s threads=%s download_threads=%s storage=%s",
            self.config.worker_name,
            self.config.worker_id,
            self.config.threads,
            self.config.download_threads,
            self.config.storage_path,
        )
        self.recover()
        self.start_threads()
        try:
            while not self.stop_event.is_set():
                if self.low_disk():
                    self.log.warning("free space is below the configured minimum, not leasing new work")
                    self.send_heartbeat()
                    self.stop_event.wait(2.0)
                    continue

                if self.recovered_range is not None:
                    block = self.recovered_range
                    self.recovered_range = None
                    self.log.info("resuming range %s at %s", block["range_id"], block["next_id"])
                    self.process_range({"kind": "range", "job_id": block["job_id"], "range": block})
                    continue

                outcome = self.coordinator.post(
                    "/api/workers/%d/next" % self.config.worker_id,
                    {},
                    retries=0,
                    timeout=45.0,
                )
                if self.stop_event.is_set():
                    break
                if not outcome.ok or not outcome.data:
                    self.stop_event.wait(self.config.poll_interval)
                    continue

                work = outcome.data
                kind = work.get("kind")
                if kind == "range" and work.get("range"):
                    self.process_range(work)
                elif kind == "download" and work.get("video"):
                    self.enqueue_download(work)
                    if self.download_queue.qsize() >= self.config.download_threads:
                        self.stop_event.wait(0.5)
                else:
                    self.log.warning("coordinator returned unknown work: %s", kind)
                    self.stop_event.wait(self.config.poll_interval)
        except KeyboardInterrupt:
            self.log.info("interrupted")
        except Exception:
            self.log.error("agent loop failed\n%s", traceback.format_exc())
        finally:
            self.shutdown()

    def start_threads(self):
        self.heartbeat_thread = threading.Thread(target=self.heartbeat_loop, name="heartbeat")
        self.heartbeat_thread.start()
        for index in range(self.config.download_threads):
            thread = threading.Thread(
                target=self.download_loop,
                name="download-%d" % index,
            )
            thread.start()
            self.download_threads.append(thread)

    def shutdown(self):
        if self.stop_event.is_set():
            self.log.info("shutdown requested")
        self.stop_event.set()
        self.flush_checkpoint(force=True)
        self.send_heartbeat()
        for thread in self.download_threads:
            thread.join(timeout=8.0)
        if self.heartbeat_thread is not None:
            self.heartbeat_thread.join(timeout=8.0)
        self.log.info("stopped")

    def recover(self):
        saved = self.state.get_range()
        if not saved:
            return
        if int(saved.get("next_id") or 0) > int(saved.get("range_end") or 0):
            self.log.info("dropping completed range checkpoint %s", saved.get("range_id"))
            self.state.clear_range()
            return
        self.recovered_range = saved

    # -- heartbeat and checkpoint -----------------------------------------

    def heartbeat_loop(self):
        while not self.stop_event.wait(self.config.heartbeat_interval):
            self.send_heartbeat()

    def send_heartbeat(self):
        if self.config.worker_id <= 0:
            return
        with self.range_lock:
            active = dict(self.active_range) if self.active_range else None
        job_id = int(active.get("job_id") or 0) if active else self.current_download_job_id
        range_id = int(active.get("range_id") or 0) if active else 0
        next_id = int(active.get("next_id") or 0) if active else 0
        with self.download_active_lock:
            active_downloads = len(self.download_active)
        queue_size = self.download_queue.qsize()
        oldest = 0
        if self.queue_oldest and queue_size:
            oldest = int(max(0.0, time.monotonic() - self.queue_oldest))
        snapshot = self.metrics.snapshot(
            job_id=job_id,
            range_id=range_id,
            next_id=next_id,
            active_downloads=active_downloads,
            queue_size=queue_size,
            oldest_in_queue=oldest,
        )
        snapshot["worker_id"] = self.config.worker_id
        outcome = self.coordinator.post(
            "/api/workers/%d/heartbeat" % self.config.worker_id,
            {"metrics": snapshot, "version": AGENT_VERSION},
            retries=1,
            timeout=15.0,
        )
        if not outcome.ok:
            self.log.warning("heartbeat failed with status %s", outcome.status)
        elif isinstance(outcome.data, dict) and outcome.data.get("range_lost"):
            self.log.info("range %s is no longer leased, stopping current work", range_id)
            self.range_cancel.set()
        return outcome

    def update_range_checkpoint(self, range_id, next_id, force=False):
        now = time.monotonic()
        with self.range_lock:
            if self.active_range and int(self.active_range.get("range_id") or 0) == int(range_id):
                self.active_range["next_id"] = int(next_id)
        if force or now - self.last_checkpoint_write >= 0.5:
            self.last_checkpoint_write = now
            self.state.checkpoint(range_id, next_id)

    def flush_checkpoint(self, force=False):
        with self.range_lock:
            active = dict(self.active_range) if self.active_range else None
        if active:
            self.state.checkpoint(active["range_id"], active["next_id"])

    def low_disk(self):
        if self.config.min_free_bytes <= 0:
            return False
        _, free = read_storage(self.config.storage_path)
        return 0 < free < self.config.min_free_bytes

    def collect_futures(self, futures):
        for future in futures:
            try:
                future.result()
            except Exception:
                self.log.error("identifier task failed\n%s", traceback.format_exc())

    # -- range processing --------------------------------------------------

    def process_range(self, work):
        block = dict(work.get("range") or {})
        job_id = int(work.get("job_id") or block.get("job_id") or 0)
        range_id = int(block.get("id") or block.get("range_id") or 0)
        range_start = int(block.get("range_start") or 0)
        range_end = int(block.get("range_end") or 0)
        if range_id <= 0 or range_end < range_start:
            self.log.warning("invalid range lease: %s", block)
            return

        limits = work.get("limits")
        self.job_limits = limits if isinstance(limits, dict) else {}
        try:
            job_rps = int(self.job_limits.get("global_rate_limit_rps") or 0)
        except (TypeError, ValueError):
            job_rps = 0
        self.job_limiter = RateLimiter(job_rps) if job_rps > 0 else None

        start = max(range_start, int(block.get("next_id") or range_start))
        saved = self.state.get_range()
        if saved and int(saved.get("range_id") or 0) == range_id:
            start = max(start, int(saved.get("next_id") or start))
        elif saved and int(saved.get("range_id") or 0) != range_id:
            self.state.clear_range()

        self.range_cancel.clear()
        self.state.set_range(block, start)
        with self.range_lock:
            self.active_range = {
                "job_id": job_id,
                "range_id": range_id,
                "range_start": range_start,
                "range_end": range_end,
                "next_id": start,
            }
        self.send_heartbeat()
        if self.range_cancel.is_set():
            self.log.info("range %s was released before it started, checkpoint stored", range_id)
            self.flush_checkpoint(force=True)
            self.send_heartbeat()
            with self.range_lock:
                self.active_range = None
            self.state.clear_range(range_id)
            return

        if start > range_end:
            self.log.info("range %s is already complete", range_id)
            self.finish_range(range_id, job_id, start, 0)
            return

        self.log.info(
            "range %s job %s ids %s-%s next %s threads %s",
            range_id,
            job_id,
            range_start,
            range_end,
            start,
            self.config.threads,
        )
        progress = RangeProgress(start, range_end)
        found = 0
        found_lock = threading.Lock()

        def task(identifier):
            nonlocal found
            if self.stop_event.is_set() or self.range_cancel.is_set():
                return
            result = self.check_identifier(job_id, range_id, identifier)
            if result.status == "found":
                if self.register_video(job_id, identifier, result.metadata):
                    with found_lock:
                        found += 1
                else:
                    result.status = "failed"
                    result.message = "coordinator did not accept the discovered video"
            self.journal.write(
                job_id=job_id,
                range_id=range_id,
                identifier=identifier,
                status=result.status,
                http_status=result.http_status,
                attempts=result.attempts,
                message=result.message,
            )
            self.metrics.record_check(result.status)
            if result.status in TERMINAL_STATUSES:
                next_id = progress.mark(identifier)
                self.update_range_checkpoint(range_id, next_id)
            elif result.status == "cancelled":
                return
            else:
                self.update_range_checkpoint(range_id, progress.checkpoint())

        executor = ThreadPoolExecutor(
            max_workers=self.config.threads,
            thread_name_prefix="check",
        )
        futures = set()
        cursor = start
        try:
            while cursor <= range_end and not self.stop_event.is_set() and not self.range_cancel.is_set():
                futures.add(executor.submit(task, cursor))
                cursor += 1
                if len(futures) >= self.config.threads * 4:
                    done, futures = wait(futures, return_when=FIRST_COMPLETED)
                    self.collect_futures(done)
            while futures:
                done, futures = wait(futures)
                self.collect_futures(done)
        finally:
            executor.shutdown(wait=True)

        processed_to = progress.checkpoint()
        self.update_range_checkpoint(range_id, processed_to, force=True)
        if self.range_cancel.is_set():
            self.log.info(
                "range %s released, paused at %s, checkpoint stored",
                range_id,
                processed_to,
            )
            self.flush_checkpoint(force=True)
            self.send_heartbeat()
            with self.range_lock:
                self.active_range = None
            self.state.clear_range(range_id)
            return
        if self.stop_event.is_set() and processed_to <= range_end:
            self.log.info(
                "range %s paused at %s, checkpoint stored",
                range_id,
                processed_to,
            )
            self.flush_checkpoint(force=True)
            return
        self.finish_range(range_id, job_id, processed_to, found)

    def finish_range(self, range_id, job_id, processed_to, found):
        with self.download_active_lock:
            active_downloads = len(self.download_active)
        snapshot = self.metrics.snapshot(
            job_id=job_id,
            range_id=range_id,
            next_id=processed_to,
            active_downloads=active_downloads,
            queue_size=self.download_queue.qsize(),
        )
        snapshot["worker_id"] = self.config.worker_id
        outcome = self.coordinator.post(
            "/api/workers/%d/complete" % self.config.worker_id,
            {"range_id": range_id, "metrics": snapshot},
            retries=2,
            timeout=30.0,
        )
        if outcome.ok:
            self.log.info("range %s completed, found %s", range_id, found)
            self.state.clear_range(range_id)
        elif outcome.status in (403, 404):
            self.log.warning("range %s is no longer owned by this worker", range_id)
            self.state.clear_range(range_id)
        else:
            self.log.warning("range %s completion failed with status %s", range_id, outcome.status)
        with self.range_lock:
            if self.active_range and int(self.active_range.get("range_id") or 0) == int(range_id):
                self.active_range = None

    # -- identifier checks -------------------------------------------------

    def job_int(self, name, default):
        try:
            value = int(self.job_limits.get(name) or 0)
        except (TypeError, ValueError):
            value = 0
        return value if value > 0 else default

    def job_float(self, name, default):
        try:
            value = float(self.job_limits.get(name) or 0)
        except (TypeError, ValueError):
            value = 0.0
        return value if value > 0 else default

    def host_limiter(self, url):
        host = urllib.parse.urlsplit(url).hostname or "default"
        with self.host_lock:
            limiter = self.host_limiters.get(host)
            if limiter is None:
                limiter = RateLimiter(self.config.server_rps)
                self.host_limiters[host] = limiter
            return limiter

    def check_identifier(self, job_id, range_id, identifier):
        url = "%s/%d" % (self.config.kinescope_base.rstrip("/"), identifier)
        limiter = self.host_limiter(url)
        attempts = 0
        message = ""
        http_status = 0
        max_tries = self.job_int("max_tries", self.config.max_tries)
        request_timeout = self.job_float("request_timeout_seconds", self.config.request_timeout)

        for attempt in range(1, max_tries + 1):
            attempts = attempt
            if self.stop_event.is_set():
                return CheckResult("cancelled", None, http_status, attempts, "stopped")
            if not self.page_limiter.acquire(self.stop_event):
                return CheckResult("cancelled", None, http_status, attempts, "stopped")
            if self.job_limiter is not None and not self.job_limiter.acquire(self.stop_event):
                return CheckResult("cancelled", None, http_status, attempts, "stopped")
            if not limiter.acquire(self.stop_event):
                return CheckResult("cancelled", None, http_status, attempts, "stopped")

            started = time.monotonic()
            try:
                request = urllib.request.Request(url, headers={
                    "User-Agent": USER_AGENT,
                    "Accept": "text/html,application/xhtml+xml",
                })
                with urllib.request.urlopen(
                    request,
                    timeout=request_timeout,
                    context=self.page_ssl,
                ) as response:
                    body = response.read()
                    http_status = response.status
                self.metrics.record_request(http_status, time.monotonic() - started)
                self.page_limiter.reward()
                if self.job_limiter is not None:
                    self.job_limiter.reward()
                limiter.reward()
                if http_status == 200:
                    metadata = parse_media_metadata(body.decode("utf-8", "replace"), identifier, url)
                    if metadata:
                        return CheckResult("found", metadata, http_status, attempts, "")
                    return CheckResult("skipped", None, http_status, attempts, "no media metadata")
                message = "unexpected status %s" % http_status
            except urllib.error.HTTPError as error:
                http_status = error.code
                self.metrics.record_request(http_status, time.monotonic() - started)
                try:
                    error.read(4096)
                except Exception:
                    pass
                if http_status == 404:
                    return CheckResult("not_found", None, http_status, attempts, "not found")
                if http_status in (401, 403):
                    return CheckResult("forbidden", None, http_status, attempts, "forbidden")
                if http_status == 429:
                    self.page_limiter.penalize()
                    if self.job_limiter is not None:
                        self.job_limiter.penalize()
                    limiter.penalize()
                    message = "rate limited"
                    if attempt < max_tries:
                        delay = parse_retry_after(error.headers.get("Retry-After"))
                        if delay is None:
                            delay = retry_delay(attempt)
                        self.stop_event.wait(min(delay, 60.0))
                        continue
                    return CheckResult("rate_limited", None, http_status, attempts, message)
                if 500 <= http_status < 600:
                    limiter.penalize()
                    message = "server error %s" % http_status
                    if attempt < max_tries:
                        self.stop_event.wait(retry_delay(attempt))
                        continue
                    return CheckResult("failed", None, http_status, attempts, message)
                message = "http status %s" % http_status
                return CheckResult("failed", None, http_status, attempts, message)
            except Exception as error:
                message = str(error)[:300]
                self.metrics.record_request(0, time.monotonic() - started)
                if attempt < max_tries:
                    self.stop_event.wait(retry_delay(attempt))
                    continue
                return CheckResult("failed", None, http_status, attempts, message)

        return CheckResult("failed", None, http_status, attempts, message)

    def register_video(self, job_id, identifier, metadata):
        source_url = "%s/%d" % (self.config.kinescope_base.rstrip("/"), identifier)
        outcome = self.coordinator.post(
            "/api/workers/%d/videos" % self.config.worker_id,
            {
                "job_id": job_id,
                "title": metadata.get("title") or ("Kinescope %d" % identifier),
                "source_url": source_url,
                "download_url": metadata.get("download_url") or "",
            },
            retries=2,
            timeout=30.0,
        )
        if not outcome.ok:
            self.log.warning(
                "could not register video %s status %s",
                identifier,
                outcome.status,
            )
            return False
        return True

    # -- downloads ---------------------------------------------------------

    def enqueue_download(self, work):
        if not self.queue_oldest:
            self.queue_oldest = time.monotonic()
        while not self.stop_event.is_set():
            try:
                self.download_queue.put(work, timeout=0.5)
                return
            except queue.Full:
                continue

    def download_loop(self):
        while not self.stop_event.is_set():
            try:
                work = self.download_queue.get(timeout=0.5)
            except queue.Empty:
                continue
            try:
                self.process_download(work)
            except Exception:
                self.log.error("download worker failed\n%s", traceback.format_exc())
            finally:
                self.download_queue.task_done()
                if self.download_queue.empty():
                    self.queue_oldest = 0.0

    def process_download(self, work):
        video = dict(work.get("video") or {})
        video_id = int(video.get("id") or 0)
        job_id = int(work.get("job_id") or video.get("job_id") or 0)
        metadata = dict(video.get("metadata") or {})
        source_url = metadata.get("source_url") or ""
        download_url = metadata.get("download_url") or ""
        title = metadata.get("title") or ("Video %d" % video_id)
        if video_id <= 0 or not download_url:
            self.log.warning("download item has no media url, video=%s", video_id)
            if video_id > 0:
                self.fail_download(video_id, "video has no download url")
            return

        external_id = external_identifier(source_url, video_id)
        target_dir = self.video_directory(external_id)
        target_dir.mkdir(parents=True, exist_ok=True)
        final_path = target_dir / "video.mp4"
        part_path = target_dir / "video.mp4.part"

        if not self.inside_storage(final_path):
            self.fail_download(video_id, "storage path escaped the configured root")
            return

        with self.download_active_lock:
            if video_id in self.download_active:
                return
            self.download_active.add(video_id)
        self.state.record_download(video_id, {
            "job_id": job_id,
            "external_id": external_id,
            "source_url": source_url,
            "download_url": download_url,
            "status": "downloading",
            "path": str(final_path),
        })
        write_metadata(target_dir / "metadata.json", {
            "id": external_id,
            "video_id": video_id,
            "job_id": job_id,
            "title": title,
            "source_url": source_url,
            "download_url": download_url,
            "status": "downloading",
            "path": str(final_path),
        })
        self.log.info("downloading video %s as %s", video_id, final_path)
        self.send_heartbeat()
        started = time.monotonic()

        self.current_download_job_id = job_id
        try:
            if not final_path.exists() or final_path.stat().st_size <= 0:
                self.download_media(source_url, download_url, part_path)
                if not part_path.exists() or part_path.stat().st_size <= 0:
                    raise RuntimeError("media download produced an empty file")
                os.replace(part_path, final_path)
                fsync_directory(target_dir)
            size = final_path.stat().st_size
            checksum = sha256_file(final_path)
            write_metadata(target_dir / "metadata.json", {
                "id": external_id,
                "video_id": video_id,
                "job_id": job_id,
                "title": title,
                "source_url": source_url,
                "download_url": download_url,
                "status": "completed",
                "file_size": size,
                "checksum": checksum,
                "path": str(final_path),
            })
            self.metrics.record_download_time(time.monotonic() - started)

            link_outcome = self.coordinator.post(
                "/api/workers/%d/upload/%d" % (self.config.worker_id, video_id),
                {},
                retries=2,
                timeout=30.0,
            )
            if not link_outcome.ok or not isinstance(link_outcome.data, dict):
                raise RuntimeError("coordinator did not return an upload link")
            link = link_outcome.data.get("link") or ""
            if not link:
                raise RuntimeError("coordinator returned an empty upload link")
            upload_file(link, final_path, self.config)
            complete_outcome = self.coordinator.post(
                "/api/workers/%d/videos/%d/complete" % (self.config.worker_id, video_id),
                {
                    "file_size": size,
                    "mime_type": "video/mp4",
                    "checksum": checksum,
                    "local_path": str(final_path),
                },
                retries=2,
                timeout=30.0,
            )
            if not complete_outcome.ok:
                raise RuntimeError("completion request failed with status %s" % complete_outcome.status)
            self.state.clear_download(video_id)
            self.log.info("video %s uploaded, %s bytes", video_id, size)
        except Exception as error:
            if self.stop_event.is_set():
                self.log.info("download of video %s interrupted and left for resume", video_id)
                write_metadata(target_dir / "metadata.json", {
                    "id": external_id,
                    "video_id": video_id,
                    "job_id": job_id,
                    "title": title,
                    "source_url": source_url,
                    "download_url": download_url,
                    "status": "interrupted",
                    "error": str(error)[:300],
                    "path": str(final_path),
                })
                self.state.record_download(video_id, {"status": "interrupted", "error": str(error)[:300]})
            else:
                self.log.warning("video %s failed: %s", video_id, error)
                write_metadata(target_dir / "metadata.json", {
                    "id": external_id,
                    "video_id": video_id,
                    "job_id": job_id,
                    "title": title,
                    "source_url": source_url,
                    "download_url": download_url,
                    "status": "failed",
                    "error": str(error)[:300],
                    "path": str(final_path),
                })
                self.state.record_download(video_id, {"status": "failed", "error": str(error)[:300]})
                self.fail_download(video_id, str(error))
        finally:
            with self.download_active_lock:
                self.download_active.discard(video_id)
            if not self.download_active:
                self.current_download_job_id = 0 # Clear when done

    def fail_download(self, video_id, message):
        self.metrics.record_final_error()
        self.coordinator.post(
            "/api/workers/%d/videos/%d/fail" % (self.config.worker_id, video_id),
            {"error_message": message[:500]},
            retries=1,
            timeout=15.0,
        )

    def video_directory(self, external_id):
        return self.config.storage_path / identifier_prefix(external_id) / external_id

    def inside_storage(self, path):
        try:
            path.resolve().relative_to(self.config.storage_path.resolve())
            return True
        except ValueError:
            return False

    def download_media(self, source_url, download_url, part_path):
        limiter = self.host_limiter(download_url)
        if not self.download_limiter.acquire(self.stop_event):
            raise RuntimeError("stopped before download")
        if not limiter.acquire(self.stop_event):
            raise RuntimeError("stopped before download")
        if is_hls_url(download_url):
            self.download_hls(source_url, download_url, part_path)
        else:
            self.download_direct(source_url, download_url, part_path)

    def download_hls(self, source_url, download_url, part_path):
        ffmpeg = shutil.which("ffmpeg")
        if ffmpeg is None:
            raise RuntimeError("ffmpeg is not installed on the worker")
        if part_path.exists():
            part_path.unlink()
        part_path.parent.mkdir(parents=True, exist_ok=True)
        headers = "Referer: %s\r\nUser-Agent: %s\r\n" % (source_url, USER_AGENT)
        base = [
            ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
            "-headers", headers, "-i", download_url,
            "-c", "copy",
        ]
        output = ["-movflags", "+faststart", "-f", "mp4", str(part_path)]
        attempts = [
            base + ["-bsf:a", "aac_adtstoasc"] + output,
            base + output,
        ]
        last_error = ""
        for command in attempts:
            if self.stop_event.is_set():
                break
            try:
                process = subprocess.Popen(
                    command,
                    stdout=subprocess.DEVNULL,
                    stderr=subprocess.PIPE,
                )
            except Exception as error:
                last_error = str(error)
                continue
            deadline = time.monotonic() + self.config.download_timeout
            timed_out = False
            while process.poll() is None:
                if self.stop_event.is_set():
                    process.terminate()
                    try:
                        process.wait(timeout=5)
                    except subprocess.TimeoutExpired:
                        process.kill()
                    break
                if time.monotonic() > deadline:
                    timed_out = True
                    process.kill()
                    break
                self.stop_event.wait(0.5)
            _, stderr = process.communicate()
            if self.stop_event.is_set():
                if part_path.exists():
                    part_path.unlink()
                raise RuntimeError("download interrupted")
            if timed_out:
                last_error = "ffmpeg timed out"
            elif process.returncode == 0 and part_path.exists() and part_path.stat().st_size > 0:
                return
            else:
                last_error = stderr.decode("utf-8", "replace")[-500:]
            if part_path.exists():
                part_path.unlink()
        if part_path.exists():
            part_path.unlink()
        raise RuntimeError("ffmpeg failed: %s" % (last_error or "unknown error"))

    def download_direct(self, source_url, download_url, part_path, allow_restart=True):
        part_path.parent.mkdir(parents=True, exist_ok=True)

        offset = part_path.stat().st_size if part_path.exists() else 0
        headers = {
            "User-Agent": USER_AGENT,
            "Referer": source_url,
            "Accept": "*/*",
        }
        if offset > 0:
            headers["Range"] = "bytes=%d-" % offset

        request = urllib.request.Request(download_url, headers=headers)
        try:
            response = urllib.request.urlopen(
                request,
                timeout=self.config.request_timeout,
                context=self.page_ssl,
            )
        except urllib.error.HTTPError as error:
            if error.code == 416 and part_path.exists():
                part_path.unlink()
                if allow_restart:
                    return self.download_direct(source_url, download_url, part_path, False)
                raise RuntimeError("partial download was rejected after restart")
            raise RuntimeError("download request failed with status %s" % error.code)

        with response:
            status = response.status
            if offset > 0 and status == 200:
                offset = 0
                mode = "wb"
            elif offset > 0 and status == 206:
                mode = "ab"
            else:
                offset = 0
                mode = "wb"
            total = None
            content_range = response.headers.get("Content-Range") or ""
            match = re.search(r"/(\d+)$", content_range)
            if match:
                total = int(match.group(1))
            elif response.headers.get("Content-Length"):
                total = offset + int(response.headers.get("Content-Length"))
            started = time.monotonic()
            written = offset
            with open(part_path, mode) as stream:
                while not self.stop_event.is_set():
                    chunk = response.read(1024 * 1024)
                    if not chunk:
                        break
                    stream.write(chunk)
                    written += len(chunk)
                    self.metrics.record_bytes(len(chunk))
                    throttle(self.config.download_bytes_per_sec, written - offset, started, self.stop_event)
                stream.flush()
                os.fsync(stream.fileno())
            if self.stop_event.is_set():
                raise RuntimeError("download interrupted")
            if total is not None and written != total:
                raise RuntimeError("download size mismatch: got %s expected %s" % (written, total))


class CheckResult:
    __slots__ = ("status", "metadata", "http_status", "attempts", "message")

    def __init__(self, status, metadata, http_status, attempts, message):
        self.status = status
        self.metadata = metadata
        self.http_status = http_status
        self.attempts = attempts
        self.message = message


# ---------------------------------------------------------------------------
# Media helpers
# ---------------------------------------------------------------------------

def parse_media_metadata(html, identifier, page_url):
    title = ""
    match = re.search(r"<title[^>]*>(.*?)</title>", html, re.S | re.I)
    if match:
        title = re.sub(r"\s+", " ", match.group(1)).strip()

    for block in re.findall(r'<script[^>]+application/ld\+json[^>]*>(.*?)</script>', html, re.S | re.I):
        try:
            data = json.loads(block)
        except Exception:
            continue
        items = data if isinstance(data, list) else [data]
        for item in items:
            if not isinstance(item, dict):
                continue
            for candidate in [item] + item.get("@graph", []):
                if isinstance(candidate, dict) and candidate.get("contentUrl"):
                    url = urllib.parse.urljoin(page_url, candidate["contentUrl"])
                    return {
                        "title": candidate.get("name") or title or ("Kinescope %d" % identifier),
                        "download_url": url,
                    }

    match = re.search(r'"contentUrl"\s*:\s*"([^"]+)"', html)
    if match:
        return {
            "title": title or ("Kinescope %d" % identifier),
            "download_url": urllib.parse.urljoin(page_url, match.group(1).replace("\\/", "/")),
        }

    match = re.search(r'<meta[^>]+property="og:video"[^>]+content="([^"]+)"', html, re.I)
    if match:
        return {
            "title": title or ("Kinescope %d" % identifier),
            "download_url": urllib.parse.urljoin(page_url, match.group(1)),
        }
    return None


def is_hls_url(url):
    path = urllib.parse.urlsplit(url).path.lower()
    return path.endswith(".m3u8") or path.endswith(".m3u")


def external_identifier(source_url, fallback):
    path = urllib.parse.urlsplit(source_url).path.rstrip("/")
    identifier = path.rsplit("/", 1)[-1] if path else ""
    identifier = re.sub(r"[^0-9A-Za-z_-]", "_", identifier)
    return identifier or str(fallback)


def identifier_prefix(external_id):
    digits = re.sub(r"\D", "", external_id)
    if digits:
        return "%04d" % (int(digits) // 1000)
    cleaned = re.sub(r"[^0-9A-Za-z_-]", "_", external_id)
    return (cleaned[:2] or "00").lower()


def write_metadata(path, values):
    temp = path.with_name(path.name + ".tmp")
    values = dict(values)
    values["updated_at"] = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
    with open(temp, "w", encoding="utf-8") as stream:
        json.dump(values, stream, ensure_ascii=False, indent=2, sort_keys=True)
        stream.flush()
        os.fsync(stream.fileno())
    os.replace(temp, path)


def fsync_directory(path):
    try:
        descriptor = os.open(str(path), os.O_RDONLY)
        try:
            os.fsync(descriptor)
        finally:
            os.close(descriptor)
    except Exception:
        pass


def sha256_file(path):
    digest = hashlib.sha256()
    with open(path, "rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def throttle(bytes_per_second, transferred, started, stop_event):
    if bytes_per_second <= 0:
        return
    expected = transferred / float(bytes_per_second)
    elapsed = time.monotonic() - started
    if expected > elapsed:
        stop_event.wait(min(expected - elapsed, 1.0))


def upload_file(url, path, config):
    parts = urllib.parse.urlsplit(url)
    if parts.scheme not in ("http", "https") or not parts.hostname:
        raise RuntimeError("invalid upload url")
    if parts.scheme == "https":
        context = ssl._create_unverified_context() if config.tls_insecure else ssl.create_default_context()
        connection = http.client.HTTPSConnection(
            parts.hostname,
            parts.port,
            timeout=config.download_timeout,
            context=context,
        )
    else:
        connection = http.client.HTTPConnection(
            parts.hostname,
            parts.port,
            timeout=config.download_timeout,
        )
    target = parts.path
    if parts.query:
        target += "?" + parts.query
    size = os.path.getsize(path)
    last_error = None
    for attempt in range(1, 4):
        try:
            with open(path, "rb") as stream:
                connection.request("PUT", target, body=stream, headers={
                    "Content-Type": "video/mp4",
                    "Content-Length": str(size),
                })
                response = connection.getresponse()
                response.read()
                if response.status not in (200, 201):
                    raise RuntimeError("S3 upload returned %s" % response.status)
            return
        except Exception as error:
            last_error = error
            try:
                connection.close()
            except Exception:
                pass
            if attempt < 3:
                time.sleep(retry_delay(attempt))
                if parts.scheme == "https":
                    context = ssl._create_unverified_context() if config.tls_insecure else ssl.create_default_context()
                    connection = http.client.HTTPSConnection(
                        parts.hostname,
                        parts.port,
                        timeout=config.download_timeout,
                        context=context,
                    )
                else:
                    connection = http.client.HTTPConnection(
                        parts.hostname,
                        parts.port,
                        timeout=config.download_timeout,
                    )
    raise RuntimeError("S3 upload failed: %s" % last_error)


# ---------------------------------------------------------------------------
# Entry point
# ---------------------------------------------------------------------------

def configure_logging(level):
    logging.basicConfig(
        level=getattr(logging, level.upper(), logging.INFO),
        format="%(asctime)s %(levelname)s %(name)s %(message)s",
    )


def parse_arguments(argv):
    parser = argparse.ArgumentParser(description="KFARM worker agent")
    parser.add_argument("--worker-id", type=int, default=None)
    parser.add_argument("--worker-name", default=None)
    parser.add_argument("--coordinator", default=None)
    parser.add_argument("--storage", default=None)
    parser.add_argument("--threads", type=int, default=None)
    parser.add_argument("--download-threads", type=int, default=None)
    parser.add_argument("--page-rps", type=float, default=None)
    parser.add_argument("--download-rps", type=float, default=None)
    parser.add_argument("--max-tries", type=int, default=None)
    parser.add_argument("--log-level", default="INFO")
    return parser.parse_args(argv)


def apply_arguments(config, args):
    if args.worker_id is not None:
        config.worker_id = args.worker_id
    if args.worker_name is not None:
        config.worker_name = args.worker_name
    if args.coordinator is not None:
        config.coordinator_url = args.coordinator
    if args.storage is not None:
        config.storage_path = Path(args.storage).expanduser()
        config.state_dir = config.storage_path / ".kfarm"
        config.state_path = config.state_dir / "state.json"
        config.journal_path = config.state_dir / "items.jsonl"
    if args.threads is not None:
        config.threads = max(1, args.threads)
    if args.download_threads is not None:
        config.download_threads = max(1, args.download_threads)
    if args.page_rps is not None:
        config.page_rps = max(0.1, args.page_rps)
    if args.download_rps is not None:
        config.download_rps = max(0.1, args.download_rps)
    if args.max_tries is not None:
        config.max_tries = max(1, args.max_tries)


def main(argv=None):
    args = parse_arguments(argv if argv is not None else sys.argv[1:])
    configure_logging(args.log_level)
    config = Config()
    apply_arguments(config, args)
    try:
        config.validate()
    except ValueError as error:
        logging.error("configuration error: %s", error)
        return 2

    agent = Agent(config)

    def handle_signal(signum, _frame):
        logging.getLogger("agent").info("received signal %s", signum)
        agent.stop_event.set()

    signal.signal(signal.SIGTERM, handle_signal)
    signal.signal(signal.SIGINT, handle_signal)
    agent.run()
    return 0


if __name__ == "__main__":
    sys.exit(main())
