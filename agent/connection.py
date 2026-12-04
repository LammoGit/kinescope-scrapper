import asyncio
import base64
import hashlib
import http.client
import json
import os
import shutil
import ssl
import time
import urllib.parse
from pathlib import Path

import httpx
import requests
from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey


class APIConnection:
    def __init__(self, options):
        self.options = options
        self.worker_id = options.worker_id
        self.base_url = (options.coordinator_url or "").rstrip("/")
        self.signature_name = "sig1"
        self.key = self._load_key(options.api_key_file)
        self.client = httpx.AsyncClient(
            verify=options.ca_file or True,
            timeout=httpx.Timeout(90, connect=15),
        )

    def _load_key(self, path):
        if not path:
            raise ValueError("api_key_file is not configured")

        key = serialization.load_pem_private_key(
            Path(path).read_bytes(),
            password=None,
        )
        if not isinstance(key, Ed25519PrivateKey):
            raise ValueError("api_key_file must contain an Ed25519 private key")
        return key

    def _encode(self, payload):
        if payload is None:
            return b"{}"
        return json.dumps(payload, ensure_ascii=False, separators=(",", ":")).encode(
            "utf-8"
        )

    def _headers(self, method, url, body):
        content_type = "application/json"
        digest = "sha-256=:" + base64.b64encode(
            hashlib.sha256(body).digest()
        ).decode() + ":"
        created = int(time.time())
        params = (
            '("@method" "@target-uri" "content-digest" "content-type")'
            + f";created={created}"
        )
        base = "\n".join(
            [
                f'"@method": {method}',
                f'"@target-uri": {url}',
                f'"content-digest": {digest}',
                f'"content-type": {content_type}',
                f'"@signature-params": {params}',
            ]
        )
        signature = base64.b64encode(self.key.sign(base.encode("utf-8"))).decode()
        return {
            "Content-Type": content_type,
            "Content-Digest": digest,
            "Signature-Input": f"{self.signature_name}={params}",
            "Signature": f"{self.signature_name}=:{signature}:",
        }

    async def _post(self, path, payload=None):
        url = self.base_url + path
        body = self._encode(payload)
        headers = self._headers("POST", url, body)

        for attempt in range(self.options.retries + 1):
            try:
                response = await self.client.post(url, content=body, headers=headers)
                if response.status_code >= 500 and attempt < self.options.retries:
                    await asyncio.sleep(1 + attempt)
                    continue
                return response
            except httpx.RequestError as error:
                if attempt >= self.options.retries:
                    print(
                        f"[{self.options.agent_name} status]: coordinator request failed - {error}"
                    )
                    return None
                await asyncio.sleep(1 + attempt)

        return None

    async def heartbeat(self, metrics=None):
        payload = {"metrics": metrics} if metrics else {}
        response = await self._post(
            f"/api/workers/{self.worker_id}/heartbeat",
            payload,
        )
        if response is None:
            return False
        if response.status_code != 200:
            print(
                f"[{self.options.agent_name} status]: heartbeat failed - {response.status_code}"
            )
            return False
        return True

    async def lease(self):
        response = await self._post(f"/api/workers/{self.worker_id}/lease")
        if response is None:
            return None
        if response.status_code == 200:
            return response.json()
        if response.status_code in (204, 408):
            return None
        print(
            f"[{self.options.agent_name} status]: lease failed - {response.status_code}"
        )
        return None

    async def progress(self, metrics):
        response = await self._post(
            f"/api/workers/{self.worker_id}/progress",
            metrics,
        )
        if response is None:
            return False
        if response.status_code != 200:
            print(
                f"[{self.options.agent_name} status]: progress failed - {response.status_code}"
            )
            return False
        return True

    async def complete(self, metrics):
        response = await self._post(
            f"/api/workers/{self.worker_id}/complete",
            metrics,
        )
        if response is None:
            return False
        if response.status_code != 200:
            print(
                f"[{self.options.agent_name} status]: complete failed - {response.status_code}"
            )
            return False
        return True

    async def fail(self, url, message):
        response = await self._post(
            f"/api/workers/{self.worker_id}/fail",
            {"url": url, "error_message": message},
        )
        if response is None:
            return False
        if response.status_code != 200:
            print(
                f"[{self.options.agent_name} status]: fail report failed - {response.status_code}"
            )
            return False
        return True

    async def upload_link(self, resource_id):
        response = await self._post(
            f"/api/workers/{self.worker_id}/upload/{resource_id}"
        )
        if response is None:
            return None
        if response.status_code != 200:
            print(
                f"[{self.options.agent_name} status]: upload link failed - {response.status_code}"
            )
            return None
        return response.json().get("link")

    async def close(self):
        await self.client.aclose()


