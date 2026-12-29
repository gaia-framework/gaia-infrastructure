#!/usr/bin/env python3
"""Restrict the Linux node's effective containerd RuntimeDefault for a headless workload."""

import argparse
import copy
import hashlib
import json
import operator
from pathlib import Path

ALLOW = "SCMP_ACT_ALLOW"
DENY_ACTIONS = {"SCMP_ACT_ERRNO", "SCMP_ACT_KILL", "SCMP_ACT_KILL_THREAD", "SCMP_ACT_KILL_PROCESS", "SCMP_ACT_TRAP"}
ARCHITECTURES = {
    "amd64": ("SCMP_ARCH_X86_64", {"SCMP_ARCH_X86", "SCMP_ARCH_X32"}),
    "arm64": ("SCMP_ARCH_AARCH64", {"SCMP_ARCH_ARM"}),
}
SOCKETS = {"socket", "socketpair"}
EXCLUDED = {"socketcall", "io_uring_setup", "io_uring_enter", "io_uring_register", "pidfd_getfd"}
AF_UNIX = 1
COMPARISONS = {
    "SCMP_CMP_EQ": operator.eq, "SCMP_CMP_NE": operator.ne,
    "SCMP_CMP_LT": operator.lt, "SCMP_CMP_LE": operator.le,
    "SCMP_CMP_GT": operator.gt, "SCMP_CMP_GE": operator.ge,
}


def permits_unix(arg):
    """Evaluate an existing predicate for socket domain AF_UNIX before narrowing it."""
    if arg["op"] == "SCMP_CMP_MASKED_EQ":
        return AF_UNIX & arg["value"] == arg.get("valueTwo", 0)
    if arg["op"] not in COMPARISONS:
        raise ValueError(f"unsupported domain comparison {arg['op']}")
    return COMPARISONS[arg["op"]](AF_UNIX, arg["value"])


def append_allowed_rule(rule, syscalls, unix_allowed):
    if not set(rule) <= {"names", "action", "args", "errnoRet"}:
        raise ValueError("expected resolved OCI syscall rules from the runtime")
    ordinary = [name for name in rule["names"] if name not in SOCKETS | EXCLUDED]
    if ordinary:
        syscalls.append({**rule, "names": ordinary})
    sockets = [name for name in rule["names"] if name in SOCKETS]
    args = rule.get("args") or []
    if sockets and all(permits_unix(arg) for arg in args if arg["index"] == 0):
        restricted = [arg for arg in args if arg["index"] != 0]
        restricted.append({"index": 0, "value": AF_UNIX, "op": "SCMP_CMP_EQ"})
        syscalls.append({**rule, "names": sockets, "args": restricted})
        unix_allowed.update(sockets)


def workload_profile(baseline, architecture="amd64"):
    if baseline.get("defaultAction") not in DENY_ACTIONS:
        raise ValueError("expected a deny-by-default RuntimeDefault")
    native, compatibility = ARCHITECTURES[architecture]
    configured = set(baseline.get("architectures", []))
    if native not in configured or not configured <= compatibility | {native}:
        raise ValueError(f"expected a RuntimeDefault from a native {architecture} node")
    if not baseline.get("syscalls"):
        raise ValueError("expected the node's full effective RuntimeDefault rules")
    result = copy.deepcopy(baseline)
    result["architectures"] = [native]
    result["syscalls"] = []
    unix_allowed = set()
    for rule in baseline["syscalls"]:
        if rule["action"] != ALLOW:
            if rule["action"] not in DENY_ACTIONS:
                raise ValueError(f"unexpected rule action {rule['action']}")
            result["syscalls"].append(rule)
            continue
        append_allowed_rule(rule, result["syscalls"], unix_allowed)
    if unix_allowed != SOCKETS:
        raise ValueError("the supplied baseline does not permit the required AF_UNIX socket calls")
    return result


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--architecture", choices=ARCHITECTURES, default="amd64", help="native architecture of the sampled execution node")
    cli.add_argument("--sandbox-dir", type=Path, help="new directory for the two native amd64 Kata policy blobs")
    cli.add_argument("baseline", type=Path, help="CRI inspect info.runtimeSpec.linux.seccomp JSON object")
    cli.add_argument("output", type=Path, help="new OCI seccomp profile path")
    options = cli.parse_args()
    source = options.baseline.read_bytes()
    baseline = json.loads(source.decode("utf-8-sig"))
    profile = workload_profile(baseline, options.architecture)
    content = (json.dumps(profile, sort_keys=True, indent=2) + "\n").encode()
    if options.sandbox_dir:
        from compile_sandbox_policies import write_sandbox_policies

        if options.output.exists():
            raise FileExistsError(options.output)
        write_sandbox_policies(baseline, profile, options.sandbox_dir)
    with options.output.open("xb") as output:
        output.write(content)
    print("baseline sha256", hashlib.sha256(source).hexdigest())
    print("workload sha256", hashlib.sha256(content).hexdigest())


if __name__ == "__main__":
    main()
