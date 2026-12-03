import { lstatSync, readFileSync, realpathSync } from "node:fs";
import { basename, dirname, join } from "node:path";
import { pathToFileURL } from "node:url";

export function verifyNativeReceipt(receipt, mode, receiptPath, expectedHead) {
  if (receipt?.schemaVersion !== "proxy-native-gate/v1" || receipt.result !== "PASS" || receipt.sdk?.mode !== mode
      || receipt.terminalTests !== 26 || !/^[a-f0-9]{32}$/.test(receipt.runId ?? "")
      || !/^[a-f0-9]{40}$/.test(expectedHead ?? "") || receipt.head !== expectedHead
      || !/^[a-f0-9]{64}$/.test(receipt.sourceArchiveSHA256 ?? "")
      || !/^[a-f0-9]{64}$/.test(receipt.workingTreeSHA256 ?? "")) {
    throw new Error("native qualification receipt identity/mode/result/26-scenario mismatch");
  }
  if (!confirmedNativeCleanup(receipt)) throw new Error("native qualification cleanup is incomplete or has unaccounted resource intents");
  const stem = basename(receiptPath, ".json");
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
      const expected = join(dirname(receiptPath), `${stem}.${profile}${suffix}`);
      if (value[field] !== expected || !lstatSync(expected, { throwIfNoEntry: false })?.isFile()) {
        throw new Error(`native qualification ${profile} ${field} must be this run's owned artifact`);
      }
    }
  }
}

export function confirmedNativeCleanup(receipt) {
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

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const args = process.argv.slice(2);
  const [requestedPath, mode, expectedHead] = args;
  if (args.length !== 3 || !requestedPath?.endsWith(".json") || !["source", "declared"].includes(mode)) {
    throw new Error("usage: verify-native-receipt.mjs <receipt.json> <source|declared> <commit-sha>");
  }
  const receiptPath = join(realpathSync(dirname(requestedPath)), basename(requestedPath));
  if (!lstatSync(receiptPath, { throwIfNoEntry: false })?.isFile()) {
    throw new Error("native qualification did not produce a fresh regular receipt");
  }
  verifyNativeReceipt(JSON.parse(readFileSync(receiptPath, "utf8")), mode, receiptPath, expectedHead);
  console.log(`Native proxy receipt verified for ${expectedHead}`);
}
