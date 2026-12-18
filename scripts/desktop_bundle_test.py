"""Exercise a local desktop bundle without running a host or an agent."""
import fcntl
import json
import runpy
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
import zipfile


class DesktopBundle(unittest.TestCase):
    def test_only_manifest_and_selected_helper(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            helper = root / "tessaro"
            helper.write_bytes(b"synthetic")
            helper.chmod(0o755)
            (root / "private.txt").write_bytes(b"excluded")
            archive = root / "bundle.mcpb"
            subprocess.run([sys.executable, "-I", "-B", "scripts/desktop_bundle.py",
                            str(helper), str(archive)], check=True)
            with zipfile.ZipFile(archive) as bundle:
                self.assertEqual(bundle.namelist(), ["manifest.json", "server/tessaro"])
                info = bundle.getinfo("server/tessaro")
                self.assertEqual(info.external_attr >> 16 & 0o777, 0o755)
                self.assertEqual(bundle.read(info), b"synthetic")
                manifest = json.loads(bundle.read("manifest.json"))
                self.assertEqual(manifest["manifest_version"], "0.3")
                self.assertEqual(manifest["server"], {
                    "type": "binary", "entry_point": "server/tessaro",
                    "mcp_config": {"command": "${__dirname}/server/tessaro", "args": ["mcp", "--desktop"]}})
                self.assertEqual(manifest["compatibility"]["platforms"], ["darwin"])


    def test_stopping_is_not_stopped(self):
        wait = runpy.run_path("scripts/desktop_launch_test.py")["wait_for_shutdown"]
        with tempfile.TemporaryDirectory() as tmp:
            state = Path(tmp)
            runtime = state / "run"
            runtime.mkdir()
            for lock in [state / "state.lock", runtime / "daemon.lock"]:
                lock.touch()
            for lock in [state / "state.lock", runtime / "daemon.lock"]:
                with lock.open() as held:
                    fcntl.flock(held, fcntl.LOCK_EX | fcntl.LOCK_NB)
                    with self.assertRaises(TimeoutError):
                        wait(state, runtime, 0.05)
            wait(state, runtime, 0.2)


if __name__ == "__main__":
    unittest.main()
