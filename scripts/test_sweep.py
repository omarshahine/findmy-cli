import importlib.util
import json
import os
import signal
import time
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

sys.dont_write_bytecode = True
ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("updater", ROOT / "scripts/update-homebrew.py")
updater = importlib.util.module_from_spec(spec)
spec.loader.exec_module(updater)


def executable(path, text):
    path.write_text("#!/bin/bash\nset -eu\n" + text)
    path.chmod(0o755)


class SweepTests(unittest.TestCase):
    def test_formula_pair_validation_and_version_guard(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "formula.rb"
            source = '  url "https://github.com/example/project/archive/refs/tags/v1.2.3.tar.gz"\n  sha256 "' + "a" * 64 + '"\n'
            resource = '  resource "dependency" do\n    sha256 "' + "b" * 64 + '"\n  end\n'
            path.write_text(source + resource)
            self.assertTrue(updater.update(path, "example/project", "1.3.0", "c" * 64))
            self.assertIn(resource, path.read_text())
            current = path.read_text()
            self.assertFalse(updater.update(path, "example/project", "1.2.4", "d" * 64))
            self.assertEqual(path.read_text(), current)
            for invalid in [source.replace("  sha256", "  # gap\n  sha256"), source + source, resource]:
                path.write_text(invalid)
                with self.assertRaises(ValueError):
                    updater.update(path, "example/project", "2.0.0", "c" * 64)
                self.assertEqual(path.read_text(), invalid)
            path.write_text(source)
            with self.assertRaises(ValueError):
                updater.update(path, "example/project", "2.0.0", "bad")
            self.assertEqual(path.read_text(), source)

    def test_release_tag_formats(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "formula.rb"
            for old, new in [("1.1", "1.2"), ("1.2", "1.2.1"), ("1.2.0", "1.3"), ("release-1", "release-2"), ("1.2.3-beta.2", "1.2.3-beta.10"), ("", "1"), ("1.2.3.4", "1.2.3.5"), ("release_²", "release_³")]:
                source = 'url "https://github.com/example/project/archive/refs/tags/v' + old + '.tar.gz"\nsha256 "' + "a" * 64 + '"\n'
                path.write_text(source)
                self.assertTrue(updater.update(path, "example/project", new, "b" * 64))
                self.assertFalse(updater.update(path, "example/project", old, "a" * 64))

    def test_failed_archive_download_never_hashes(self):
        workflow = (ROOT / ".github/workflows/publish-homebrew.yml").read_text()
        block = workflow.split("        run: |\n", 1)[1].split("\n      - name:", 1)[0]
        script = "\n".join(line[10:] for line in block.splitlines())
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            executable(folder / "curl", "exit 1\n")
            executable(folder / "sleep", "exit 0\n")
            executable(folder / "sha256sum", "touch hashed\nprintf '%s\\n' " + "a" * 64 + "\n")
            env = dict(os.environ, PATH=tmp + os.pathsep + os.environ["PATH"], GITHUB_REF_NAME="v1.2.3", GITHUB_REPOSITORY="example/project", GITHUB_OUTPUT=str(folder / "output"))
            result = subprocess.run(["bash", "-e", "-c", script], cwd=tmp, env=env, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse((folder / "hashed").exists())
            self.assertFalse((folder / "output").exists())

    def test_make_rebuilds_when_source_removed(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            (folder / "Makefile").write_text((ROOT / "Makefile").read_text())
            (folder / "cmd").mkdir()
            (folder / "internal").mkdir()
            (folder / "go.mod").touch()
            (folder / "bin").mkdir()
            (folder / "bin/findmy").touch()
            executable(folder / "go", "echo build >> builds\n")
            env = dict(os.environ, PATH=tmp + os.pathsep + os.environ["PATH"])
            subprocess.run(["make", "bin/findmy"], cwd=tmp, env=env, check=True, capture_output=True)
            self.assertEqual((folder / "builds").read_text().splitlines(), ["build"])

    def test_concurrent_wrapper_builds_once(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            executable(folder / "make", 'echo build >> "$CLAUDE_PLUGIN_ROOT/builds"\nsleep 0.3\nmkdir -p "$CLAUDE_PLUGIN_ROOT/bin"\nprintf "#!/bin/bash\\nexit 0\\n" > "$CLAUDE_PLUGIN_ROOT/bin/findmy"\ncp "$CLAUDE_PLUGIN_ROOT/bin/findmy" "$CLAUDE_PLUGIN_ROOT/bin/findmy-helper"\nchmod +x "$CLAUDE_PLUGIN_ROOT/bin/"*\n')
            executable(folder / "go", "exit 0\n")
            executable(folder / "swiftc", "exit 0\n")
            env = dict(os.environ, PATH=tmp + os.pathsep + os.environ["PATH"], CLAUDE_PLUGIN_ROOT=tmp)
            processes = [subprocess.Popen(["bash", str(ROOT / "scripts/findmy.sh"), "--help"], env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE) for _ in range(2)]
            for process in processes:
                output = process.communicate(timeout=15)
                self.assertEqual(process.returncode, 0, output)
            self.assertEqual((folder / "builds").read_text().splitlines(), ["build"])
            self.assertFalse((folder / ".findmy-build-lock").exists())

    def test_build_lock_recovers_after_sigkill(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            executable(folder / "make", 'if [[ ! -e "$CLAUDE_PLUGIN_ROOT/started" ]]; then\n touch "$CLAUDE_PLUGIN_ROOT/started"\n sleep 30\nfi\nmkdir -p "$CLAUDE_PLUGIN_ROOT/bin"\nprintf "#!/bin/bash\\nexit 0\\n" > "$CLAUDE_PLUGIN_ROOT/bin/findmy"\ncp "$CLAUDE_PLUGIN_ROOT/bin/findmy" "$CLAUDE_PLUGIN_ROOT/bin/findmy-helper"\nchmod +x "$CLAUDE_PLUGIN_ROOT/bin/"*\n')
            executable(folder / "go", "exit 0\n")
            executable(folder / "swiftc", "exit 0\n")
            env = dict(os.environ, PATH=tmp + os.pathsep + os.environ["PATH"], CLAUDE_PLUGIN_ROOT=tmp)
            first = subprocess.Popen(["bash", str(ROOT / "scripts/findmy.sh")], env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, start_new_session=True)
            try:
                deadline = time.monotonic() + 5
                while not (folder / "started").exists():
                    if time.monotonic() > deadline:
                        self.fail("builder did not start")
                    time.sleep(0.02)
                os.killpg(first.pid, signal.SIGKILL)
                first.communicate(timeout=5)
                second = subprocess.Popen(["bash", str(ROOT / "scripts/findmy.sh")], env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, start_new_session=True)
                try:
                    output = second.communicate(timeout=5)
                    self.assertEqual(second.returncode, 0, output)
                finally:
                    if second.poll() is None:
                        os.killpg(second.pid, signal.SIGKILL)
                        second.communicate()
            finally:
                if first.poll() is None:
                    os.killpg(first.pid, signal.SIGKILL)
                    first.communicate()

    def test_inspector_is_local_and_locked(self):
        package = json.loads((ROOT / "openclaw/package.json").read_text())
        lock = json.loads((ROOT / "openclaw/package-lock.json").read_text())
        self.assertEqual(package["devDependencies"]["@openclaw/plugin-inspector"], lock["packages"]["node_modules/@openclaw/plugin-inspector"]["version"])
        self.assertTrue(package["scripts"]["plugin:ci"].startswith("plugin-inspector "))
        self.assertIn("npm run plugin:ci", (ROOT / ".github/workflows/plugin-inspector.yml").read_text())


if __name__ == "__main__":
    unittest.main()
