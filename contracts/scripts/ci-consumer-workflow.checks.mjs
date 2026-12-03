import assert from "node:assert/strict";
import { copyFileSync, mkdtempSync, mkdirSync, readFileSync, realpathSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import test from "node:test";
import YAML from "yaml";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const source = readFileSync(join(root, "../.github/workflows/contracts-ci.yml"), "utf8");
const workflow = YAML.parse(source);
const steps = workflow.jobs.consumers.steps;
const declared = steps.find((step) => step.id === "declared");
const candidate = steps.find((step) => step.id === "candidate");
const summary = steps.find((step) => step.name === "Report both dependency modes");
const internal = workflow.jobs["internal-source"];
const sameSource = internal.steps.find((step) => step.run?.includes("--internal-source --require-all"));
const shaExpression = "${{ inputs.contracts_sha || github.sha }}";
const readWorkflow = (name) => YAML.parse(readFileSync(join(root, `../.github/workflows/${name}.yml`), "utf8"));
const goConsumers = ["soha", "soha-cli", "soha-agent"];
const sameSourceConsumers = ["soha-web", "soha-cli", "soha-agent", "soha-skills"];

test("explicit candidate SHA is validated before either checkout and never supplies publication credentials", () => {
  assert.equal(workflow.on.workflow_dispatch.inputs.contracts_sha.type, "string");
  assert.equal(workflow.jobs.verify.steps[1].with["fetch-depth"], 0, "real old-tag fixture requires the original Git objects in CI");
  assert.deepEqual(workflow.permissions, { contents: "read" });
  assert.equal(source.includes("secrets."), false);
  for (const job of Object.values(workflow.jobs)) {
    assert.equal(job.permissions, undefined);
    const validation = job.steps[0];
    assert.equal(validation.name, "Validate Contracts candidate SHA");
    assert.equal(validation.env.CONTRACTS_SHA, shaExpression);
    const checkout = job.steps[1];
    assert.equal(checkout.with.ref, shaExpression);
    assert.equal(checkout.with["persist-credentials"], false);
    for (const sha of ["a".repeat(40), "main", "abcdef0", "a".repeat(40) + "\n", '$(exit 0)']) {
      const result = spawnSync("bash", ["-e", "-c", validation.run], { env: { ...process.env, CONTRACTS_SHA: sha, RECOVERY_CONTROL_SHA: "" } });
      assert.equal(result.status === 0, sha === "a".repeat(40));
    }
    assert.ok(job.steps.some((step) => step.run?.includes('rev-parse HEAD)" = "$CONTRACTS_SHA"')));
  }
  assert.equal(candidate.env.CONTRACTS_SHA, shaExpression);
  assert.ok(candidate.run.includes('--contracts-sha "$CONTRACTS_SHA"'));
});

test("existing required consumer jobs and pinned selection remain; neither mode can mask a failure", () => {
  assert.deepEqual(workflow.jobs.consumers.strategy.matrix.consumer, ["soha", "soha-web", "soha-app", "soha-cli", "soha-agent", "soha-skills"]);
  assert.equal(workflow.jobs.consumers.strategy["fail-fast"], false);
  assert.equal(workflow.jobs.consumers["continue-on-error"], undefined);
  assert.equal(steps.find((step) => step.id === "consumer-ref").env.CONSUMER_REVISION_MODE, "${{ inputs.consumer_mode || 'pinned' }}");
  assert.equal(declared.if, undefined);
  assert.equal(candidate.if, "${{ !cancelled() && steps.consumer-setup.outcome == 'success' && env.CANDIDATE_IN_SOURCE_MATRIX != 'true' }}");
  assert.ok(steps.findIndex((step) => step.id === "consumer-setup") < steps.indexOf(declared));
  assert.ok(steps.indexOf(declared) < steps.indexOf(candidate));
  for (const step of [declared, candidate]) {
    assert.equal(step["continue-on-error"], undefined);
    assert.equal(step.run.includes("||"), false);
  }
  assert.ok(declared.run.includes("--declared --archived-declared-sdk --out ../../consumer-reports/declared.json"));
  assert.ok(candidate.run.includes("--out ../../consumer-reports/candidate.json"));
  assert.equal(summary.if, "always()");
  const artifacts = steps.find((step) => step.uses?.startsWith("actions/upload-artifact@"));
  assert.equal(artifacts.if, "always()");
  assert.equal(artifacts.with.name, "consumer-${{ matrix.consumer }}-reports");
  assert.deepEqual(artifacts.with.path.trim().split("\n"), ["consumer-reports/*.json", "${{ runner.temp }}/opensoha-consumer-native-*/**"]);
  for (const step of [declared, candidate]) assert.equal(step.env.OPENSOHA_KEEP_VERIFY_ARTIFACTS, "1");
});

test("Go consumer setup succeeds without installing Node dependencies", (t) => {
  const setup = steps.find((step) => step.id === "consumer-setup");
  assert.equal(setup.env.CONSUMER, "${{ matrix.consumer }}");
  const directory = mkdtempSync(join(tmpdir(), "consumer-ci-setup-"));
  t.after(() => rmSync(directory, { recursive: true, force: true }));
  const source = join(directory, "source");
  const trace = join(directory, "trace");
  mkdirSync(source);
  writeFileSync(trace, "");
  writeFileSync(join(source, "pnpm-lock.yaml"), "");
  writeFileSync(join(directory, "pnpm"), '#!/bin/sh\nprintf "%s\\n" "$*" >> "$TRACE"\n', { mode: 0o755 });
  const run = (consumer) => spawnSync("bash", ["-e", "-c", setup.run], {
    cwd: source,
    env: { ...process.env, PATH: `${directory}:${process.env.PATH}`, TRACE: trace, CONSUMER: consumer },
  });
  for (const consumer of goConsumers) assert.equal(run(consumer).status, 0);
  assert.equal(readFileSync(trace, "utf8"), "");
  assert.equal(run("soha-web").status, 0);
  assert.equal(readFileSync(trace, "utf8"), "install --frozen-lockfile\n");
});

test("internal Web preparation runs after Go consumers and immediately before Web", (t) => {
  const directory = mkdtempSync(join(tmpdir(), "consumer-ci-preparation-"));
  t.after(() => rmSync(directory, { recursive: true, force: true }));
  const contracts = join(directory, "contracts");
  for (const path of ["contracts/scripts", "web", "cli", "agent", "skills"]) mkdirSync(join(directory, path), { recursive: true });
  writeFileSync(join(directory, "package.json"), JSON.stringify({ private: true, packageManager: "pnpm@10.33.2" }));
  writeFileSync(join(directory, "pnpm-workspace.yaml"), "packages: []\n");
  writeFileSync(join(contracts, "package.json"), JSON.stringify({ name: "@opensoha/contracts", version: "0.2.5" }));
  for (const name of ["check-consumers.mjs", "archived-go-sdk.mjs", "verify-native-receipt.mjs"]) {
    copyFileSync(join(root, "scripts", name), join(contracts, "scripts", name));
  }
  const run = (args) => spawnSync(process.execPath, [join(contracts, "scripts/check-consumers.mjs"), "--internal-source", "--require-all", "--dry-run", ...args], {
    cwd: contracts,
    encoding: "utf8",
    env: { ...process.env, GITHUB_ACTIONS: "true" },
  });
  const ordinaryReport = join(directory, "ordinary.json");
  const ordinary = run(["--out", ordinaryReport]);
  assert.equal(ordinary.status, 0, ordinary.stderr);
  assert.deepEqual(JSON.parse(readFileSync(ordinaryReport, "utf8")).results.map((entry) => entry.consumer),
    ["soha", "soha-web", "soha-cli", "soha-agent", "soha-skills"]);

  const reportPath = join(directory, "prepared.json");
  const prepared = run(["--prepare-internal-web", "--out", reportPath]);
  assert.equal(prepared.status, 0, prepared.stderr);
  const report = JSON.parse(readFileSync(reportPath, "utf8"));
  assert.deepEqual(report.results.map((entry) => entry.consumer), ["soha", "soha-cli", "soha-agent", "soha-skills", "soha-web"]);
  assert.deepEqual(report.results.at(-1).commands, [
    ["pnpm", ["install", "--frozen-lockfile"]],
    ["pnpm", ["--filter", "@opensoha/contracts", "run", "generate"]],
    ["pnpm", ["--filter", "soha-web", "run", "build"]],
  ]);
  assert.ok(prepared.stdout.indexOf("[dry-run] soha-skills") < prepared.stdout.indexOf("[dry-run] soha-web"));
  assert.ok(prepared.stdout.indexOf("pnpm install --frozen-lockfile") < prepared.stdout.indexOf("pnpm --filter soha-web run build"));

  const selected = run(["--prepare-internal-web", "--consumer", "soha"]);
  assert.notEqual(selected.status, 0);
  assert.match(selected.stderr, /requires the full internal-source matrix/);
});

test("only root CI opts into parallel same-source validation alongside the Core workflow", () => {
  const ci = readWorkflow("ci");
  assert.equal(ci.jobs.contracts.uses, "./.github/workflows/contracts-ci.yml");
  assert.deepEqual(ci.jobs.contracts.with, { contracts_sha: "${{ github.sha }}", parallel_checks: true });
  const release = readWorkflow("contracts-release");
  assert.equal(release.jobs.verify.with.parallel_checks, undefined);
  assert.equal(workflow.on.workflow_call.inputs.parallel_checks.type, "boolean");
  assert.equal(workflow.on.workflow_call.inputs.parallel_checks.default, false);
  assert.equal(workflow.on.workflow_dispatch.inputs.parallel_checks, undefined);
  assert.equal(internal.needs, undefined);
  assert.equal(internal.if, undefined);
  assert.equal(internal["continue-on-error"], undefined);
  assert.equal(internal.strategy["fail-fast"], false);
  assert.equal(internal.strategy.matrix.consumer,
    `\${{ fromJSON(inputs.parallel_checks && '${JSON.stringify(sameSourceConsumers)}' || '["all"]') }}`);
  assert.equal(workflow.jobs.consumers.env.CANDIDATE_IN_SOURCE_MATRIX,
    `\${{ inputs.parallel_checks && contains(fromJSON('${JSON.stringify(goConsumers)}'), matrix.consumer) }}`);
  assert.equal(sameSource.env.CONTRACTS_SHA, shaExpression);
  assert.equal(sameSource.env.CONSUMER, "${{ matrix.consumer }}");
  assert.equal(sameSource.env.PARALLEL_CHECKS, "${{ inputs.parallel_checks && 'true' || 'false' }}");
});

test("parallel non-Go checks keep their source workspace setup and mandatory generated-artifact verification", () => {
  assert.equal(internal.env.PARALLEL_GO_CONSUMER, workflow.jobs.consumers.env.CANDIDATE_IN_SOURCE_MATRIX);
  const node = internal.steps.find((step) => step.uses?.startsWith("actions/setup-node@"));
  assert.equal(node.with["package-manager-cache"], false);
  assert.equal(node.with.cache, "${{ env.PARALLEL_GO_CONSUMER != 'true' && (hashFiles('source/pnpm-lock.yaml') != '' && 'pnpm' || 'npm') || '' }}");
  const install = internal.steps.find((step) => step.name === "Install exact source workspace");
  const generation = internal.steps.find((step) => step.name === "Generate SDK from exact source");
  assert.ok(install && internal.steps.indexOf(install) < internal.steps.indexOf(generation));
  assert.ok(generation && internal.steps.indexOf(generation) < internal.steps.indexOf(sameSource));
  for (const step of [install, generation]) assert.equal(step.if, "inputs.parallel_checks && env.PARALLEL_GO_CONSUMER != 'true'");
  assert.match(install.run, /pnpm install --frozen-lockfile/);
  assert.match(install.run, /else\s+npm ci/);
  assert.match(generation.run, /pnpm --filter @opensoha\/contracts run generate/);
  assert.match(generation.run, /else\s+npm run generate --workspace @opensoha\/contracts/);
  assert.match(sameSource.run, /test "\$CONSUMER" = all\s+preparation=\(--prepare-internal-web\)/);
  assert.equal(sameSource.if, undefined);
  assert.equal(sameSource["continue-on-error"], undefined);
  const contractsScripts = JSON.parse(readFileSync(join(root, "package.json"), "utf8")).scripts;
  assert.ok(contractsScripts.test.includes("npm run check:generated"));
  const verify = workflow.jobs.verify;
  assert.equal(verify.if, undefined);
  assert.equal(verify["continue-on-error"], undefined);
  assert.equal(verify.steps[1].with.ref, shaExpression);
  assert.equal(internal.steps[1].with.ref, shaExpression);
  const contractsTest = verify.steps.find((step) => step.name === "Test exact Contracts source");
  assert.equal(contractsTest.if, undefined);
  assert.equal(contractsTest["continue-on-error"], undefined);
});

test("same-source checks use the real checker path, preserve legacy recovery arguments, and propagate errors", (t) => {
  const directory = mkdtempSync(join(tmpdir(), "consumer-ci-internal-"));
  t.after(() => rmSync(directory, { recursive: true, force: true }));
  const trace = join(directory, "trace");
  writeFileSync(join(directory, "node"), '#!/bin/sh\nprintf "%s\\n" "$*" >> "$TRACE"\nexit "$CHECKER_EXIT"\n', { mode: 0o755 });
  const contractsSha = "a".repeat(40);
  const recoverySha = "b".repeat(40);
  const tool = join(directory, "control");
  const env = { ...process.env, PATH: `${directory}:${process.env.PATH}`, TRACE: trace, CONTRACTS_SHA: contractsSha,
    GITHUB_WORKSPACE: directory, RECOVERY_CONTROL_SHA: "", CONTRACTS_TOOL_ROOT: tool, CHECKER_EXIT: "0" };
  const run = (change) => spawnSync("bash", ["-e", "-c", sameSource.run], { env: { ...env, ...change } }).status;
  assert.equal(run({ PARALLEL_CHECKS: "true", CONSUMER: "" }), 1);
  assert.equal(run({ PARALLEL_CHECKS: "true", CONSUMER: "soha" }), 1);
  assert.equal(run({ PARALLEL_CHECKS: "false", CONSUMER: "soha" }), 1);
  assert.equal(run({ PARALLEL_CHECKS: "true", CONSUMER: "soha-cli", CHECKER_EXIT: "17" }), 17);
  for (const consumer of sameSourceConsumers) {
    assert.equal(run({ PARALLEL_CHECKS: "true", CONSUMER: consumer }), 0);
  }
  assert.equal(run({ PARALLEL_CHECKS: "false", CONSUMER: "all" }), 0);
  assert.equal(run({ PARALLEL_CHECKS: "false", CONSUMER: "all", RECOVERY_CONTROL_SHA: recoverySha }), 0);
  const flags = `--contracts-sha ${contractsSha} --out ${join(directory, "internal-source-report.json")}`;
  const selected = (name) => `contracts/scripts/check-consumers.mjs --internal-source --require-all --consumer ${name} ${flags}`;
  assert.deepEqual(readFileSync(trace, "utf8").trim().split("\n"), [
    selected("soha-cli"), ...sameSourceConsumers.map(selected),
    `contracts/scripts/check-consumers.mjs --internal-source --require-all --prepare-internal-web ${flags}`,
    `${tool}/contracts/scripts/check-consumers.mjs --contracts-root ${directory}/source/contracts --control-sha ${recoverySha} --internal-source --require-all --prepare-internal-web ${flags}`,
  ]);
});

for (const failures of [[true, false], [false, true], [true, true], [false, false]]) {
  test(`workflow commands keep both mode results visible (declared fails=${failures[0]}, candidate fails=${failures[1]})`, (t) => {
    const directory = mkdtempSync(join(tmpdir(), "consumer-ci-unit-"));
    t.after(() => rmSync(directory, { recursive: true, force: true }));
    const trace = join(directory, "trace");
    const report = join(directory, "summary");
    writeFileSync(join(directory, "npm"), '#!/bin/sh\nprintf "%s\\n" "$*" >> "$TRACE"\ncase "$*" in *--declared*) exit "$DECLARED_EXIT";; *) exit "$CANDIDATE_EXIT";; esac\n', { mode: 0o755 });
    const env = { ...process.env, PATH: `${directory}:${process.env.PATH}`, TRACE: trace, CONSUMER: "soha-web", CONTRACTS_SHA: "a".repeat(40), GITHUB_WORKSPACE: directory, DECLARED_EXIT: failures[0] ? "17" : "0", CANDIDATE_EXIT: failures[1] ? "23" : "0" };
    const cwd = join(directory, "source/contracts");
    mkdirSync(cwd, { recursive: true });
    const results = [declared, candidate].map((step) => spawnSync("bash", ["-e", "-o", "pipefail", "-c", step.run], { cwd, env }));
    assert.deepEqual(results.map((result) => result.status !== 0), failures);
    assert.equal(readFileSync(trace, "utf8").trim().split("\n").length, 2);
    const outcomes = results.map((result) => result.status === 0 ? "success" : "failure");
    const result = spawnSync("bash", ["-e", "-c", summary.run], { env: { ...env, GITHUB_STEP_SUMMARY: report, DECLARED_RESULT: outcomes[0], CANDIDATE_RESULT: outcomes[1] } });
    assert.equal(result.status, 0);
    assert.equal(readFileSync(report, "utf8"), `Declared dependency (pinned): \`${outcomes[0]}\`\nCandidate (candidate-source): \`${outcomes[1]}\`\n`);
  });
}


test("external baselines are outside the workspace and internal-source is a separate check", () => {
  const checkout = steps.find((step) => step.with?.path === "consumers/${{ matrix.consumer }}");
  assert.equal(checkout.with.repository, "${{ steps.consumer-ref.outputs.repository }}");
  assert.equal(checkout.with.ref, "${{ steps.consumer-ref.outputs.ref }}");
  assert.equal(steps.find((step) => step.id === "consumer-ref").run, 'node "$CONTRACTS_TOOL_ROOT/contracts/scripts/select-consumer-revision.mjs" --revisions-file compat/consumer-revisions.json');
  assert.deepEqual(workflow.on.workflow_dispatch.inputs.consumer_mode.options, ["pinned"]);
  for (const step of [declared, candidate]) {
    assert.equal(step.env.SOHA_CONSUMER_ROOT, "${{ github.workspace }}/consumers");
    assert.equal(step["working-directory"], "source/contracts");
  }
  for (const flag of ["--contracts-skill-schema", "--contracts-mcp-preset-schema", "--contracts-agent-profile-schema", "--contracts-permission-catalog"])
    assert.ok(candidate.run.includes(flag));
  assert.ok(workflow.jobs["internal-source"].steps.some((step) => step.run?.includes("--internal-source --require-all")));
  assert.equal(workflow.jobs["internal-source"]["continue-on-error"], undefined);
});

for (const consumer of ["soha", "soha-web", "soha-app", "soha-cli", "soha-agent", "soha-skills"]) {
  test(`candidate command and summary identify the actual dependency mode for ${consumer}`, (t) => {
    const directory = mkdtempSync(join(tmpdir(), "consumer-ci-mode-"));
    t.after(() => rmSync(directory, { recursive: true, force: true }));
    const trace = join(directory, "trace");
    const report = join(directory, "summary");
    const cwd = join(directory, "source/contracts");
    mkdirSync(join(cwd, "scripts"), { recursive: true });
    writeFileSync(join(cwd, "scripts/check-consumers.mjs"), "");
    writeFileSync(join(directory, "source/pnpm-lock.yaml"), "");
    const traceCommand = '#!/bin/sh\nprintf "%s\\n" "$*" "$SOHA_CONSUMER_ROOT" >> "$TRACE"\n';
    writeFileSync(join(directory, "node"), traceCommand.replace("printf", 'test -f "$1" || exit 34\nprintf'), { mode: 0o755 });
    writeFileSync(join(directory, "pnpm"), traceCommand, { mode: 0o755 });
    const env = { ...process.env, PATH: `${directory}:${process.env.PATH}`, TRACE: trace, CONSUMER: consumer,
      CONTRACTS_SHA: "a".repeat(40), GITHUB_WORKSPACE: directory, RECOVERY_CONTROL_SHA: "",
      SOHA_CONSUMER_ROOT: join(directory, "consumers"), GITHUB_STEP_SUMMARY: report,
      DECLARED_RESULT: "success", CANDIDATE_RESULT: "success" };
    const result = spawnSync("bash", ["-e", "-c", candidate.run], { cwd, env });
    assert.equal(result.status, 0, result.stderr?.toString());
    const [command, consumerRoot] = readFileSync(trace, "utf8").trim().split("\n");
    const fromSource = goConsumers.includes(consumer);
    assert.match(command, fromSource ? /^scripts\/check-consumers\.mjs / : /^--filter @opensoha\/contracts run check:consumers /);
    assert.equal(command.includes("--internal-source"), fromSource);
    assert.equal(consumerRoot, join(directory, fromSource ? "source" : "consumers"));
    assert.ok(command.includes(`--consumer ${consumer} --require-all --contracts-sha ${env.CONTRACTS_SHA}`));
    assert.equal(spawnSync("bash", ["-e", "-c", summary.run], { env }).status, 0);
    assert.ok(readFileSync(report, "utf8").includes(`Candidate (${fromSource ? "internal-source" : "candidate-source"}):`));
    if (fromSource) {
      writeFileSync(trace, "");
      const pinned = spawnSync("bash", ["-e", "-c", declared.run], { cwd, env });
      assert.equal(pinned.status, 0, pinned.stderr?.toString());
      const [declaredCommand, declaredRoot] = readFileSync(trace, "utf8").trim().split("\n");
      assert.match(declaredCommand, /^scripts\/check-consumers\.mjs .*--declared --archived-declared-sdk/);
      assert.equal(declaredRoot, join(directory, "consumers"));
      writeFileSync(report, "");
      const parallel = spawnSync("bash", ["-e", "-c", summary.run], { env: { ...env, CANDIDATE_IN_SOURCE_MATRIX: "true", CANDIDATE_RESULT: "skipped" } });
      assert.equal(parallel.status, 0);
      const evidence = consumer === "soha"
        ? "required Core Go test shards and native proxy receipt for this commit"
        : `\`internal-source-${consumer}-report\` job artifact`;
      assert.equal(readFileSync(report, "utf8"), `Declared dependency (pinned): \`success\`\nCandidate (internal-source): see the ${evidence}\n`);
    }
  });
}

test("active router waits for every selected workflow and preserves the original gates", () => {
  const ci = readWorkflow("ci");
  assert.deepEqual(Object.keys(ci.on), ["pull_request", "push", "workflow_dispatch"]);
  assert.equal(ci.jobs.summary.if, "always()");
  assert.deepEqual(ci.jobs.summary.needs, ["route", "core", "web", "contracts", "cli", "agent", "connectors", "skills", "deletion"]);
  assert.equal(ci.jobs.summary.steps.at(-1).env.CI_NEEDS, "${{ toJSON(needs) }}");
  assert.equal(ci.jobs.summary.steps.at(-1).run, "python3 scripts/ci-impact.py summary");
  for (const name of ["core", "web", "contracts", "cli", "agent", "connectors", "skills", "deletion"]) {
    assert.equal(ci.jobs[name].needs, "route");
    assert.equal(ci.jobs[name].if, `needs.route.outputs.${name} == 'true'`);
  }
  assert.equal(ci.jobs.core.uses, "./.github/workflows/core-ci.yml");
  assert.equal(ci.jobs.web.uses, "./.github/workflows/web-ci.yml");
  const core = readWorkflow("core-ci");
  assert.deepEqual(Object.keys(core.on), ["workflow_call"]);
  assert.deepEqual(core.permissions, { contents: "read" });
  assert.equal(core.env.GOWORK, "${{ github.workspace }}/go.work");
  const coreVerify = core.jobs.verify.steps;
  const pnpm = coreVerify.findIndex((step) => /^pnpm\/action-setup@[a-f0-9]{40}$/.test(step.uses ?? ""));
  const node = coreVerify.findIndex((step) => step.uses?.startsWith("actions/setup-node@"));
  const counterexamples = coreVerify.findIndex((step) => step.name === "Embedded artifact ownership counterexamples");
  assert.ok(pnpm >= 0 && pnpm < node && node < counterexamples);
  assert.equal(coreVerify[node].with["node-version"], "22");
  assert.equal(coreVerify[node].with["package-manager-cache"], false);
  const coreGates = {
    verify: ["Vet", "Production complexity gate", "Govulncheck", "Golangci-lint"],
    binaries: ["Build and stage same-source Web and SDK", "Build application binaries"],
    test: ["Test"],
    race: ["Race test"],
    "native-proxy": ["Require isolated native proxy integration", "Verify strict native proxy receipt for this commit"],
    images: ["Verify network test assets", "Validate optional runtime Compose profiles", "Docker build", "Verify container storage permissions"],
  };
  for (const [name, gates] of Object.entries(coreGates)) {
    const job = core.jobs[name];
    assert.equal(job.needs, undefined, `Core ${name} must run independently`);
    assert.equal(job.if, undefined, `Core ${name} must run whenever selected`);
    assert.equal(job["continue-on-error"], undefined, `Core ${name} must fail on a gate failure`);
    for (const gate of gates) {
      const step = job.steps.find((step) => step.name === gate);
      assert.ok(step, `missing Core ${name} gate ${gate}`);
      assert.equal(step.if, gate === "Golangci-lint" ? "github.event_name == 'pull_request'" : undefined);
      assert.equal(step["continue-on-error"], undefined);
    }
  }
  for (const [name, gate] of [["test", "Test"], ["race", "Race test"]]) {
    const job = core.jobs[name];
    assert.equal(job.strategy["fail-fast"], false);
    assert.deepEqual(job.strategy.matrix, { shard: [1, 2] });
    const step = job.steps.find((step) => step.name === gate);
    assert.equal(step.env.SHARD, "${{ matrix.shard }}");
    const command = `bash scripts/run-core-go-test-shard.sh ${name} "$SHARD"`;
    assert.equal(step.run.trimEnd(), name === "test" ? `test "$(git rev-parse HEAD)" = "$GITHUB_SHA"\n${command}` : command);
  }
  const goTest = core.jobs.test;
  assert.equal(goTest.steps[0].with.ref, "${{ github.sha }}");
  assert.equal(goTest.steps.find((step) => step.name === "Test").env.GOFLAGS, "-mod=readonly");
  assert.ok(core.jobs.verify.steps.find((step) => step.name === "Verify same-source Go workspace and module state").run.includes("python3 scripts/source-workspace.py check-go"));
  const coreBuilds = core.jobs.images.steps.find((step) => step.name === "Docker build").run
    .split("\n").filter((line) => line.startsWith("docker build "));
  assert.deepEqual(coreBuilds.map((line) => line.match(/ --target (\S+)/)?.[1] ?? "core"), [
    "core",
    "network-gateway-runtime",
    "network-relay-runtime",
    "radius-eap-test-runtime",
    "proxy-runtime-mihomo",
    "radius-runtime",
  ]);
  const web = readWorkflow("web-ci");
  assert.deepEqual(Object.keys(web.on), ["workflow_call"]);
  const webGates = {
    verify: ["Release workflow guard", "Enhanced workflow trust guard", "E2E typecheck", "Route architecture guard", "Frontend boundary guard", "Shared table import guard", "Lint", "Format check", "Typecheck"],
    build: ["Build", "Bundle budget", "Upload the verified Web build for browser shards"],
    coverage: ["Test with coverage", "Upload coverage shard"],
    "coverage-report": ["Download coverage shards for this source revision", "Require all coverage shards", "Merge coverage and enforce global thresholds"],
    browser: ["Require the verified Web build artifact ID", "Download the verified Web build", "Browser regression including migrated Kubernetes baseline"],
  };
  const webDependencies = { browser: "build", "coverage-report": "coverage" };
  for (const [name, gates] of Object.entries(webGates)) {
    const job = web.jobs[name];
    assert.equal(job.needs, webDependencies[name]);
    assert.equal(job.if, undefined, `Web ${name} must run whenever selected and ready`);
    assert.equal(job["continue-on-error"], undefined, `Web ${name} must fail on a gate failure`);
    for (const gate of gates) {
      const step = job.steps.find((step) => step.name === gate);
      assert.ok(step, `missing Web ${name} gate ${gate}`);
      assert.equal(step.if, undefined);
      assert.equal(step["continue-on-error"], undefined);
    }
  }
  const webStep = (job, name) => web.jobs[job].steps.find((step) => step.name === name);
  const coverage = webStep("coverage", "Test with coverage");
  assert.equal(coverage["working-directory"], "web");
  assert.equal(coverage.run, 'pnpm run test:coverage --config scripts/ci-coverage-shard.config.mjs --reporter=blob --reporter=dot --shard="$SHARD/$COVERAGE_SHARDS"');
  assert.equal(webStep("coverage-report", "Merge coverage and enforce global thresholds").run,
    'pnpm run test:coverage --merge-reports="$RUNNER_TEMP/web-coverage-merge"');
  assert.deepEqual(web.jobs.coverage.strategy.matrix, { shard: [1, 2, 3, 4, 5] });
  assert.deepEqual(web.jobs.browser.strategy.matrix, { shard: [1, 2, 3, 4, 5, 6] });
  for (const name of ["coverage", "browser"]) assert.equal(web.jobs[name].strategy["fail-fast"], false);
  assert.equal(web.env.COVERAGE_SHARDS, "5");
  assert.equal(web.jobs.build.outputs["dist-artifact-id"], "${{ steps.upload-dist.outputs.artifact-id }}");
  assert.equal(webStep("build", "Upload the verified Web build for browser shards").id, "upload-dist");
  const download = webStep("browser", "Download the verified Web build");
  assert.equal(download.with["artifact-ids"], "${{ needs.build.outputs.dist-artifact-id }}");
  assert.equal(download.with["digest-mismatch"], "error");
  const browser = webStep("browser", "Browser regression including migrated Kubernetes baseline");
  assert.equal(browser.env.SOHA_E2E_WORKERS, "2");
  assert.ok(browser.run.includes('node scripts/prepare-ci-browser-shard.mjs "$SHARD" "$SHARD_COUNT"'));
  assert.ok(browser.run.includes('pnpm run test:e2e --test-list "$RUNNER_TEMP/browser-specs.txt"'));
  const webScripts = JSON.parse(readFileSync(join(root, "../web/package.json"), "utf8")).scripts;
  assert.equal(webStep("verify", "Typecheck").run, "pnpm run typecheck");
  assert.equal(webStep("build", "Build").run, "pnpm exec vite build");
  assert.equal(webScripts.build, `${webScripts.typecheck} && vite build`);
  assert.equal(webScripts["test:coverage"], "vitest run --coverage");
  const deletion = readWorkflow("deletion-integration");
  assert.deepEqual(Object.keys(deletion.on), ["workflow_call", "workflow_dispatch"]);
  assert.ok(deletion.jobs["postgres-deletion"].services.postgres);
  assert.ok(deletion.jobs["postgres-deletion"].steps.find((step) => step.name === "Run actual PostgreSQL deletion scenarios").run.includes("scripts/check-go-test-evidence.py"));
  const contractsTest = workflow.jobs.verify.steps.find((step) => step.name === "Test exact Contracts source");
  assert.equal(contractsTest.env.GOWORK, "off");
  assert.match(contractsTest.run, /pnpm --filter @opensoha\/contracts run test/);
  assert.match(contractsTest.run, /else\s+npm test/);
});


test("native proxy gate is mandatory in Core, both release SDK modes and internal consumers", () => {
  const core = readWorkflow("core-ci");
  const release = readWorkflow("release");
  for (const [job, modes] of [[core.jobs["native-proxy"], ["source"]], [release.jobs.release, ["declared", "source"]]]) {
    const native = job.steps.filter((step) => step.run?.includes("scripts/run-proxy-native-tests.py"));
    assert.equal(native.length, modes.length);
    native.forEach((step, i) => {
      assert.equal(step.if, undefined);
      assert.equal(step["continue-on-error"], undefined);
      assert.equal(step.run, `python3 scripts/run-proxy-native-tests.py --sdk-mode ${modes[i]} --out "$RUNNER_TEMP/proxy-native-${modes[i]}.json"`);
    });
    const artifacts = job.steps.find((step) => step.with?.name?.includes("native-proxy"));
    assert.equal(artifacts.if, "always()");
    assert.ok(artifacts.with.path.includes("proxy-native-"));
    assert.equal(job.steps.some((step) => step.env?.SOHA_REAL_ENGINE_DIR || step.run?.includes("prepare-proxy-test-engines.py")), false);
  }
  const coreNative = core.jobs["native-proxy"];
  assert.equal(coreNative.steps[0].with.ref, "${{ github.sha }}");
  const command = 'node contracts/scripts/verify-native-receipt.mjs "$RUNNER_TEMP/proxy-native-source.json" source "$GITHUB_SHA"';
  const runner = coreNative.steps.findIndex((step) => step.run?.includes("scripts/run-proxy-native-tests.py"));
  assert.equal(coreNative.steps[runner + 1].run, command);
  assert.equal(coreNative.steps[runner + 1].if, undefined);
  assert.deepEqual(internal.steps.find((step) => step.uses?.startsWith("actions/setup-go@")).with["cache-dependency-path"].trim().split("\n"), ["source/go.sum", "source/contracts/go.sum", "source/cli/go.sum", "source/agent/go.sum"]);
  assert.equal(sameSource.if, undefined);
  assert.equal(sameSource["continue-on-error"], undefined);
  assert.equal(sameSource.env.OPENSOHA_KEEP_VERIFY_ARTIFACTS, "1");
  const artifacts = internal.steps.find((step) => step.uses?.startsWith("actions/upload-artifact@"));
  assert.equal(artifacts.if, "always()");
  assert.equal(artifacts.with.name, "${{ inputs.parallel_checks && format('internal-source-{0}-report', matrix.consumer) || 'internal-source-report' }}");
  assert.deepEqual(artifacts.with.path.trim().split("\n"), ["internal-source-report.json", "${{ runner.temp }}/opensoha-consumer-native-*/**"]);
});

test("Core strict receipt CLI accepts exact current and historical schemas and rejects drift", (t) => {
  const directory = mkdtempSync(join(tmpdir(), "core-native-receipt-unit-"));
  t.after(() => rmSync(directory, { recursive: true, force: true }));
  const prefix = join(realpathSync(directory), "proxy-native-source");
  const receiptPath = prefix + ".json";
  const head = "a".repeat(40);
  const resource = { kind: "container", name: "fixture", id: "b".repeat(64) };
  const profile = (name, terminalTests, scopes) => {
    const log = `${prefix}.${name}.go.json`;
    const stderr = `${prefix}.${name}.stderr.log`;
    writeFileSync(log, "");
    writeFileSync(stderr, "");
    return { log, stderr, exitCode: 0, attachExitCode: 0, evidence: { result: "PASS", terminalTests,
      scopes: scopes.map(([parent, children]) => ({ parent, children, result: "PASS" })) } };
  };
  const receipt = (schemaVersion, terminalTests, dataplane, parser) => ({ schemaVersion, result: "PASS",
    runId: "c".repeat(32), sdk: { mode: "source" }, head, sourceArchiveSHA256: "d".repeat(64),
    workingTreeSHA256: "e".repeat(64), terminalTests, resources: [resource],
    cleanup: [{ ...resource, result: "PASS" }],
    profiles: { dataplane: profile("dataplane", ...dataplane), parser: profile("parser", ...parser) } });
  const current = receipt("proxy-native-gate/v2", 16,
    [15, [["TestRealEngineIntegration", 12], ["TestRealUDPIntegration", 6]]],
    [1, [["TestRealKernelPreflightIntegration", 1]]]);
  const historical = receipt("proxy-native-gate/v1", 26,
    [23, [["TestRealEngineIntegration", 22], ["TestRealUDPIntegration", 6]]],
    [3, [["TestRealKernelPreflightIntegration", 3]]]);
  const cli = join(root, "scripts/verify-native-receipt.mjs");
  const run = (path, value) => {
    writeFileSync(path, JSON.stringify(value));
    return spawnSync(process.execPath, [cli, path, "source", head], { encoding: "utf8" });
  };
  for (const value of [current, historical]) {
    const pass = run(receiptPath, value);
    assert.equal(pass.status, 0, pass.stderr);
  }
  for (const [path, value, reason] of [
    [join(directory, "different.json"), current, /owned artifact/],
    [receiptPath, { ...current, schemaVersion: "proxy-native-gate/v3" }, /schema/],
    [receiptPath, { ...current, head: "f".repeat(40) }, /identity\/mode/],
    [receiptPath, { ...current, sdk: { mode: "declared" } }, /identity\/mode/],
    [receiptPath, { ...current, terminalTests: 15 }, /identity\/mode/],
    [receiptPath, { ...current, profiles: { ...current.profiles,
      dataplane: { ...current.profiles.dataplane, evidence: { ...current.profiles.dataplane.evidence, terminalTests: 14 } } } },
    /dataplane receipt/],
    [receiptPath, { ...current, profiles: { ...current.profiles,
      dataplane: profile("dataplane", 15, [["TestRealEngineIntegration", 11], ["TestRealUDPIntegration", 6]]) } },
    /dataplane receipt/],
    [receiptPath, { ...current, profiles: { ...current.profiles, extra: profile("extra", 1, []) } },
    /profiles do not match/],
    [receiptPath, { ...historical, terminalTests: 25 }, /identity\/mode/],
    [receiptPath, { ...historical, profiles: { ...historical.profiles,
      parser: profile("parser", 3, [["TestRealKernelPreflightIntegration", 2]]) } }, /parser receipt/],
    [receiptPath, { ...current, cleanup: [] }, /cleanup is incomplete/],
  ]) {
    const invalid = run(path, value);
    assert.equal(invalid.status, 1);
    assert.match(invalid.stderr, reason);
  }
});

test("recovery controls require the exact owning main caller before any checkout", () => {
  assert.equal(workflow.on.workflow_call.inputs.recovery_control_sha.type, "string");
  assert.equal(workflow.on.workflow_dispatch.inputs.recovery_control_sha, undefined);
  assert.equal(workflow.on.workflow_call.inputs.publish_mode.type, "string");
  assert.equal(workflow.on.workflow_dispatch.inputs.publish_mode, undefined);
  assert.equal(workflow.env.NPM_PUBLISH_MODE, "${{ inputs.publish_mode }}");
  assert.equal(workflow.env.RECOVERY_CONTROL_SHA, "${{ inputs.recovery_control_sha }}");
  assert.equal(workflow.env.CONTRACTS_TOOL_ROOT, "${{ github.workspace }}/${{ inputs.recovery_control_sha && 'control' || 'source' }}");
  const sha = "b".repeat(40);
  const context = { GITHUB_EVENT_NAME: "workflow_dispatch", GITHUB_REPOSITORY: "opensoha/soha", GITHUB_REF: "refs/heads/main",
    GITHUB_WORKFLOW_REF: "opensoha/soha/.github/workflows/contracts-release.yml@refs/heads/main",
    GITHUB_SHA: sha, RECOVERY_CONTROL_SHA: sha, CONTRACTS_SHA: "f160aa3ae7fc0d7e9215cc0f330f88cabad084d8", NPM_PUBLISH_MODE: "recover" };
  for (const job of Object.values(workflow.jobs)) {
    const run = (change) => spawnSync("bash", ["-e", "-c", job.steps[0].run], { env: { ...process.env, ...context, ...change } });
    assert.equal(run({}).status, 0);
    for (const change of [{ GITHUB_REF: "refs/tags/contracts/v0.2.0" }, { GITHUB_EVENT_NAME: "push" },
      { GITHUB_REPOSITORY: "other/soha" }, { GITHUB_WORKFLOW_REF: "opensoha/soha/.github/workflows/contracts-ci.yml@refs/heads/main" },
      { GITHUB_SHA: "c".repeat(40) }, { RECOVERY_CONTROL_SHA: "main" }, { NPM_PUBLISH_MODE: "stage" }]) {
      assert.notEqual(run(change).status, 0);
    }
    assert.equal(job.steps[1].with.path, "source");
    const control = job.steps.find((step) => step.name === "Checkout exact recovery consumer controls");
    assert.equal(control.if, "inputs.recovery_control_sha != ''");
    assert.equal(control.with.repository, "opensoha/soha");
    assert.equal(control.with.ref, "${{ inputs.recovery_control_sha }}");
    assert.equal(control.with.path, "control");
    assert.equal(control.with["persist-credentials"], false);
    assert.ok(control.with["sparse-checkout"].includes(".github/legacy-goproxy"));
    assert.ok(control.with["sparse-checkout"].includes("contracts/scripts/verify-native-receipt.mjs"));
    const identity = job.steps.find((step) => step.name === "Verify exact recovery consumer controls");
    assert.equal(identity["working-directory"], "control");
    assert(identity.run.includes('test "$(git rev-parse HEAD)" = "$RECOVERY_CONTROL_SHA"'));
    assert(identity.run.includes('test -z "$(git diff HEAD --name-only)"'));
  }
  const dependency = workflow.jobs.verify.steps.find((step) => step.name === "Consumer dependency mode tests");
  assert.equal(dependency.run, "node --test scripts/check-consumer-dependency-mode.checks.mjs");
  assert.equal(workflow.jobs.verify.steps.find((step) => step.name === "Archived SDK mirror tests from selected controls").run,
    'node --test "$CONTRACTS_TOOL_ROOT/contracts/scripts/archived-go-sdk.checks.mjs"');
  for (const name of ["Verify staged release workflow", "Verify consumer CI independence and candidate selection"]) {
    const step = workflow.jobs.verify.steps.find((step) => step.name === name);
    assert.equal(step["working-directory"], undefined);
    assert.equal(step.if, undefined);
    assert.equal(step.run.includes("CONTRACTS_TOOL_ROOT"), false, "YAML tests stay with installed original-source dependencies");
  }
  assert.equal(workflow.jobs.verify.defaults.run["working-directory"], "source/contracts");
  const install = workflow.jobs.verify.steps.find((step) => step.name === "Install exact source workspace");
  assert.equal(install["working-directory"], "source");
  assert.match(install.run, /pnpm install --frozen-lockfile/);
  assert.match(install.run, /else\s+npm ci/);
  assert.equal(workflow.jobs["internal-source"].defaults.run["working-directory"], "source");
});

test("parallel routing requires the exact root CI candidate before checkout", () => {
  const validation = workflow.jobs.verify.steps[0];
  assert.equal(validation.env.PARALLEL_CHECKS, "${{ inputs.parallel_checks && 'true' || 'false' }}");
  const sha = "a".repeat(40);
  const env = { ...process.env, CONTRACTS_SHA: sha, GITHUB_SHA: sha, RECOVERY_CONTROL_SHA: "", NPM_PUBLISH_MODE: "", PARALLEL_CHECKS: "true",
    GITHUB_REPOSITORY: "opensoha/soha", GITHUB_WORKFLOW_REF: "opensoha/soha/.github/workflows/ci.yml@refs/pull/42/merge" };
  const run = (change) => spawnSync("bash", ["-e", "-c", validation.run], { env: { ...env, ...change } });
  assert.equal(run({}).status, 0);
  assert.equal(run({ NPM_PUBLISH_MODE: "stage" }).status, 1);
  assert.equal(run({ RECOVERY_CONTROL_SHA: "b".repeat(40) }).status, 1);
  assert.equal(run({ GITHUB_SHA: "c".repeat(40) }).status, 1);
  assert.equal(run({ GITHUB_WORKFLOW_REF: "opensoha/soha/.github/workflows/contracts-ci.yml@refs/heads/main" }).status, 1);
});

test("missing selector repository cannot silently checkout Root for App", () => {
  const validation = steps.find((step) => step.name === "Validate selected consumer repository and immutable pin");
  assert(steps.indexOf(validation) < steps.findIndex((step) => step.with?.path === "consumers/${{ matrix.consumer }}"));
  const run = (repository) => spawnSync("bash", ["-e", "-c", validation.run], { env: { ...process.env,
    CONSUMER: "soha-app", CONSUMER_SHA: "a".repeat(40), CONSUMER_REPOSITORY: repository } });
  assert.equal(run("opensoha/soha-app").status, 0);
  for (const repository of ["", "opensoha/soha", "other/soha-app"]) assert.notEqual(run(repository).status, 0);
});
