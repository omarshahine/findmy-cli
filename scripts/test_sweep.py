import importlib.util
import json
import os
import signal
import shutil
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
    def test_tap_push_retry_preserves_competing_changes(self):
        workflow = (ROOT / ".github/workflows/publish-homebrew.yml").read_text()
        block = workflow.split("      - name: Update, commit and push formula", 1)[1].split("        run: |\n", 1)[1]
        script = "\n".join(line[10:] for line in block.splitlines())
        real_git = shutil.which("git")
        for newer_release in [False, True]:
            with self.subTest(newer_release=newer_release), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                remote = root / "remote.git"
                seed = root / "seed"
                competitor = root / "competitor"
                job = root / "job"
                job.mkdir()
                (job / "scripts").mkdir()
                (job / "scripts/update-homebrew.py").write_text((ROOT / "scripts/update-homebrew.py").read_text())
                env = dict(os.environ, GIT_AUTHOR_NAME="Fixture", GIT_AUTHOR_EMAIL="fixture.invalid", GIT_COMMITTER_NAME="Fixture", GIT_COMMITTER_EMAIL="fixture.invalid")

                def git(*args):
                    return subprocess.check_output([real_git, *map(str, args)], env=env, stderr=subprocess.PIPE, text=True)

                git("init", "--bare", "--initial-branch=main", remote)
                git("clone", remote, seed)
                (seed / "Formula").mkdir()
                (seed / "Formula/findmy-cli.rb").write_text('url "https://github.com/example/project/archive/refs/tags/v1.0.tar.gz"\nsha256 "' + "a" * 64 + '"\n')
                (seed / "Formula/other.rb").write_text("original\n")
                git("-C", seed, "add", "Formula")
                git("-C", seed, "commit", "-m", "Initial fixture")
                git("-C", seed, "push", "origin", "main")
                git("clone", remote, job / "tap")
                git("clone", remote, competitor)
                shim = root / "shim"
                shim.mkdir()
                wrapper = shim / "git"
                wrapper.write_text('''#!/usr/bin/env python3
import os
from pathlib import Path
import subprocess
import sys
real = os.environ["REAL_GIT"]
marker = Path(os.environ["TAP_RACE_MARKER"])
if sys.argv[1:3] == ["push", "origin"] and not marker.exists():
    marker.touch()
    competitor = Path(os.environ["TAP_COMPETITOR"])
    (competitor / "Formula/other.rb").write_text("competing change\\n")
    if os.environ["TAP_NEWER_RELEASE"] == "1":
        formula = competitor / "Formula/findmy-cli.rb"
        formula.write_text(formula.read_text().replace("/v1.0.tar.gz", "/v2.0.tar.gz"))
    for args in [["add", "Formula"], ["commit", "-m", "Competing fixture"], ["push", "origin", "main"]]:
        subprocess.run([real, "-C", str(competitor), *args], check=True)
os.execv(real, [real, *sys.argv[1:]])
''')
                wrapper.chmod(0o755)
                env.update(PATH=str(shim) + os.pathsep + env["PATH"], REAL_GIT=real_git, TAP_RACE_MARKER=str(root / "raced"), TAP_COMPETITOR=str(competitor), TAP_NEWER_RELEASE="1" if newer_release else "0", FORMULA_PATH="Formula/findmy-cli.rb", GITHUB_REPOSITORY="example/project", NEW_VERSION="1.1", NEW_SHA="b" * 64)
                result = subprocess.run(["bash", "-c", script], cwd=job, env=env, capture_output=True, text=True, timeout=20)
                self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                self.assertTrue((root / "raced").exists())
                self.assertIn("[rejected]", result.stderr)
                formula = git("--git-dir", remote, "show", "main:Formula/findmy-cli.rb")
                self.assertIn("/v2.0.tar.gz" if newer_release else "/v1.1.tar.gz", formula)
                self.assertEqual(git("--git-dir", remote, "show", "main:Formula/other.rb"), "competing change\n")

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
            for invalid in [source.replace("  sha256", "  # gap\n  sha256"), resource]:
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
            for old, new in [("1", "2"), ("1.1", "1.2"), ("1.2", "1.2.1"), ("1.2.0", "1.3"), ("1.2.3-beta.2", "1.2.3-beta.10"), ("1.2.3-beta.10", "1.2.3"), ("1.2.3.4", "1.2.3.5")]:
                source = 'url "https://github.com/example/project/archive/refs/tags/v' + old + '.tar.gz"\nsha256 "' + "a" * 64 + '"\n'
                path.write_text(source)
                self.assertTrue(updater.update(path, "example/project", new, "b" * 64))
                self.assertFalse(updater.update(path, "example/project", old, "a" * 64))

    def test_invalid_tags_fail_through_workflow_entrypoint(self):
        workflow = (ROOT / ".github/workflows/publish-homebrew.yml").read_text()
        invocation = next(line.strip() for line in workflow.splitlines() if "python3 ../scripts/update-homebrew.py" in line)
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "scripts").mkdir()
            (root / "scripts/update-homebrew.py").write_text((ROOT / "scripts/update-homebrew.py").read_text())
            tap = root / "tap"
            tap.mkdir()
            formula = tap / "formula.rb"
            original = 'url "https://github.com/example/project/archive/refs/tags/v1.0.tar.gz"\nsha256 "' + "a" * 64 + '"\n'
            formula.write_text(original)
            for version in ["release-2", "-beta", '2.0"invalid', "2.0#{invalid}", "2.0+build", "", "2.0-beta-1"]:
                env = dict(os.environ, FORMULA_PATH="formula.rb", GITHUB_REPOSITORY="example/project", NEW_VERSION=version, NEW_SHA="b" * 64)
                result = subprocess.run(["bash", "-c", invocation], cwd=tap, env=env, capture_output=True, text=True)
                self.assertNotEqual(result.returncode, 0, version)
                self.assertIn("unsupported release tag", result.stderr)
                self.assertEqual(formula.read_text(), original)

    def test_only_primary_archive_pair_is_updated(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "formula.rb"
            source = '  url "https://github.com/example/project/archive/refs/tags/v1.0.tar.gz"\n  sha256 "' + "a" * 64 + '"\n'
            resource = '  resource "dependency" do\n' + "\n".join("  " + line for line in source.splitlines()) + '\n  end\n'
            invalid = source.replace("example/project", "example/other") + resource
            path.write_text(invalid)
            with self.assertRaises(ValueError):
                updater.update(path, "example/project", "2.0", "b" * 64)
            self.assertEqual(path.read_text(), invalid)
            for original in [source + resource, resource + source]:
                path.write_text(original)
                updater.update(path, "example/project", "2.0", "b" * 64)
                self.assertIn(resource, path.read_text())
                self.assertEqual(path.read_text().count("/v2.0.tar.gz"), 1)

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
