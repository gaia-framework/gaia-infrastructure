# Headless workspace pods

A Kubernetes execution profile gives each GAIA workspace a pod and a retained claim. Use an enrolled or hosted VM for Firefox, desktop streaming and human takeover. The pod option supports headless work. A replacement pod can reopen its files after GAIA confirms the old writer has stopped. Processes in the retired pod end.

## Prepare an execution pool

Use a dedicated execution cluster for workloads that need separation from the GAIA control plane, or an explicitly trusted in-cluster pool. Choose the storage and policy baseline before enabling a profile.

| Overlay | Persistent storage | Node failure |
| --- | --- | --- |
| [k3s](k3s/kustomization.yaml) | Rancher local-path, ext4, `ReadWriteOnce`, retained PV bound to the storage node | Preserve the original disk, filesystem and node affinity. A local volume cannot follow a pod to arbitrary replacement hardware. |
| [k3s-fixed](k3s-fixed/kustomization.yaml) | A preallocated, independently mounted ext4 volume for each workspace, with equal-sized claims | The workspace waits for its storage node and its retained volume. Add another prepared volume for another workspace. |
| [aks](aks/kustomization.yaml) | Azure Disk CSI, ext4, `StandardSSD_LRS`, delayed binding, retained PV | Schedule in a compatible disk zone. Use `ReadWriteOncePod` with a compatible CSI release. Confirm fencing and successful detach/reattach before admitting a replacement. |
| [aks-kata](aks-kata/kustomization.yaml) | The same CSI configuration in a separately named storage class and execution namespace | Each pod requests an isolated guest kernel. The sandbox image verifies and installs its two role policies and process limit inside that guest. |

