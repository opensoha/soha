import os
from pathlib import Path
import subprocess
import tempfile
import unittest


SCRIPT = Path(__file__).with_name("run-core-go-test-shard.sh").resolve()
MODULE = "github.com/opensoha/soha/"


class CoreGoTestShardTests(unittest.TestCase):
    def setUp(self):
        self.bin = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.log = self.bin / "go.log"
        stub = self.bin / "go"
        stub.write_text(r'''#!/usr/bin/env bash
printf '%s\n' "$*" >> "$GO_LOG"
case "$1" in
  list) printf '%s\n' "$GO_PACKAGES"; exit "${GO_LIST_STATUS:-0}" ;;
  test) exit "${GO_TEST_STATUS:-0}" ;;
  *) exit 99 ;;
esac
''')
        stub.chmod(0o755)

    def run_shard(self, *args, packages=(), **overrides):
        self.log.unlink(missing_ok=True)
        env = {
            **os.environ,
            "PATH": f"{self.bin}{os.pathsep}{os.environ['PATH']}",
            "GO_LOG": str(self.log),
            "GO_PACKAGES": "\n".join(MODULE + package for package in packages),
            **overrides,
        }
        result = subprocess.run(["bash", SCRIPT, *args], env=env, capture_output=True, text=True)
        calls = self.log.read_text().splitlines() if self.log.exists() else []
        return result.returncode, calls

    def test_both_modes_partition_all_discovered_packages(self):
        heavy_one = ("internal/networkproxyruntime", "internal/api/handlers")
        heavy_two = ("internal/application/identityprovider", "internal/application/aigateway")
        expected = (sorted((*heavy_one, "cmd/server", "internal/new-test-only")),
                    sorted((*heavy_two, "internal/bootstrap", "pkg/new-package")))
        discovered = [*reversed(expected[0]), *expected[1]]

        for mode, flag in (("test", ""), ("race", " -race")):
            for shard, partition in enumerate(expected, 1):
                with self.subTest(mode=mode, shard=shard):
                    ordered = discovered if shard == 1 else list(reversed(discovered))
                    code, calls = self.run_shard(mode, str(shard), packages=ordered)
                    self.assertEqual(code, 0)
                    self.assertEqual(calls, [f"list{flag} ./...",
                                             f"test{flag} " + " ".join(MODULE + name for name in partition)])

    def test_invalid_invocations_never_call_go(self):
        for args in ((), ("test",), ("test", "3"), ("invalid", "1"), ("test", "1", "extra")):
            with self.subTest(args=args):
                self.assertEqual(self.run_shard(*args), (2, []))

    def test_empty_or_failed_discovery_never_runs_tests(self):
        for packages in ((), ("cmd/server",)):
            with self.subTest(packages=packages):
                self.assertEqual(self.run_shard("test", "1", packages=packages), (1, ["list ./..."]))
        self.assertEqual(self.run_shard("race", "2", packages=("a", "b"), GO_LIST_STATUS="9"),
                         (9, ["list -race ./..."]))

    def test_preserves_go_test_failure(self):
        self.assertEqual(self.run_shard("race", "2", packages=("a", "b"), GO_TEST_STATUS="7"),
                         (7, ["list -race ./...", f"test -race {MODULE}b"]))
