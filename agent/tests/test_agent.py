import json
import os
import sys
import tempfile
import time
import unittest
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


if __name__ == "__main__":
    unittest.main()
