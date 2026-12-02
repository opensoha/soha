import { createHash } from "node:crypto";
import { mkdtemp, rm } from "node:fs/promises";
import { existsSync, lstatSync, mkdirSync, readFileSync, readlinkSync, realpathSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { basename, dirname, isAbsolute, join, relative, resolve, sep } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { spawnSync } from "node:child_process";
import { archivedGoProxy } from "./archived-go-sdk.mjs";

const args = process.argv.slice(2);
const toolContractsRoot = resolve(fileURLToPath(new URL("..", import.meta.url)));
const requestedContractsRoot = valueArg("--contracts-root");
const controlSHA = valueArg("--control-sha");
if (requestedContractsRoot === "") throw new Error("--contracts-root requires a value");
const contractsRoot = requestedContractsRoot === undefined ? toolContractsRoot : resolve(requestedContractsRoot);
const workspaceRoot = dirname(contractsRoot);
const workspacePackagePath = join(workspaceRoot, "package.json");
const workspacePackage = existsSync(workspacePackagePath) ? JSON.parse(readFileSync(workspacePackagePath, "utf8")) : {};
const pnpmSource = workspacePackage.packageManager?.startsWith("pnpm@") || existsSync(join(workspaceRoot, "pnpm-workspace.yaml"));
const npmSource = Array.isArray(workspacePackage.workspaces) && workspacePackage.workspaces.includes("contracts") && workspacePackage.workspaces.includes("web");
const sourceWorkspaceCheck = pnpmSource ? "check-workspace" : "check-npm";
const sourceWebBuild = pnpmSource ? ["pnpm", ["--filter", "soha-web", "run", "build"]] : ["npm", ["run", "build", "--workspace", "web"]];
const contractsTarballPlaceholder = "<contracts-tarball>";

const consumers = [
  {
    name: "soha",
    path: "soha",
    kind: "go",
    commands: [["go", ["test", "./..."]]],
  },
  {
    name: "soha-web",
    path: "soha-web",
    kind: "npm",
    commands: npmCommands(),
  },
  {
    name: "soha-cli",
    path: "soha-cli",
    kind: "go",
    commands: [["go", ["test", "./..."]]],
  },
  {
    name: "soha-app",
    path: "soha-app/frontend",
    kind: "npm",
    commands: npmCommands(),
  },
  {
    name: "soha-agent",
    path: "soha-agent",
    kind: "go",
    commands: [["go", ["test", "./..."]]],
  },
  {
    name: "soha-skills",
    path: "soha-skills",
    kind: "python",
    commands: [["python3", ["tools/validate_assets.py"]]],
  },
];

const requireAll = args.includes("--internal-source") || args.includes("--require-all") || process.env.SOHA_CONSUMER_REQUIRE_ALL === "1";
const dryRun = args.includes("--dry-run");
const declaredSDK = args.includes("--declared");
const archivedDeclaredSDK = args.includes("--archived-declared-sdk");
const internalSource = args.includes("--internal-source");
const allowRemoteNativeDocker = args.includes("--allow-remote-native-docker");
const consumerRoot = internalSource ? workspaceRoot : resolve(process.env.SOHA_CONSUMER_ROOT ?? dirname(contractsRoot));
const availableConsumers = internalSource ? [
  { name: "soha", path: ".", kind: "go", commands: [["go", ["test", "./..."]]] },
  { name: "soha-web", path: "web", kind: "npm", commands: [sourceWebBuild] },
  { name: "soha-cli", path: "cli", kind: "go", commands: [["go", ["test", "./..."]]] },
  { name: "soha-agent", path: "agent", kind: "go", commands: [["go", ["test", "./..."]]] },
  { name: "soha-skills", path: "skills", kind: "python", commands: [["python3", ["tools/validate_assets.py"]]] },
] : consumers;
const listOnly = args.includes("--list");
const outputPath = valueArg("--out");
const expectedContracts = { head: valueArg("--contracts-sha"), sourceHash: valueArg("--contracts-source-hash") };
const selected = selectedConsumers(args);
if (internalSource && declaredSDK) throw new Error("--internal-source cannot be combined with --declared");
if (archivedDeclaredSDK && !declaredSDK) throw new Error("--archived-declared-sdk requires --declared");

if (listOnly) {
  console.log(availableConsumers.map((consumer) => consumer.name).join("\n"));
  process.exit(0);
}

const targets = selected.length > 0 ? availableConsumers.filter((consumer) => selected.includes(consumer.name)) : availableConsumers;
const unknown = selected.filter((name) => !availableConsumers.some((consumer) => consumer.name === name));
if (unknown.length > 0) {
  throw new Error(`unknown consumer(s): ${unknown.join(", ")}`);
}

let checked = 0;
let skipped = 0;
let failed = 0;
const contractsRevision = revision(contractsRoot);
const results = [];
try {
  verifyRecoveryControls();
  verifyContractsIdentity();
  if (internalSource && process.env.SOHA_CONSUMER_ROOT && realpathSync(process.env.SOHA_CONSUMER_ROOT) !== realpathSync(workspaceRoot)) {
    throw new Error("internal-source consumer root must be this workspace");
  }
} catch (error) {
  console.error(error.message);
  failed = 1;
  writeReport(error.message);
  process.exit(1);
}
for (const target of targets) {
  let env = process.env;
  let packageDir;
  let ownedGoWorkspace;
  let ownedNativeDirectory;
  let ownedNpmMirror;
  let manifests;
  let entry;
  try {
    let consumer = declaredSDK ? { ...target, commands: target.commands.filter(([, values]) => !values.includes(contractsTarballPlaceholder)) } : target;
    if (!internalSource && !declaredSDK && target.name === "soha-skills") consumer = {
      ...consumer, commands: [["python3", ["tools/validate_assets.py",
        "--contracts-skill-schema", join(contractsRoot, "skills/skill-manifest.schema.json"),
        "--contracts-mcp-preset-schema", join(contractsRoot, "presets/mcp-preset.schema.json"),
        "--contracts-agent-profile-schema", join(contractsRoot, "profiles/agent-profile.schema.json"),
        "--contracts-permission-catalog", join(contractsRoot, "auth/permission-catalog.json"),
      ]]],
    };
    const dir = resolve(consumerRoot, consumer.path);
    if (!existsSync(dir)) {
      const message = `consumer ${consumer.name} not found at ${dir}`;
      if (requireAll || selected.includes(consumer.name)) {
        throw new Error(message);
      }
      console.warn(`warning: ${message}; skipping`);
      results.push({
        consumer: consumer.name,
        commands: consumer.commands,
        path: dir,
        reason: "missing checkout",
        status: "skipped",
      });
      skipped += 1;
      continue;
    }

    if (!internalSource && (pnpmSource || npmSource)) {
      const path = relative(realpathSync(workspaceRoot), realpathSync(dir));
      if (path === "" || (path !== ".." && !path.startsWith(`..${sep}`) && !isAbsolute(path))) {
        throw new Error("external consumer checkout must be outside the source workspace");
      }
    }
    if (internalSource && realpathSync(dir) !== resolve(realpathSync(workspaceRoot), consumer.path)) {
      throw new Error("internal-source consumer directory must not redirect outside its same-checkout component");
    }
    entry = { consumer: consumer.name, path: dir, commands: [...consumer.commands], revision: revision(dir) };
    if (dryRun) {
      console.log(`[dry-run] ${consumer.name}: ${dir}`);
      for (const [command, commandArgs] of consumer.commands) {
        console.log(`[dry-run]   ${command} ${commandArgs.join(" ")}`);
      }
      if (consumer.name === "soha") {
        entry.nativeQualification = { status: "failed" };
        const native = nativePlan(dir);
        entry.nativeQualification = native.qualification;
        if (native.helper) {
          const command = nativeCommand(native, "<native-output-dir>/receipt.json");
          entry.commands.push(command);
          console.log(`[dry-run]   ${command[0]} ${command[1].join(" ")}`);
        }
      }
      results.push({
        ...entry,
        status: "dry-run",
      });
      checked += 1;
      continue;
    }

    console.log(`checking consumer ${consumer.name} in ${dir}`);
    if (internalSource) {
      env = { ...process.env, GOWORK: join(workspaceRoot, "go.work"), GOFLAGS: "-mod=readonly" };
      if (consumer.kind !== "python") {
        const checkCommand = consumer.kind === "go" ? "check-go" : sourceWorkspaceCheck;
        run("python3", [join(workspaceRoot, "scripts/source-workspace.py"), checkCommand], workspaceRoot, env);
      }
    } else if (consumer.kind === "go") {
      if (declaredSDK) {
        env = { ...process.env, GOWORK: "off", GOFLAGS: "-mod=readonly" };
        if (archivedDeclaredSDK) {
          const sdk = declaredSDKRequirement(dir);
          if (sdk.name === "github.com/opensoha/soha-contracts") {
            env.GOPROXY = archivedGoProxy(dirname(toolContractsRoot), sdk.name, sdk.version);
          }
        }
      }
      else {
        const temporary = await goWorkspaceEnv(dir);
        env = temporary.env;
        ownedGoWorkspace = temporary.directory;
      }
    }
    if (declaredSDK && consumer.kind === "go") verifyDeclaredGoSDK(dir, env);
    if (declaredSDK && archivedDeclaredSDK && consumer.kind === "npm") {
      const archived = await archivedNpmEnv(dir, env);
      ownedNpmMirror = archived.directory;
      env = archived.env;
      if (archived.sdk) {
        entry.declaredSDK = archived.sdk;
        run("git", ["init", "--bare", "--initial-branch=archived-sdk"], ownedNpmMirror, process.env);
        run("git", ["fetch", "--depth=1", "--no-tags", archived.sdk.mirrorRepository,
          `${archived.sdk.revision}:refs/heads/archived-sdk`], ownedNpmMirror, process.env);
        const head = spawnSync("git", ["rev-parse", "HEAD"], { cwd: ownedNpmMirror, env: process.env, encoding: "utf8" });
        if (head.status !== 0 || head.stdout.trim() !== archived.sdk.revision) throw new Error("Archived npm mirror commit mismatch");
      }
    }
    packageDir = consumer.kind === "npm" && !declaredSDK && !internalSource ? await packContracts() : undefined;
    if (packageDir) manifests = ["package.json", "package-lock.json"].map((name) => ({ path: join(dir, name), contents: readFileSync(join(dir, name)) }));
    for (const [command, commandArgs] of consumer.commands) {
      const resolvedArgs = commandArgs.map((arg) =>
        arg === contractsTarballPlaceholder ? contractsTarball(packageDir) : arg,
      );
      run(command, resolvedArgs, internalSource && consumer.kind === "npm" ? workspaceRoot : dir, env);
    }
    if (consumer.name === "soha") {
      entry.nativeQualification = { status: "failed" };
      const native = nativePlan(dir);
      entry.nativeQualification = native.qualification;
      if (native.helper) {
        let temporaryRoot = realpathSync(process.env.RUNNER_TEMP || tmpdir());
        if (process.env.OPENSOHA_VERIFY_DIR) {
          const automaticRoot = realpathSync(process.env.OPENSOHA_VERIFY_DIR);
          const path = relative(automaticRoot, temporaryRoot);
          if (path === "" || (path !== ".." && !path.startsWith(`..${sep}`) && !isAbsolute(path))) {
            temporaryRoot = dirname(automaticRoot);
          }
        }
        for (const source of [dir, workspaceRoot]) {
          const path = relative(realpathSync(source), temporaryRoot);
          if (path === "" || (path !== ".." && !path.startsWith(`..${sep}`) && !isAbsolute(path))) {
            throw new Error("native qualification artifacts must be outside source checkouts");
          }
        }
        ownedNativeDirectory = await mkdtemp(join(temporaryRoot, "opensoha-consumer-native-"));
        const receiptPath = join(ownedNativeDirectory, "receipt.json");
        const command = nativeCommand(native, receiptPath);
        entry.commands.push(command);
        Object.assign(entry.nativeQualification, { receiptPath, artifactDirectory: ownedNativeDirectory,
          artifactsRetained: process.env.OPENSOHA_KEEP_VERIFY_ARTIFACTS === "1" });
        let invocationError;
        try {
          run(command[0], command[1], dir, env);
        } catch (error) {
          invocationError = error;
          entry.nativeQualification.invocationError = error.message;
        }
        entry.nativeQualification.status = "failed";
        const receiptStat = lstatSync(receiptPath, { throwIfNoEntry: false });
        if (!receiptStat?.isFile()) throw invocationError ?? new Error("native qualification did not produce a fresh regular receipt");
        const receipt = JSON.parse(readFileSync(receiptPath, "utf8"));
        entry.nativeQualification.receipt = receipt;
        if (invocationError) throw invocationError;
        verifyNativeReceipt(receipt, native.mode, receiptPath, entry.revision);
        entry.nativeQualification.status = "passed";
      }
    }
    results.push({
      ...entry,
      status: "passed",
    });
    checked += 1;
  } catch (error) {
    console.error(error.message);
    if (entry?.nativeQualification?.status === "failed") entry.nativeQualification.reason = error.message;
    results.push({ ...entry, consumer: target.name, status: "failed", reason: error.message });
    failed += 1;
  } finally {
    if (manifests) for (const file of manifests) writeFileSync(file.path, file.contents);
    if (ownedNpmMirror) await rm(ownedNpmMirror, { recursive: true, force: true });
    if (ownedNativeDirectory) {
      const qualification = entry.nativeQualification;
      const confirmed = qualification.status === "passed" && confirmedNativeCleanup(qualification.receipt);
      qualification.artifactsRetained = process.env.OPENSOHA_KEEP_VERIFY_ARTIFACTS === "1" || !confirmed;
      qualification.recoveryRequired = !confirmedNativeCleanup(qualification.receipt);
      if (qualification.artifactsRetained) console.error(`[native] retained qualification artifacts: ${ownedNativeDirectory}`);
      else await rm(ownedNativeDirectory, { recursive: true, force: true });
    }
    if (process.env.OPENSOHA_KEEP_VERIFY_ARTIFACTS !== "1") {
      if (ownedGoWorkspace) await rm(ownedGoWorkspace, { recursive: true, force: true });
      if (packageDir) await rm(packageDir, { recursive: true, force: true });
    }
  }
}

if (requireAll && checked !== targets.length) {
  console.error(`consumer matrix checked ${checked}/${targets.length} required consumer(s)`);
  process.exitCode = 1;
}

console.log(`consumer matrix complete: checked ${checked}, skipped ${skipped}, root ${consumerRoot}`);

writeReport();

if (failed) process.exitCode = 1;

function writeReport(identityError) {
  if (!outputPath) return;
  const resolvedOutputPath = resolve(outputPath);
  mkdirSync(dirname(resolvedOutputPath), { recursive: true });
  writeFileSync(
    resolvedOutputPath,
    `${JSON.stringify(
      {
        schemaVersion: 1,
        dependencyMode: internalSource ? "internal-source" : declaredSDK ? "declared" : "candidate-source",
        ...(internalSource ? { workspaceRoot, workspaceInputs: internalInputs() } : {}),
        contractsVersion: packageVersion(),
        contractsRevision,
        expectedContracts,
        ...(identityError ? { identityError } : {}),
        contractsRoot,
        consumerRoot,
        requireAll,
        dryRun,
        status: failed ? "failed" : dryRun ? "dry-run" : skipped ? "incomplete" : "passed",
        checked,
        skipped,
        failed,
        results,
      },
      null,
      2,
    )}\n`,
  );
}

function verifyContractsIdentity() {
  const { head, sourceHash } = expectedContracts;
  if (head === undefined && sourceHash === undefined) return;
  if (!head || !/^[0-9a-f]{40}$/.test(head)) throw new Error("--contracts-sha must be a full lowercase 40-character commit SHA");
  if (sourceHash !== undefined && !/^[0-9a-f]{64}$/.test(sourceHash)) throw new Error("--contracts-source-hash must be a SHA-256 digest");
  if (!contractsRevision || contractsRevision.head !== head) throw new Error("contracts candidate SHA mismatch");
  if (sourceHash !== undefined ? contractsRevision.sourceHash !== sourceHash : contractsRevision.files.length > 0) {
    throw new Error(sourceHash === undefined ? "contracts candidate has uncommitted source; bind --contracts-source-hash as well" : "contracts candidate source hash mismatch");
  }
}

function verifyRecoveryControls() {
  if (requestedContractsRoot === undefined && controlSHA === undefined) return;
  if (expectedContracts.sourceHash !== undefined) throw new Error("Recovery requires an unmodified tagged source, not a source hash override");
  if (!requestedContractsRoot || !expectedContracts.head || !/^[a-f0-9]{40}$/.test(controlSHA ?? "")
      || process.env.GITHUB_REPOSITORY !== "opensoha/soha" || process.env.GITHUB_EVENT_NAME !== "workflow_dispatch"
      || process.env.GITHUB_REF !== "refs/heads/main" || process.env.NPM_PUBLISH_MODE !== "recover"
      || process.env.GITHUB_WORKFLOW_REF !== "opensoha/soha/.github/workflows/contracts-release.yml@refs/heads/main"
      || process.env.GITHUB_SHA !== controlSHA) {
    throw new Error("Separate consumer controls require the exact Root main recovery workflow and source SHA");
  }
  const controls = revision(toolContractsRoot);
  if (!controls || controls.head !== controlSHA || controls.files.length !== 0) {
    throw new Error("Consumer control checkout differs from the bound clean workflow SHA");
  }
  if (realpathSync(workspaceRoot) === realpathSync(dirname(toolContractsRoot))) {
    throw new Error("Recovery source and consumer controls must be separate checkouts");
  }
}

function npmCommands() {
  return [
    ["npm", ["install", "--package-lock-only", "--ignore-scripts", "--no-audit", "--no-fund", contractsTarballPlaceholder]],
    ["npm", ["ci"]],
    ["npm", ["run", "build"]],
  ];
}

function nativePlan(dir) {
  const files = ["real_engine_integration_test.go", "real_udp_integration_test.go"]
    .map((name) => lstatSync(join(dir, "internal/networkproxyruntime", name), { throwIfNoEntry: false }));
  if (files.every((file) => !file)) return { qualification: { status: "not-applicable", reason: "fixed source has no native suite" } };
  if (!files.every((file) => file?.isFile())) throw new Error("Core native suite is partial or not regular source files");
  if (!internalSource && !declaredSDK) throw new Error("external candidate Core native qualification is unsupported: refusing to substitute its embedded SDK for the producer");
  const helper = join(dir, "scripts/run-proxy-native-tests.py");
  if (!lstatSync(helper, { throwIfNoEntry: false })?.isFile()) throw new Error("Core native suite requires its owning run-proxy-native-tests.py helper");
  const mode = internalSource ? "source" : "declared";
  return { helper, mode, qualification: { status: dryRun ? "dry-run" : "pending", sdkMode: mode } };
}

function nativeCommand(native, receiptPath) {
  return ["python3", [native.helper, "--sdk-mode", native.mode, "--out", receiptPath,
    ...(allowRemoteNativeDocker ? ["--allow-remote-docker"] : [])]];
}

function verifyNativeReceipt(receipt, mode, receiptPath, sourceRevision) {
  if (receipt?.schemaVersion !== "proxy-native-gate/v1" || receipt.result !== "PASS" || receipt.sdk?.mode !== mode
      || receipt.terminalTests !== 26 || !/^[a-f0-9]{32}$/.test(receipt.runId ?? "")
      || !sourceRevision || receipt.head !== sourceRevision.head
      || !/^[a-f0-9]{64}$/.test(receipt.sourceArchiveSHA256 ?? "")
      || !/^[a-f0-9]{64}$/.test(receipt.workingTreeSHA256 ?? "")) {
    throw new Error("native qualification receipt identity/mode/result/26-scenario mismatch");
  }
  if (!confirmedNativeCleanup(receipt)) throw new Error("native qualification cleanup is incomplete or has unaccounted resource intents");
  for (const [profile, count, scopes] of [
    ["dataplane", 23, [["TestRealEngineIntegration", 22], ["TestRealUDPIntegration", 6]]],
    ["parser", 3, [["TestRealKernelPreflightIntegration", 3]]],
  ]) {
    const value = receipt.profiles?.[profile];
    if (!value || value.exitCode !== 0 || value.attachExitCode !== 0 || value.evidence?.result !== "PASS"
        || value.evidence.terminalTests !== count || !Array.isArray(value.evidence.scopes)
        || value.evidence.scopes.length !== scopes.length
        || scopes.some(([parent, children]) => !value.evidence.scopes.some((scope) =>
          scope.result === "PASS" && scope.parent === parent && scope.children === children))) {
      throw new Error(`native qualification ${profile} receipt is missing complete required scenarios`);
    }
    for (const [field, suffix] of [["log", ".go.json"], ["stderr", ".stderr.log"]]) {
      const expected = join(dirname(receiptPath), `receipt.${profile}${suffix}`);
      if (value[field] !== expected || !lstatSync(expected, { throwIfNoEntry: false })?.isFile()) {
        throw new Error(`native qualification ${profile} ${field} must be this run's owned artifact`);
      }
    }
  }
}

function confirmedNativeCleanup(receipt) {
  const resources = receipt?.resources;
  const cleanup = receipt?.cleanup;
  return Array.isArray(resources) && resources.length > 0 && Array.isArray(cleanup) && cleanup.length === resources.length
    && !receipt.cleanupError && !receipt.receiptWriteErrors?.length
    && resources.every((resource) => ["container", "network", "image"].includes(resource.kind)
      && typeof resource.name === "string" && /^(sha256:)?[a-f0-9]{64}$/.test(resource.id ?? "")
      && cleanup.filter((entry) => entry.kind === resource.kind && entry.name === resource.name && entry.id === resource.id
        && entry.image === resource.image && entry.network === resource.network
        && ["PASS", "ALREADY_ABSENT"].includes(entry.result)).length === 1);
}

// Include uncommitted source: a HEAD alone does not identify a candidate worktree.
function revision(dir) {
  const head = spawnSync("git", ["-C", dir, "rev-parse", "HEAD"], { encoding: "utf8" });
  if (head.status !== 0) return null;
  const root = spawnSync("git", ["-C", dir, "rev-parse", "--show-toplevel"], { encoding: "utf8" }).stdout.trim();
  const git = (args) => spawnSync("git", ["-C", root, ...args], { encoding: "utf8" });
  const tracked = git(["-c", "core.filemode=true", "diff", "HEAD", "--name-only", "-z"]);
  const untracked = git(["ls-files", "--others", "--exclude-standard", "-z"]);
  if (tracked.status !== 0 || untracked.status !== 0) throw new Error(`cannot identify candidate source at ${dir}`);
  const paths = tracked.stdout + untracked.stdout;
  const files = [...new Set(paths.split("\0").filter(Boolean))].sort().map((path) => {
    const file = join(root, path);
    const stat = lstatSync(file, { throwIfNoEntry: false });
    if (!stat) return { path, type: "deleted", mode: null, sha256: null };
    const symlink = stat.isSymbolicLink();
    if (!symlink && !stat.isFile()) throw new Error(`unsupported candidate source entry: ${path}`);
    return {
      path,
      type: symlink ? "symlink" : "file",
      mode: symlink ? "120000" : stat.mode & 0o100 ? "100755" : "100644",
      sha256: createHash("sha256").update(symlink ? readlinkSync(file, { encoding: "buffer" }) : readFileSync(file)).digest("hex"),
    };
  });
  return { head: head.stdout.trim(), files, sourceHash: createHash("sha256").update(JSON.stringify({ head: head.stdout.trim(), files })).digest("hex") };
}

function selectedConsumers(argv) {
  const names = [];
  for (let i = 0; i < argv.length; i += 1) {
    if (argv[i] === "--consumer" && argv[i + 1]) {
      names.push(argv[i + 1]);
      i += 1;
    }
  }
  if (process.env.SOHA_CONSUMER) {
    names.push(...process.env.SOHA_CONSUMER.split(",").map((name) => name.trim()).filter(Boolean));
  }
  return [...new Set(names)];
}

function valueArg(name) {
  const prefix = `${name}=`;
  const value = args.find((arg) => arg.startsWith(prefix));
  if (value) {
    return value.slice(prefix.length);
  }
  const index = args.indexOf(name);
  if (index < 0) return undefined;
  if (!args[index + 1] || args[index + 1].startsWith("--")) throw new Error(`${name} requires a value`);
  return args[index + 1];
}

function packageVersion() {
  const packageJson = JSON.parse(readFileSync(join(contractsRoot, "package.json"), "utf8"));
  return packageJson.version;
}

async function packContracts() {
  const packageDir = await mkdtemp(join(tmpdir(), "opensoha-contracts-pack-"));
  try {
    run("npm", ["pack", "--silent", "--pack-destination", packageDir], contractsRoot, process.env);
    return packageDir;
  } catch (error) {
    if (process.env.OPENSOHA_KEEP_VERIFY_ARTIFACTS !== "1") await rm(packageDir, { recursive: true, force: true });
    throw error;
  }
}

function contractsTarball(packageDir) {
  return join(packageDir, `opensoha-contracts-${packageVersion()}.tgz`);
}

function declaredSDKRequirement(consumerDir) {
  const manifest = readFileSync(join(consumerDir, "go.mod"), "utf8");
  const requirements = [...manifest.replace(/\/\/[^\n]*/g, "").matchAll(/^\s*require[ \t]+(?:\(([^)]*)\)|([^\n]+))/gm)]
    .flatMap((match) => (match[1] ?? match[2]).split("\n"));
  const paths = requirements.map((line) => line.trim().split(/\s+/))
    .filter(([name, version, extra]) => ["github.com/opensoha/soha-contracts", "github.com/opensoha/soha/contracts"].includes(name) && version?.startsWith("v") && !extra)
    .map(([name, version]) => ({ name, version }));
  if (paths.length !== 1) throw new Error("consumer must declare exactly one supported contracts module");
  return paths[0];
}

