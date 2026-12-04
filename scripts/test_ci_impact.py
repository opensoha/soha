import importlib.util
import json
import os
from pathlib import Path
import re
import subprocess
from tempfile import TemporaryDirectory
import unittest

spec = importlib.util.spec_from_file_location("ci_impact", Path(__file__).with_name("ci-impact.py"))
impact = importlib.util.module_from_spec(spec)
spec.loader.exec_module(impact)


class ImpactTests(unittest.TestCase):
    def assert_selection(self, data, selected):
        self.assertEqual(impact.select(data), {job: job in selected for job in impact.JOBS})

    def test_all_eight_required_job_identities_are_explicit(self):
        self.assertEqual(impact.JOBS, ("core", "web", "contracts", "cli", "agent", "connectors", "skills", "deletion"))

    def test_first_import_baseline_requires_exact_reviewed_tree_and_ancestry(self):
        with TemporaryDirectory(prefix="soha-web-import-base-") as directory:
            root = Path(directory)
            def git(*args, data=None):
                return subprocess.check_output(["git", "-C", directory, *args], input=data, text=True).strip()
            git("init", "--quiet", "-b", "main")
            git("config", "user.name", "Test")
            git("config", "user.email", "test@example.invalid")
            (root / "README.md").write_text("Core")
            git("add", ".")
            git("commit", "--quiet", "-m", "Core baseline")
            core = git("rev-parse", "HEAD")
            git("checkout", "--quiet", "--orphan", "raw-web")
            git("rm", "--quiet", "-rf", ".")
            (root / "package.json").write_text('{"name":"soha-web"}')
            (root / "existing-debt.ts").write_text("reviewed existing debt")
            git("add", ".")
            git("commit", "--quiet", "-m", "Reviewed Web")
            web = git("rev-parse", "HEAD")
            git("checkout", "--quiet", "main")
            git("read-tree", "--prefix=web/", "-u", web)
            imported = git("commit-tree", git("write-tree"), "-p", core, "-p", web, data="Import Web\n")
            git("update-ref", "HEAD", imported, core)
            manifest = root / "contracts/compat/consumer-revisions.json"
            manifest.parent.mkdir(parents=True)
            manifest.write_text(json.dumps({"soha-web": web}))
            git("add", ".")
            git("commit", "--quiet", "-m", "Source workspace")
            workspace = git("rev-parse", "HEAD")
            merge = git("commit-tree", git("rev-parse", "HEAD^{tree}"), "-p", core, "-p", workspace, data="PR merge\n")
            git("update-ref", "HEAD", merge, workspace)
            self.assertEqual(impact.web_baseline(core, root), imported)
            self.assertEqual(impact.web_baseline(imported, root), imported)
            with self.assertRaises(ValueError):
                impact.web_baseline("main", root)
            manifest.write_text(json.dumps({"soha-web": core}))
            with self.assertRaisesRegex(ValueError, "differs"):
                impact.web_baseline(core, root)

    def test_cli_reads_actual_git_rename_and_delete_and_falls_back_on_bad_event(self):
        with TemporaryDirectory(prefix="soha-ci-impact-") as directory:
            root = Path(directory)
            def git(*args):
                return subprocess.check_output(["git", "-C", directory, *args], text=True).strip()
            git("init", "--quiet")
            git("config", "user.name", "Test")
            git("config", "user.email", "test@example.invalid")
            (root / "contracts").mkdir()
            (root / "contracts/old.json").write_text("old")
            (root / "contracts/deleted.json").write_text("delete")
            git("add", ".")
            git("commit", "--quiet", "-m", "base")
            base = git("rev-parse", "HEAD")
            (root / "contracts/old.json").rename(root / "renamed.md")
            (root / "contracts/deleted.json").unlink()
            git("add", "-A")
            git("commit", "--quiet", "-m", "rename and delete")
            event = root / "event.json"
            event.write_text(json.dumps({"before": base}))
            output = root / "output"
            env = {**os.environ, "GITHUB_EVENT_PATH": str(event), "GITHUB_EVENT_NAME": "push", "GITHUB_SHA": git("rev-parse", "HEAD"), "GITHUB_OUTPUT": str(output)}
            for data in [json.dumps({"before": base}), "broken json"]:
                event.write_text(data)
                output.write_text("")
                result = subprocess.run([os.sys.executable, str(Path(impact.__file__).resolve()), "route"], cwd=root, env=env, capture_output=True, text=True)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(output.read_text().splitlines(), [f"{job}=true" for job in impact.JOBS])

    def test_component_and_documentation_paths(self):
        self.assertFalse(any(impact.select(b"M\0docs/guide.md\0").values()))
        self.assert_selection(b"M\0web/src/example.test.ts\0", {"core", "web"})
        self.assert_selection(b"M\0internal/example_test.go\0", {"core", "deletion"})

    def test_generated_cli_document_always_selects_existing_cli_gate(self):
        for status in ("A", "M", "D", "T"):
            with self.subTest(status=status):
                self.assert_selection(f"{status}\0cli/docs/commands.md\0".encode(), {"cli"})
        for status in ("R100", "C100"):
            for old, new in (("cli/docs/commands.md", "cli/docs/old.md"),
                             ("docs/old.md", "cli/docs/commands.md")):
                with self.subTest(status=status, old=old, new=new):
                    self.assert_selection(f"{status}\0{old}\0{new}\0".encode(), {"cli"})
        self.assert_selection(b"M\0cli/docs/usage.md\0M\0cli/docs/commands.md\0", {"cli"})

    def test_reviewed_guidance_only_uses_route_local_validation(self):
        for path in impact.GUIDANCE_PATHS:
            for status in ("A", "M", "D"):
                with self.subTest(path=path, status=status):
                    self.assert_selection(f"{status}\0{path}\0".encode(), set())
        guide = b"M\0.agents/skills/soha-frontend/SKILL.md\0"
        self.assert_selection(guide + b"M\0web/src/example.tsx\0", {"core", "web"})
        self.assert_selection(guide + b"M\0cli/docs/commands.md\0", {"cli"})
        self.assert_selection(guide + b"M\0skills/skills/example/SKILL.md\0", {"skills", "cli", "agent"})

    def test_unknown_development_paths_and_executables_keep_full_validation(self):
        for path in (".agents/skills/new/SKILL.md", ".agents/skills/soha-cli/references/new.md",
                     ".agents/skills/soha-cli/check.py", ".agents/skills/soha-security/scripts/ocr.py",
                     ".agents/skills/soha-cli/.hidden", "web/.agents/skills/new/SKILL.md"):
            with self.subTest(path=path):
                self.assertTrue(all(impact.select(f"M\0{path}\0".encode()).values()))

    def test_guidance_renames_union_both_classifications(self):
        for status in ("R100", "C100"):
            for old, new in ((".agents/skills/soha-cli/SKILL.md", "cli/internal/rules.md"),
                             ("cli/internal/rules.md", ".agents/skills/soha-cli/SKILL.md")):
                with self.subTest(status=status, old=old, new=new):
                    self.assert_selection(f"{status}\0{old}\0{new}\0".encode(), {"cli"})
            for old, new in (("AGENTS.md", "unknown.md"), ("unknown.md", "AGENTS.md"),
                             (".agents/skills/soha-cli/SKILL.md", ".agents/skills/new/SKILL.md")):
                with self.subTest(status=status, old=old, new=new):
                    self.assertTrue(all(impact.select(f"{status}\0{old}\0{new}\0".encode()).values()))

    def test_new_component_source_tests_fixtures_and_generated_paths(self):
        examples = {
            "cli": ["cli/cmd/soha/main.go", "cli/internal/fixture_test.go", "cli/testdata/prompt.md", "cli/npm/cli/bin/soha.js"],
            "agent": ["agent/cmd/agent/main.go", "agent/runtimes/dsh/service.test.mjs", "agent/testdata/prompt.md", "agent/generated/types.go"],
            "connectors": ["connectors/src/index.ts", "connectors/test/example.test.ts", "connectors/fixtures/example.json", "connectors/dist/index.js"],
        }
        for job, paths in examples.items():
            for path in paths:
                for status in ("A", "M", "D"):
                    with self.subTest(path=path, status=status):
                        self.assert_selection(f"{status}\0{path}\0".encode(), {job})

    def test_skills_markdown_assets_and_catalogs_select_real_consumers(self):
        for path in ["skills/skills/example/SKILL.md", "skills/agent-skills/soha/SKILL.md",
                     "skills/agent-skills/soha/agents/openai.yaml", "skills/mcp-presets/default.json",
                     "skills/agent-profiles/default.json", "skills/catalog/README.md",
                     "skills/schemas/skill.schema.json", "skills/tools/validate_assets.py"]:
            for status in ("A", "M", "D"):
                with self.subTest(path=path, status=status):
                    self.assert_selection(f"{status}\0{path}\0".encode(), {"skills", "cli", "agent"})

    def test_shared_tooling_manifests_locks_and_patches_select_every_gate(self):
        for path in ["go.mod", "go.sum", "go.work", "go.work.sum", "cli/go.mod", "cli/go.sum",
                     "agent/go.mod", "agent/go.sum", "contracts/go.mod", "package.json", "package-lock.json",
                     "contracts/package.json", "web/package.json", "connectors/package.json", "cli/npm/cli/package.json",
                     "connectors/package-lock.json", "cli/npm/cli/package-lock.json", "agent/unexpected/package-lock.json",
                     "agent/npm-shrinkwrap.json", "scripts/source-workspace.py", "Makefile", ".prettierignore",
                     ".prettierrc.json", "pnpm-lock.yaml", "pnpm-workspace.yaml",
                     "web/scripts/patches/zod-4.6.7.patch", "web/scripts/dependency-patches.json",
                     "web/scripts/apply-dependency-patches.mjs"]:
            for status in ("M", "D"):
                with self.subTest(path=path, status=status):
                    self.assertTrue(all(impact.select(f"{status}\0{path}\0".encode()).values()))

    def test_independent_dsh_runtime_lock_and_manifest_select_only_agent(self):
        for path in ("agent/runtimes/dsh/package.json", "agent/runtimes/dsh/package-lock.json"):
            for status in ("A", "M", "D"):
                with self.subTest(path=path, status=status):
                    self.assert_selection(f"{status}\0{path}\0".encode(), {"agent"})

    def test_documentation_exceptions_do_not_hide_runtime_markdown_or_unknown_paths(self):
        for path in ["README.md", "docs/design.md", "web/docs/testing.md", "cli/docs/usage.md",
                     "agent/docs/usage.md", "connectors/docs/usage.md", "skills/docs/usage.md", "skills/README.md"]:
            with self.subTest(path=path):
                self.assert_selection(f"M\0{path}\0".encode(), set())
        self.assert_selection(b"D\0cli/README.md\0", {"cli"})
        self.assert_selection(b"D\0skills/README.md\0", {"skills", "cli", "agent"})
        for path in ["new-tool.conf", "unknown/docs/guide.md", "unknown.md", "docs/runtime.py", ".prettierrc"]:
            with self.subTest(path=path):
                self.assertTrue(all(impact.select(f"M\0{path}\0".encode()).values()))

    def test_all_imported_workflow_paths_remain_shared_inputs(self):
        for component in ("cli", "agent", "connectors", "skills", "web"):
            for status in ("M", "D"):
                self.assertTrue(all(impact.select(f"{status}\0{component}/.github/workflows/ci.yml\0".encode()).values()))

    def test_rename_and_copy_union_both_component_paths(self):
        for status in ("R100", "C100"):
            self.assert_selection(f"{status}\0cli/src/old.go\0agent/src/new.go\0".encode(), {"cli", "agent"})
            self.assert_selection(f"{status}\0skills/skills/old/SKILL.md\0docs/old.md\0".encode(), {"skills", "cli", "agent"})
            self.assertTrue(all(impact.select(f"{status}\0agent/runtimes/dsh/package-lock.json\0package-lock.json\0".encode()).values()))

    def test_rename_delete_shared_generated_and_unknown(self):
        for diff in [b"R100\0contracts/gen/sdk.ts\0docs/sdk.md\0", b"D\0contracts/fixtures/a.json\0", b"M\0package-lock.json\0", b"M\0web/.github/workflows/ci.yml\0", b"M\0new-tool.conf\0", b"M\0.github/workflows/ci.yml\0"]:
            with self.subTest(diff=diff):
                self.assertTrue(all(impact.select(diff).values()))
        self.assertTrue(impact.select(b"R100\0web/src/a.ts\0docs/a.md\0")["web"])
        self.assertTrue(impact.select(b"D\0internal/old.go\0")["core"])

    def test_malformed_diff_fails_closed(self):
        for diff in [b"M\0a", b"R100\0a\0", b"WHAT\0a\0", b"M\0../a\0", b"M\0\xff\0"]:
            self.assertTrue(all(impact.select(diff).values()))

    def test_required_results_cannot_be_hidden(self):
        needs = {job: {"result": "success"} for job in impact.JOBS}
        needs["route"] = {"result": "success", "outputs": dict.fromkeys(impact.JOBS, "true")}
        impact.check_summary(needs)
        for job in impact.JOBS:
            for state in ["skipped", "cancelled", "failure", None]:
                broken = {**needs, job: {"result": state}}
                with self.subTest(job=job, state=state), self.assertRaises(ValueError):
                    impact.check_summary(broken)
            with self.subTest(missing=job), self.assertRaises(ValueError):
                impact.check_summary({key: value for key, value in needs.items() if key != job})
        for broken in [{**needs, "route": {"result": "failure"}}, {**needs, "route": {"result": "success", "outputs": {}}}, {key: value for key, value in needs.items() if key != "web"}]:
            with self.assertRaises(ValueError):
                impact.check_summary(broken)
        needs["route"]["outputs"]["web"] = "false"
        needs["web"]["result"] = "skipped"
        impact.check_summary(needs)
        needs["web"]["result"] = "cancelled"
        with self.assertRaises(ValueError):
            impact.check_summary(needs)

    def test_invalid_route_and_job_shapes_fail_closed_for_each_job(self):
        for value in (None, [], True):
            with self.assertRaises(ValueError):
                impact.check_summary(value)
        needs = {job: {"result": "success"} for job in impact.JOBS}
        for route in (None, [], {"result": "cancelled"}, {"result": "success", "outputs": []}):
            with self.subTest(route=route), self.assertRaises(ValueError):
                impact.check_summary({**needs, "route": route})
        for job in impact.JOBS:
            for invalid in (None, True, "TRUE", "", [], {}):
                outputs = dict.fromkeys(impact.JOBS, "true")
                outputs[job] = invalid
                with self.subTest(job=job, invalid=invalid), self.assertRaises(ValueError):
                    impact.check_summary({**needs, "route": {"result": "success", "outputs": outputs}})
            outputs = dict.fromkeys(impact.JOBS, "true")
            del outputs[job]
            with self.assertRaises(ValueError):
                impact.check_summary({**needs, "route": {"result": "success", "outputs": outputs}})
            for entry in (None, [], "success"):
                with self.assertRaises(ValueError):
                    impact.check_summary({**needs, job: entry, "route": {"result": "success", "outputs": dict.fromkeys(impact.JOBS, "true")}})

    def test_only_explicitly_unselected_success_or_skip_can_pass(self):
        for job in impact.JOBS:
            outputs = dict.fromkeys(impact.JOBS, "true")
            outputs[job] = "false"
            if job == "core":
                outputs.update(contracts="false", web="false")
            for state in ("success", "skipped", "cancelled", "failure", None):
                needs = {name: {"result": "success"} for name in impact.JOBS}
                needs.update(route={"result": "success", "outputs": outputs})
                needs[job] = {"result": state}
                if state in ("success", "skipped"):
                    impact.check_summary(needs)
                else:
                    with self.assertRaises(ValueError):
                        impact.check_summary(needs)

    def test_summary_cli_rejects_selected_cancelled_omitted_and_skipped_jobs(self):
        root = Path(impact.__file__).resolve().parents[1]
        needs = {"route": {"result": "success", "outputs": dict.fromkeys(impact.JOBS, "true")}}
        needs.update({job: {"result": "success"} for job in impact.JOBS})

        def summary(data):
            return subprocess.run(
                ["python3", "scripts/ci-impact.py", "summary"],
                cwd=root,
                env={**os.environ, "CI_NEEDS": json.dumps(data)},
                capture_output=True,
                text=True,
            )

        clean = summary(needs)
        self.assertEqual(clean.returncode, 0, clean.stderr)
        self.assertEqual(clean.stdout, "All required component gates succeeded\n")
        cases = [
            ("cancelled", {**needs, "core": {"result": "cancelled"}}, "core: required=true, result='cancelled'"),
            ("core failed", {**needs, "core": {"result": "failure"}}, "core: required=true, result='failure'"),
            ("core not routed", {**needs, "core": {"result": "skipped"}, "route": {
                "result": "success", "outputs": {**needs["route"]["outputs"], "core": "false"},
            }}, "Contracts CI requires the same-source Core gate"),
            ("Web without Core", {**needs, "core": {"result": "skipped"}, "route": {
                "result": "success", "outputs": {**needs["route"]["outputs"], "core": "false", "contracts": "false"},
            }}, "Web CI requires the same-source Core gate"),
            ("omitted", {key: value for key, value in needs.items() if key != "web"}, "web: required=true, result=None"),
            ("skipped", {**needs, "cli": {"result": "skipped"}}, "cli: required=true, result='skipped'"),
        ]
        for name, broken, diagnostic in cases:
            with self.subTest(name=name):
                result = summary(broken)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn(diagnostic, result.stderr)
                self.assertNotIn("All required component gates succeeded", result.stdout)


