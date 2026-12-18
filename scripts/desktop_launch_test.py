"""Validate the actual local Desktop bundle without opening Claude Desktop."""
import fcntl
import json
import os
from pathlib import Path
import platform
import stat
import subprocess
import sys
import tempfile
import time
import zipfile


def wait_for_shutdown(state, runtime, timeout):
    # The RPC acknowledges cancellation before Run releases its two locks.
    deadline = time.monotonic() + timeout
    while True:
        try:
            with (state / "state.lock").open("rb") as journal, (runtime / "daemon.lock").open("rb") as listener:
                for lock in (journal, listener):
                    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
                if not (runtime / "daemon.sock").exists() and not (state / "runtime.path").exists():
                    return
        except BlockingIOError:
            pass
        if time.monotonic() >= deadline:
            raise TimeoutError("Desktop daemon did not release the mailbox and socket")
        time.sleep(0.025)


def check_bundle(archive):
    with zipfile.ZipFile(archive) as bundle:
        if bundle.namelist() != ["manifest.json", "server/tessaro"]:
            raise ValueError("unexpected bundle layout")
        mode = bundle.getinfo("server/tessaro").external_attr >> 16
        if not stat.S_ISREG(mode) or stat.S_IMODE(mode) != 0o755:
            raise ValueError("expected a regular 0755 executable in the ZIP")
    with tempfile.TemporaryDirectory(prefix="tsd-", dir="/tmp") as temp:
        root = Path(temp).resolve()
        extension = root / "Claude Extensions" / "local.mcpb.tessaro-mailbox"
        extension.mkdir(parents=True)
        other = root / "unrelated working directory"
        other.mkdir()
        subprocess.run(["/usr/bin/unzip", "-q", str(archive.resolve()), "-d", str(extension)],
                       cwd=other, check=True, timeout=15)
        manifest = json.loads((extension / "manifest.json").read_text())
        server = manifest["server"]
        config = server["mcp_config"]
        binary = extension / "server/tessaro"
        mode = binary.lstat().st_mode
        if not stat.S_ISREG(mode) or not mode & stat.S_IXUSR or not os.access(binary, os.X_OK):
            raise ValueError("unzip lost executable permissions")
        architecture = subprocess.check_output(["/usr/bin/file", "-b", str(binary)], text=True).strip()
        print(f"Unpacked mode {stat.S_IMODE(mode):04o}, {architecture}", flush=True)
        if "Mach-O" not in architecture or platform.machine() not in architecture:
            raise ValueError("bundle must contain a native macOS executable")
        # Desktop expands variables but does not prepend the extension directory.
        command = Path(config["command"].replace("${__dirname}", str(extension)))
        if not command.is_absolute() or command != binary or extension / server["entry_point"] != binary:
            raise ValueError(f"unresolved Desktop command: {config['command']}")
        if config["args"] != ["mcp", "--desktop"]:
            raise ValueError("wrong Desktop mailbox selector")
        # Desktop strips TMPDIR and XDG_*. Only an explicit owner-created
        # mailbox may be started by the first tool request.
        env = {"HOME": str(root), "PATH": "/usr/bin:/bin"}
        subprocess.run([str(command), "init", "--desktop", "--file-permissions"],
                       cwd=other, env=env, capture_output=True, check=True, timeout=12)
        requests = [
            {"id": 1, "method": "initialize", "params": {
                "protocolVersion": "2025-06-18", "capabilities": {},
                "clientInfo": {"name": "desktop-launch-check", "version": "1"}}},
            {"method": "notifications/initialized"},
            {"id": 2, "method": "tools/list", "params": {}},
            {"id": 3, "method": "tools/call", "params": {"name": "peer_inbox", "arguments": {}}},
        ]
        wire = "".join(json.dumps({"jsonrpc": "2.0", **r}) + "\n" for r in requests)
        try:
            for _ in range(2):
                proc = subprocess.run([str(command), *config["args"]], cwd=other, input=wire,
                                      text=True, timeout=20, check=True, capture_output=True, env=env)
                hello, tools, inbox = (json.loads(line) for line in proc.stdout.splitlines())
                result = inbox["result"]
                page = json.loads(result["content"][0]["text"])
                if inbox["id"] != 3 or result.get("isError") or page.get("messages") != []:
                    raise ValueError(f"Desktop peer_inbox failed: {page.get('code')}")
        finally:
            state = root / "Library/Application Support/Tessaro"
            runtime = Path((state / "runtime.path").read_text().strip())
            stopped = subprocess.run([str(command), "daemon", "stop"], cwd=other, env=env,
                                     capture_output=True, timeout=10, check=True)
            if json.loads(stopped.stdout).get("state") != "stopping":
                raise ValueError("Desktop daemon refused to stop")
            wait_for_shutdown(state, runtime, 10)
        if (hello.get("id") != 1 or hello["result"]["serverInfo"]["name"] != "tessaro"
                or hello["result"]["protocolVersion"] != "2025-06-18" or tools.get("id") != 2):
            raise ValueError("MCP initialize or discovery failed")
        names = [t["name"] for t in tools["result"]["tools"]]
        if sorted(names) != ["peer_inbox", "peer_list", "peer_receipt", "peer_reply", "peer_send", "peer_status"]:
            raise ValueError("unexpected Desktop tool surface")
        print(f"Desktop command {config['command']}, MCP initialize and peer_inbox OK, tools: {', '.join(names)}")


if __name__ == "__main__":
    check_bundle(Path(sys.argv[1]))
