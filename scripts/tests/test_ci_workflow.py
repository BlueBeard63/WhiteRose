import os
from pathlib import Path
import re
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
TRUST_CHECKOUT = 'git config --global --add safe.directory "$GITHUB_WORKSPACE"'


class ContainerCheckoutTests(unittest.TestCase):
    def test_container_jobs_trust_only_checkout_before_project_commands(self):
        workflow = (ROOT / ".github/workflows/ci.yml").read_text()
        jobs = dict(re.findall(r"(?ms)^  ([a-z][a-z0-9_-]*):\n(.*?)(?=^  [a-z][a-z0-9_-]*:\n|\Z)", workflow))
        containers = {name: body for name, body in jobs.items() if re.search(r"^    container:", body, re.M)}
        self.assertTrue({"compositor", "ui"} <= containers.keys())
        for name, body in containers.items():
            with self.subTest(job=name):
                checkout = body.index("- uses: actions/checkout@")
                trust = body.index("- run: " + TRUST_CHECKOUT)
                make = re.search(r"^      - run: make ", body, re.M)
                self.assertIsNotNone(make)
                self.assertLess(checkout, trust)
                self.assertLess(trust, make.start())
                self.assertEqual(body.count(TRUST_CHECKOUT), 1)
        self.assertNotRegex(workflow, r"""safe\.directory\s+['"]?\*""")

    def test_trust_command_does_not_modify_personal_git_configuration(self):
        with tempfile.TemporaryDirectory() as temp:
            config = Path(temp) / "gitconfig"
            checkout = Path(temp) / "mounted checkout"
            checkout.mkdir()
            env = {**os.environ, "GIT_CONFIG_GLOBAL": str(config), "GIT_CONFIG_NOSYSTEM": "1",
                   "GITHUB_WORKSPACE": str(checkout)}
            subprocess.run(["sh", "-c", TRUST_CHECKOUT], env=env, check=True, timeout=5)
            entries = subprocess.check_output(["git", "config", "--global", "--get-all", "safe.directory"],
                                              env=env, text=True, timeout=5).splitlines()
            self.assertEqual(entries, [str(checkout)])
