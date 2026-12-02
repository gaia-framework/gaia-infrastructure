"""Exercise actual libseccomp export for the optional linux/amd64 Kata runner."""

import importlib.util
import sys
import tempfile
import unittest
from pathlib import Path

tools = Path(__file__).resolve().parents[1] / "gitops/examples/computers/pods"
sys.path.insert(0, str(tools))
from compile_sandbox_policies import write_sandbox_policies

spec = importlib.util.spec_from_file_location("workload_seccomp", tools / "make-workload-seccomp.py")
generator = importlib.util.module_from_spec(spec)
spec.loader.exec_module(generator)


class SandboxSeccompTest(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.output = Path(self.directory.name) / "policies"
        self.source = {
            "architectures": ["SCMP_ARCH_X86_64", "SCMP_ARCH_X86"],
            "defaultAction": "SCMP_ACT_ERRNO",
            "syscalls": [{"names": ["exit", "getpid", "socket", "socketpair"], "action": "SCMP_ACT_ALLOW"}],
        }

    def build(self):
        write_sandbox_policies(self.source, generator.workload_profile(self.source), self.output)

    def test_preserves_default_and_distinct_errno_rules(self):
        self.build()
        reference = (self.output / "supervisor.bpf").read_bytes()
        self.source["syscalls"].append({"names": ["open_by_handle_at"], "action": "SCMP_ACT_ERRNO", "errnoRet": 1})
        self.output = self.output.with_name("redundant")
        self.build()
        self.assertEqual(reference, (self.output / "supervisor.bpf").read_bytes())
        self.source["syscalls"][-1]["errnoRet"] = 38
        self.output = self.output.with_name("distinct")
        self.build()
        self.assertNotEqual(reference, (self.output / "supervisor.bpf").read_bytes())

    def test_refuses_ambiguous_default_exception_overlap(self):
        self.source["syscalls"].append({"names": ["socket"], "action": "SCMP_ACT_ERRNO", "errnoRet": 1})
        with self.assertRaisesRegex(ValueError, "same syscall"):
            self.build()
        self.assertFalse(self.output.exists())

    def test_emits_complete_distinct_policies_and_preserves_existing_pair(self):
        self.build()
        pair = {p.name: p.read_bytes() for p in self.output.iterdir()}
        self.assertEqual(set(pair), {"supervisor.bpf", "workload.bpf"})
        self.assertTrue(all(len(blob) > 0 and len(blob) % 8 == 0 for blob in pair.values()))
        self.assertNotEqual(pair["supervisor.bpf"], pair["workload.bpf"])
        with self.assertRaises(FileExistsError):
            self.build()
        self.assertEqual(pair, {p.name: p.read_bytes() for p in self.output.iterdir()})

    def test_preserves_masked_comparisons_and_specific_error_numbers(self):
        self.source["syscalls"].extend([
            {"names": ["clone"], "action": "SCMP_ACT_ALLOW",
             "args": [{"index": 0, "op": "SCMP_CMP_MASKED_EQ", "value": 0x7E020000}]},
            {"names": ["clone3"], "action": "SCMP_ACT_ERRNO", "errnoRet": 38},
        ])
        self.build()
        self.assertTrue((self.output / "workload.bpf").is_file())

    def test_refuses_unrecognized_policy_rules_and_invalid_values_without_publishing(self):
        for rule in [
            {"names": ["bogus_unknown_syscall"], "action": "SCMP_ACT_ALLOW"},
            {"names": ["openat"], "action": "SCMP_ACT_ERRNO", "errnoRet": 0},
            {"names": ["openat"], "action": "SCMP_ACT_ERRNO", "runtimeHint": "unsupported"},
            {"names": ["openat"], "action": "SCMP_ACT_ALLOW",
             "args": [{"index": 9, "op": "SCMP_CMP_EQ", "value": 0}]},
        ]:
            self.source["syscalls"].append(rule)
            with self.subTest(rule=rule), self.assertRaises((ValueError, RuntimeError)):
                self.build()
            self.assertFalse(self.output.exists())
            self.source["syscalls"].pop()

    def test_requires_supported_global_fields_and_native_abi(self):
        with self.assertRaises(ValueError):
            write_sandbox_policies({**self.source, "flags": ["unexpected"]},
                                   generator.workload_profile(self.source), self.output)
        with self.assertRaises(ValueError):
            write_sandbox_policies(self.source, {**self.source, "architectures": ["SCMP_ARCH_AARCH64"]}, self.output)
        self.assertFalse(self.output.exists())
