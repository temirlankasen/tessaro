"""Check the actual preview contract, including its next automated bump."""
import json
from pathlib import Path
import re
import runpy
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
COMMON = runpy.run_path(str(ROOT / "scripts/runtime_common.py"))
SKILLS = ("adapters/claude/skills/tessaro/SKILL.md", "adapters/codex/plugin/skills/tessaro/SKILL.md")
HELPER = "adapters/codex/plugin/scripts/inform.sh"


class ReleaseVersion(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        for name in COMMON["EDITABLE"] | set(SKILLS):
            dest = self.root / name
            dest.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(ROOT / name, dest)
        installer = (self.root / "scripts/install.sh").read_text()
        self.version = re.search(r"(?m)^version=(\S+)$", installer)[1]
        self.tag = "v" + self.version

    def test_first_run_matches_installer_and_omits_old_server(self):
        self.assertGreaterEqual(COMMON["pin_series"](self.root), 3)
        line = ("curl -fsSL https://github.com/temirlankasen/tessaro/releases/download/"
                + self.tag + "/install.sh -o install.sh && sh install.sh")
        for path in ("README.md", "docs/install.md"):
            doc = (self.root / path).read_text()
            self.assertEqual(doc.splitlines().count(line), 1)
            self.assertIn("gh attestation verify install.sh --repo temirlankasen/tessaro", doc)
            self.assertNotIn("--relay", doc)
            self.assertIn("tessaro connect --no-invite", doc)
            self.assertIn("--mail-only", doc)
            self.assertIn("public IP", doc)
            self.assertIn("coauthor", doc)
        readme = (self.root / "README.md").read_text()
        self.assertLess(readme.index(line), 1500)

    def test_skill_history_survives_promotion(self):
        before = {path: (self.root / path).read_text() for path in SKILLS}
        tag = COMMON["next_tag"]([self.tag], COMMON["pin_series"](self.root))
        COMMON["bump_pins"](self.root, tag, "2030-01-02")
        for path, text in before.items():
            self.assertIn("0.2.x", text)
            self.assertNotIn(self.version, text)
            self.assertEqual((self.root / path).read_text(), text)
        COMMON["check_release"](self.root, tag)

    def test_guard_rejects_wrong_tag_and_stale_files(self):
        check = COMMON["check_release"]
        check(self.root, self.tag)
        for tag in ("", "v0.8.8-preview", self.version, "refs/tags/" + self.tag):
            with self.assertRaises(ValueError):
                check(self.root, tag)
        for name in sorted(COMMON["MANIFESTS"] | {HELPER, "scripts/install.sh", "docs/install.md", "README.md"}):
            path = self.root / name
            text = path.read_text()
            if name in COMMON["MANIFESTS"]:
                data = json.loads(text)
                data["version"] = "0.0.0"
                path.write_text(json.dumps(data))
            else:
                path.write_text(text.replace(self.version, "0.0.0-preview"))
            with self.subTest(name=name), self.assertRaises(ValueError):
                check(self.root, self.tag)
            path.write_text(text)

    def test_tag_checked_before_build_and_timeouts_allow_race(self):
        workflow = (ROOT / ".github/workflows/release.yml").read_text()
        guard = 'python3 -I -B scripts/runtime_common.py --check-tag "$GITHUB_REF_NAME"'
        self.assertIn(guard, workflow)
        self.assertLess(workflow.index(guard), workflow.index("make ci"))
        self.assertLess(workflow.index(guard), workflow.index("goreleaser/goreleaser-action"))
        for doc in (workflow, (ROOT / ".github/workflows/ci.yml").read_text()):
            self.assertGreaterEqual(int(re.search(r"timeout-minutes: (\d+)", doc)[1]), 45)
        self.assertIn("TEST_FLAGS ?= -timeout=30m", (ROOT / "Makefile").read_text())

    def test_public_author_and_no_internal_ticket_numbers(self):
        author = "Temirlan Kasen <48218803+temirlankasen@users.noreply.github.com>"
        self.assertIn(author, (ROOT / "CONTRIBUTING.md").read_text())
        self.assertIn('PUBLIC_AUTHOR = "' + author + '"', (ROOT / "scripts/export_public.py").read_text())
        self.assertIn("Copyright 2026 Temirlan Kasen", (ROOT / "NOTICE").read_text())
        names = subprocess.check_output(["git", "ls-files", "-z"], cwd=ROOT).decode().split("\0")
        for path in filter(None, names):
            if (ROOT / path).is_file():
                self.assertIsNone(re.search(rb"\bSLF-\d+\b", (ROOT / path).read_bytes()), path)

    def test_container_has_a_real_entrypoint(self):
        docker = (ROOT / "packaging/docker/Dockerfile").read_text()
        self.assertIn('ENTRYPOINT ["/tessaro"]', docker)
        self.assertNotIn("EXPOSE 8443", docker)


if __name__ == "__main__":
    unittest.main()
