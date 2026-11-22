#!/usr/bin/env python3
"""Deterministic, read-only local Soha CLI smoke check with root-cause diagnostics.

Executes the baseline sequence from .agents/references/local-verification.md without
reading ~/.soha/config.json directly or echoing credentials/tokens.
"""

import argparse
import json
from pathlib import Path
import re
import shutil
import subprocess
import sys
import urllib.error
import urllib.request

SECRET_PATTERNS = (
    (re.compile(r"(?i)(bearer\s+)[A-Za-z0-9._~+/=-]+"), r"\1[REDACTED]"),
    (re.compile(r"(?i)(\bsoha_token\s*=\s*)[^\s\"']+"), r"\1[REDACTED]"),
    (re.compile(r"\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b"), "[REDACTED_JWT]"),
    (re.compile(r"\bsk-[A-Za-z0-9_-]{12,}\b"), "[REDACTED_KEY]"),
    (
        re.compile(
            r'(?i)("(?:[a-z0-9_]*_?)?(?:token|api_?key|password|secret)"\s*:\s*")[^"]*(")'
        ),
        r"\1[REDACTED]\2",
    ),
)


def redact_text(text: str) -> str:
    cleaned = text or ""
    for pattern, replacement in SECRET_PATTERNS:
        cleaned = pattern.sub(replacement, cleaned)
    return cleaned.strip()


def probe_readyz(server: str, timeout_seconds: float) -> tuple[bool, str]:
    url = server.rstrip("/") + "/readyz"
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    request = urllib.request.Request(url, method="GET")
    try:
        with opener.open(request, timeout=timeout_seconds) as response:
            status = getattr(response, "status", 200)
            if 200 <= status < 300:
                return True, f"HTTP {status}"
            return False, f"HTTP {status}"
    except (urllib.error.URLError, TimeoutError, OSError) as error:
        return False, redact_text(str(error))


def run_cmd(args: list[str], timeout_seconds: float = 15.0) -> subprocess.CompletedProcess[str]:
    try:
        return subprocess.run(
            args,
            text=True,
            capture_output=True,
            timeout=timeout_seconds,
            stdin=subprocess.DEVNULL,
        )
    except subprocess.TimeoutExpired as exc:
        out = exc.stdout if isinstance(exc.stdout, str) else (exc.stdout or b"").decode(errors="replace")
        err = exc.stderr if isinstance(exc.stderr, str) else (exc.stderr or b"").decode(errors="replace")
        detail = f"Command timed out after {timeout_seconds}s"
        return subprocess.CompletedProcess(
            args=args,
            returncode=124,
            stdout=out,
            stderr=f"{err}\n{detail}".strip() if err else detail,
        )


def extract_items(payload: object) -> list[dict]:
    if isinstance(payload, list):
        return [item for item in payload if isinstance(item, dict)]
    if isinstance(payload, dict):
        for key in ("items", "upstreams", "routes", "modelRoutes", "data", "result"):
            nested = payload.get(key)
            if isinstance(nested, list):
                return [item for item in nested if isinstance(item, dict)]
            if isinstance(nested, dict):
                found = extract_items(nested)
                if found:
                    return found
    return []


def is_auth_failure(output: str) -> bool:
    lowered = output.casefold()
    return any(
        token in lowered
        for token in ("401", "unauthorized", "unauthenticated", "not logged in", "token expired")
    )


