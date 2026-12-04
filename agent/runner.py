import asyncio
import shutil
import signal
from itertools import count
from pathlib import Path

from connection import APIConnection, SiteConnection, upload_file
from metrics import MetricsCollector
from parser import KinescopeParser
from state import StateStore


class NoSpaceError(Exception):
    pass


def item_id_from_url(url):
    return url.rstrip("/").rsplit("/", 1)[-1]


class RangeRunner:
    def __init__(self, options, parser, site, api, state, metrics, semaphore):
        self.options = options
        self.parser = parser
        self.site = site
        self.api = api
        self.state = state
        self.metrics = metrics
        self.semaphore = semaphore
        self.current_range_id = 0

    def check_space(self):
        free = shutil.disk_usage(self.options.storage_path).free
        required = self.options.min_free_space_gb * 1024 * 1024 * 1024
        if free < required:
            raise NoSpaceError(
                f"not enough free space: {free} bytes available, {required} required"
            )

    async def heartbeat_loop(self, stop):
        while not stop.is_set():
            try:
                metrics = self.metrics.snapshot() if self.current_range_id else None
                await self.api.heartbeat(metrics)
            except Exception as error:
                print(f"[{self.options.agent_name} status]: heartbeat error - {error}")
            try:
                await asyncio.wait_for(
                    stop.wait(), timeout=self.options.heartbeat_interval
                )
            except asyncio.TimeoutError:
                pass

    async def progress_loop(self, stop):
        while not stop.is_set():
            if self.current_range_id:
                try:
                    await self.api.progress(self.metrics.snapshot())
                except Exception as error:
                    print(
                        f"[{self.options.agent_name} status]: progress error - {error}"
                    )
            try:
                await asyncio.wait_for(
                    stop.wait(), timeout=self.options.progress_interval
                )
            except asyncio.TimeoutError:
                pass

    async def run(self, stop):
        while not stop.is_set():
            leased = await self.api.lease()
            if leased is None:
                try:
                    await asyncio.wait_for(stop.wait(), timeout=1)
                except asyncio.TimeoutError:
                    pass
                continue

            try:
                await self.run_range(leased, stop)
            except NoSpaceError as error:
                print(f"[{self.options.agent_name} status]: {error}")
                self.state.event("no_space", range_id=self.current_range_id)
                stop.set()
            except Exception as error:
                print(f"[{self.options.agent_name} status]: range failed - {error}")
                self.state.event(
                    "range_error",
                    range_id=self.current_range_id,
                    error=str(error),
                )
                try:
                    await asyncio.wait_for(stop.wait(), timeout=5)
                except asyncio.TimeoutError:
                    pass

    async def run_range(self, leased, stop):
        range_id = int(leased.get("id", 0))
        job_id = int(leased.get("job_id", 0))
        start = int(leased.get("range_start", 0))
        next_id = int(leased.get("next_id", start) or start)
        end = int(leased.get("range_end", start))

        self.current_range_id = range_id
        self.metrics.set_range(range_id, job_id)
        self.state.event(
            "lease",
            range_id=range_id,
            job_id=job_id,
            range_start=start,
            range_end=end,
            next_id=next_id,
        )

        completed = True
        for item_id in range(max(start, next_id), end + 1):
            if stop.is_set():
                completed = False
                break
            try:
                await self.process_item(item_id, range_id, job_id)
            except NoSpaceError:
                completed = False
                raise
            except Exception as error:
                print(
                    f"[{self.options.agent_name} status]: {item_id} failed - {error}"
                )
                self.metrics.error()
                self.state.mark(
                    item_id,
                    "failed",
                    range_id=range_id,
                    job_id=job_id,
                    error=str(error),
                )
                self.state.event(
                    "item_failed",
                    item_id=item_id,
                    range_id=range_id,
                    error=str(error),
                )
                await self.api.fail(f"{self.options.base_url}/{item_id}", str(error))

        self.current_range_id = 0

        if completed and not stop.is_set():
            if await self.api.complete(self.metrics.snapshot()):
                self.state.event("complete", range_id=range_id, job_id=job_id)
                print(
                    f"[{self.options.agent_name} status]: range {range_id} completed"
                )

        self.metrics.set_range(0, 0)

    async def process_item(self, item_id, range_id, job_id):
        self.check_space()

        record = self.state.load(item_id)
        if record and record.get("status") in ("done", "not_found"):
            return

        url = f"{self.options.base_url}/{item_id}"

        if record and record.get("status") == "downloaded":
            qualities = record.get("qualities") or {}
            await self.upload_item(item_id, qualities)
            self.state.mark(
                item_id,
                "done",
                range_id=range_id,
                job_id=job_id,
                qualities=qualities,
            )
            return

        started = self.metrics.start_check()
        search = await asyncio.to_thread(
            self.parser.search_for_metadata,
            self.site,
            url,
            self.options.agent_name,
        )
        self.metrics.finish_check(started, bool(search))

        if not search:
            self.state.mark(item_id, "not_found", range_id=range_id, job_id=job_id)
            self.state.event("not_found", item_id=item_id, range_id=range_id)
            return

        self.state.mark(
            item_id,
            "found",
            range_id=range_id,
            job_id=job_id,
            url=url,
        )

        await asyncio.to_thread(
            self.site.download_metadata,
            str(item_id),
            search[1],
            search[2],
        )
        if len(search) > 3 and search[3]:
            await asyncio.to_thread(
                self.site.download_media,
                search[3],
                str(item_id),
                "thumbnail.jpg",
            )

        qualities = await self.parser.download_video(
            self.site,
            search[0],
            str(item_id),
            self.options.agent_name,
            self.semaphore,
        )
        if not any(qualities.values()):
            raise IOError("video was not downloaded")

        self.state.mark(
            item_id,
            "downloaded",
            range_id=range_id,
            job_id=job_id,
            qualities=qualities,
        )
        await self.upload_item(item_id, qualities)
        self.state.mark(
            item_id,
            "done",
            range_id=range_id,
            job_id=job_id,
            qualities=qualities,
        )
        self.state.event("item_done", item_id=item_id, range_id=range_id)

    async def upload_item(self, item_id, qualities):
        path = None
        for quality in ("1080", "720", "480"):
            if not qualities.get(quality):
                continue
            candidate = (
                Path(self.options.storage_path) / str(item_id) / quality / "video.mp4"
            )
            if candidate.exists() and candidate.stat().st_size > 0:
                path = candidate
                break

        if path is None:
            raise IOError("downloaded video file was not found")

        link = await self.api.upload_link(item_id)
        if not link:
            raise IOError("coordinator did not return an upload link")

        await asyncio.to_thread(upload_file, link, path, self.options.ca_file)


