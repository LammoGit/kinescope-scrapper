from pydantic import BaseModel
from pathlib import Path
from typing import Optional


class Options(BaseModel):
    agent_name: str = "agent"
    base_url: str = "https://kinescope.io"
    host: str = "127.0.0.1"
    ssh_port: str = "22"
    ssh_user: str = "root"

    range_start: int = 0
    range_end: Optional[int] = None

    storage_path: str = str(Path(__file__).parent.parent) + "/downloads/"
    min_free_space_gb: int = 10
    threads: int = 4
    timeout: float = 120
    retries: int = 3
    heartbeat_interval: float = 10
    progress_interval: float = 5

    worker_id: Optional[int] = None
    coordinator_url: Optional[str] = None
    api_key_file: Optional[str] = None
    ca_file: Optional[str] = None
    config_file: Optional[str] = None