def run_smoke(
    *,
    repo_root: Path,
    soha_bin: str,
    profile: str,
    server: str,
    timeout_flag: str,
    check_ai: bool,
    allow_commit_mismatch: bool,
    readyz_fn=probe_readyz,
    runner=run_cmd,
) -> tuple[int, dict]:
    repo_root = repo_root.resolve()
    resolved_bin_str = shutil.which(soha_bin) if "/" not in soha_bin else soha_bin
    if not resolved_bin_str or not Path(resolved_bin_str).exists():
        return 1, {
            "status": "failed",
            "failureStage": "binary",
            "reason": "cli_binary_missing",
            "cliPath": soha_bin,
            "hint": "Build and install the local CLI first via 'make -C soha/cli install-local'.",
        }

    resolved_bin = Path(resolved_bin_str).resolve()
    if resolved_bin == (repo_root / "bin/soha").resolve():
        return 1, {
            "status": "failed",
            "failureStage": "binary",
            "reason": "wrong_binary_server_not_cli",
            "cliPath": str(resolved_bin),
            "hint": "soha/bin/soha is the Core server binary; install and invoke ~/.local/bin/soha via 'make -C soha/cli install-local'.",
        }

    ready_ok, ready_detail = readyz_fn(server, 5.0)
    if not ready_ok:
        return 1, {
            "status": "failed",
            "failureStage": "readyz",
            "reason": "server_unreachable",
            "server": server,
            "detail": ready_detail,
            "hint": "Local /readyz failed; check Soha Core server and PostgreSQL before attributing failures to the CLI.",
        }

    ver_proc = runner([str(resolved_bin), "version", "--json"])
    if ver_proc.returncode != 0:
        return 1, {
            "status": "failed",
            "failureStage": "version",
            "reason": "cli_version_failed",
            "cliPath": str(resolved_bin),
            "detail": redact_text(ver_proc.stderr or ver_proc.stdout),
        }
    try:
        version_info = json.loads(ver_proc.stdout)
    except json.JSONDecodeError:
        version_info = {"raw": redact_text(ver_proc.stdout)}

    cli_commit = str(version_info.get("commit", "")).strip()
    head_proc = runner(["git", "-C", str(repo_root), "rev-parse", "HEAD"])
    repo_head = head_proc.stdout.strip() if head_proc.returncode == 0 else ""

    if not repo_head and not allow_commit_mismatch:
        return 1, {
            "status": "failed",
            "failureStage": "version",
            "reason": "repo_head_unavailable",
            "repoRoot": str(repo_root),
            "detail": redact_text(head_proc.stderr or head_proc.stdout),
            "hint": "Unable to resolve repository HEAD via 'git -C <repo_root> rev-parse HEAD'; pass a valid --repo-root or --allow-commit-mismatch.",
        }

    if repo_head and cli_commit != repo_head and not allow_commit_mismatch:
        return 1, {
            "status": "failed",
            "failureStage": "version",
            "reason": "cli_commit_mismatch",
            "cliPath": str(resolved_bin),
            "cliCommit": cli_commit,
            "repoHead": repo_head,
            "hint": "Installed CLI commit differs from repository HEAD; run 'make -C soha/cli install-local'.",
        }

    prof_proc = runner([str(resolved_bin), "profile", "show", profile])
    if prof_proc.returncode != 0:
        return 1, {
            "status": "failed",
            "failureStage": "profile",
            "reason": "profile_missing_or_invalid",
            "profile": profile,
            "detail": redact_text(prof_proc.stderr or prof_proc.stdout),
            "hint": f"Configure and authenticate profile '{profile}' via 'soha login --server {server} --login <username> --profile {profile}'.",
        }

    steps = (
        ("diagnose", [str(resolved_bin), "diagnose", "--profile", profile, "--timeout", timeout_flag]),
        (
            "capabilities",
            [
                str(resolved_bin),
                "capabilities",
                "--profile",
                profile,
                "--output",
                "names",
                "--timeout",
                timeout_flag,
            ],
        ),
        (
            "governance_status",
            [
                str(resolved_bin),
                "tool",
                "call",
                "gateway.governance.status",
                "--profile",
                profile,
                "--input-json",
                "{}",
                "--timeout",
                timeout_flag,
            ],
        ),
    )

    capability_count = 0
    for stage, cmd in steps:
        proc = runner(cmd)
        if proc.returncode != 0:
            combined = redact_text((proc.stderr or "") + "\n" + (proc.stdout or ""))
            auth_err = is_auth_failure(combined)
            return 1, {
                "status": "failed",
                "failureStage": stage,
                "reason": "auth_required" if auth_err else f"{stage}_failed",
                "profile": profile,
                "server": server,
                "detail": combined[:400],
                "hint": (
                    f"Session expired or unauthorized; run 'soha login --server {server} --login <username> --profile {profile}' (never guess credentials or bypass auth)."
                    if auth_err
                    else f"Inspect '{stage}' failure against local server logs."
                ),
            }
        if stage == "capabilities":
            capability_count = len([line for line in proc.stdout.splitlines() if line.strip()])

    report = {
        "status": "passed",
        "cliPath": str(resolved_bin),
        "cliVersion": str(version_info.get("version", "")),
        "cliCommit": cli_commit,
        "repoHead": repo_head,
        "profile": profile,
        "server": server,
        "capabilityCount": capability_count,
        "aiChecked": check_ai,
    }

    if check_ai:
        up_proc = runner(
            [
                str(resolved_bin),
                "tool",
                "call",
                "gateway.relay.upstreams.list",
                "--profile",
                profile,
                "--input-json",
                "{}",
                "--timeout",
                timeout_flag,
            ]
        )
        rt_proc = runner(
            [
                str(resolved_bin),
                "tool",
                "call",
                "gateway.relay.model_routes.list",
                "--profile",
                profile,
                "--input-json",
                "{}",
                "--timeout",
                timeout_flag,
            ]
        )
        if up_proc.returncode != 0 or rt_proc.returncode != 0:
            return 1, {
                **report,
                "status": "failed",
                "failureStage": "ai_relay",
                "reason": "ai_relay_query_failed",
                "detail": redact_text((up_proc.stderr or "") + "\n" + (rt_proc.stderr or ""))[:400],
            }
        try:
            upstreams = extract_items(json.loads(up_proc.stdout))
            routes = extract_items(json.loads(rt_proc.stdout))
        except json.JSONDecodeError:
            upstreams, routes = [], []
        enabled_routes = [
            r for r in routes if r.get("enabled") is True or r.get("status") == "enabled"
        ]
        ai_ready = len(upstreams) > 0 and len(enabled_routes) > 0
        report.update(
            upstreamConfigured=len(upstreams) > 0,
            upstreamCount=len(upstreams),
            enabledRouteCount=len(enabled_routes),
            aiInferenceReady=ai_ready,
        )
        if not ai_ready:
            return 1, {
                **report,
                "status": "failed",
                "failureStage": "ai_relay",
                "reason": "ai_inference_not_configured",
                "hint": "Both an available LLM upstream and an enabled model route are required before claiming AI inference verification.",
            }

    return 0, report


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo-root", type=Path, default=Path(__file__).resolve().parents[2])
    parser.add_argument("--soha-bin", default=str(Path.home() / ".local/bin/soha"))
    parser.add_argument("--profile", default="local")
    parser.add_argument("--server", default="http://127.0.0.1:8080")
    parser.add_argument("--timeout", default="10s")
    parser.add_argument("--check-ai", action="store_true")
    parser.add_argument("--allow-commit-mismatch", action="store_true")
    args = parser.parse_args(argv)

    code, report = run_smoke(
        repo_root=args.repo_root,
        soha_bin=args.soha_bin,
        profile=args.profile,
        server=args.server,
        timeout_flag=args.timeout,
        check_ai=args.check_ai,
        allow_commit_mismatch=args.allow_commit_mismatch,
    )
    print(json.dumps(report, ensure_ascii=False, indent=2))
    return code


if __name__ == "__main__":
    sys.exit(main())