def upload_file(link, file_path, ca_file=None):
    parsed = urllib.parse.urlsplit(link)
    if parsed.hostname is None:
        raise ValueError(f"invalid upload link: {link}")

    if parsed.scheme == "https":
        context = ssl.create_default_context(cafile=ca_file or None)
        connection = http.client.HTTPSConnection(
            parsed.hostname,
            parsed.port,
            timeout=120,
            context=context,
        )
    else:
        connection = http.client.HTTPConnection(
            parsed.hostname,
            parsed.port,
            timeout=120,
        )

    path = parsed.path or "/"
    if parsed.query:
        path += "?" + parsed.query

    size = os.path.getsize(file_path)
    connection.putrequest("PUT", path, skip_host=True)
    connection.putheader("Host", parsed.netloc)
    connection.putheader("Content-Length", str(size))
    connection.putheader("Content-Type", "video/mp4")
    connection.endheaders()

    with open(file_path, "rb") as file:
        while True:
            chunk = file.read(1024 * 1024)
            if not chunk:
                break
            connection.send(chunk)

    response = connection.getresponse()
    body = response.read()
    connection.close()

    if response.status >= 400:
        raise IOError(
            f"upload failed with status {response.status}: {body[:200].decode(errors='ignore')}"
        )


class SiteConnection:
    def __init__(self, options):
        self.options = options
        self.video_count = 0
        self.metrics = None

    def get_count(self):
        catalog = Path(self.options.storage_path)
        catalog.mkdir(parents=True, exist_ok=True)
        self.video_count = sum(
            1
            for path in catalog.iterdir()
            if path.is_dir() and not path.name.startswith(".")
        )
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
        with temp_path.open("w", encoding="utf-8") as file:
            json.dump(data, file, ensure_ascii=False)
            file.flush()
            os.fsync(file.fileno())
        os.replace(temp_path, path)

    def _check_space(self, storage_path):
        free = shutil.disk_usage(storage_path).free
        required = self.options.min_free_space_gb * 1024 * 1024 * 1024
        if free < required:
            raise IOError(
                f"not enough free space: {free} bytes available, {required} required"
            )

    def site_connect(self, url):
        session = self._create_session()
        try:
            for attempt in range(self.options.retries + 1):
                if self.metrics is not None:
                    self.metrics.request()
                try:
                    response = session.get(url, timeout=(15, self.options.timeout))
                    if response.status_code == 200:
                        return (
                            response.text,
                            f"[{self.options.agent_name} status]: checking for {url}",
                        )
                    if response.status_code == 429:
                        if self.metrics is not None:
                            self.metrics.retry()
                        time.sleep(15)
                        continue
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

            return (
                None,
                f"[{self.options.agent_name} status]: rate_limited for {url}",
            )
        finally:
            session.close()

    def download_metadata(self, catalog, name, description):
        storage_path = Path(self.options.storage_path + catalog)
        storage_path.mkdir(parents=True, exist_ok=True)
        file_path = storage_path / "metadata.json"
        temp_path = storage_path / "metadata.json.tmp"
        with temp_path.open("w", encoding="utf-8") as file:
            file.write("{\n")
            file.write(name + ",\n")
            file.write(description + "\n")
            file.write("}")
            file.flush()
            os.fsync(file.fileno())
        os.replace(temp_path, file_path)
        print(
            f"[{self.options.agent_name} status]: {file_path} downloaded successfuly"
        )

    def download_media(self, url, catalog, filename):
        storage_path = Path(self.options.storage_path + catalog)
        storage_path.mkdir(parents=True, exist_ok=True)
        self._check_space(storage_path)

        file_path = storage_path / filename
        part_path = storage_path / (filename + ".part")
        meta_path = storage_path / (filename + ".meta.json")

        if file_path.exists() and file_path.stat().st_size > 0:
            part_path.unlink(missing_ok=True)
            meta_path.unlink(missing_ok=True)
            return True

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

        started = None
        if self.metrics is not None:
            started = self.metrics.download_started()

        try:
            with requests.get(
                url,
                stream=True,
                headers=headers,
                timeout=(15, self.options.timeout),
            ) as response:
                if response.status_code == 416 and meta.get("total") == offset:
                    self._finish_download(part_path, file_path, meta_path)
                    return True
                if response.status_code == 416:
                    part_path.unlink(missing_ok=True)
                    meta_path.unlink(missing_ok=True)
                    raise IOError(
                        f"unexpected range response for {catalog}/{filename}"
                    )
                if response.status_code == 200:
                    offset = 0
                    total = int(response.headers.get("Content-Length", 0)) or None
                    meta = {
                        "etag": response.headers.get("ETag"),
                        "last_modified": response.headers.get("Last-Modified"),
                        "total": total,
                    }
                    self._write_json(meta_path, meta)
                    mode = "wb"
                elif response.status_code == 206:
                    total = meta.get("total")
                    if not total:
                        length = int(response.headers.get("Content-Length", 0))
                        total = offset + length if length else None
                    mode = "ab"
                else:
                    response.raise_for_status()
                    raise IOError(
                        f"[{self.options.agent_name} status]: unexpected status {response.status_code}\n"
                    )

                with part_path.open(mode) as file:
                    for chunk in response.iter_content(1024 * 1024):
                        if chunk:
                            file.write(chunk)
                            if self.metrics is not None:
                                self.metrics.add_bytes(len(chunk))
                    file.flush()
                    os.fsync(file.fileno())

            if total and part_path.stat().st_size != total:
                raise IOError(
                    f"[{self.options.agent_name}]: expected {total} bytes, got {part_path.stat().st_size} for {part_path}\n"
                )

            self._finish_download(part_path, file_path, meta_path)
            print(
                f"[{self.options.agent_name} status]: {catalog}/{filename} downloaded successfuly"
            )
            return True

        finally:
            if self.metrics is not None:
                self.metrics.download_finished(started)
