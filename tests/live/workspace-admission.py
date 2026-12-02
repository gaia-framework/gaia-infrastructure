"""Exercise the rendered pool policies against an ephemeral Kubernetes admission API."""

import copy
import json
from pathlib import Path
import subprocess
import time


POOL = Path(__file__).resolve().parents[2] / "gitops/examples/computers/pods"
K3S = "rancher/k3s:v1.37.2-k3s1@sha256:21ea6e0fac4e3930c2ce8aa40ddd41a8b18cb3e9a0222c030dc005e7e88c4332"
SUPERVISOR = "registry.example.org/supervisor@sha256:" + "a" * 64
WORKLOAD = "registry.example.org/workload@sha256:" + "b" * 64
PROFILE = "gaia/workload-amd64-0123456789ab.json"


def workspace_pod(namespace):
    limits = {"cpu": "100m", "memory": "32Mi", "ephemeral-storage": "64Mi"}
    container = {
        "name": "prepare", "image": SUPERVISOR,
        "resources": {"requests": limits, "limits": limits},
        "securityContext": {
            "allowPrivilegeEscalation": False, "readOnlyRootFilesystem": True,
            "capabilities": {"drop": ["ALL"]}, "seccompProfile": {"type": "RuntimeDefault"},
        },
    }
    supervisor = dict(copy.deepcopy(container), name="supervisor")
    workload = dict(copy.deepcopy(container), name="workload", image=WORKLOAD)
    workload["securityContext"]["seccompProfile"] = {"type": "Localhost", "localhostProfile": PROFILE}
    return {
        "apiVersion": "v1", "kind": "Pod", "metadata": {"namespace": namespace, "name": "workspace"},
        "spec": {
            "serviceAccountName": "gaia-workspace", "automountServiceAccountToken": False,
            "securityContext": {"runAsNonRoot": True, "seccompProfile": {"type": "RuntimeDefault"}},
            "initContainers": [container], "containers": [supervisor, workload],
        },
    }


def verify(cluster):
    def kubectl(*args, stdin=None, check=True):
        return subprocess.run(["docker", "exec", "-i", cluster, "kubectl", "--request-timeout=5s", *args],
                              input=stdin, text=True, capture_output=True, check=check, timeout=45)

    def eventually(probe, ready):
        deadline = time.monotonic() + 90
        while True:
            result = probe()
            if ready(result):
                return
            if time.monotonic() >= deadline:
                raise TimeoutError(f"Kubernetes readiness or policy propagation timed out: {result.stdout}{result.stderr}")
            time.sleep(1)

    def admit(pod):
        return kubectl("create", "--dry-run=server", "-f", "-", stdin=json.dumps(pod), check=False)

    def expect_denied(pod, message):
        result = admit(pod)
        if result.returncode == 0 or message not in result.stderr:
            raise AssertionError(f"Expected admission denial containing {message!r}: {result.stdout}{result.stderr}")

    def set_pins(policy, pins):
        patch = [{"op": "replace", "path": "/spec/variables/0/expression", "value": json.dumps(pins)}]
        kubectl("patch", "validatingadmissionpolicy", policy, "--type=json", "-p", json.dumps(patch))

    eventually(lambda: kubectl("get", "--raw=/readyz", check=False), lambda result: result.stdout == "ok")
    for mode, namespace, policy in [
        ("k3s", "gaia-workspaces", "gaia-workspace-images"),
        ("aks", "gaia-workspaces", "gaia-workspace-images"),
        ("aks-kata", "gaia-sandbox-workspaces", "gaia-sandbox-images"),
    ]:
        manifests = subprocess.check_output(["kubectl", "kustomize", str(POOL / mode)], text=True)
        kubectl("apply", "-f", "-", stdin=manifests)
        eventually(lambda: kubectl("get", "serviceaccount", "default", "-n", namespace, check=False),
                   lambda result: result.returncode == 0)
        pod = workspace_pod(namespace)
        spec = pod["spec"]
        if mode == "aks-kata":
            runtime = {"apiVersion": "node.k8s.io/v1", "kind": "RuntimeClass",
                       "metadata": {"name": "kata-vm-isolation"}, "handler": "kata"}
            kubectl("create", "-f", "-", stdin=json.dumps(runtime))
            spec["runtimeClassName"] = runtime["metadata"]["name"]
            for container in spec["initContainers"] + spec["containers"]:
                role = "workload" if container["name"] == "workload" else "supervisor"
                container["image"] = SUPERVISOR
                container["command"] = ["/usr/local/libexec/gaia-sandbox", role, "c" * 64, "d" * 64, "128", "node"]
            pins = {SUPERVISOR: {"supervisor": "c" * 64, "workload": "d" * 64, "maxProcesses": "128"}}
        else:
            pins = {SUPERVISOR: {WORKLOAD: [PROFILE]}}

        # The two standard overlays target the same namespace. Reset the previous test's pins.
        if mode == "aks":
            set_pins(policy, {})
        # First observe this binding denying the normal pod. An inactive policy must never pass the test.
        eventually(lambda: admit(pod), lambda result: policy in result.stderr)
        set_pins(policy, pins)
        eventually(lambda: admit(pod), lambda result: result.returncode == 0)

        if mode != "aks-kata":
            for seccomp in [None, {"type": "RuntimeDefault"}, {"type": "Localhost", "localhostProfile": "gaia/other.json"}]:
                changed = copy.deepcopy(pod)
                security = changed["spec"]["containers"][1]["securityContext"]
                if seccomp is None:
                    del security["seccompProfile"]
                else:
                    security["seccompProfile"] = seccomp
                expect_denied(changed, "approved Localhost workload seccomp profile")
        else:
            changed = copy.deepcopy(pod)
            changed["spec"]["containers"][1]["command"][4] = "256"
            expect_denied(changed, "approved Kata runtime")

        for field, value in [("serviceAccountName", None), ("serviceAccountName", "default"),
                             ("automountServiceAccountToken", None), ("automountServiceAccountToken", True)]:
            changed = copy.deepcopy(pod)
            if value is None:
                del changed["spec"][field]
            else:
                changed["spec"][field] = value
            expect_denied(changed, "gaia-workspace service account")
        token = {"serviceAccountToken": {"path": "token"}}
        changed = copy.deepcopy(pod)
        changed["spec"]["volumes"] = [{"name": "token", "projected": {"sources": [token]}}]
        expect_denied(changed, "no projected service account tokens")
        print(f"{mode}: approved pod admitted, missing or incompatible controls denied")


if __name__ == "__main__":
    cluster = subprocess.check_output([
        "docker", "run", "--detach", K3S, "server", "--disable-agent",
        "--disable=traefik,servicelb,local-storage,metrics-server",
    ], text=True).strip()
    try:
        verify(cluster)
    except subprocess.CalledProcessError as error:
        raise SystemExit(error.stderr or str(error)) from error
    finally:
        subprocess.run(["docker", "rm", "-fv", cluster], check=True)
