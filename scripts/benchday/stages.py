"""Bounded, payload-free progress for the private Office automation helper."""
import json
from pathlib import Path
import time

STAGES = ("connect", "inventory_before", "open", "edit", "save", "close", "inventory_after", "complete")
MAX_BYTES = 8 * 1024**2


class OfficeStages:
    def __init__(self, root):
        self.file = (Path(root) / "office.jsonl").open("x", buffering=1)
        self.action = 0
        self.stage = "connect"

    def __enter__(self):
        return self

    def __exit__(self, *_):
        self.file.close()

    def record(self, stage, *, error_type=None, code=None):
        if stage not in STAGES:
            raise ValueError("Unknown Office diagnostic stage")
        self.stage = stage
        value = {"at": time.monotonic(), "wall_time": time.time(), "action": self.action, "stage": stage}
        if error_type is not None:
            value["error_type"] = error_type
            value["code"] = code
        line = json.dumps(value, separators=(",", ":")) + "\n"
        if self.file.tell() + len(line.encode()) > MAX_BYTES:
            raise RuntimeError("Office stage journal reached its 8 MiB cap")
        self.file.write(line)
