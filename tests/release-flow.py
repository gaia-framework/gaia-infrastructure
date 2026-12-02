"""Rehearse releases locally, without GitHub credentials, tags on a remote, or cloud resources."""
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]


class ReleaseFlow(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.repo = Path(temp.name)
        self.git("init", "-b", "master")
        self.git("config", "user.name", "Test")
        self.git("config", "user.email", "test@example.org")
        self.git("config", "commit.gpgsign", "false")
        shutil.copy(ROOT / "GitVersion.yml", self.repo)
        self.git("add", "GitVersion.yml")
        self.commit("Initial import")
        self.git("switch", "-c", "develop")

    def git(self, *args):
        return subprocess.check_output(["git", *args], cwd=self.repo, text=True, stderr=subprocess.PIPE).strip()

    def commit(self, message):
        self.git("commit", "--allow-empty", "-m", message)
        return self.git("rev-parse", "HEAD")

    def plan(self, branch, head, *merge, success=True):
        result = subprocess.run(
            [sys.executable, str(ROOT / "eng/release-version.py"), branch, head, *merge],
            cwd=self.repo, env=os.environ.copy(), capture_output=True, text=True,
        )
        if success:
            self.assertEqual(result.returncode, 0, result.stderr)
        else:
            self.assertNotEqual(result.returncode, 0)
        return result.stdout.strip()

    def test_release_and_hotfix(self):
        dev = self.commit("Add an optional module")
        self.assertRegex(self.plan("develop", dev), r"^\d+\.\d+\.\d+-alpha\.\d+$")
        for branch, target in [("release/1.0.0", "1.0.0"), ("hotfix/1.0.1", "1.0.1")]:
            self.git("switch", "-c", branch)
            head = self.commit("Prepare infrastructure changes")
            self.assertTrue(self.plan(branch, head).startswith(target + "-beta."))
            self.git("switch", "master")
            self.git("merge", "--no-ff", branch, "-m", "Reviewed infrastructure release")
            merge = self.git("rev-parse", "HEAD")
            self.plan(branch, dev, merge, success=False)
            self.assertEqual(self.plan(branch, head, merge), "v" + target)
            self.git("switch", "master")
            self.git("tag", "v" + target, head)
            self.plan(branch, head, merge, success=False)
            self.git("tag", "-d", "v" + target)
            self.git("switch", "master")
            self.git("tag", "v" + target, merge)
            self.assertEqual(self.plan(branch, head, merge), "v" + target)
            self.git("switch", "master")
        self.plan("feature/example", self.git("rev-parse", "HEAD"), success=False)

    def test_patch_release_cut_from_develop_after_stable_tag(self):
        self.git("tag", "v1.0.0", "master")
        head = self.commit("Clarify the deployment guide")
        branch = "release/1.0.1"
        self.git("switch", "-c", branch)
        self.assertRegex(self.plan(branch, head), r"^1\.0\.1-beta\.\d+$")
        self.git("switch", "master")
        self.git("merge", "--no-ff", branch, "-m", "Release documentation patch")
        self.assertEqual(self.plan(branch, head, self.git("rev-parse", "HEAD")), "v1.0.1")

    def test_squash_cannot_release(self):
        self.git("switch", "-c", "release/1.0.0")
        head = self.commit("Prepare release")
        self.git("switch", "master")
        squash = self.commit("Squash release changes")
        self.plan("release/1.0.0", head, squash, success=False)


if __name__ == "__main__":
    unittest.main()