class WorkflowWiringTests(unittest.TestCase):
    directory = Path(__file__).resolve().parents[1] / ".github/workflows"

    def workflow(self, component):
        return (self.directory / f"{component}-ci.yml").read_text()

    def job_blocks(self, workflow):
        workflow = workflow.split("\njobs:\n", 1)[1]
        matches = list(re.finditer(r"^  ([a-z][a-z-]*):\n", workflow, re.M))
        return {item[1]: workflow[item.end():matches[i + 1].start() if i + 1 < len(matches) else len(workflow)]
                for i, item in enumerate(matches)}

    def assert_shard_matrix(self, block, count):
        strategy = block.split("    strategy:\n", 1)[1].split("    steps:\n", 1)[0]
        shards = ", ".join(map(str, range(1, count + 1)))
        self.assertEqual(strategy, f"      fail-fast: false\n      matrix:\n        shard: [{shards}]\n")

    def test_root_routes_and_summarizes_exactly_the_same_eight_jobs(self):
        blocks = self.job_blocks((self.directory / "ci.yml").read_text())
        self.assertEqual(set(blocks), {"route", "summary", *impact.JOBS})
        outputs = blocks["route"].split("    outputs:\n", 1)[1].split("    steps:", 1)[0]
        self.assertEqual(re.findall(r"^      ([a-z]+):", outputs, re.M), list(impact.JOBS))
        for job in impact.JOBS:
            self.assertIn("needs: route", blocks[job])
            self.assertIn(f"needs.route.outputs.{job} == 'true'", blocks[job])
            filename = "deletion-integration" if job == "deletion" else f"{job}-ci"
            self.assertIn(f"uses: ./.github/workflows/{filename}.yml", blocks[job])
        summary = blocks["summary"]
        self.assertIn("if: always()", summary)
        names = re.search(r"needs: \[([^\]]+)\]", summary)[1]
        self.assertEqual([name.strip() for name in names.split(",")], ["route", *impact.JOBS])
        self.assertIn("CI_NEEDS: ${{ toJSON(needs) }}", summary)
        self.assertIn("python3 scripts/ci-impact.py summary", summary)
        route = blocks["route"]
        self.assertIn("python3 -m unittest discover -v -s scripts -p 'test_ci_impact.py'", route)
        self.assertIn("python3 -m unittest discover -s scripts -p 'test_check_dev_guidance.py'", route)
        self.assertIn("run: python3 scripts/check_dev_guidance.py", route)
        self.assertNotIn("continue-on-error", route)
        self.assertLess(route.index("run: python3 scripts/check_dev_guidance.py"), route.index("id: impact"))

    def test_core_runs_independently_sharded_go_and_original_gates(self):
        workflow = self.workflow("core")
        jobs = self.job_blocks(workflow)
        self.assertEqual(set(jobs), {"verify", "binaries", "test", "race", "native-proxy", "images"})
        self.assertIn("\nenv:\n  GOWORK: ${{ github.workspace }}/go.work\n", workflow)
        self.assertIn("&setup-go\n        uses: actions/setup-go@v6", jobs["verify"])
        self.assertIn('go-version: "1.27.4"', jobs["verify"])
        for name in ("binaries", "test", "race", "native-proxy"):
            self.assertIn("- *setup-go", jobs[name])
        for path in ("go.sum", "contracts/go.sum", "cli/go.sum", "agent/go.sum"):
            self.assertIn(f"            {path}\n", jobs["verify"])
        for script in ("source_workspace", "remote_source", "release_dependency", "release_control", "publish_release_assets",
                       "package_native", "proxy_test_engines", "proxy_native_tests", "go_test_evidence", "core_go_test_shard"):
            self.assertIn(f"python3 -m unittest discover -s scripts -p 'test_{script}.py'", jobs["verify"])
        gates = {
            "verify": ("Record same-commit source combination", "check-module-boundaries.go",
                       "source-workspace.py check-go", "source-workspace.py tidy", "go mod verify",
                       "Embedded artifact ownership counterexamples",
                       "go vet ./...", "make complexity-check", "govulncheck@v1.8.0",
                       "prepare-pr-lint-patch.sh", "check-pr-go-format.sh", "golangci-lint-action@v9",
                       "--new-from-patch="),
            "binaries": ("cache: pnpm", "cache-dependency-path: pnpm-lock.yaml", "pnpm install --frozen-lockfile", "pnpm run build:web",
                       "go build -tags embedassets", "go build -o /tmp/network-control", "go build -o /tmp/ingest"),
            "test": ('bash scripts/run-core-go-test-shard.sh test "$SHARD"',),
            "race": ('bash scripts/run-core-go-test-shard.sh race "$SHARD"',),
            "native-proxy": ("run-proxy-native-tests.py --sdk-mode source",
                             "name: Save native proxy evidence\n        if: always()",
                             "name: core-native-proxy-source-${{ github.run_attempt }}", "proxy-native-source*"),
            "images": ("generate-eap-test-pki_test.sh", "eapol-test_test.sh", "--profile network-test config --quiet",
                       "--profile dsh --profile hindsight config --quiet", "Docker build",
                       "Verify container storage permissions", "docker run --rm --entrypoint sh"),
        }
        for name, block in jobs.items():
            with self.subTest(job=name):
                self.assertNotRegex(block, r"(?m)^    (needs|if):")
                self.assertNotIn("continue-on-error:", block)
                self.assertIn("persist-credentials: false", block)
                for gate in gates[name]:
                    self.assertIn(gate, block)
                    for other, unrelated_block in jobs.items():
                        if other != name:
                            self.assertNotIn(gate, unrelated_block)
        for name in ("test", "race"):
            self.assert_shard_matrix(jobs[name], 2)
            self.assertIn("SHARD: ${{ matrix.shard }}", jobs[name])
            self.assertNotRegex(jobs[name], r"(?m)^\s*if:")
        self.assertLess(jobs["binaries"].index("pnpm run build:web"), jobs["binaries"].index("go build -tags embedassets"))
        self.assertEqual(jobs["images"].count("docker build "), 6)
        self.assertIn("--target network-relay-runtime", jobs["images"])

    def test_web_runs_independent_verification_build_and_sharded_coverage(self):
        workflow = self.workflow("web")
        jobs = self.job_blocks(workflow)
        self.assertEqual(set(jobs), {"verify", "build", "coverage", "coverage-report", "browser"})
        verify, build, coverage, report, browser = (jobs[name] for name in ("verify", "build", "coverage", "coverage-report", "browser"))
        for name, block in jobs.items():
            self.assertNotRegex(block, r"(?m)^\s*(if|continue-on-error):")
            if name in ("verify", "build"):
                self.assertIn("persist-credentials: false", block)
            else:
                self.assertIn("- *checkout-source", block)
        for block in (verify, build, coverage):
            self.assertNotRegex(block, r"(?m)^    needs:")
        self.assertIn("- &checkout-source\n", build)
        for gate in ("check:release-workflow", "check:quality-workflows", "check:auth-artifacts",
                     "check-dependency-compat.mjs", "check-selector-compat.mjs", "typecheck:e2e", "check:routes",
                     "ci-impact.py web-base", "check:frontend-boundaries", "check-table-boundaries.mjs",
                     "pnpm run lint", "pnpm run format:check", "pnpm run typecheck\n",
                     "pnpm --filter @opensoha/plugin-ui-sdk run test", "pnpm run check:dependencies", "pnpm run check:workspace"):
            self.assertIn(gate, verify)
        self.assertLess(verify.index("playwright install"), verify.index("check:auth-artifacts"))
        self.assertIn("path: web/dist/.vite/manifest.json\n          include-hidden-files: true", build)
        upload = build.split("id: upload-dist", 1)[1]
        self.assertIn("dist-artifact-id: ${{ steps.upload-dist.outputs.artifact-id }}", build)
        self.assertIn("name: soha-web-dist-${{ github.run_attempt }}", upload)
        self.assertIn("path: web/dist\n          include-hidden-files: true\n          if-no-files-found: error", upload)
        self.assertLess(build.index("run: pnpm exec vite build"), build.index("run: pnpm run check:bundle-budget"))
        self.assertLess(build.index("run: pnpm run check:bundle-budget"), build.index("id: upload-dist"))
        self.assertIn("- *generate-sdk", build)
        self.assertIn("run: pnpm run check:workspace", coverage)
        self.assertNotIn("- *generate-sdk", coverage)
        for block in (build, coverage, report, browser):
            self.assertIn("- *setup-pnpm", block)
            self.assertIn("- *setup-node", block)
            self.assertIn("- *install-workspace", block)

        self.assert_shard_matrix(coverage, 5)
        self.assertIn("  COVERAGE_SHARDS: '5'\n", workflow)
        self.assertIn("SHARD: ${{ matrix.shard }}", coverage)
        self.assertIn('pnpm run test:coverage --config scripts/ci-coverage-shard.config.mjs --reporter=blob --reporter=dot --shard="$SHARD/$COVERAGE_SHARDS"', coverage)
        self.assertIn("name: soha-web-coverage-${{ github.sha }}-${{ matrix.shard }}", coverage)
        self.assertIn("path: web/.vitest-reports/blob-${{ matrix.shard }}-${{ env.COVERAGE_SHARDS }}.json\n"
                      "          include-hidden-files: true\n          if-no-files-found: error", coverage)
        self.assertIn("    needs: coverage\n", report)
        self.assertIn("actions/download-artifact@70fc10c6e5e1ce46ad2ea6f2b72d43f7d47b13c3", report)
        self.assertIn("pattern: soha-web-coverage-${{ github.sha }}-*\n"
                      "          path: ${{ runner.temp }}/web-coverage-download\n          digest-mismatch: error", report)
        for argument in ('"$RUNNER_TEMP/web-coverage-download" "$RUNNER_TEMP/web-coverage-merge"',
                         '"soha-web-coverage-$GITHUB_SHA" "$COVERAGE_SHARDS"'):
            self.assertIn(argument, report)
        self.assertLess(report.index("node scripts/prepare-ci-coverage-reports.mjs"),
                        report.index('pnpm run test:coverage --merge-reports="$RUNNER_TEMP/web-coverage-merge"'))

        self.assertIn("    needs: build\n", browser)
        self.assert_shard_matrix(browser, 6)
        self.assertIn("- *install-chromium", browser)
        self.assertIn("DIST_ARTIFACT_ID: ${{ needs.build.outputs.dist-artifact-id }}", browser)
        self.assertLess(browser.index('[[ "$DIST_ARTIFACT_ID" =~ ^[0-9]+$ ]]'),
                        browser.index("Download the verified Web build"))
        self.assertIn("actions/download-artifact@70fc10c6e5e1ce46ad2ea6f2b72d43f7d47b13c3", browser)
        self.assertIn("artifact-ids: ${{ needs.build.outputs.dist-artifact-id }}", browser)
        self.assertIn("path: web/dist\n          digest-mismatch: error", browser)
        self.assertIn("SOHA_E2E_TASK_ID: ci-browser-${{ matrix.shard }}", browser)
        self.assertIn("SOHA_E2E_WORKERS: '2'", browser)
        self.assertIn("SHARD: ${{ matrix.shard }}", browser)
        self.assertIn("SHARD_COUNT: ${{ strategy.job-total }}", browser)
        self.assertLess(browser.index('node scripts/prepare-ci-browser-shard.mjs "$SHARD" "$SHARD_COUNT" "$RUNNER_TEMP/browser-specs.txt"'),
                        browser.index('pnpm run test:e2e --test-list "$RUNNER_TEMP/browser-specs.txt"'))
        self.assertNotRegex(browser, r"run: pnpm (run build|exec vite build)")
        self.assertNotIn("pnpm run test:e2e", verify + build + coverage + report)
        self.assertNotIn("pnpm run test:coverage", verify + build + browser)

    def test_new_workflows_are_callable_and_keep_read_only_checkout_permissions(self):
        for component in ("core", "web", "cli", "agent", "connectors", "skills"):
            with self.subTest(component=component):
                workflow = self.workflow(component)
                self.assertRegex(workflow, r"(?m)^  workflow_call:$")
                self.assertIn("permissions:\n  contents: read", workflow)
                self.assertEqual(workflow.count("uses: actions/checkout@"), workflow.count("persist-credentials: false"))
                for forbidden in ("contents: write", "id-token:", "attestations:", "secrets: inherit",
                                  "pull_request_target", "--push", "npm publish", "action-gh-release", "docker login", "GH_TOKEN"):
                    self.assertNotIn(forbidden, workflow)

    def test_source_go_jobs_preserve_full_gates_and_complete_root_build_context(self):
        for component in ("cli", "agent"):
            workflow = self.workflow(component)
            self.assertIn("go-version: '1.27.4'", workflow)
            self.assertIn("GOWORK: ${{ github.workspace }}/go.work", workflow)
            self.assertNotIn("GOWORK=off", workflow)
            for path in ("go.sum", "contracts/go.sum", "cli/go.sum", "agent/go.sum"):
                self.assertIn(f"            {path}\n", workflow)
            for gate in ("source-workspace.py check-go", "source-workspace.py tidy", "go mod verify",
                         "go test -race ./...", "go vet ./...", "govulncheck@v1.8.0", "golangci-lint-action@v9", "CGO_ENABLED=0 go build",
                         "against declared public SDK", "GOWORK: 'off'"):
                self.assertIn(gate, workflow)
            builds = [line.strip() for line in workflow.splitlines() if line.strip().startswith("docker build") or line.strip().startswith("run: docker build")]
            self.assertEqual(len(builds), 1 if component == "cli" else 6)
            for build in builds:
                self.assertTrue(build.endswith(" ."), build)
                self.assertIn(f"-f {component}/", build)
                self.assertIn('--build-arg COMMIT="$SOURCE_COMMIT"', build)
                self.assertIn('--build-arg DATE="$SOURCE_DATE"', build)
                self.assertNotIn("--build-arg VERSION", build)
        self.assertIn("pnpm --filter @opensoha/cli run test", self.workflow("cli"))
        self.assertIn("npm pack --dry-run ./cli/npm/cli", self.workflow("cli"))
        self.assertIn("python3 cli/scripts/test_source_layout.py", self.workflow("cli"))
        self.assertIn("python3 cli/scripts/test_smoke_local_cli.py", self.workflow("cli"))

    def test_agent_keeps_node24_lock_schema_hermes_outpost_and_startup_gates(self):
        jobs = self.job_blocks(self.workflow("agent"))
        self.assertEqual(set(jobs), {"verify", "race", "images"})
        verify, race, images = (jobs[name] for name in ("verify", "race", "images"))
        for block in jobs.values():
            self.assertNotRegex(block, r"(?m)^    (needs|if):")
            self.assertNotIn("continue-on-error:", block)
        for gate in ("resolve_contracts.py --mode source", "test_resolve_contracts.py", "contracts/agent/dsh-runtime.schema.json",
                     "deploy/hermes-tools/test_plugin.py", "kubectl kustomize", "kubeconform@v0.8.0",
                     "node-version: '24'", "cache-dependency-path: agent/runtimes/dsh/package-lock.json",
                     "npm --prefix agent/runtimes/dsh --workspaces=false ci", "npm --prefix agent/runtimes/dsh --workspaces=false test",
                     "git diff --exit-code -- agent/runtimes/dsh/package-lock.json", "go vet ./...",
                     "govulncheck@v1.8.0", "golangci-lint-action@v9", "CGO_ENABLED=0 go build"):
            self.assertIn(gate, verify)
        self.assertIn("env: &go-env\n      GOWORK: ${{ github.workspace }}/go.work\n      GOTOOLCHAIN: local", verify)
        self.assertIn("- &checkout-source\n        uses: actions/checkout@v7", verify)
        self.assertIn("- &setup-go\n        uses: actions/setup-go@v6", verify)
        for gate in ("env: *go-env", "defaults: *bash-defaults", "- *checkout-source", "- *setup-go",
                     "working-directory: agent\n        run: go test -race ./..."):
            self.assertIn(gate, race)
        self.assertNotRegex(race, r"(?m)^\s*if:")
        self.assertNotIn("go test -race ./...", verify + images)
        self.assertIn("- &record-source\n        name: Record Root source identity", verify)
        self.assertIn("- *record-source", images)
        self.assertIn("SOURCE_COMMIT: ${{ steps.source.outputs.commit }}", images)
        self.assertIn("SOURCE_DATE: ${{ steps.source.outputs.date }}", images)
        self.assertNotIn("docker build ", verify)
        self.assertEqual(images.count("docker build "), 6)
        self.assertLess(images.rindex("docker build "), images.index("Smoke test dsh runtime startup"))
        for gate in ("--target volume-reader-runtime", "--target buildpacks-runtime", "--target buildpacks-daemonless-runtime",
                     "Dockerfile.hermes-agent-runner", "Dockerfile.dsh-runtime", "running healthy", "--network none --read-only"):
            self.assertIn(gate, images)

    def test_connectors_and_skills_keep_real_package_and_source_validation_gates(self):
        workflow = self.workflow("connectors")
        for gate in ("node-version: '22'", "cache-dependency-path: pnpm-lock.yaml", "pnpm install --frozen-lockfile",
                     "pnpm run check:workspace", "pnpm --filter @opensoha/connectors run check",
                     "pnpm --filter @opensoha/connectors run package:check", "npm pack --json ./connectors",
                     "pnpm --filter @opensoha/connectors run release:artifacts",
                     "pnpm --filter @opensoha/connectors run release:verify", "source-provenance.checks.mjs"):
            self.assertIn(gate, workflow)
        workflow = self.workflow("skills")
        for gate in ("working-directory: skills", "test -f agent-profiles/README.md", "test -f mcp-presets/README.md",
                     "python3 -m unittest discover -s tools", "--package-dry-run", "--package-output-dir dist", "--verify-package"):
            self.assertIn(gate, workflow)


if __name__ == "__main__":
    unittest.main()
