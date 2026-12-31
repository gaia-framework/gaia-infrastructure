"""Export the supported native OCI rules through the distribution's libseccomp bindings."""

import errno
import hashlib
from pathlib import Path
from tempfile import TemporaryDirectory

import seccomp


COMPARISONS = {
    "SCMP_CMP_NE": seccomp.NE, "SCMP_CMP_LT": seccomp.LT, "SCMP_CMP_LE": seccomp.LE,
    "SCMP_CMP_EQ": seccomp.EQ, "SCMP_CMP_GE": seccomp.GE, "SCMP_CMP_GT": seccomp.GT,
    "SCMP_CMP_MASKED_EQ": seccomp.MASKED_EQ,
}


def integer(value, maximum, minimum=0):
    if type(value) is not int or not minimum <= value <= maximum:
        raise ValueError(f"expected an integer between {minimum} and {maximum}")
    return value


def check_fields(item, allowed):
    if not isinstance(item, dict) or set(item) - allowed:
        raise ValueError(f"unsupported OCI fields; supported fields are {sorted(allowed)}")


def action(name, error_number=None):
    if name == "SCMP_ACT_ALLOW" and error_number is None:
        return seccomp.ALLOW
    if name == "SCMP_ACT_ERRNO":
        return seccomp.ERRNO(integer(errno.EPERM if error_number is None else error_number, 4095, 1))
    raise ValueError(f"unsupported sandbox action {name}")


def comparison(arg):
    check_fields(arg, {"index", "op", "value", "valueTwo"})
    op = COMPARISONS.get(arg["op"])
    if op is None:
        raise ValueError(f"unsupported comparison {arg['op']}")
    index = integer(arg["index"], 5)
    value = integer(arg["value"], 2**64 - 1)
    value_two = integer(arg.get("valueTwo", 0), 2**64 - 1)
    if op != seccomp.MASKED_EQ and value_two:
        raise ValueError("valueTwo is only meaningful for a masked comparison")
    return seccomp.Arg(index, op, value, value_two)


def resolve_syscall(name):
    if not isinstance(name, str) or not name.isascii() or not name.isidentifier():
        raise ValueError("invalid syscall name")
    syscall = seccomp.resolve_syscall(seccomp.Arch.NATIVE, name)
    if syscall == -1:
        raise ValueError(f"unknown syscall {name}")
    return syscall


def add_rules(rules, syscalls, default):
    explicit_defaults = set()
    exceptions = set()
    for rule in syscalls:
        check_fields(rule, {"names", "action", "args", "errnoRet"})
        if not isinstance(rule["names"], list) or not rule["names"]:
            raise ValueError("expected syscall names")
        rule_action = action(rule["action"], rule.get("errnoRet"))
        args = [comparison(arg) for arg in rule.get("args", [])]
        for name in rule["names"]:
            syscall = resolve_syscall(name)
            if rule_action == default:
                # libseccomp rejects a redundant rule with EACCES.
                explicit_defaults.add(syscall)
            else:
                exceptions.add(syscall)
                rules.add_rule(rule_action, name, *args)
    if explicit_defaults & exceptions:
        raise ValueError("explicit default and exception rules for the same syscall require policy review")


def compile_policy(policy, path):
    check_fields(policy, {"defaultAction", "defaultErrnoRet", "architectures", "syscalls"})
    if policy["architectures"] != ["SCMP_ARCH_X86_64"] or policy["defaultAction"] != "SCMP_ACT_ERRNO":
        raise ValueError("the sandbox compiler requires a native amd64, deny-by-default policy")
    if not policy["syscalls"]:
        raise ValueError("empty OCI policy")

    default = action(policy["defaultAction"], policy.get("defaultErrnoRet"))
    rules = seccomp.SyscallFilter(defaction=default)
    if not rules.exist_arch(seccomp.Arch.X86_64):
        raise ValueError("run the sandbox compiler on linux/amd64")
    add_rules(rules, policy["syscalls"], default)
    with path.open("xb") as output:
        rules.export_bpf(output)


def write_sandbox_policies(baseline, workload, directory):
    if directory.exists():
        raise FileExistsError(directory)
    # Only the native ABI is admitted in the VM. The supervisor retains its normal socket rules.
    supervisor = {**baseline, "architectures": workload["architectures"]}
    with TemporaryDirectory(dir=directory.parent) as temporary:
        pair = Path(temporary) / "policies"
        pair.mkdir()
        for role, policy in (("supervisor", supervisor), ("workload", workload)):
            compile_policy(policy, pair / f"{role}.bpf")
        pair.rename(directory)
    for role in ("supervisor", "workload"):
        print(f"{role} BPF sha256", hashlib.sha256((directory / f"{role}.bpf").read_bytes()).hexdigest())
