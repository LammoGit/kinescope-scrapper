import requests
import time
import os
import json
import asyncio
from options import Options
from pathlib import Path

import options


class ApiConnection:
    def __init__(self, options):
        self.options = options


class SiteConnection:
    def __init__(self, options):
        self.options = options
        self.video_count = 0
        self.metrics = None

    def get_count(self):
        catalog = Path(self.options.storage_path)
        catalog.mkdir(parents=True, exist_ok=True)
        self.video_count = sum(1 for path in catalog.iterdir() if path.is_dir())
        return self.video_count

    def _create_session(self):
        session = requests.Session()
        session.headers.update(
            {"User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64)"}
        )
        return session

    def _finish_download(self, part_path, file_path, meta_path):
        os.replace(part_path, file_path)
        meta_path.unlink(missing_ok=True)

        try:
            descriptor = os.open(file_path.parent, os.O_RDONLY)
            try:
                os.fsync(descriptor)
            finally:
                os.close(descriptor)
        except OSError:
            pass

    def _write_json(self, path, data):
        temp_path = path.with_suffix(path.suffix + ".tmp")
        with temp_path.open("w", encodeing="utf-8") as file:
            json.dump(data, file, ensure_ascii=False)
            file.flush()
            os.fsync(file.fileno())
        os.replace(temp_path, path)

    def site_connect(self, url):
        session = self._create_session()
        for attempt in range(self.options.retries + 1):
            try:
                response = session.get(url, timeout=(15, self.options.timeout))
                if response.status_code == 200:
                    return (
                        response.text,
                        f"[{self.options.agent_name} status]: checking for {url}",
                    )
                if response.status_code == 429:
                    time.sleep(15)
                    if attempt > self.options.retries:
                        return (
                            None,
                            f"[{self.options.agent_name} status]: rate_limited for {url}",
                        )
                if response.status_code in (401, 403):
                    return (
                        None,
                        f"[{self.options.agent_name} status]: forbidden for {url}",
                    )
                if response.status_code == 404:
                    return (
                        None,
                        f"[{self.options.agent_name} status]: not_found for {url}",
                    )
            except requests.exceptions.Timeout:
                return (
                    None,
                    f"[{self.options.agent_name} status]: failed - timeout fail for {url}",
                )
            except requests.exceptions.RequestException:
                return (
                    None,
                    f"[{self.options.agent_name} status]: failed - request fail for {url}",
                )

    def download_metadata(self, catalog, name, description):
        storage_path = Path(self.options.storage_path + catalog)
        storage_path.mkdir(parents=True, exist_ok=True)
        file_path = storage_path / "metadata.json"
        with file_path.open("w", encoding="utf-8") as f:
            f.write("{\n")
            f.write(name + ",\n")
            f.write(description + "\n")
            f.write("}")
        print(
            f"\r[{self.options.agent_name} status]: {file_path} downloaded successfuly"
        )

    def download_media(self, url, catalog, filename):
        result = requests.get(url, stream=True, timeout=(15, self.options.timeout))
        result.raise_for_status()
        total = int(result.headers.get("Content-Length", 0))
        downloaded = 0
        storage_path = Path(self.options.storage_path + catalog)
        storage_path.mkdir(parents=True, exist_ok=True)

        file_path = storage_path / filename
        part_path = storage_path / (filename + ".part")
        meta_path = storage_path / (filename + ".meta.json")

        if file_path.exists() and file_path.stat().st_size > 0:
            part_path.unlink(missing_ok=True)
            meta_path.unlink(missing_ok=True)
            return

        meta = {}

        if meta_path.exists():
            try:
                meta = json.loads(meta_path.read_text(encoding="utf-8"))
            except (OSError, ValueError):
                meta = {}

        offset = part_path.stat().st_size if part_path.exists() else 0
        headers = {}

        if offset:
            headers["Range"] = f"bytes={offset}-"
            if meta.get("etag"):
                headers["If-Range"] = meta["etag"]
            elif meta.get("last_modified"):
                headers["If-Range"] = meta["last_modified"]

        if self.metric is not None:
            self.metrics.active_downloads += 1

        try:
            with requests.get(
                url, stream=True, headers=headers, timeout=(15, self.options.timeout)
            ) as response:
                if response.status_code == 416 and meta.get("total") == offset:
                    self._finish_download(part_path, file_path, meta_path)
                    return
                if response.status_code == 200:
                    offset = 0
                    total = int(response.headers.get("Content-Length", 0)) or None
                    meta = {
                        "etag": response.headers.get("ETag"),
                        "last_modified": response.headers.get("Last-Modified"),
                        "total": total,
                    }
                    self._write_json(meta_path, meta)

                else:
                    response.raise_for_status()
                    raise IOError(
                        f"[{self.options.agent_name} status]: unexpected status {response.status_code}\n"
                    )

                with part_path.open("wb") as file:
                    for chunk in response.iter_content(1024 * 1024):
                        if chunk:
                            file.write(chunk)
                            if self.metrics is not None:
                                self.metrics.add_bytes(len(chunk))
                    file.flush()
                    os.fsync(file.fileno())

            if total and part_path.stat.st_size != total:
                raise IOError(
                    f"[{self.options.agent_name}]: expected {total} bytes, got {part_path.stat().st_size()} for {part_path}\n"
                )

            self._finish_download(part_path, file_path, meta_path)
            print(
                f"[{self.options.agent_name} status]: {catalog}/{filename} downloaded successfuly"
            )

        finally:
            if self.metrics is not None:
                self.metrics.active_downloads -= 1
