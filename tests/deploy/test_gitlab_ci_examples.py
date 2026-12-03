from pathlib import Path
import unittest


EXAMPLES = Path(__file__).resolve().parents[2] / "examples" / "ci-demo"


class GitLabCIExamplesTest(unittest.TestCase):
    def test_gate_is_downloaded_instead_of_built_or_shared(self):
        for name in (".gitlab-ci.changeguard.yml", ".gitlab-ci.joint-release.yml"):
            with self.subTest(example=name):
                config = (EXAMPLES / name).read_text(encoding="utf-8")
                self.assertNotRegex(config, r"\bgo\s+build\b|\bgolang\b|(?:cmd|bin)/changeguard-gate")
                self.assertNotRegex(config, r"\bbuild_(?:gate|changeguard_gate)\b|(?m:^\s*dependencies:)")
                self.assertIn('gate_dir="$(mktemp -d)"', config)
                self.assertIn('bash examples/ci-demo/download-changeguard-gate.sh v5.1.0 "$gate_dir"', config)

    def test_joint_release_still_consumes_as_the_deploying_gitlab_jobs(self):
        config = (EXAMPLES / ".gitlab-ci.joint-release.yml").read_text(encoding="utf-8")
        for job, step in (("migrate_orders", "migration"), ("deploy_orders", "application")):
            with self.subTest(job=job):
                self.assertIn(f"\n{job}:\n", config)
                self.assertIn(f"examples/ci-demo/.changeguard.{step}.json", config)
        self.assertEqual(config.count('"$gate_dir/changeguard-gate" consume -gitlab-job '), 2)
