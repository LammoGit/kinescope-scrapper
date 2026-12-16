import json
import os
import queue
import sys
import tempfile
import threading
import time
import types
import unittest
import unittest.mock
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

import main


class RangeAndMetadataTests(unittest.TestCase):
    def test_parse_retry_after_seconds(self):
        self.assertEqual(main.parse_retry_after("12"), 12.0)

    def test_parse_retry_after_date(self):
        value = main.email.utils.formatdate(time.time() + 30, usegmt=True)
        parsed = main.parse_retry_after(value)
        self.assertIsNotNone(parsed)
        self.assertGreater(parsed, 0)

    def test_parse_retry_after_invalid(self):
        self.assertIsNone(main.parse_retry_after("not a date"))

    def test_parse_media_metadata_from_ldjson(self):
        html = """
        <html><head><title>Page title</title></head><body>
        <script type="application/ld+json">
        {"@context":"https://schema.org","name":"Video title",
         "contentUrl":"https://cdn.example/video.m3u8"}
        </script></body></html>
        """
        metadata = main.parse_media_metadata(html, 42, "https://kinescope.io/42")
        self.assertEqual(metadata["title"], "Video title")
        self.assertEqual(metadata["download_url"], "https://cdn.example/video.m3u8")

    def test_parse_media_metadata_relative_url(self):
        html = '<script type="application/ld+json">{"contentUrl":"/media/42.m3u8"}</script>'
        metadata = main.parse_media_metadata(html, 42, "https://kinescope.io/42")
        self.assertEqual(metadata["download_url"], "https://kinescope.io/media/42.m3u8")

    def test_parse_media_metadata_missing(self):
        self.assertIsNone(main.parse_media_metadata("<html>empty</html>", 1, "https://kinescope.io/1"))

    def test_external_identifier(self):
        self.assertEqual(main.external_identifier("https://kinescope.io/12345", 7), "12345")
        self.assertEqual(main.external_identifier("", 7), "7")

    def test_identifier_prefix(self):
        self.assertEqual(main.identifier_prefix("12345"), "0012")
        self.assertEqual(main.identifier_prefix("42"), "0000")
        self.assertEqual(main.identifier_prefix("ab"), "ab")

    def test_is_hls_url(self):
        self.assertTrue(main.is_hls_url("https://cdn.example/master.m3u8?token=1"))
        self.assertFalse(main.is_hls_url("https://cdn.example/master.mp4"))

    def test_parse_hls_variants(self):
        text = "\n".join([
            "#EXTM3U",
            '#EXT-X-STREAM-INF:BANDWIDTH=960896,RESOLUTION=640x360',
            "media.m3u8?quality=360",
            '#EXT-X-STREAM-INF:BANDWIDTH=3206568,RESOLUTION=1280x720',
            "media.m3u8?quality=720",
        ])
        variants = main.parse_hls_variants(text, "https://cdn.example/master.m3u8")
        self.assertEqual([item["height"] for item in variants], [360, 720])
        self.assertEqual(variants[1]["url"], "https://cdn.example/media.m3u8?quality=720")

    def test_parse_hls_audio_renditions(self):
        text = "\n".join([
            "#EXTM3U",
            '#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio/mp4a",NAME="Unknown",DEFAULT=YES,URI="media.m3u8?quality=360&type=audio&lang=und"',
            '#EXT-X-STREAM-INF:BANDWIDTH=960896,RESOLUTION=640x360,AUDIO="audio/mp4a"',
            "media.m3u8?quality=360&type=video",
        ])
        variants = main.parse_hls_variants(text, "https://cdn.example/video/master.m3u8")
        self.assertEqual(variants[0]["audio_group"], "audio/mp4a")
        audio = main.parse_hls_audio_renditions(text, "https://cdn.example/video/master.m3u8")
        self.assertEqual(
            audio["audio/mp4a"],
            "https://cdn.example/video/media.m3u8?quality=360&type=audio&lang=und",
        )

    def test_select_hls_rendition_caps_height(self):
        variants = [
            {"height": 360, "bandwidth": 900, "url": "360"},
            {"height": 480, "bandwidth": 1500, "url": "480"},
            {"height": 1080, "bandwidth": 5000, "url": "1080"},
        ]
        self.assertEqual(main.select_hls_rendition(variants, 360)["url"], "360")
        self.assertEqual(main.select_hls_rendition(variants, 720)["url"], "480")
        self.assertEqual(main.select_hls_rendition(variants, 1440)["url"], "1080")
        self.assertEqual(main.select_hls_rendition(variants, 240)["url"], "360")
        self.assertIsNone(main.select_hls_rendition(variants, 0))


