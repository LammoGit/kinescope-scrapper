import json
import os
import time
from pathlib import Path


class StateStore:
    def __init__(self, storage_path):
        self.root = Path(storage_path) / ".state"
        self.items = self.root / "items"
        self.events_path = self.root / "events.jsonl"
        self.items.mkdir(parents=True, exist_ok=True)
        self.events_path.touch(exist_ok=True)

    def _path(self, item_id):
        return self.items / (str(item_id) + ".json")

    def load(self, item_id):
        path = self._path(item_id)
        if not path.exists():
            return None
        try:
            return json.loads(path.read_text(encoding="utf-8"))
        except (OSError, ValueError):
            return None

    def save(self, item_id, data):
        data["item_id"] = int(item_id)
        data["updated_at"] = time.time()

        path = self._path(item_id)
        temp_path = path.with_suffix(".tmp")
        with temp_path.open("w", encoding="utf-8") as file:
            json.dump(data, file, ensure_ascii=False)
            file.flush()
            os.fsync(file.fileno())
        os.replace(temp_path, path)

    def mark(self, item_id, status, **fields):
        data = self.load(item_id) or {}
        data.update(fields)
        data["status"] = status
        self.save(item_id, data)
        return data

    def event(self, event, **fields):
        record = {"time": time.time(), "event": event}
        record.update(fields)
        with self.events_path.open("a", encoding="utf-8") as file:
            file.write(json.dumps(record, ensure_ascii=False) + "\n")
            file.flush()
            os.fsync(file.fileno())
