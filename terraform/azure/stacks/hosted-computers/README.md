# Private Azure infrastructure for hosted Computers

Use this optional root when a GAIA installation should allocate its owners’ Azure VMs. One installation gets a dedicated resource group, private subnet, network security group, outbound NAT and IP, Compute Gallery, and a narrowly scoped allocator role. GAIA creates each owner's VM, NIC and disks when its allocation policy admits a request. An operator who enrolls an existing VM can skip this root.

## Supply installation inputs

Use a distinct remote Terraform state and a new resource group. Supply a non-overlapping guest subnet that can reach the GAIA HTTPS/WSS callback and the installation’s required artifact and identity endpoints. The subnet denies unsolicited inbound connections, including connections from peers. NAT provides outbound Internet connectivity. Apply additional outbound filtering through your installation’s existing firewall if needed.

```hcl
subscription_id     = "<subscription-id>"
resource_group_name = "rg-gaia-personal-computers"
location            = "eastus2"
gallery_name        = "GaiaPersonalComputers"
vnet_cidr           = "10.60.0.0/16"
guest_subnet_cidr   = "10.60.1.0/24"

allocator = {
  federation = {
    issuer_url      = "<AKS oidc_issuer_url output, including its trailing slash>"
    namespace       = "gaia"
    service_account = "gaia-computer-maintenance"
  }
}
```

For K3s with a dedicated certificate-backed Entra application, replace `allocator` with `{ existing_principal_id = "<service-principal-object-id>" }`. The Terraform identity needs permission to create the resources and manage the scoped role definition and assignment. The running allocator only receives the VM, disk, subnet, NIC, NSG and gallery operations in [identity.tf](identity.tf).

Run `terraform init`, review `terraform plan -out=computers.plan`, then apply that reviewed plan. Protect the plan and state using your installation’s normal access controls. Budget for the NAT gateway, reserved IP, image replicas and retained disks as well as active VM hours. [Azure NAT pricing](https://azure.microsoft.com/pricing/details/azure-nat-gateway/) · [Managed disks pricing](https://azure.microsoft.com/pricing/details/managed-disks/)

## Connect GAIA

| Terraform output | GAIA configuration |
| --- | --- |
| `guest_resource_group` | `workspace-execution.hostedAzure.resourceGroup` |
| `guest_subnet_id` | `workspace-execution.hostedAzure.subnetId` |
| `guest_nsg_id` | `workspace-execution.hostedAzure.securityGroupId` |
| `gallery_id` | Publish the signed guest and configure the resulting **numbered image version ID** as `imageVersionId`. |
| `allocator_client_id` | Annotate the AKS maintenance account and set `allocatorClientId`. For an external principal, supply that existing application's client ID. |
| `guest_egress_ip` | Use where callbacks or an upstream require an outbound IP allowlist. |

Set the installation's tenant, subscription, guest audience, operator SSH public key, guest release digest, immutable image IDs, workspace limits, VM offers and retained disk policy in the Framework runtime configuration. Create the tenant-scoped guest identity audience separately. The backend validates guest identity and the signed release before admitting an owner. [Framework hosted guest instructions](https://github.com/gaia-framework/gaia-framework/blob/HEAD/infra/azure/computers/HOSTED.md) · [Argo CD installation examples](../../../../gitops/examples/computers/README.md)

The resource group contains runtime-created owner data outside Terraform state. Retire each Computer through the installation's lifecycle process and preserve required owner files before any planned group deletion. Deallocating VMs leaves their disks and the shared network in place.
