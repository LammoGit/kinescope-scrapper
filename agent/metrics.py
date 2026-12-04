import os
import shutil
import threading
import time

import psutil


class MetricsCollector:
    def __init__(self, options):
        self.options = options
        self.worker_id = options.worker_id or 0
        self.range_id = 0
        self.job_id = 0

        self.started = time.monotonic()
        self.checked = 0
        self.found = 0
        self.requests = 0
        self.active_downloads = 0
        self.downloads = 0
        self.total_bytes = 0
        self.check_seconds = 0.0
        self.download_seconds = 0.0
        self.final_errors = 0
        self.repeated_attempts = 0

        self.lock = threading.Lock()
        self.process = psutil.Process()
        self.last_network = psutil.net_io_counters()
        self.last_disk = self._disk_counters()
        self.last_time = time.monotonic()
        self.last_bytes = 0

        psutil.cpu_percent(None)

    def _disk_counters(self):
        try:
            counters = psutil.disk_io_counters()
            if counters is None:
                return None
            return counters.read_bytes + counters.write_bytes
        except (OSError, RuntimeError):
            return None

    def set_range(self, range_id, job_id):
        with self.lock:
            self.range_id = int(range_id or 0)
            self.job_id = int(job_id or 0)

    def request(self):
        with self.lock:
            self.requests += 1

    def retry(self):
        with self.lock:
            self.repeated_attempts += 1

    def start_check(self):
        return time.monotonic()

    def finish_check(self, started, found):
        with self.lock:
            self.checked += 1
            self.check_seconds += max(0.0, time.monotonic() - started)
            if found:
                self.found += 1

    def download_started(self):
        with self.lock:
            self.active_downloads += 1
        return time.monotonic()

    def download_finished(self, started):
        with self.lock:
            self.active_downloads = max(0, self.active_downloads - 1)
            self.downloads += 1
            if started is not None:
                self.download_seconds += max(0.0, time.monotonic() - started)

    def add_bytes(self, count):
        with self.lock:
            self.total_bytes += max(0, int(count))

    def error(self):
        with self.lock:
            self.final_errors += 1

    def _opened_files(self):
        try:
            return self.process.num_fds()
        except (AttributeError, OSError, psutil.Error):
            pass
        try:
            return len(os.listdir("/proc/self/fd"))
        except OSError:
            return 0

    def _active_connections(self):
        try:
            return len(self.process.net_connections(kind="inet"))
        except (OSError, psutil.Error):
            return 0

    def snapshot(self):
        now = time.monotonic()
        with self.lock:
            elapsed = max(now - self.started, 0.001)
            interval = max(now - self.last_time, 0.001)

            network = psutil.net_io_counters()
            if network is None:
                network = self.last_network
            if self.last_network is None:
                self.last_network = network
            if network is None or self.last_network is None:
                network_delta = 0
            else:
                network_delta = max(
                    0,
                    network.bytes_sent
                    + network.bytes_recv
                    - self.last_network.bytes_sent
                    - self.last_network.bytes_recv,
                )
            disk = self._disk_counters()
            disk_delta = 0
            if disk is not None and self.last_disk is not None:
                disk_delta = max(0, disk - self.last_disk)

            bytes_delta = max(0, self.total_bytes - self.last_bytes)
            bytes_per_second = int(bytes_delta / interval)
            network_load = min(1.0, network_delta / interval / 100_000_000)
            disk_load = min(1.0, disk_delta / interval / 200_000_000)

            self.last_network = network
            self.last_disk = disk
            self.last_time = now
            self.last_bytes = self.total_bytes

            try:
                free_space = shutil.disk_usage(self.options.storage_path).free
            except OSError:
                free_space = 0

            try:
                memory_load = psutil.virtual_memory().percent / 100
            except psutil.Error:
                memory_load = 0.0

            snapshot = {
                "range_id": self.range_id,
                "job_id": self.job_id,
                "worker_id": self.worker_id,
                "cpu_load": min(1.0, max(0.0, psutil.cpu_percent(None) / 100)),
                "memory_load": min(1.0, max(0.0, memory_load)),
                "disk_load": min(1.0, max(0.0, disk_load)),
                "network_load": min(1.0, max(0.0, network_load)),
                "free_space_bytes": int(max(0, free_space)),
                "opened_files": int(max(0, self._opened_files())),
                "active_connections": int(max(0, self._active_connections())),
                "worker_uptime": float(max(0.0, now - self.started)),
                "identifiers_per_second": float(self.checked / elapsed),
                "requests": int(self.requests),
                "found_materials": int(self.found),
                "active_downloads": int(self.active_downloads),
                "bytes_per_second": int(max(0, bytes_per_second)),
                "avg_check_speed": float(
                    self.check_seconds / self.checked if self.checked else 0.0
                ),
                "avg_download_speed": float(
                    self.download_seconds / self.downloads if self.downloads else 0.0
                ),
                "download_queue_size": int(self.active_downloads),
                "repeated_attempts": int(self.repeated_attempts),
                "final_errors": int(self.final_errors),
                "oldest_in_queue": 0,
            }

        return snapshot