async function archivedNpmEnv(dir, inherited) {
  const manifest = JSON.parse(readFileSync(join(dir, "package.json"), "utf8"));
  const lock = JSON.parse(readFileSync(join(dir, "package-lock.json"), "utf8"));
  const declared = "git+https://github.com/opensoha/soha-contracts.git#4aef3ea31f6a892c36473e58908652b571cc2813";
  const sdk = lock.packages?.["node_modules/@opensoha/contracts"];
  if (![manifest.dependencies?.["@opensoha/contracts"], lock.packages?.[""]?.dependencies?.["@opensoha/contracts"], sdk?.resolved]
    .some(value => typeof value === "string" && /github\.com[:/]opensoha\/soha-contracts(?:[.#/]|$)/.test(value))) return { env: inherited };
  if (manifest.dependencies?.["@opensoha/contracts"] !== declared
      || lock.packages?.[""]?.dependencies?.["@opensoha/contracts"] !== declared
      || sdk?.resolved !== declared || sdk.version !== "0.1.29"
      || sdk.integrity !== "sha512-vTMIG6wW3xAXpScHku4FfpKpQvYlHafJEg5uAuXmNtVhTW/4j3YzRsuPkyylR6CAqkdUV6N6QyhHzIkmq4S6mQ==") {
    throw new Error("Declared npm SDK does not match the archived commit and integrity");
  }
  const count = inherited.GIT_CONFIG_COUNT ?? "0";
  const urls = ["https://github.com/opensoha/soha-contracts.git",
    "ssh://git@github.com/opensoha/soha-contracts.git", "git@github.com:opensoha/soha-contracts.git"];
  if (!/^\d+$/.test(count) || !Number.isSafeInteger(Number(count) + urls.length)
      || Number(count) + urls.length > 2147483647) throw new Error("Invalid inherited GIT_CONFIG_COUNT");
  const directory = await mkdtemp(join(tmpdir(), "opensoha-declared-sdk-"));
  const mirror = pathToFileURL(directory).href;
  const env = { ...inherited, GIT_CONFIG_COUNT: String(Number(count) + urls.length) };
  // The unchanged Git object lives in Root history; only its transport changes, never the lock.
  for (const [offset, url] of urls.entries()) {
    const index = Number(count) + offset;
    env[`GIT_CONFIG_KEY_${index}`] = `url.${mirror}.insteadOf`;
    env[`GIT_CONFIG_VALUE_${index}`] = url;
  }
  return { directory, env, sdk: { name: "@opensoha/contracts", version: sdk.version, resolved: sdk.resolved,
    revision: declared.split("#")[1], integrity: sdk.integrity, mirrorRepository: "https://github.com/opensoha/soha.git" } };
}

function declaredSDKModule(consumerDir) {
  return declaredSDKRequirement(consumerDir).name;
}

async function goWorkspaceEnv(consumerDir) {
  consumerDir = realpathSync(consumerDir);
  const modulePath = declaredSDKModule(consumerDir);
  const sourceModule = readFileSync(join(contractsRoot, "go.mod"), "utf8").match(/^module (\S+)$/m)?.[1];
  if (modulePath !== sourceModule) throw new Error("candidate SDK module identity differs from consumer; migrate imports/pin or use the matching legacy SDK checkout");
  const workDir = await mkdtemp(join(tmpdir(), "opensoha-consumer-work-"));
  const goWork = join(workDir, "go.work");
  const env = { ...process.env, GOWORK: goWork };
  try {
    run("go", ["work", "init", consumerDir], workDir, { ...process.env, GOWORK: "off" });
    run("go", ["work", "edit", `-replace=${modulePath}=${contractsRoot}`], workDir, env);
    return { env, directory: workDir };
  } catch (error) {
    if (process.env.OPENSOHA_KEEP_VERIFY_ARTIFACTS !== "1") await rm(workDir, { recursive: true, force: true });
    throw error;
  }
}

function run(command, args, cwd, env) {
  const label = `${basename(cwd)}$ ${command} ${args.join(" ")}`;
  console.log(label);
  const result = spawnSync(command, args, {
    cwd,
    env,
    encoding: "utf8",
    stdio: "inherit",
  });
  if (result.status !== 0) {
    throw new Error(`${label} failed with status ${result.status}`);
  }
}


function verifyDeclaredGoSDK(dir, env) {
  const modulePath = declaredSDKModule(dir);
  const result = spawnSync("go", ["list", "-m", "-json", modulePath], { cwd: dir, env, encoding: "utf8" });
  if (result.status !== 0) throw new Error(`cannot resolve declared contracts module for ${basename(dir)}: ${result.stderr ?? result.error?.message ?? ""}`);
  const module = JSON.parse(result.stdout);
  if (module.Replace || !module.Version) throw new Error(`declared contracts module must have a version and checksum without replacement: ${basename(dir)}`);
  const downloaded = spawnSync("go", ["mod", "download", "-json", modulePath], { cwd: dir, env, encoding: "utf8" });
  if (downloaded.status !== 0) throw new Error(`cannot download declared contracts module for ${basename(dir)}: ${downloaded.stderr ?? downloaded.error?.message ?? ""}`);
  const resolved = JSON.parse(downloaded.stdout);
  if (!resolved.Sum || resolved.Version !== module.Version || (module.Sum && resolved.Sum !== module.Sum)) throw new Error("declared SDK checksum/version mismatch");
  console.log(`declared SDK: ${resolved.Version} ${resolved.Sum}; GOWORK=off, readonly modules`);
}

function internalInputs() {
  const packageInputs = pnpmSource ? ["pnpm-workspace.yaml", "pnpm-lock.yaml"] : ["package-lock.json"];
  const inputs = ["go.work", "go.work.sum", "package.json", ...packageInputs, "go.mod", "go.sum",
    "contracts/package.json", "contracts/go.mod", "contracts/go.sum", "web/package.json",
    "cli/go.mod", "cli/go.sum", "agent/go.mod", "agent/go.sum", "cli/npm/cli/package.json", "connectors/package.json", "plugin-sdk/ui/package.json",
    "skills/tools/validate_assets.py", "skills/catalog/compatibility-matrix.json",
    "contracts/skills/skill-manifest.schema.json", "contracts/presets/mcp-preset.schema.json",
    "contracts/profiles/agent-profile.schema.json", "contracts/auth/permission-catalog.json",
    "internal/application/aigateway/catalog.go", "internal/domain/cluster/capabilities.go"];
  return Object.fromEntries(inputs.map((path) => [path, existsSync(join(workspaceRoot, path))
    ? createHash("sha256").update(readFileSync(join(workspaceRoot, path))).digest("hex") : null]));
}
