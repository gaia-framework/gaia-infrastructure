# Azure Blob Storage for recordings and snapshots

LiveKit carries live video and audio. When GAIA starts an Egress job, it supplies a private storage destination for the MP4 or JPEG. After the job finishes, GAIA reads the object, imports it into the user's configured Media Library and attempts to remove the temporary copy. A running session can use Azure for these intermediate files even if the library uses a different storage backend. Live viewing alone does not require creating a container per camera or project.

## Choose who owns the container

| What you already have | Setup | Terraform destroy owns |
| --- | --- | --- |
| No recording storage | Set `media_blob.account_name` and `container_name` on the Azure services stack. | The new account and container, including their contents. |
| An existing storage account | Set `media_blob.existing_account_id` and a **new** container name. Configure networking on the existing account yourself. | The new container and its contents. |
| An existing private container | Skip the storage module. Pass the account and container to the media configuration below. | Neither storage resource. |

Use a dedicated account when possible. The current LiveKit Azure uploader takes a storage account key. Its permissions extend beyond the chosen container. Use the public Azure Blob service hostname (including private DNS resolution for a private endpoint), HTTPS, disabled anonymous Blob access and a private container. Both Egress and the GAIA import worker need a route to storage. The public viewer needs a route only to the media edge.

## Provision storage if needed

Use the [services stack](../../../terraform/azure/stacks/services). It also owns its resource group. For a new deployment, choose an unused group name. Keep its state private and durable. Supply these values in your operator-owned variables file, alongside the stack's required `subscription_id`, `resource_group_name` and `location`.

```hcl
media_blob = {
  account_name       = "replacewithuniquename"
  container_name     = "recording-buffer"
  allowed_subnet_ids = ["/subscriptions/<id>/resourceGroups/<group>/providers/Microsoft.Network/virtualNetworks/<vnet>/subnets/<media>"]
}
```

Enable the Microsoft.Storage service endpoint on each allowed same-region workload subnet first. For clients outside Azure, use `allowed_ips` for their stable public IPv4 egress addresses. The new account firewall denies other networks. An existing account can use its existing firewall or private endpoints. To create **only a new container** replace `account_name` with `existing_account_id` (the full storage account resource ID) and omit network rules. Choose an account outside resource groups scheduled for destruction.

```sh
STACK=terraform/azure/stacks/services
terraform -chdir="$STACK" init -lockfile=readonly
terraform -chdir="$STACK" plan -var-file="$OPERATOR_VARS" -out="$PRIVATE_PLAN"
terraform -chdir="$STACK" apply "$PRIVATE_PLAN"
terraform -chdir="$STACK" output -json media_blob
```

The output gives the account and container names. Obtain the account key separately from your secret manager. Keep keys, plan files, state, generated Secrets and recordings out of Git.

## Configure a fresh media installation

Follow the [edge, DNS, capacity and namespace prerequisites](README.md#before-installing). Provide the account key in a private file readable by the operator. Set the shell variables below to your installation's values. Choose an unused private configuration directory outside Git.

```sh
MEDIA=gitops/examples/realtime-media
python3 "$MEDIA/prepare.py" --api-tls --storage azure-blob \
  --azure-account "$STORAGE_ACCOUNT" --container "$RECORDING_CONTAINER" \
  --azure-account-key-file "$ACCOUNT_KEY_FILE" \
  --directory "$PRIVATE" --namespace "$NS" --rtc-ip "$RTC_IP" \
  --viewer-url "wss://$MEDIA_HOST" --whip-url "https://$MEDIA_HOST/whip" \
  --webhook-url "$GAIA_WEBHOOK_URL"
kubectl --context "$CONTEXT" apply --server-side -k "$PRIVATE"
kubectl --context "$CONTEXT" -n "$NS" apply -k "$MEDIA/azure-blob-tls"
kubectl --context "$CONTEXT" -n "$NS" rollout status deployment/media-egress
```

Follow [Connect GAIA](README.md#connect-gaia) to deliver the generated `media-backend` Secret, API client label and `media-api-trust` mount. Apply the signaling proxy label described in [Choose the private connection](README.md#choose-the-private-livekit-api-connection). The private CA secures the LiveKit API. Azure Blob uses the standard TLS trust store. The base contains LiveKit, Ingress, Egress and their private Redis. For SeaweedFS instead, use the [default installation and its CA mount](README.md#install).

The generator also accepts the key from `REALTIME_MEDIA_TEMP_STORAGE_ACCOUNT_KEY` or the previous `REALTIME_MEDIA_STAGING_ACCOUNT_KEY` input. Different values require an explicit key file or removal of the stale variable. New Secrets use the current names.

For an **existing** media deployment, [upgrade the setting names](README.md#upgrade-an-existing-installation) and keep the LiveKit API keys, Redis credentials, grants and public endpoints. Finish active jobs and let imports drain. Change just `REALTIME_MEDIA_TEMP_STORAGE_PROVIDER=azure`, `REALTIME_MEDIA_TEMP_STORAGE_ACCOUNT_NAME`, `REALTIME_MEDIA_TEMP_STORAGE_ACCOUNT_KEY` and `REALTIME_MEDIA_TEMP_STORAGE_BUCKET` in the backend secret, remove obsolete S3 settings and roll the API and media workers. The key goes to Egress as part of the job request.

## Verify and retire

Run the [external browser test](../../../tests/live/media/README.md) with the configured destination. Give that workstation temporary network access to read and delete **its own generated test objects**. Then test through a GAIA user session: record, stop, wait for the library item, play its signed URL and confirm the corresponding staging object disappears. Keep the library item accessible after stopping the session. If import fails, retain the temporary object while diagnosing credentials, network access and webhook delivery. Before retiring storage, drain imports and inspect the saved Terraform destroy plan for every resource it owns.