1. Enable an enforcing NetworkPolicy engine. Keep the K3s network-policy controller enabled or provide a compatible CNI. For a **new** Azure CNI cluster, the [AKS stack](../../../../terraform/azure/stacks/aks/README.md) accepts `network_policy = "calico"`. Provision sufficient addresses, disk-attachment quota, PersistentVolume capacity and compute for the planned pool. Review any proposed cluster replacement before changing networking on an existing cluster.
2. For K3s, mount each eligible worker's durable ext4 disk at `/srv/gaia-workspace-disks` by filesystem UUID. Require that mount before starting the worker or local-path provisioner. Configure the provisioner's `nodePathMap` to allow this exact directory on each eligible node. Verify the filesystem, free space and mount after reboot. Directory volume capacity enforcement depends on the provisioner and backing filesystem. Kubernetes requested storage controls admission. Use actual filesystem quotas or isolated volumes if hard per-workspace capacity guarantees are required. [Rancher local-path provisioner](https://github.com/rancher/local-path-provisioner)
3. For AKS, verify the `disk.csi.azure.com` driver, node topology, the configured SKU and the allowed access mode on the installed CSI versions. Configure a dedicated Linux pool with a supported, repeatable node bootstrap for the workload seccomp profile below. New or reimaged nodes become eligible only after that exact profile and the expected storage and network controls are verified. [Azure Disk CSI](https://learn.microsoft.com/azure/aks/azure-disk-csi)
4. Set the callback destination in [network.yaml](base/network.yaml). Replace documentation address `192.0.2.10/32` with the ingress IP reached by the runner. If your CNI applies policy after Service DNAT, match the actual backend namespace and pods on the actual target port. Adapt the DNS peer if your cluster uses node-local DNS. Any additional artifact destinations must be individually scoped to the deployment. Verify necessary callback traffic, isolation from other namespaces and blocked general Internet egress. These policies cover every container in the pod. The separate workload seccomp profile restricts socket creation even for destinations the trusted supervisor can reach.
5. Review the [quota](base/quota.yaml) for the number of simultaneous runs and retained claims. The installation's storage administrator owns the StorageClass and namespace. Render and apply **one** storage overlay after updating the site-specific values. Keep the workspace namespace outside ordinary Argo application pruning. Give GAIA only the namespaced [controller Role](base/rbac.yaml). Reserve admission to trusted control-plane identities. Creating a pod in this namespace can grant access to its volumes and workspace credentials.
6. Issue the controller identity for the actual execution API. In the same cluster, apply the [pool controller overlay](../pool-controller/kustomization.yaml) and bind `gaia/gaia-workspace-controller` as shown in the RoleBinding. The chart projects a rotating Kubernetes API token and CA into only the API and worker roles that need the controller. Keep workload, migration and object-storage Job token automount disabled. If using a dedicated hosted allocator on the same installation, combine its Helm values with this overlay and add its exact maintenance account as another subject of the same RoleBinding. For a separate execution cluster, supply a short-lived, renewable credential issued by **that** cluster and its CA to the authorized backend roles. Set the credential paths and API origin accordingly. Test renewal and revocation before admitting work. Keep cluster-admin kubeconfigs and long-lived service account tokens out of the application.

## Enforce admission and storage limits

Keep the StorageClass, namespace, quota, RBAC and admission objects in a platform-owned deployment path. For Argo CD, sync that path under an administrator-controlled project and review retirement manually. The ordinary `gaia-helm` AppProject deploys the namespaced backend application.

Apply the controller Role before rolling out a backend that prepares provisional claims. The controller patches a new PVC to remove its temporary owner reference before admitting a writer. This lets Kubernetes collect an abandoned initial claim while retaining a workspace that has held owner files. The execution service account receives no additional permissions.

The [admission policy](base/admission.yaml) starts with an empty allowlist, so an unconfigured namespace refuses workspace pods. Verify both image signatures and qualify the workload seccomp profile on the chosen nodes. In the installation overlay, map each supervisor digest to its approved workload digests and each workload digest to its allowed `Localhost` profile paths. Enter the same path as the backend's `workloadSeccompProfile`. Replace the placeholders below with the verified values.

```yaml
patches:
  - target: {kind: ValidatingAdmissionPolicy, name: gaia-workspace-images}
    patch: |-
      - op: replace
        path: /spec/variables/0/expression
        value: >-
          {"registry.example.org/gaia/supervisor@sha256:<verified-digest>":
           {"registry.example.org/gaia/workload@sha256:<verified-digest>":
            ["gaia/workload-amd64-<digest-prefix>.json"]}}
```

If your existing allowlist maps each supervisor to a list of workload digests, convert it to the nested map above in the same rollout as the new policy. Keep each old image pair and profile path admitted through retirement of the last pod using them. Both the standard and Kata bindings require the `gaia-workspace` service account, explicit `automountServiceAccountToken: false`, and no projected service account tokens.

For several installations in a cluster, use a distinct policy and binding per execution namespace. The example uses the immutable namespace-name label. The workload controller has no permission to change either admission object. Keep release signature verification in your image promotion pipeline. [Kubernetes validating admission policies](https://kubernetes.io/docs/reference/access-authn-authz/validating-admission-policy/)

For a pool that accepts untrusted users, require a measured hard storage limit on each writable filesystem. The stock local-path provisioner creates directories that can share the whole node disk. Install a quota-enforcing provisioner, or supply dedicated capped local volumes. A per-site local-path setup can enforce and verify a filesystem project quota before returning a populated volume. Keep the pool private to trusted development until a write at the configured limit reliably fails and the neighboring workspace remains usable. Verify retained capacity and ownership again after reattachment.

For the fixed-volume overlay, prepare one dedicated 8 GiB block device or logical volume per slot, format it as ext4 and mount it persistently by UUID. Each slot in [storage.yaml](k3s-fixed/storage.yaml) names the existing mount and its protected storage-node label. Add an explicit mount dependency to the node service and verify the backing device, filesystem size, available bytes and ownership before labeling the worker. An empty directory on the node root filesystem cannot serve as a slot. Create one uniquely named PV per mount and use `storageClassName: gaia-workspace-local-volume`, `storageSizeGiB: 8`, and `accessMode: ReadWriteOnce`. To offer a different capacity, adjust the block allocation, PV capacity, claim policy and profile together. A retained volume stays bound to its owner’s claim until the operator explicitly retires it. [Kubernetes local volumes](https://kubernetes.io/docs/concepts/storage/volumes/#local)

## Install the workload seccomp profile

Set a finite per-pod PID limit on every eligible worker, with system PID headroom, then verify its effective cgroup limit. The AKS stack's optional `workspace_node_pool.pod_max_pid` defaults to 512. K3s can configure the equivalent kubelet `podPidsLimit` or `--pod-max-pids`. Queue limits in GAIA, namespace ResourceQuota, individual LimitRange and the kernel PID cap address distinct resources. [Kubernetes PID limits](https://kubernetes.io/docs/concepts/policy/pid-limiting/)

A pod runs a trusted supervisor and an untrusted workload. The supervisor uses `RuntimeDefault`. The workload gets a narrower `Localhost` profile with Unix-domain IPC for its action socket. Its service account has no roles and receives no token. The application configures non-root containers with a read-only root filesystem, no Linux capabilities and private retained subdirectories. The admission namespace enforces restricted Pod Security.

For each Linux architecture (amd64 or arm64), runtime and node-image combination, start a disposable UID 1000 pod with the signed headless image, all capabilities dropped, and an explicit `RuntimeDefault` seccomp profile. On the node, use the root-owned container runtime management tool to export the effective OCI policy for that container. The commands below apply to containerd with CRI inspect output. Review the captured policy and record the node image, runtime version and digest in the node provisioning system.

```sh
crictl inspect -o json "$CONTAINER_ID" | jq -e '.info.runtimeSpec.linux.seccomp' > runtime-default.json
python3 make-workload-seccomp.py --architecture amd64 runtime-default.json workload.json
sha256sum workload.json
```

The generator starts with that runtime's deny-by-default policy. It preserves the baseline rules for ordinary syscalls, restricts sockets to Unix IPC, and excludes unsupported ABI and asynchronous socket mechanisms. The example keeps the native amd64 ABI. For an arm64 worker, sample its effective policy and select `--architecture arm64`. Use a separate profile, image digest and qualified-node label for each architecture. Install the generated file root-owned with mode 0644 below the kubelet’s configured seccomp directory, for example `gaia/workload-amd64-<digest-prefix>.json`. Configure node-image/bootstrap automation to install it before the node is eligible. Do not mount node disks or grant host privileges to workspace pods to install policy. [Kubernetes seccomp profiles](https://kubernetes.io/docs/reference/node/seccomp/)

Verify Unix socket communication using the signed workload, refusal of a normal network socket, and successful authenticated callback from the supervisor. Verify that a missing profile blocks pod startup. With Node authorization and the NodeRestriction admission plugin enabled, a platform administrator can then label the node with an operator-owned protected key ending in `.node-restriction.kubernetes.io/workload-profile` and a digest-based value. Requalify before labeling replacement nodes. Keep profiles disabled on a node pool whose lifecycle cannot reliably maintain this requirement. [Kubernetes node isolation](https://kubernetes.io/docs/concepts/scheduling-eviction/assign-pod-node/#node-isolation-restriction)

## Configure the backend

Merge a new named profile under `workspace-execution.profiles` in the installation's existing runtime configuration. Keep your VM profile as the installation default. Supply deployer-controlled immutable OCI image references and the actual node label in place of the placeholders.

Enable `workspace-executor.durable.enabled` and supply the durable executor signing secret, HTTPS and WSS callback addresses, and `toolApprovals.providerContinuationEncryptionKey` to the GAIA API and Run workers. Supply the 64-hex-character continuation key through your existing secret-management process. Enabling the `workspace` tool capability below makes it available in owner tool settings.

```yaml
tools:
  capabilities:
    workspace:
      enabled: true

workspace-execution:
  profiles:
    batch-pool:
      enabled: true
      provider: kubernetes
      kubernetes:
        apiServer: https://kubernetes.default.svc
        namespace: gaia-workspaces
        caFile: /var/run/gaia-kubernetes/ca.crt
        tokenFile: /var/run/gaia-kubernetes/token
        storageClassName: gaia-workspace-ext4
        storageSizeGiB: 8
        accessMode: ReadWriteOnce
        architecture: linux/amd64
        supervisorImage: ${GAIA_POOL_SUPERVISOR_IMAGE}
        workloadImage: ${GAIA_POOL_WORKLOAD_IMAGE}
        workloadSeccompProfile: gaia/workload-amd64-<digest-prefix>.json
        cpuMillis: 1000
        memoryBytes: 1073741824
        admission: {maxActive: 8, maxActivePerOwner: 2, maxQueued: 32, maxQueuedPerOwner: 8}
        nodeSelector:
          kubernetes.io/arch: amd64
          gaia.example.org.node-restriction.kubernetes.io/workload-profile: <digest-prefix>
```

Use `gaia-workspace-disk` and the qualified CSI access mode on AKS. Supply `imagePullSecretName` for a private image registry if node identity does not provide pull access. If your callback uses private PKI, set `callbackCaConfigMap` to a ConfigMap containing the public CA as `ca.pem` in the execution namespace. Pin certificates, images, resource limits, selector and storage as a coherent execution profile. Preserve the prior profile revisions and mounted files while they are needed to reconcile existing workspaces.

## Build the optional AKS Kata release

Use the [AKS stack](../../../../terraform/azure/stacks/aks/README.md) to enable a Kata-capable Azure Linux node pool and select its qualified nodes. The stock runtime in our AKS test created a separate kernel for each pod. A regular container on the host enforced the expected PID and seccomp settings, while the stock guest allowed more processes and socket access than the profile permitted. The `pooled-kata` image applies the restrictions inside the guest before starting the trusted preparation process, supervisor and workload.

On a trusted Linux amd64 build host with the distribution's `python3-seccomp` package, export the complete platform-approved RuntimeDefault OCI policy as described above. Use a fresh output directory. The compiler accepts the supported native syscall comparisons, preserves the supplied errno values and refuses unsupported OCI fields or actions. It exports two classic BPF files using libseccomp. Record the node baseline hash, compiler/library versions and both output hashes with the signed release. [libseccomp filter export](https://man7.org/linux/man-pages/man3/seccomp_export_bpf.3.html)

```sh
/usr/bin/python3 make-workload-seccomp.py --architecture amd64 --sandbox-dir ./sandbox-policies \
  runtime-default.json workload-amd64.json
supervisor_hash=$(sha256sum sandbox-policies/supervisor.bpf | cut -d' ' -f1)
workload_hash=$(sha256sum sandbox-policies/workload.bpf | cut -d' ' -f1)

docker buildx build --platform linux/amd64 --target pooled-kata \
  --build-context sandbox-policies=./sandbox-policies \
  --build-arg SUPERVISOR_POLICY_SHA256="$supervisor_hash" \
  --build-arg WORKLOAD_POLICY_SHA256="$workload_hash" \
  --file "$FRAMEWORK_ROOT/apps/workspace-executor/docker/isolated-gui/Dockerfile" \
  --tag "$CANDIDATE_IMAGE" --push "$FRAMEWORK_ROOT"
```

Sign the resulting image at its immutable digest and verify that signature. Configure the same digest for both image roles in the GAIA profile. Supply its two policy hashes and a bounded process count under `kubernetes.sandbox`. On the tested runtime, `maxProcesses` limits processes and threads for the shared, unprivileged workspace UID inside that pod's private kernel.

```yaml
namespace: gaia-sandbox-workspaces
storageClassName: gaia-sandbox-disk
runtimeClassName: kata-vm-isolation
sandbox:
  supervisorPolicySha256: <64-hex-supervisor-hash>
  workloadPolicySha256: <64-hex-workload-hash>
  maxProcesses: 128
```

In the [sandbox admission overlay](aks-kata/admission-patch.yaml), set the CEL variable `policiesByImage` to a map from each approved image-at-digest to its exact `supervisor`, `workload` and `maxProcesses` strings. For example, the value for the process setting above is `"128"`. The supplied empty map refuses all workspace pods. Admission checks the selected runtime, launcher and policy pair for all three containers. Bind only the installation's trusted controller identities. Install the node-side workload policy and verify effective in-guest process, network and storage controls on every supported node image.

## Accept the pool

Use the standard container runtime for a trusted pool. For mutually untrusted owners, qualify the installed VM-isolated runtime and node image or assign each owner a dedicated VM. Record the kernel and the effective storage, process and network limits observed inside the signed workload.

Run a signed file task through GAIA’s normal ingress, remove the finished pod, reopen its workspace and verify the file, claim UID and original filesystem binding. Check two distinct owner accounts, queueing at the configured capacity, a full or unavailable volume and an ordinary policy-denied connection. Test an interrupted action, disconnect and node loss during active work. Require proof the old writer stopped, ownership of the same volume and recovery of the original result before allowing more effects. A disconnected node, a missing pod object or a stale attachment alone is insufficient evidence to resume. Preserve unknown writers and retained disks for operator recovery. Repeat after cluster, CSI, container-runtime or image changes. These checks are separate from restoring an entire GAIA installation from backup.
