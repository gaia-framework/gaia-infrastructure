# Optional Azure services

For durable uploads shared by API and worker replicas, see [application storage](../../application-storage.md). For temporary LiveKit recording and snapshot output, see [media staging](../../../../gitops/examples/realtime-media/azure-blob.md).

Use this root when your application needs an additional Azure service. Set `subscription_id`, a fresh `resource_group_name`, `location` and optional `tags`. Set only the service objects you want. The default plan creates the resource group alone. Use individual child modules directly to manage a service in an existing resource group.

| Input | What it provisions | Operator responsibility |
| --- | --- | --- |
| `container_app` | A container, managed identity and a new or existing Container Apps environment. Ingress is internal by default. | Supply an accessible release image, target port, required runtime settings and secrets; set `external = true` only for a public service. |
| [managed_redis](managed-redis.md) | Create an Azure Managed Redis cluster and database, or use an existing cache. | Provide network access and a runtime secret for standalone GAIA or distributed workers. |
| `vault` | An Azure Key Vault with Azure RBAC, purge protection by default, and public access limited to permitted IPs if supplied. | Assign appropriate data roles; provide private routing/DNS if using private access. Soft-delete retention applies after deletion. |
| `mqtt` | Event Grid MQTT namespace, device authorization, separate gateway and provisioning identities, and Azure Monitor alerts. | Enroll your devices, attach the identities to your runtime, supply certificates and configure GAIA’s MQTT provider. For log export, configure the optional diagnostics destination below. |
| `waf` | A prevention policy; optional gateway security-policy association using a supplied Azure gateway ID. | Configure the Kubernetes policy and controller permissions appropriate to your gateway. Confirm protection with your actual traffic. |

```hcl
location            = "eastus2"
resource_group_name = "my-gaia-services"
subscription_id     = "<subscription-id>"
mqtt = {
  name                 = "my-unique-mqtt"
  gateway_identity     = "my-device-gateway"
  provisioner_identity = "my-device-provisioner"
}
```

For private ACR set `container_app.registry` to an object with `hostname` and `id`. The stack grants the app identity AcrPull on that registry. For application secrets, use `key_vault_secrets` entries with the environment variable name in `env` and the Key Vault secret URI in `uri`. List the permitted Azure secret or vault resource IDs in `secret_read_scopes` to grant the app identity read access. Use a secret-level scope when the app needs a single secret. The environment must also have a network route permitted by the vault firewall.

Register the providers for the options you enable, including Microsoft.App, Microsoft.KeyVault, Microsoft.EventGrid, Microsoft.Insights or Microsoft.Network. Run `terraform init`, `terraform plan -var-file=/private/services.tfvars -out=/private/services.plan`, review, then `terraform apply /private/services.plan`. Make each service’s application-level check separately. A WAF policy without a binding does not filter traffic, and provisioning an MQTT namespace does not pair a device.

Keep other stacks’ resources outside this group's lifecycle. To remove a rehearsal, review and apply a saved destroy plan scoped to this root. Azure Key Vault may still appear in the list of soft-deleted vaults during its retention period.

For a polling bot with no inbound HTTP endpoint, set container_app.enable_ingress to false. The default replica floor and ceiling are both one. Webhook receivers need ingress and a reachable authenticated route.

## Send MQTT diagnostics to Log Analytics

Omit `mqtt.diagnostics` to keep log export off. To enable it, add **one** of these blocks inside the `mqtt` object above. The setting exports all namespace resource logs and the `AllMetrics` metric category. Azure Monitor ingestion and retention charges can apply. Register `Microsoft.OperationalInsights` when creating a workspace.

**Use an existing workspace** to share monitoring or retain logs independently of this stack. Supply its Azure resource ID (available under the workspace's Properties). Keep the workspace in a resource group owned separately from this stack, and give the deploying identity permission to configure the namespace diagnostic setting and use the destination workspace.

```hcl
diagnostics = {
  existing_workspace_id = "/subscriptions/<subscription-id>/resourceGroups/<monitoring-group>/providers/Microsoft.OperationalInsights/workspaces/<workspace-name>"
}
```

**Create a workspace** to manage its lifecycle with this stack. Terraform creates a PerGB2018 workspace in the services resource group with the stack's location and tags. Retention defaults to 30 days. Removing this block or destroying the stack deletes the managed workspace along with the diagnostic setting. If you need to keep that workspace, transfer its Terraform ownership before switching to `existing_workspace_id`. Pointing at the same ID alone still plans to destroy the resource this stack owns.

```hcl
diagnostics = {
  workspace = {
    name              = "my-gaia-mqtt-logs"
    retention_in_days = 30
  }
}
```

After applying, `terraform output -raw mqtt_diagnostics_workspace_id` identifies the destination. Connect an enrolled MQTT client, disconnect it, then open **Logs** in that workspace. Allow time for Azure Monitor ingestion. Use the `namespace_id` from `terraform output -json mqtt` in the filter so the query also works in a shared workspace.

```kusto
EGNSuccessfulMqttConnections
| where TimeGenerated > ago(1h) and _ResourceId =~ "<namespace-resource-id>"
| project TimeGenerated, SessionName
| order by TimeGenerated desc
```

See [Azure Event Grid namespace monitoring](https://learn.microsoft.com/en-us/azure/event-grid/monitor-namespaces) for disconnects and failed connections.
