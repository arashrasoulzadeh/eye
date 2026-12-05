#!/usr/bin/env python3
"""Scan the checked-out Git tree and reachable history without publishing secrets."""
import argparse
import json
from pathlib import Path
import re
import subprocess
import tempfile

FINDINGS_EXIT = 23
# Reviewed: this commit provisions a disposable Compose tenant on 127.0.0.1
# using the same synthetic key in the two curl requests. Never exempt tree
# findings, other rules, paths, lines or commits.
REVIEWED_HISTORY = {
    ("curl-auth-header", ".github/workflows/e2e-compose.yml", line,
     "49840fbc3e976122674c229d3a491533479d1825")
    for line in (37, 42)
}


def summarize(report, scope):
    """Only allowlisted metadata leaves the disposable report directory."""
    data = json.loads(report.read_text())
    if not isinstance(data, list):
        raise ValueError("invalid scanner report")
    unresolved = 0
    reviewed = 0
    for item in data:
        if not isinstance(item, dict):
            raise ValueError("invalid scanner finding")
        rule = item["RuleID"]
        file = item["File"]
        line = item["StartLine"]
        commit = item.get("Commit", "")
        if (not isinstance(rule, str) or not re.fullmatch(r"[a-zA-Z0-9._-]{1,128}", rule)
                or not isinstance(file, str) or not file
                or type(line) is not int or line < 1
                or not isinstance(commit, str)
                or (commit and not re.fullmatch(r"[0-9a-f]{40,64}", commit))):
            raise ValueError("invalid scanner finding metadata")
        if scope == "history" and (rule, file, line, commit) in REVIEWED_HISTORY:
            reviewed += 1
            continue
        unresolved += 1
        print(json.dumps({"scope": scope, "rule": rule, "file": file[:512],
                          "line": line, "commit": commit}, ensure_ascii=True))
    print(f"SECRET_AUDIT scope={scope} findings={unresolved} reviewed_fixture_findings={reviewed}")
    return unresolved


def scan(scanner, scope, path, work, extra=()):
    report = work / (scope + ".json")
    # Ignore repository-side allow comments; a finding is not dismissed
    # until separately reviewed. Do not retain scanner stdout/stderr.
    result = subprocess.run(
        [scanner, "git" if scope == "history" else "dir", "--redact=100",
         "--no-banner", "--no-color", "--log-level=error",
         "--exit-code", str(FINDINGS_EXIT), "--report-format=json",
         "--report-path", str(report), "--ignore-gitleaks-allow",
         "--config", str(work / "default.toml"),
         "--gitleaks-ignore-path", str(work / "empty.ignore"),
         "--timeout", "480", *extra, str(path)],
        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=500,
        check=False,
    )
    if result.returncode not in (0, FINDINGS_EXIT) or not report.is_file():
        raise RuntimeError("secret scanner did not complete successfully")
    count = summarize(report, scope)
    raw_count = len(json.loads(report.read_text()))
    if (result.returncode == FINDINGS_EXIT) != (raw_count > 0):
        raise RuntimeError("secret scanner exit and report disagree")
    return count


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--scanner", default="gitleaks")
    parser.add_argument("--repo", type=Path, default=Path.cwd())
    parser.add_argument("--all-refs", action="store_true")
    args = parser.parse_args()
    root = args.repo.resolve()
    # Full depth is mandatory: a shallow scan must not look complete.
    shallow = subprocess.check_output(
        ["git", "-C", str(root), "rev-parse", "--is-shallow-repository"],
        text=True,
    ).strip()
    if shallow != "false":
        raise RuntimeError("full Git history is required")
    with tempfile.TemporaryDirectory(prefix="eye-secret-audit-") as directory:
        work = Path(directory)
        # Explicit default config, no implicit project allowlist or ignore
        # file. Temporary reports never become build artifacts.
        (work / "default.toml").write_text("[extend]\nuseDefault = true\n")
        (work / "empty.ignore").touch()
        tree = work / "tree"
        tree.mkdir()
        # Git archive excludes untracked working-directory credentials.
        with subprocess.Popen(["git", "-C", str(root), "archive", "HEAD"],
                              stdout=subprocess.PIPE) as archive:
            subprocess.run(["tar", "-xf", "-", "-C", str(tree)],
                           stdin=archive.stdout, check=True)
            archive.stdout.close()
            if archive.wait():
                raise RuntimeError("could not archive tracked tree")
        count = scan(args.scanner, "tree", tree, work)
        count += scan(args.scanner, "history", root, work,
                      ("--log-opts=" + ("--all" if args.all_refs else "HEAD"),))
        return 1 if count else 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except Exception:
        # Never print a raw report, matched line, or subprocess error.
        print("secret audit failed to complete; inspect scanner configuration")
        raise SystemExit(2)
