"""Calculate the infrastructure version in a disposable Actions checkout."""
import json
import os
import re
import subprocess
import sys


def git(*args):
    return subprocess.check_output(["git", *args], text=True).strip()


def version(branch, sha):
    match = re.fullmatch(r"(?:release|hotfix)/((?:0|[1-9]\d*)(?:\.(?:0|[1-9]\d*)){2})", branch)
    if branch != "develop" and not match:
        raise ValueError("Use develop, release/X.Y.Z or hotfix/X.Y.Z.")

    # Ignore GitHub's synthetic branch name while calculating the exact event commit.
    git("switch", "-C", branch, sha)
    env = {k: v for k, v in os.environ.items() if not k.startswith("GITHUB_")}
    tool = os.environ.get("GITVERSION_EXE", "dotnet-gitversion")
    info = json.loads(subprocess.check_output(
        [tool, "/config", "GitVersion.yml", "/nonormalize", "/nocache", "/output", "json"],
        env=env, text=True,
    ))
    expected = re.escape(match[1]) + r"-beta\.\d+" if match else r"\d+\.\d+\.\d+-alpha\.\d+"
    if info["Sha"] != sha or info["BranchName"] != branch or not re.fullmatch(expected, info["SemVer"]):
        raise ValueError(f"Unexpected GitVersion result for {branch} at {sha}: {info['SemVer']}")
    return info["SemVer"]


def plan(branch, head, merge=None):
    if git("rev-parse", "HEAD") != (merge or head):
        raise ValueError("Checkout differs from the event.")
    if merge:
        parents = git("show", "-s", "--format=%P", merge).split()
        if len(parents) != 2 or parents[1] != head or branch == "develop":
            raise ValueError("Use a merge commit with the reviewed release or hotfix head as its second parent.")
    candidate = version(branch, head)
    if not merge:
        return candidate

    target = candidate.split("-")[0]
    tag = "v" + target
    previous = git("tag", "--merged", parents[0]).splitlines()
    for prior in previous:
        if re.fullmatch(r"v\d+\.\d+\.\d+", prior) and tuple(map(int, prior[1:].split("."))) >= tuple(map(int, target.split("."))):
            raise ValueError(f"{tag} must advance the existing stable version {prior}.")
    if git("tag", "--list", tag) and git("rev-parse", f"{tag}^{{commit}}") != merge:
        raise ValueError(f"{tag} already belongs to another commit.")
    return tag


if __name__ == "__main__":
    print(plan(*sys.argv[1:]))
