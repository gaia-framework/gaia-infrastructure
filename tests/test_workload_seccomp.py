"""Checks for narrowing a node's effective containerd policy for a headless workspace."""

import copy
import importlib.util
import unittest
from pathlib import Path


path = Path(__file__).resolve().parents[1] / "gitops/examples/computers/pods/make-workload-seccomp.py"
spec = importlib.util.spec_from_file_location("workload_seccomp", path)
seccomp = importlib.util.module_from_spec(spec)
spec.loader.exec_module(seccomp)


class WorkloadSeccompTest(unittest.TestCase):
    def setUp(self):
        self.unix_predicate = {"index": 0, "value": 1, "op": "SCMP_CMP_EQ"}
        self.type_predicate = {"index": 1, "value": 2, "op": "SCMP_CMP_NE"}
        self.baseline = {
            "defaultAction": "SCMP_ACT_ERRNO",
            "architectures": ["SCMP_ARCH_X86_64", "SCMP_ARCH_X86"],
            "syscalls": [
                {"action": seccomp.ALLOW, "names": ["close", "socket", *sorted(seccomp.EXCLUDED)]},
                {"action": seccomp.ALLOW, "names": ["socketpair"], "args": [self.type_predicate]},
                {"action": "SCMP_ACT_ERRNO", "names": ["open_by_handle_at"], "errnoRet": 1},
            ],
        }

    def test_narrows_real_rules_without_changing_other_arguments_or_the_source(self):
        previous = copy.deepcopy(self.baseline)
        actual = seccomp.workload_profile(self.baseline)
        self.assertEqual(self.baseline, previous)
        self.assertEqual(actual["defaultAction"], "SCMP_ACT_ERRNO")
        self.assertEqual(actual["architectures"], ["SCMP_ARCH_X86_64"])
        self.assertEqual(actual["syscalls"], [
            {"action": seccomp.ALLOW, "names": ["close"]},
            {"action": seccomp.ALLOW, "names": ["socket"], "args": [self.unix_predicate]},
            {"action": seccomp.ALLOW, "names": ["socketpair"], "args": [self.type_predicate, self.unix_predicate]},
            self.baseline["syscalls"][-1],
        ])

    def test_refuses_to_widen_a_domain_restriction(self):
        self.baseline["syscalls"][1]["args"] = [{"index": 0, "op": "SCMP_CMP_MASKED_EQ", "value": 255, "valueTwo": 2}]
        with self.assertRaisesRegex(ValueError, "required AF_UNIX"):
            seccomp.workload_profile(self.baseline)

    def test_arm64_requires_its_own_baseline_and_keeps_only_its_native_abi(self):
        with self.assertRaisesRegex(ValueError, "native arm64"):
            seccomp.workload_profile(self.baseline, "arm64")
        arm = {**self.baseline, "architectures": ["SCMP_ARCH_AARCH64", "SCMP_ARCH_ARM"]}
        policy = seccomp.workload_profile(arm, "arm64")
        self.assertEqual(policy["architectures"], ["SCMP_ARCH_AARCH64"])
        self.assertEqual(policy["syscalls"], seccomp.workload_profile(self.baseline)["syscalls"])
        with self.assertRaisesRegex(ValueError, "native arm64"):
            seccomp.workload_profile({**arm, "architectures": arm["architectures"] + ["SCMP_ARCH_X86_64"]}, "arm64")

    def test_rejects_unresolved_unsupported_or_permissive_baselines(self):
        changes = [
            {"defaultAction": seccomp.ALLOW},
            {"architectures": ["SCMP_ARCH_AARCH64"]},
            {"syscalls": []},
            {"syscalls": [{"names": ["socket"], "action": "SCMP_ACT_NOTIFY"}]},
            {"syscalls": [{"names": ["socket"], "action": seccomp.ALLOW, "includes": {"arches": ["amd64"]}}]},
        ]
        for change in changes:
            with self.subTest(change=change), self.assertRaises(ValueError):
                seccomp.workload_profile({**self.baseline, **change})
