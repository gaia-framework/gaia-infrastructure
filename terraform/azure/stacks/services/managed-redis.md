# Azure Managed Redis for GAIA

Use the optional `managed_redis` input in the [services stack](README.md) when GAIA should connect to Azure Managed Redis (AMR). Omitting it creates no cache or database and performs no cache lookup. Supply the stack's normal subscription, resource group and location inputs alongside one of the following blocks.

## Create a cache

```hcl
managed_redis = {
  create = {
    name = "my-gaia-redis"
    sku  = "Balanced_B0"
  }
}
```

The stack owns the cluster and its default database. It enables high availability, TLS, access-key authentication and `NoEviction`. The default clustering policy is `NoCluster`. Azure supports `NoCluster` up to 25 GB. For a larger cache, select a supported SKU and clustering policy together. With `OSSCluster`, the client connects on the database port and discovers additional shard ports. Allow the API and workers to reach those ports through your network rules. [Azure clustering policies](https://learn.microsoft.com/en-us/azure/redis/choose-clustering-policy) High availability protects against individual node failures. This recipe does not configure disk persistence. Cache capacity and high availability incur Azure charges. A disposable lab can set `high_availability = false`.

Public network access defaults to disabled. Provide a private endpoint for the cluster and private DNS reachable by the API **and** any workers. Use the cluster resource ID as the private endpoint target and select the `redisEnterprise` subresource. Link the `privatelink.redis.azure.net` private DNS zone to the application VNet and associate it with the endpoint. From the application network, verify the output hostname resolves to the private endpoint IP. Connect with that hostname for TLS certificate verification. An operator who needs a public endpoint can explicitly set `public_network_access = true`. This stack provisions the Redis service; private endpoints, subnet selection and DNS links belong to the operator's network. [Azure Managed Redis private endpoints](https://learn.microsoft.com/en-us/azure/redis/private-link)

## Use an existing cache

```hcl
managed_redis = {
  existing_id = "/subscriptions/<subscription-id>/resourceGroups/<cache-group>/providers/Microsoft.Cache/redisEnterprise/<cache-name>"
}
```

Use the cluster resource ID. The stack reads the hostname and default database settings. It does not change the cache, fetch its keys or manage its deletion. Keep the existing cache in a separately owned resource group. GAIA's current Redis clients use a password for Azure Managed Redis. An Entra-only database needs an explicit authentication decision by its owner. For BullMQ, use a database with `NoEviction` so Redis cannot evict jobs under memory pressure.

## Connect GAIA

Run `terraform output -json managed_redis`. Set the following for every process using this GAIA installation:

| Runtime setting | Value |
| --- | --- |
| `REDIS_ENABLED` | `true` |
| `REDIS_URL` | The output's `url`, including the `rediss://` scheme and port |
| `REDIS_MODE` | The output's `mode`: `cluster` for OSS clustering, `standalone` for NoCluster or Enterprise clustering |
| `REDIS_TLS_SERVER_NAME` | The output's `host` |
| `REDIS_PASSWORD` | An access key delivered through the application's secret store |

The output contains connection metadata. Keep the password out of tfvars, command history and Git. Do not enable plaintext Redis to troubleshoot TLS.

**One backend.** Keep `GAIA_DEPLOYMENT_MODE=standalone`. A single GAIA process can use Redis for caches, rate limiting, presence and event delivery according to its feature configuration. For example, select `GAIA_RATE_LIMIT_PROVIDER=redis` for Redis-backed rate limits. Enabling Redis does not itself select BullMQ or start dedicated workers. When overriding the framework self-hosted Compose setup, override the backend service's `environment.REDIS_URL`, which is explicitly set to the local Redis service in the base file.

**Separate API and workers.** Use the framework's distributed profile, shared PostgreSQL and shared storage. Select `QUEUE_PROVIDER=bullmq` and give the API and all workers the same Redis connection, queue names and prefixes. Preserve GAIA's Redis hash tags in queue prefixes for clustered deployments. The runtime's deployment mode and the Redis client's connection mode are independent settings. See [GAIA background workers](https://github.com/gaia-framework/gaia-framework/blob/HEAD/docs/docs/deployment/workers.md).

## Verify and retire

Check `/health/ready` on the API. In a disposable distributed installation, submit a Run, stop its worker after processing begins, start a replacement with the same configuration, and verify that the original Run completes. Submit a second Run to check the queue still accepts work. Give independent GAIA installations separate caches to avoid queue and key collisions.

Review a saved destroy plan before teardown. Destroying the stack or removing `create` removes its managed database and cache, including queued work. Azure Managed Redis cannot move between resource groups. If several stacks need the same cache, create it in a dedicated owner stack and pass its resource ID to the consumer stacks. Destroying a consumer leaves the cache with its owner. To retire an owner group while keeping the service, provision a replacement in another group, drain queued work, migrate any required data, and verify GAIA against the replacement before destroying the original. [Azure resource move support](https://learn.microsoft.com/en-us/azure/azure-resource-manager/management/move-support-resources#microsoftcache)

For repeatable OSS and Enterprise worker recovery, planned maintenance and role checks, see [Managed Redis live qualification](../../../../tests/live/managed-redis.md).
