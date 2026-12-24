#!/usr/bin/env python3
import argparse
import json
import os
import select
import shutil
import subprocess
import tempfile
import time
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
    parser = argparse.ArgumentParser(description="Validate a release through real room and gq tool flows")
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
        api = a.call("gq_api", {"command": "SET_MOVE"})
        if api.get("document") != "gq-api" or not api.get("operations") or not api.get("details"):
            raise RuntimeError(f"gq_api command documentation failed: {api}")
        full_api = a.call("gq_api", {"section": "all"})
        markdown = full_api.get("markdown", "")
        if "## 2. 工具调用" not in markdown or "gq_command" not in markdown:
            raise RuntimeError("gq_api full documentation is missing tool usage")
        for forbidden in ("WebSocket", "WS RPC", "rpc_request", "state.patch", "Cookie", "/api/v1/rooms", "command_id", "base_turn"):
            if forbidden in markdown:
                raise RuntimeError(f"gq_api leaked transport detail: {forbidden}")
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
            deadline = time.monotonic() + 5
            while True:
                state = player.call("gq_state")
                game = state.get("game", {})
                if game.get("you", {}).get("faction") == player.faction and len(game.get("players", [])) == 2:
                    break
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    raise RuntimeError(f"player snapshot mismatch for {player.faction}: {state}")
                player.call("gq_wait", {"timeout_ms": max(1, min(250, int(remaining * 1000)))})
            if game.get("room_id") != room_id or game.get("phase") != "deploy":
                raise RuntimeError(f"deployment snapshot failed for {player.faction}: {state}")
            if not state.get("mine", {}).get("fleet"):
                raise RuntimeError(f"normalized fleet view missing for {player.faction}: {state}")
        print(f"release business smoke OK: room={room_id}, gq-api/create/join/watch/gq-state")
    finally:
        for player in players:
            player.close()
        shutil.rmtree(state_dir, ignore_errors=True)


if __name__ == "__main__":
    main()