async def run_agent(options):
    if not options.coordinator_url or options.worker_id is None:
        print(f"[{options.agent_name} status]: coordinator is not configured")
        return
    if not options.api_key_file:
        print(f"[{options.agent_name} status]: api_key_file is not configured")
        return

    parser = KinescopeParser()
    site = SiteConnection(options)
    api = APIConnection(options)
    state = StateStore(options.storage_path)
    metrics = MetricsCollector(options)
    semaphore = asyncio.Semaphore(max(1, options.threads))
    site.metrics = metrics

    runner = RangeRunner(options, parser, site, api, state, metrics, semaphore)
    stop = asyncio.Event()

    loop = asyncio.get_running_loop()
    for sig in (signal.SIGINT, signal.SIGTERM):
        try:
            loop.add_signal_handler(sig, stop.set)
        except NotImplementedError:
            pass

    state.event("start", worker_id=options.worker_id)
    print(f"[{options.agent_name} status]: connected to coordinator")

    tasks = [
        asyncio.create_task(runner.heartbeat_loop(stop)),
        asyncio.create_task(runner.progress_loop(stop)),
    ]

    try:
        await runner.run(stop)
    finally:
        stop.set()
        for task in tasks:
            task.cancel()
        await asyncio.gather(*tasks, return_exceptions=True)
        await api.close()
        state.event("stop", worker_id=options.worker_id)
        print(f"[{options.agent_name} status]: stopped")


async def run_one(parser, connection, options, url):
    catalog = item_id_from_url(url)
    search = await asyncio.to_thread(
        parser.search_for_metadata,
        connection,
        url,
        options.agent_name,
    )
    if not search:
        return False

    await asyncio.to_thread(
        connection.download_metadata,
        catalog,
        search[1],
        search[2],
    )
    if len(search) > 3 and search[3]:
        await asyncio.to_thread(
            connection.download_media,
            search[3],
            catalog,
            "thumbnail.jpg",
        )

    await parser.download_video(
        connection,
        search[0],
        catalog,
        options.agent_name,
    )
    return True


async def run_batch(parser, connection, options, start, end=None):
    semaphore = asyncio.Semaphore(max(1, options.threads))

    async def download(item_id):
        url = f"{options.base_url}/{item_id}"
        catalog = str(item_id)
        search = await asyncio.to_thread(
            parser.search_for_metadata,
            connection,
            url,
            options.agent_name,
        )
        if not search:
            return False

        await asyncio.to_thread(
            connection.download_metadata,
            catalog,
            search[1],
            search[2],
        )
        if len(search) > 3 and search[3]:
            await asyncio.to_thread(
                connection.download_media,
                search[3],
                catalog,
                "thumbnail.jpg",
            )

        return await parser.download_video(
            connection,
            search[0],
            catalog,
            options.agent_name,
            semaphore,
        )

    if end is None:
        for item_id in count(start):
            await download(item_id)
    else:
        for item_id in range(start, end):
            await download(item_id)
