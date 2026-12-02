# Keep Terraform state in Azure Blob Storage

Use this setup before the first apply of a persistent environment. Each Azure stack is an independent Terraform root. Give each environment and stack its own blob key. For example:

| Environment | Stack | Blob key |
| --- | --- | --- |
| dev | aks | `dev/aks.tfstate` |
| production | aks | `production/aks.tfstate` |
| production | services | `production/services.tfstate` |
| production | appservice-postgres | `production/appservice-postgres.tfstate` |

A key identifies a state file. All operators who manage the same deployment must use the same storage account, container, key and default Terraform workspace. Blob leases serialize writers for that key. Anyone with data access to the whole container can read other keys there. Use separate containers or accounts and role assignments when teams or environments need separate access.

## Prepare storage once

Use an existing general-purpose v2 storage account or create one in a dedicated resource group outside the stacks it protects. Create a private blob container, enable HTTPS, disable anonymous blob access, and enable blob versioning and soft delete for blobs and containers. The Terraform runner needs a network route to the blob endpoint. With a firewall or private endpoint, configure access and DNS for that runner.

Grant the operator **Storage Blob Data Contributor** scoped to the container. A storage administrator can create the container and assignment through Azure Resource Manager. The stack's Azure provisioning permissions are separate from this data role. The example uses the standard Azure public cloud blob endpoint, Azure CLI sign-in and Microsoft Entra authentication. Shared Key access can stay disabled. See [Azure backend authentication and locking](https://developer.hashicorp.com/terraform/language/backend/azurerm) and [Blob role assignment scopes](https://learn.microsoft.com/en-us/azure/storage/blobs/assign-azure-role-data-access).

## Initialize one environment and stack

Run the following shell commands from a clean checkout of `gaia-infrastructure` at the commit you intend to deploy. Set the storage account and container to the ones you prepared. Select your intended Azure subscription with the Azure CLI first. Use a fresh private working directory per deployment so cached backend settings and saved plans stay with the matching environment.

```sh
set -eu
umask 077
environment=dev
stack=aks
state_account=yourstorageaccount
state_container=tfstate

work=$(mktemp -d)
git archive HEAD terraform | tar -x -C "$work"
root="$work/terraform/azure/stacks/$stack"

cat > "$root/backend.tf" <<'HCL'
terraform {
  backend "azurerm" {}
}
HCL

terraform -chdir="$root" init -input=false -lockfile=readonly \
  -backend-config="storage_account_name=$state_account" \
  -backend-config="container_name=$state_container" \
  -backend-config="key=$environment/$stack.tfstate" \
  -backend-config="use_azuread_auth=true" \
  -backend-config="use_cli=true"
```

The working copy includes the root's locked providers and its relative module paths. The backend declaration is added only to this copy. Keep using `"$root"` for the plan, apply and state commands in that stack's guide. Use an absolute path to your private variables file. Inspect the plan before applying. You can recreate this working copy later from the same revision and backend coordinates.

For the production AKS deployment repeat the block with `environment=production` and `stack=aks`. For production optional services use `environment=production` and `stack=services`. Use the chosen environment **and** stack whenever initializing a new runner. Changing the blob key selects a different deployment; verify the expected resource addresses with `terraform -chdir="$root" state list` before changing an established installation.

## Existing state and recovery

If this stack already has resources under management, stop concurrent runs, preserve a protected state backup and start in the **already initialized working directory** that can read the original state. Add or update its backend configuration and use `terraform init -migrate-state` with the destination settings above. Review the source and destination before confirming the copy. Reopen the destination from a fresh working directory and compare resource addresses before retiring the source. Starting with an empty key and applying could attempt to create the same resources twice. See [Terraform backend initialization and migration](https://developer.hashicorp.com/terraform/language/backend).

If an apply reports that it saved `errored.tfstate` after a backend write failed, preserve that file and stop other writers. Verify the backend coordinates and check whether the remote state advanced. From the same initialized directory, follow the recovery instructions Terraform printed and verify the result from another reader before resuming. A new apply can fork the state.

Keep state, plans, CLI credentials and local Terraform metadata outside Git. Restore a previous blob version only after stopping writers and checking the state against the actual infrastructure. Retain the state storage when destroying an application stack.
