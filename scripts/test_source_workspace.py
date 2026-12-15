import importlib.util
import json
import os
import shutil
import subprocess
from pathlib import Path
import tempfile
import unittest
import uuid
from unittest.mock import patch


spec = importlib.util.spec_from_file_location("source_workspace", Path(__file__).with_name("source-workspace.py"))
workspace = importlib.util.module_from_spec(spec)
spec.loader.exec_module(workspace)
run_go = workspace.run


class WebStageTest(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory(prefix="soha-stage-test-")
        self.addCleanup(self.directory.cleanup)
        self.base = Path(self.directory.name).resolve()
        self.root = self.base / "checkout"
        self.root.mkdir()
        self.source = self.root / "web/dist"
        self.destination = self.root / "internal/staticassets/web/dist"
        self.source.mkdir(parents=True)
        self.destination.mkdir(parents=True)
        (self.source / "index.html").write_text("same-source web")
        (self.source / ".vite").mkdir()
        (self.source / ".vite/manifest.json").write_text('{"index.html":{}}')
        (self.destination / "stale.txt").write_text("old generated output")
        self.protected = self.base / "protected.txt"
        self.protected.write_text("keep")
        for patcher in [patch.object(workspace, "ROOT", self.root),
                        patch.object(workspace, "check_workspace", return_value=None),
                        patch.object(workspace, "run", return_value="a" * 40)]:
            patcher.start()
            self.addCleanup(patcher.stop)

    def test_stages_all_bytes_and_removes_only_stale_generated_output(self):
        workspace.stage_web()
        self.assertFalse((self.destination / "stale.txt").exists())
        for relative in ["index.html", ".vite/manifest.json"]:
            self.assertEqual((self.source / relative).read_bytes(), (self.destination / relative).read_bytes())
        self.assertEqual(self.protected.read_text(), "keep")
        self.assertTrue((self.root / ".tmp/embedded-web.json").is_file())

    def test_rejects_source_symlink_before_touching_previous_artifact(self):
        (self.source / "external").symlink_to(self.protected)
        with self.assertRaisesRegex(ValueError, "symlinks"):
            workspace.stage_web()
        self.assertTrue((self.destination / "stale.txt").is_file())
        self.assertEqual(self.protected.read_text(), "keep")

    def test_rejects_output_redirection_without_touching_target(self):
        (self.destination / "stale.txt").unlink()
        self.destination.rmdir()
        self.destination.symlink_to(self.root / "web")
        with self.assertRaisesRegex(ValueError, "inside this checkout"):
            workspace.stage_web()
        self.assertEqual((self.source / "index.html").read_text(), "same-source web")

    def test_missing_entrypoint_preserves_previous_artifact(self):
        (self.source / "index.html").unlink()
        with self.assertRaisesRegex(ValueError, "index.html"):
            workspace.stage_web()
        self.assertTrue((self.destination / "stale.txt").exists())

    def test_receipt_directory_symlink_preserves_artifact_and_external_file(self):
        outside = self.base / "outside"
        outside.mkdir()
        protected = outside / "embedded-web.json"
        protected.write_text("keep")
        (self.root / ".tmp").symlink_to(outside)
        with self.assertRaisesRegex(ValueError, "receipt"):
            workspace.stage_web()
        self.assertEqual(protected.read_text(), "keep")
        self.assertTrue((self.destination / "stale.txt").exists())

    def test_receipt_file_symlink_preserves_artifact_and_external_file(self):
        (self.root / ".tmp").mkdir()
        (self.root / ".tmp/embedded-web.json").symlink_to(self.protected)
        with self.assertRaisesRegex(ValueError, "receipt"):
            workspace.stage_web()
        self.assertEqual(self.protected.read_text(), "keep")
        self.assertTrue((self.destination / "stale.txt").exists())

    def test_atomic_receipt_replacement_preserves_other_hardlink(self):
        (self.root / ".tmp").mkdir()
        (self.root / ".tmp/embedded-web.json").hardlink_to(self.protected)
        workspace.stage_web()
        self.assertEqual(self.protected.read_text(), "keep")


class GoSourceTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix="soha-go-source-")
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name).resolve()
        self.addCleanup(patch.stopall)
        patch.object(workspace, "ROOT", self.root).start()
        patch.object(workspace, "SDK", self.root / "contracts").start()
        self.modules = workspace.go_modules()
        for name, directory in self.modules:
            directory.mkdir(parents=True, exist_ok=True)
            (directory / "go.mod").write_text(f"module {name}\n\ngo 1.27.4\n")
            (directory / "go.sum").write_text("")
        self.versions = ["v0.0.0-20261113000000-" + uuid.uuid4().hex[:12] for _ in range(3)]
        for version, (_, directory) in zip(self.versions, [m for m in self.modules if m[1] != workspace.SDK]):
            with (directory / "go.mod").open("a") as stream:
                stream.write(f"require {workspace.SDK_MODULE} {version}\n")
        self.aliases = [{"Old": {"Path": workspace.SDK_MODULE, "Version": v},
                         "New": {"Path": "./contracts"}} for v in self.versions]
        (self.root / "go.work").write_text("go 1.27.4\n\nuse (\n .\n ./contracts\n ./cli\n ./agent\n)\n" +
            "".join(f"replace {workspace.SDK_MODULE} {v} => ./contracts\n" for v in self.versions))

    def fake_go(self, args, **kwargs):
        if args == ["go", "env", "GOWORK"]:
            return str(self.root / "go.work")
        if args[:4] == ["go", "work", "edit", "-json"]:
            return json.dumps({"Use": [{"DiskPath": str(directory)} for _, directory in self.modules], "Replace": self.aliases})
        if args[:4] == ["go", "mod", "edit", "-json"]:
            return run_go(args, **kwargs)
        if args[:2] == ["go", "run"]:
            return ""
        name = args[-1]
        directory = dict(self.modules)[name]
        return json.dumps({"Path": name, "Dir": str(directory), "Main": True})

    def test_exact_four_module_identity(self):
        with patch.object(workspace, "run", side_effect=self.fake_go):
            workspace.check_go()

    def test_import_boundary_guard_failure_is_not_ignored(self):
        def run(args, **kwargs):
            if args[:2] == ["go", "run"]:
                raise subprocess.CalledProcessError(1, args)
            return self.fake_go(args, **kwargs)
        with patch.object(workspace, "run", side_effect=run), self.assertRaises(subprocess.CalledProcessError):
            workspace.check_go()

    def test_missing_component_manifest_fails(self):
        (self.root / "cli/go.mod").unlink()
        with self.assertRaisesRegex(ValueError, "same-checkout"):
            workspace.check_go()

    def test_component_symlink_fails(self):
        shutil.rmtree(self.root / "agent")
        (self.root / "agent").symlink_to(self.root / "cli", target_is_directory=True)
        with self.assertRaisesRegex(ValueError, "confined"):
            workspace.check_go()

    def test_wrong_workspace_and_replacement_fail(self):
        for config in ({"Use": [{"DiskPath": str(self.root)}]},
                       {"Use": [{"DiskPath": str(d)} for _, d in self.modules], "Replace": [{"Old": "sdk"}]}):
            def run(args, **kwargs):
                return json.dumps(config) if args[1:3] == ["work", "edit"] else self.fake_go(args, **kwargs)
            with self.subTest(config=config), patch.object(workspace, "run", side_effect=run):
                with self.assertRaisesRegex(ValueError, "exactly"):
                    workspace.check_go()

    def test_each_module_rejects_non_sdk_replacements(self):
        for _, directory in self.modules:
            manifest = directory / "go.mod"
            before = manifest.read_text()
            for replacement in ("replace github.com/google/uuid v1.6.0 => /outside\n", "replace (\n)\n"):
                with self.subTest(module=directory, replacement=replacement):
                    manifest.write_text(before + replacement)
                    with self.assertRaisesRegex(ValueError, "must not contain replacements"):
                        workspace.check_go()
            manifest.write_text(before)

    def test_wrong_module_resolution_fails(self):
        def run(args, **kwargs):
            if args[-1] == "github.com/opensoha/soha/cli":
                return json.dumps({"Path": args[-1], "Dir": str(self.root / "cli"), "Main": False})
            return self.fake_go(args, **kwargs)
        with patch.object(workspace, "run", side_effect=run):
            with self.assertRaisesRegex(ValueError, "same-checkout source"):
                workspace.check_go()

    def test_sdk_aliases_reject_missing_extra_unversioned_foreign_and_redirects(self):
        cases = [[], self.aliases + [self.aliases[0]], self.aliases[:-1]]
        for section, key, value in [("Old", "Version", ""), ("Old", "Version", "v9.0.0"),
                                     ("Old", "Path", "example.invalid/foreign"),
                                     ("New", "Path", "../contracts"), ("New", "Path", str(workspace.SDK)),
                                     ("New", "Version", "v1.0.0")]:
            aliases = json.loads(json.dumps(self.aliases))
            aliases[0][section][key] = value
            cases.append(aliases)
        for aliases in cases:
            with self.subTest(aliases=aliases), self.assertRaisesRegex(ValueError, "exactly"):
                workspace.validate_sdk_aliases({"Replace": aliases}, set(self.versions))

    def test_sdk_alias_versions_come_only_from_require_declarations(self):
        manifest = self.root / "cli/go.mod"
        manifest.write_text(f"module github.com/opensoha/soha/cli\nrequire (\n {workspace.SDK_MODULE} {self.versions[1]} // SDK\n)\n"
                            f"exclude {workspace.SDK_MODULE} v0.9.0\n")
        with patch.object(workspace, "run", side_effect=self.fake_go):
            workspace.check_go()
        with manifest.open("a") as stream:
            stream.write(f"require {workspace.SDK_MODULE} {self.versions[1]}\n")
        with patch.object(workspace, "run", side_effect=self.fake_go), self.assertRaisesRegex(ValueError, "exactly one"):
            workspace.check_go()

    def check_offline(self):
        with patch.dict(os.environ, {"GOWORK": str(self.root / "go.work"),
                                     "GOTOOLCHAIN": "local", "GOPROXY": "off", "GOSUMDB": "off"}):
            workspace.check_go()

    def test_go_legal_require_variants_keep_the_same_sdk_aliases(self):
        manifest = self.root / "agent/go.mod"
        original = manifest.read_text()
        dependency = f"{workspace.SDK_MODULE} {self.versions[2]}"
        for declaration in (f"require\t(\n {dependency} // indirect\n)",
                            f"require  (\n {dependency}\n)",
                            f'require "{workspace.SDK_MODULE}" {self.versions[2]}',
                            f'require {workspace.SDK_MODULE} "{self.versions[2]}"'):
            with self.subTest(declaration=declaration):
                manifest.write_text(original.replace(f"require {dependency}", declaration))
                original_bytes = manifest.read_bytes()
                self.check_offline()
                self.assertEqual(manifest.read_bytes(), original_bytes)

    def test_go_rejects_unknown_manifest_directives(self):
        for relative in ("agent/go.mod", "go.work"):
            manifest = self.root / relative
            original = manifest.read_text()
            with self.subTest(relative=relative):
                manifest.write_text(original + "typoDirective unexpected\n")
                with self.assertRaises(subprocess.CalledProcessError):
                    self.check_offline()
            manifest.write_text(original)

    def test_sdk_pin_must_match_before_go_normalizes_the_version(self):
        manifest = self.root / "agent/go.mod"
        original = manifest.read_text()
        work = self.root / "go.work"
        work.write_text(work.read_text().replace(self.versions[2], "v0.2.0"))
        for pin in ("v0.2", "v0.2.0+custom"):
            with self.subTest(pin=pin):
                manifest.write_text(original.replace(self.versions[2], pin))
                with self.assertRaisesRegex(ValueError, "exact SDK version"):
                    self.check_offline()

    def test_workspace_use_is_compared_by_directory(self):
        work = self.root / "go.work"
        work.write_text(work.read_text().replace("./agent", "agent"))
        self.check_offline()

    def test_unpublished_sdk_graph_with_external_dependency_builds_from_source_workspace(self):
        sdk = self.root / "contracts/unpublished"
        sdk.mkdir()
        (sdk / "value.go").write_text('package unpublished\nimport "github.com/google/uuid"\nvar Value = uuid.Nil.String()\n')
        sums = "".join(line + "\n" for line in (Path(spec.origin).parents[1] / "go.sum").read_text().splitlines()
                       if line.startswith("github.com/google/uuid v1.6.0 ") or line.startswith("github.com/google/uuid v1.6.0/go.mod "))
        self.assertEqual(len(sums.splitlines()), 2)
        for _, directory in self.modules:
            with (directory / "go.mod").open("a") as stream:
                stream.write("require github.com/google/uuid v1.6.0\n")
            (directory / "go.sum").write_text(sums)
            if directory != workspace.SDK:
                (directory / "source.go").write_text('package source\nimport "github.com/opensoha/soha/contracts/unpublished"\nvar Value = unpublished.Value\n')
        def assert_go(arguments, directory, environment):
            result = subprocess.run(["go", *arguments], cwd=directory, env=environment, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, f"go {arguments!r}:\n{result.stdout}\n{result.stderr}")

        online = {**os.environ, "GOWORK": str(self.root / "go.work"), "GOTOOLCHAIN": "local"}
        # Package compilation need not cache .info; offline module graph commands require it.
        assert_go(["mod", "download", "github.com/google/uuid@v1.6.0"], self.root, online)
        env = {**online, "GOPROXY": "off", "GOSUMDB": "off"}
        manifests = {p: p.read_bytes() for p in self.root.rglob("go.mod")}
        with patch.dict(os.environ, env):
            workspace.check_go()
            for _, directory in self.modules:
                assert_go(["test", "./..."], directory, env)
            for args in (["list", "-m", "all"], ["mod", "download"], ["mod", "download", "all"]):
                assert_go(args, self.root, env)
            standalone = subprocess.run(["go", "test", "./..."], cwd=self.root, env={**env, "GOWORK": "off"}, capture_output=True)
            self.assertNotEqual(standalone.returncode, 0)
        self.assertEqual(manifests, {p: p.read_bytes() for p in manifests})


class PnpmSourceTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix="soha-pnpm-source-")
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name).resolve()
        real_run = workspace.run
        for patcher in [
            patch.object(workspace, "ROOT", self.root),
            patch.object(workspace, "SDK", self.root / "contracts"),
            patch.object(workspace, "run", side_effect=lambda args: real_run(args, cwd=self.root)),
        ]:
            patcher.start()
            self.addCleanup(patcher.stop)
        self.parts = {"contracts": "@opensoha/contracts", "web": "soha-web", "connectors": "@opensoha/connectors",
                      "cli/npm/cli": "@opensoha/cli", "plugin-sdk/ui": "@opensoha/plugin-ui-sdk",
                      "packages/chat-ui": "@opensoha/chat-ui"}
        self.write_package(".", name="soha-source-workspace", private=True, packageManager="pnpm@10.33.2")
        self.write_package("contracts", name=self.parts["contracts"], exports={"./gen/ts/sohaapi": "./index.js"})
        self.write_package("web", name=self.parts["web"], dependencies={"@opensoha/contracts": "workspace:*"})
        for part, name in self.parts.items():
            if part not in ("contracts", "web"):
                self.write_package(part, name=name)
        (workspace.SDK / "index.js").write_text("")
        self.link = self.root / "web/node_modules/@opensoha/contracts"
        self.link.parent.mkdir(parents=True)
        self.link.symlink_to(workspace.SDK, target_is_directory=True)
        self.config = self.root / "pnpm-workspace.yaml"
        self.config.write_text("packages:\n" + "".join(f"  - {part}\n" for part in self.parts))
        self.lock = self.root / "pnpm-lock.yaml"
        self.lock.write_text(
            "lockfileVersion: '9.0'\nimporters:\n  .: {}\n"
            + "".join(f"  {part}: {{}}\n" for part in self.parts if part != "web")
            + "  web:\n    dependencies:\n      '@opensoha/contracts':\n"
              "        specifier: workspace:*\n        version: link:../contracts\n"
        )

    def write_package(self, part, **manifest):
        directory = self.root / part
        directory.mkdir(parents=True, exist_ok=True)
        (directory / "package.json").write_text(json.dumps({"version": "1.0.0", **manifest}))

    def test_root_workspaces_and_separate_dsh_lock(self):
        dsh = self.root / "agent/runtimes/dsh"
        dsh.mkdir(parents=True)
        (dsh / "package-lock.json").write_text("{}")
        workspace.check_workspace()

    def test_changed_workspace_members_fail(self):
        self.write_package("agent/runtimes/dsh", name="agent-dsh")
        original = self.config.read_text()
        for bad_config in (original + "  - agent/runtimes/dsh\n",
                           original.replace("  - connectors\n", "")):
            with self.subTest(bad_config=bad_config):
                self.config.write_text(bad_config)
                with self.assertRaisesRegex(ValueError, "exactly the six"):
                    workspace.check_workspace()

    def test_other_install_lock_fails(self):
        for relative in ("package-lock.json", "connectors/package-lock.json", "web/pnpm-lock.yaml"):
            with self.subTest(relative=relative):
                other_lock = self.root / relative
                other_lock.write_text("{}")
                with self.assertRaisesRegex(ValueError, "only the root"):
                    workspace.check_workspace()
                other_lock.unlink()

    def test_locked_sdk_redirect_fails(self):
        self.lock.write_text(self.lock.read_text().replace("link:../contracts", "link:../connectors"))
        with self.assertRaisesRegex(ValueError, "lockfile must link"):
            workspace.check_workspace()

    def test_missing_web_sdk_link_fails_even_with_root_link(self):
        self.link.unlink()
        root_link = self.root / "node_modules/@opensoha/contracts"
        root_link.parent.mkdir(parents=True)
        root_link.symlink_to(workspace.SDK, target_is_directory=True)
        with self.assertRaisesRegex(ValueError, "same-checkout"):
            workspace.check_workspace()

    def test_installed_sdk_redirect_fails(self):
        self.link.unlink()
        self.link.symlink_to(self.root / "web", target_is_directory=True)
        with self.assertRaisesRegex(ValueError, "same-checkout"):
            workspace.check_workspace()

    def test_sdk_export_redirect_fails(self):
        entry = workspace.SDK / "index.js"
        entry.unlink()
        outside_sdk = self.root / "web/index.js"
        outside_sdk.write_text("")
        entry.symlink_to(outside_sdk)
        with self.assertRaisesRegex(ValueError, "outside same-checkout"):
            workspace.check_workspace()


if __name__ == "__main__":
    unittest.main()
