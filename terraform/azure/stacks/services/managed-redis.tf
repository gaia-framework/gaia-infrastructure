variable "managed_redis" {
  description = "Use an existing Azure Managed Redis cluster or create a cache for GAIA."
  type = object({
    existing_id = optional(string)
    create = optional(object({
      name                  = string
      sku                   = optional(string, "Balanced_B0")
      high_availability     = optional(bool, true)
      public_network_access = optional(bool, false)
      clustering_policy     = optional(string, "NoCluster")
    }))
  })
  default = null

  validation {
    condition     = var.managed_redis == null ? true : (var.managed_redis.create != null) != (var.managed_redis.existing_id != null)
    error_message = "Set exactly one of create or existing_id."
  }
  validation {
    condition = try(var.managed_redis.existing_id, null) == null ? true : can(regex(
      "(?i)^/subscriptions/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/resourceGroups/[^/]+/providers/Microsoft[.]Cache/redisEnterprise/[^/]+$",
      var.managed_redis.existing_id
    ))
    error_message = "existing_id must identify the Redis cluster, without a database suffix."
  }
  validation {
    condition     = try(var.managed_redis.create, null) == null ? true : try(trimspace(var.managed_redis.create.name) != "", false)
    error_message = "Provide a cache name when creating Azure Managed Redis."
  }
  validation {
    condition     = try(var.managed_redis.create, null) == null ? true : contains(["NoCluster", "EnterpriseCluster", "OSSCluster"], var.managed_redis.create.clustering_policy)
    error_message = "Choose NoCluster, EnterpriseCluster, or OSSCluster."
  }
}

locals {
  redis_client_modes = {
    NoCluster         = "standalone"
    EnterpriseCluster = "standalone"
    OSSCluster        = "cluster"
  }
  redis_create      = try(var.managed_redis.create, null)
  redis_existing_id = try(var.managed_redis.existing_id, null)
  redis_existing    = var.managed_redis != null && local.redis_create == null
}

resource "azapi_resource" "redis" {
  count     = local.redis_create == null ? 0 : 1
  type      = "Microsoft.Cache/redisEnterprise@2025-07-01"
  parent_id = azurerm_resource_group.services.id
  name      = local.redis_create.name
  location  = var.location
  tags      = var.tags
  body = {
    sku = { name = local.redis_create.sku }
    properties = {
      highAvailability    = local.redis_create.high_availability ? "Enabled" : "Disabled"
      minimumTlsVersion   = "1.2"
      publicNetworkAccess = local.redis_create.public_network_access ? "Enabled" : "Disabled"
    }
  }
  response_export_values = ["properties.hostName"]
}

resource "azapi_resource" "redis_database" {
  count     = local.redis_create == null ? 0 : 1
  type      = "Microsoft.Cache/redisEnterprise/databases@2025-07-01"
  parent_id = azapi_resource.redis[0].id
  name      = "default"
  body = {
    properties = {
      accessKeysAuthentication = "Enabled"
      clientProtocol           = "Encrypted"
      clusteringPolicy         = local.redis_create.clustering_policy
      evictionPolicy           = "NoEviction"
      port                     = 10000
    }
  }
  response_export_values = ["properties.port", "properties.clusteringPolicy", "properties.evictionPolicy"]
}

data "azapi_resource" "redis" {
  count                  = local.redis_existing ? 1 : 0
  type                   = "Microsoft.Cache/redisEnterprise@2025-07-01"
  resource_id            = local.redis_existing_id
  response_export_values = ["properties.hostName"]
}

data "azapi_resource" "redis_database" {
  count                  = local.redis_existing ? 1 : 0
  type                   = "Microsoft.Cache/redisEnterprise/databases@2025-07-01"
  parent_id              = local.redis_existing_id
  name                   = "default"
  response_export_values = ["properties.port", "properties.clusteringPolicy", "properties.clientProtocol", "properties.evictionPolicy", "properties.accessKeysAuthentication"]
  lifecycle {
    precondition {
      condition     = !startswith(lower(local.redis_existing_id), lower("/subscriptions/${var.subscription_id}/resourceGroups/${var.resource_group_name}/"))
      error_message = "Use an existing cache outside the resource group owned by this services stack so it survives stack deletion."
    }
    postcondition {
      condition     = try(contains(keys(local.redis_client_modes), self.output.properties.clusteringPolicy), false)
      error_message = "The existing database must report a clustering policy supported by GAIA: NoCluster, EnterpriseCluster, or OSSCluster."
    }
    postcondition {
      condition     = try(self.output.properties.clientProtocol == "Encrypted" && self.output.properties.accessKeysAuthentication == "Enabled", false)
      error_message = "GAIA needs a TLS database with access-key authentication. Configure compatibility with the cache owner before attaching."
    }
  }
}

locals {
  redis_cluster_properties  = one(concat(azapi_resource.redis[*].output.properties, data.azapi_resource.redis[*].output.properties))
  redis_database_properties = one(concat(azapi_resource.redis_database[*].output.properties, data.azapi_resource.redis_database[*].output.properties))
}

output "managed_redis" {
  description = "TLS connection metadata. Provide REDIS_PASSWORD separately from a secret store."
  value = var.managed_redis == null ? null : {
    id              = one(concat(azapi_resource.redis[*].id, data.azapi_resource.redis[*].id))
    host            = local.redis_cluster_properties.hostName
    url             = "rediss://${local.redis_cluster_properties.hostName}:${local.redis_database_properties.port}"
    mode            = try(local.redis_client_modes[local.redis_database_properties.clusteringPolicy], null)
    eviction_policy = local.redis_database_properties.evictionPolicy
  }
}