class RangeProgressTests(unittest.TestCase):
    def test_out_of_order_completion(self):
        progress = main.RangeProgress(10, 20)
        self.assertEqual(progress.mark(12), 10)
        self.assertEqual(progress.mark(10), 11)
        self.assertEqual(progress.mark(11), 13)
        self.assertEqual(progress.mark(13), 14)

    def test_duplicate_completion(self):
        progress = main.RangeProgress(0, 2)
        progress.mark(0)
        progress.mark(0)
        self.assertEqual(progress.checkpoint(), 1)

    def test_checkpoint_never_moves_backwards(self):
        progress = main.RangeProgress(5, 9)
        progress.mark(7)
        self.assertEqual(progress.checkpoint(), 5)
        progress.mark(5)
        progress.mark(6)
        self.assertEqual(progress.checkpoint(), 8)


class StateTests(unittest.TestCase):
    def test_state_roundtrip(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "state.json"
            store = main.StateStore(path)
            store.set_range({"id": 4, "job_id": 2, "range_start": 10, "range_end": 20}, 10)
            store.checkpoint(4, 15)
            loaded = main.StateStore(path)
            saved = loaded.get_range()
            self.assertEqual(saved["range_id"], 4)
            self.assertEqual(saved["next_id"], 15)
            loaded.clear_range(4)
            self.assertIsNone(main.StateStore(path).get_range())

    def test_write_metadata_is_atomic(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "metadata.json"
            main.write_metadata(path, {"id": "42", "status": "found"})
            with open(path, encoding="utf-8") as stream:
                data = json.load(stream)
            self.assertEqual(data["id"], "42")
            self.assertIn("updated_at", data)


class RateLimiterTests(unittest.TestCase):
    def test_penalty_reduces_effective_rate(self):
        limiter = main.RateLimiter(10.0)
        before = limiter.effective_rate
        limiter.penalize()
        self.assertLess(limiter.effective_rate, before)
        limiter.reward()
        self.assertGreaterEqual(limiter.effective_rate, limiter.base_rate * 0.05)

    def test_acquire_respects_started(self):
        limiter = main.RateLimiter(1000.0, burst=1)
        started = time.monotonic()
        self.assertTrue(limiter.acquire())
        self.assertLess(time.monotonic() - started, 1.0)


class MetricsTests(unittest.TestCase):
    def test_snapshot_has_coordinator_fields(self):
        with tempfile.TemporaryDirectory() as directory:
            collected = main.MetricsCollector(directory)
            collected.record_check("found")
            collected.record_bytes(1024)
            collected.record_download_time(0.5)
            snapshot = collected.snapshot(job_id=1, range_id=2, next_id=3)
            required = {
                "range_id", "job_id", "worker_id", "next_id", "cpu_load",
                "memory_load", "disk_load", "network_load", "free_space_bytes",
                "opened_files", "active_connections", "worker_uptime",
                "identifiers_per_second", "requests", "found_materials",
                "active_downloads", "bytes_per_second", "avg_check_speed",
                "avg_download_speed", "download_queue_size", "repeated_attempts",
                "final_errors", "oldest_in_queue",
            }
            self.assertTrue(required.issubset(snapshot.keys()))
            self.assertEqual(snapshot["found_materials"], 1)


class DownloadDispatchTests(unittest.TestCase):
    def make_agent(self, threads, responses):
        agent = main.Agent.__new__(main.Agent)
        agent.stop_event = threading.Event()
        agent.config = types.SimpleNamespace(
            download_threads=threads,
            poll_interval=0.01,
            worker_id=7,
        )
        agent.download_queue = queue.Queue(maxsize=16)
        agent.download_active = set()
        agent.download_active_lock = threading.Lock()
        agent.download_assigned = set()
        agent.cancelled_downloads = set()
        agent.cancelled_lock = threading.Lock()
        agent.queue_oldest = 0.0
        agent.log = main.logging.getLogger("agent-test")
        calls = []
        lock = threading.Lock()

        class FakeCoordinator:
            def post(inner, path, payload=None, retries=2, timeout=30.0):
                with lock:
                    index = len(calls)
                    calls.append(path)
                if index < len(responses):
                    data = responses[index]
                else:
                    data = None
                outcome = types.SimpleNamespace(ok=data is not None, status=200 if data else 204, data=data)
                return outcome

        agent.coordinator = FakeCoordinator()
        return agent, calls

    def work(self, video_id):
        return {"kind": "download", "job_id": 1, "video": {"id": video_id}}

    def test_dispatcher_respects_thread_capacity(self):
        agent, calls = self.make_agent(2, [self.work(1), self.work(2), self.work(3)])
        thread = threading.Thread(target=agent.download_dispatch_loop, daemon=True)
        thread.start()
        try:
            deadline = time.time() + 2
            while len(calls) < 2 and time.time() < deadline:
                time.sleep(0.01)
            time.sleep(0.1)
            self.assertEqual(len(calls), 2)
            self.assertEqual(agent.download_queue.qsize(), 2)
            self.assertEqual(agent.download_assigned, {1, 2})

            first = agent.download_queue.get_nowait()
            agent.download_queue.task_done()
            with agent.download_active_lock:
                agent.download_assigned.discard(first["video"]["id"])
            deadline = time.time() + 2
            while len(calls) < 3 and time.time() < deadline:
                time.sleep(0.01)
            self.assertEqual(len(calls), 3)
            self.assertEqual(agent.download_queue.qsize(), 2)
            self.assertEqual(agent.download_assigned, {2, 3})
        finally:
            agent.stop_event.set()
            thread.join(timeout=2)

    def test_dispatcher_clears_stale_pause_cancel_on_fresh_assignment(self):
        agent, _ = self.make_agent(1, [self.work(11)])
        agent.cancelled_downloads.add(11)
        thread = threading.Thread(target=agent.download_dispatch_loop, daemon=True)
        thread.start()
        try:
            deadline = time.time() + 2
            while 11 not in agent.download_assigned and time.time() < deadline:
                time.sleep(0.01)
            self.assertNotIn(11, agent.cancelled_downloads)
        finally:
            agent.stop_event.set()
            thread.join(timeout=2)

    def test_process_download_skips_queued_item_cancelled_by_pause(self):
        agent = main.Agent.__new__(main.Agent)
        agent.range_lock = threading.RLock()
        agent.active_range = None
        agent.metrics = types.SimpleNamespace(begin_job=lambda job_id: None)
        agent.cancelled_lock = threading.Lock()
        agent.cancelled_downloads = {5}
        agent.log = main.logging.getLogger("agent-test")
        agent.process_download({
            "kind": "download",
            "job_id": 1,
            "video": {
                "id": 5,
                "metadata": {
                    "title": "paused",
                    "source_url": "https://kinescope.io/5",
                    "download_url": "https://cdn.example/5.m3u8",
                },
            },
        })


class HLSCommandTests(unittest.TestCase):
    def test_download_hls_omits_ffmpeg_reconnect_flags(self):
        with tempfile.TemporaryDirectory() as directory:
            part_path = Path(directory) / "video.mp4.part"
            agent = main.Agent.__new__(main.Agent)
            agent.config = types.SimpleNamespace(download_timeout=30)
            agent.stop_event = threading.Event()
            agent.metrics = types.SimpleNamespace(record_bytes=lambda count: None)
            agent.select_hls_variant = lambda source, url: (
                "https://cdn.example/media.m3u8?quality=360&type=video",
                "https://cdn.example/media.m3u8?quality=360&type=audio",
            )
            commands = []

            class FakeProcess:
                def __init__(self, command):
                    commands.append(command)
                    part_path.write_bytes(b"video")
                    self.returncode = 0

                def poll(self):
                    return self.returncode

                def communicate(self):
                    return b"", b""

            with unittest.mock.patch.object(main.shutil, "which", return_value="/opt/ffmpeg"):
                with unittest.mock.patch.object(main.subprocess, "Popen", side_effect=lambda command, **kwargs: FakeProcess(command)):
                    agent.download_hls("https://kinescope.io/42", "https://cdn.example/master.m3u8", part_path)

            self.assertEqual(len(commands), 1)
            command = commands[0]
            self.assertNotIn("-reconnect", command)
            self.assertNotIn("-reconnect_streamed", command)
            self.assertNotIn("-reconnect_delay_max", command)
            self.assertIn("-rw_timeout", command)
            self.assertEqual(command.count("-i"), 2)
            self.assertIn(str(part_path), command)


class ConfigTests(unittest.TestCase):
    def test_validate_rejects_empty_key(self):
        config = main.Config()
        config.worker_id = 1
        config.signing_key = ""
        with self.assertRaises(ValueError):
            config.validate()

    def test_validate_accepts_well_formed_values(self):
        config = main.Config()
        config.worker_id = 1
        config.signing_key = "00" * 32
        config.coordinator_url = "https://localhost:9000"
        config.worker_name = "worker"
        config.validate()


class MissingMediaTests(unittest.TestCase):
    def test_http_404_and_410_are_missing(self):
        self.assertTrue(main.media_is_missing("Server returned 404 Not Found"))
        self.assertTrue(main.media_is_missing("HTTP 410 Gone"))
        self.assertTrue(main.media_is_missing("Error: not found"))

    def test_network_failures_are_not_missing(self):
        self.assertFalse(main.media_is_missing("Remote end closed connection without response"))
        self.assertFalse(main.media_is_missing("ffmpeg failed: timeout"))
        self.assertFalse(main.media_is_missing("HTTP 500"))


class MetricsTests(unittest.TestCase):
    def test_begin_job_resets_per_job_counters(self):
        metrics = main.MetricsCollector(tempfile.mkdtemp())
        metrics.begin_job(1)
        metrics.record_check("failed")
        metrics.record_check("found")
        self.assertEqual(metrics.final_errors, 1)
        self.assertEqual(metrics.found, 1)

        metrics.begin_job(2)
        self.assertEqual(metrics.final_errors, 0)
        self.assertEqual(metrics.found, 0)
        self.assertEqual(metrics.checks_done, 0)

    def test_errors_from_another_job_are_ignored(self):
        metrics = main.MetricsCollector(tempfile.mkdtemp())
        metrics.begin_job(1)
        metrics.record_final_error(2)
        self.assertEqual(metrics.final_errors, 0)
        metrics.record_final_error(1)
        self.assertEqual(metrics.final_errors, 1)

    def test_snapshot_reports_rolling_speed(self):
        metrics = main.MetricsCollector(tempfile.mkdtemp())
        metrics.begin_job(1)
        for _ in range(5):
            metrics.record_check("found")
        rate = metrics.snapshot(job_id=1)["identifiers_per_second"]
        self.assertGreater(rate, 0)


class SSLTests(unittest.TestCase):
    def test_default_context_includes_public_roots(self):
        context = main.build_ssl_context()
        self.assertGreater(context.cert_store_stats().get("x509_ca", 0), 0)


if __name__ == "__main__":
    unittest.main()
