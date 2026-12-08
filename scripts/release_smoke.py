#!/usr/bin/env python3
import argparse
import json
import os
import select
import shutil
import subprocess
import tempfile
import urllib.request
from pathlib import Path


class Player:
    def __init__(self, root, cli, server, state_dir, faction):
        self.faction = faction
        self.process = subprocess.Popen(
            [cli, "-server", server, "-state-dir", str(state_dir)],
            cwd=root,
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            text=True,
            bufsize=1,
        )
        self.sequence = 0

    def call(self, method, params=None):
        self.sequence += 1
        request_id = f"smoke-{self.faction}-{self.sequence}"
        request = {"id": request_id, "method": method, "params": params or {}}
        self.process.stdin.write(json.dumps(request, separators=(",", ":")) + "\n")
        self.process.stdin.flush()
        ready, _, _ = select.select([self.process.stdout], [], [], 45)
        if not ready:
            raise RuntimeError(f"{method} timed out")
        line = self.process.stdout.readline()
        if not line:
            raise RuntimeError(f"{method}: gqcli exited with {self.process.poll()}")
        response = json.loads(line)
        if response.get("id") != request_id or not response.get("ok"):
            raise RuntimeError(f"{method}: {response.get('error') or response}")
        return response["result"]

    def close(self):
        if self.process.poll() is not None:
            return
        try:
            self.process.stdin.close()
            self.process.wait(timeout=5)
        except (BrokenPipeError, subprocess.TimeoutExpired):
            self.process.kill()
            self.process.wait(timeout=5)


def main():
    root = Path(__file__).resolve().parents[1]
    parser = argparse.ArgumentParser(description="Validate a release through real room and WebSocket flows")
    parser.add_argument("--server", default=os.environ.get("GQ_SERVER", "http://127.0.0.1:8100"))
    parser.add_argument("--cli", default=os.environ.get("GQ_CLI_PATH", str(root / ".gq/bin/gqcli")))
    args = parser.parse_args()
    server = args.server.rstrip("/")
    cli = str(Path(args.cli).resolve())

    with urllib.request.urlopen(server + "/healthz", timeout=10) as response:
        if json.load(response).get("status") != "ok":
            raise RuntimeError("health check failed")

    temp_root = root / ".gq/tmp"
    temp_root.mkdir(parents=True, exist_ok=True)
    state_dir = Path(tempfile.mkdtemp(prefix="release-smoke-", dir=temp_root))
    players = []
    try:
        a = Player(root, cli, server, state_dir / "a", "A")
        b = Player(root, cli, server, state_dir / "b", "B")
        players = [a, b]
        created = a.call("gq_create", {"scenario_id": "_symmetric", "solo": False})
        room_id = created["room_id"]
        token = created["join_token"]
        for player in players:
            joined = player.call("gq_join", {"token": token, "faction": player.faction, "name": f"发布验收 {player.faction}"})
            if joined.get("room_id") != room_id or not joined.get("synced"):
                raise RuntimeError(f"join/sync failed for {player.faction}: {joined}")
        with urllib.request.urlopen(server + "/api/v1/watch/" + token, timeout=10) as response:
            if json.load(response).get("room_id") != room_id:
                raise RuntimeError("watch token resolution failed")
        for player in players:
            state = player.call("gq_state")
            if state.get("room_id") != room_id or state.get("phase") != "deploy":
                raise RuntimeError(f"deployment snapshot failed for {player.faction}: {state}")
            if state.get("you", {}).get("faction") != player.faction or len(state.get("players", [])) != 2:
                raise RuntimeError(f"player snapshot mismatch for {player.faction}: {state}")
        print(f"release business smoke OK: room={room_id}, create/join/watch/websocket-state")
    finally:
        for player in players:
            player.close()
        shutil.rmtree(state_dir, ignore_errors=True)


if __name__ == "__main__":
    main()
