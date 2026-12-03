import importlib.util
import json
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory
import unittest

SCRIPT = Path(__file__).with_name("smoke-local-cli.py")
SPEC = importlib.util.spec_from_file_location("smoke_local_cli", SCRIPT)
smoke = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(smoke)


def completed(args, returncode=0, stdout="", stderr=""):
    return subprocess.CompletedProcess(args=args, returncode=returncode, stdout=stdout, stderr=stderr)


class SmokeLocalCliTests(unittest.TestCase):
    def setUp(self):
        self.tmp = TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name).resolve()
        (self.root / "bin").mkdir()
        (self.root / "bin/soha").write_text("server-binary")
        self.cli_bin = self.root / "local-bin/soha"
        self.cli_bin.parent.mkdir()
        self.cli_bin.write_text("cli-binary")
        self.head = "a" * 40

    def make_runner(self, overrides=None):
        overrides = overrides or {}

        def runner(args, timeout_seconds=15.0):
            key = " ".join(args[1:4])
            if args[:3] == ["git", "-C", str(self.root)]:
                return completed(args, 0, self.head + "\n")
            for pattern, response in overrides.items():
                if pattern in " ".join(args):
                    return response(args) if callable(response) else response
            if args[1:3] == ["version", "--json"]:
                return completed(args, 0, json.dumps({"version": "0.1.14", "commit": self.head}))
            if args[1:3] == ["profile", "show"]:
                return completed(args, 0, "profile: local\nserver: http://127.0.0.1:8080\n")
            if args[1] == "diagnose":
                return completed(args, 0, "ok\n")
            if args[1] == "capabilities":
                return completed(args, 0, "gateway.governance.status\nk8s.clusters.list\n")
            if "gateway.governance.status" in args:
                return completed(args, 0, '{"result":{"status":"ok"}}')
            if "gateway.relay.upstreams.list" in args:
                return completed(args, 0, '{"items":[{"id":"u1"}]}')
            if "gateway.relay.model_routes.list" in args:
                return completed(args, 0, '{"items":[{"id":"r1","enabled":true}]}')
            raise AssertionError(f"Unexpected command: {args} ({key})")

        return runner

    def test_rejects_core_server_binary_path(self):
        code, report = smoke.run_smoke(
            repo_root=self.root,
            soha_bin=str(self.root / "bin/soha"),
            profile="local",
            server="http://127.0.0.1:8080",
            timeout_flag="10s",
            check_ai=False,
            allow_commit_mismatch=False,
            readyz_fn=lambda *_: (True, "HTTP 200"),
            runner=self.make_runner(),
        )
        self.assertEqual(code, 1)
        self.assertEqual(report["reason"], "wrong_binary_server_not_cli")

    def test_reports_server_unreachable_before_cli_calls(self):
        code, report = smoke.run_smoke(
            repo_root=self.root,
            soha_bin=str(self.cli_bin),
            profile="local",
            server="http://127.0.0.1:8080",
            timeout_flag="10s",
            check_ai=False,
            allow_commit_mismatch=False,
            readyz_fn=lambda *_: (False, "Connection refused"),
            runner=self.make_runner(),
        )
        self.assertEqual(code, 1)
        self.assertEqual(report["reason"], "server_unreachable")
        self.assertIn("PostgreSQL", report["hint"])

    def test_detects_cli_commit_mismatch_with_install_hint(self):
        code, report = smoke.run_smoke(
            repo_root=self.root,
            soha_bin=str(self.cli_bin),
            profile="local",
            server="http://127.0.0.1:8080",
            timeout_flag="10s",
            check_ai=False,
            allow_commit_mismatch=False,
            readyz_fn=lambda *_: (True, "HTTP 200"),
            runner=self.make_runner(
                {"version --json": completed([], 0, json.dumps({"version": "0.1.14", "commit": "b" * 40}))}
            ),
        )
        self.assertEqual(code, 1)
        self.assertEqual(report["reason"], "cli_commit_mismatch")
        self.assertIn("install-local", report["hint"])

    def test_classifies_401_and_redacts_tokens(self):
        secret_err = (
            'HTTP 401 Unauthorized: Authorization: Bearer secret-tok-123456 '
            'SOHA_TOKEN=env-secret-999 {"accessToken":"raw-secret","serviceAccountToken":"sa-secret-777","pluginSecret":"plug-secret-888"}'
        )
        code, report = smoke.run_smoke(
            repo_root=self.root,
            soha_bin=str(self.cli_bin),
            profile="local",
            server="http://127.0.0.1:8080",
            timeout_flag="10s",
            check_ai=False,
            allow_commit_mismatch=False,
            readyz_fn=lambda *_: (True, "HTTP 200"),
            runner=self.make_runner({"diagnose": completed([], 1, "", secret_err)}),
        )
        self.assertEqual(code, 1)
        self.assertEqual(report["reason"], "auth_required")
        serialized = json.dumps(report)
        self.assertNotIn("secret-tok-123456", serialized)
        self.assertNotIn("env-secret-999", serialized)
        self.assertNotIn("raw-secret", serialized)
        self.assertNotIn("sa-secret-777", serialized)
        self.assertNotIn("plug-secret-888", serialized)
        self.assertIn("soha login", report["hint"])

    def test_fails_closed_when_repo_head_unavailable_and_handles_timeout(self):
        code, report = smoke.run_smoke(
            repo_root=self.root,
            soha_bin=str(self.cli_bin),
            profile="local",
            server="http://127.0.0.1:8080",
            timeout_flag="10s",
            check_ai=False,
            allow_commit_mismatch=False,
            readyz_fn=lambda *_: (True, "HTTP 200"),
            runner=lambda args, timeout_seconds=15.0: (
                completed(args, 128, "", "fatal: not a git repository")
                if args[:2] == ["git", "-C"]
                else self.make_runner()(args, timeout_seconds)
            ),
        )
        self.assertEqual(code, 1)
        self.assertEqual(report["reason"], "repo_head_unavailable")

        timed_out = smoke.run_cmd(["python3", "-c", "import time; time.sleep(2)"], timeout_seconds=0.05)
        self.assertEqual(timed_out.returncode, 124)
        self.assertIn("timed out", timed_out.stderr)

    def test_passes_baseline_and_enforces_optional_ai_route_readiness(self):
        code, report = smoke.run_smoke(
            repo_root=self.root,
            soha_bin=str(self.cli_bin),
            profile="local",
            server="http://127.0.0.1:8080",
            timeout_flag="10s",
            check_ai=True,
            allow_commit_mismatch=False,
            readyz_fn=lambda *_: (True, "HTTP 200"),
            runner=self.make_runner(),
        )
        self.assertEqual(code, 0)
        self.assertEqual(report["status"], "passed")
        self.assertEqual(report["capabilityCount"], 2)
        self.assertTrue(report["aiInferenceReady"])

        code_no_route, report_no_route = smoke.run_smoke(
            repo_root=self.root,
            soha_bin=str(self.cli_bin),
            profile="local",
            server="http://127.0.0.1:8080",
            timeout_flag="10s",
            check_ai=True,
            allow_commit_mismatch=False,
            readyz_fn=lambda *_: (True, "HTTP 200"),
            runner=self.make_runner(
                {"gateway.relay.model_routes.list": completed([], 0, '{"items":[{"id":"r1","enabled":false}]}')}
            ),
        )
        self.assertEqual(code_no_route, 1)
        self.assertEqual(report_no_route["reason"], "ai_inference_not_configured")


if __name__ == "__main__":
    unittest.main()
