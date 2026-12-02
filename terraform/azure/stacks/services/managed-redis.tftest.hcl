mock_provider "azurerm" {}
mock_provider "azapi" {}

variables {
  subscription_id     = "11111111-1111-1111-1111-111111111111"
  resource_group_name = "example-services"
  location            = "eastus2"
}

run "disabled" {
  command = plan
  assert {
    condition     = output.managed_redis == null && length(azapi_resource.redis) == 0 && length(data.azapi_resource.redis) == 0
    error_message = "Redis is opt-in."
  }
}

run "private_cache_with_queue_safe_defaults" {
  command = plan
  variables { managed_redis = { create = { name = "example-cache" } } }
  assert {
    condition = (
      azapi_resource.redis[0].body.properties.publicNetworkAccess == "Disabled" &&
      azapi_resource.redis[0].body.properties.highAvailability == "Enabled" &&
      azapi_resource.redis_database[0].body.properties.evictionPolicy == "NoEviction" &&
      azapi_resource.redis_database[0].body.properties.clientProtocol == "Encrypted" &&
      azapi_resource.redis_database[0].body.properties.accessKeysAuthentication == "Enabled"
    )
    error_message = "The default cache must use private access, HA, TLS and queue-compatible authentication and eviction."
  }
}

run "existing_cache" {
  command = plan
  variables {
    managed_redis = { existing_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/cache/providers/Microsoft.Cache/redisEnterprise/existing-cache" }
  }
  override_data {
    target = data.azapi_resource.redis
    values = { output = { properties = { hostName = "existing.example.com" } } }
  }
  override_data {
    target = data.azapi_resource.redis_database
    values = { output = { properties = { port = 10000, clusteringPolicy = "OSSCluster", clientProtocol = "Encrypted", accessKeysAuthentication = "Enabled", evictionPolicy = "NoEviction" } } }
  }
  assert {
    condition = (
      length(azapi_resource.redis) == 0 && length(azapi_resource.redis_database) == 0 &&
      output.managed_redis.mode == "cluster" && output.managed_redis.url == "rediss://existing.example.com:10000"
    )
    error_message = "An existing cache must be read-only and report the actual TLS address and Redis client mode."
  }
}

run "ambiguous_source" {
  command = plan
  variables {
    managed_redis = {
      existing_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/cache/providers/Microsoft.Cache/redisEnterprise/existing-cache"
      create      = { name = "example-cache" }
    }
  }
  expect_failures = [var.managed_redis]
}

run "missing_source" {
  command = plan
  variables { managed_redis = {} }
  expect_failures = [var.managed_redis]
}

run "reject_incompatible_existing_database" {
  command = plan
  variables {
    managed_redis = { existing_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/cache/providers/Microsoft.Cache/redisEnterprise/existing-cache" }
  }
  override_data {
    target = data.azapi_resource.redis
    values = { output = { properties = { hostName = "existing.example.com" } } }
  }
  override_data {
    target = data.azapi_resource.redis_database
    values = { output = { properties = { port = 10000, clusteringPolicy = "OSSCluster", clientProtocol = "Encrypted", accessKeysAuthentication = "Disabled", evictionPolicy = "NoEviction" } } }
  }
  expect_failures = [data.azapi_resource.redis_database]
}

run "reject_existing_cache_in_stack_owned_group" {
  command = plan
  variables {
    managed_redis = { existing_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/EXAMPLE-SERVICES/providers/Microsoft.Cache/redisEnterprise/existing-cache" }
  }
  override_data {
    target = data.azapi_resource.redis
    values = { output = { properties = { hostName = "existing.example.com" } } }
  }
  expect_failures = [data.azapi_resource.redis_database]
}

run "reject_blank_create_name" {
  command = plan
  variables { managed_redis = { create = { name = " " } } }
  expect_failures = [var.managed_redis]
}

run "reject_unknown_existing_clustering_policy" {
  command = plan
  variables {
    managed_redis = { existing_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/cache/providers/Microsoft.Cache/redisEnterprise/existing-cache" }
  }
  override_data {
    target = data.azapi_resource.redis
    values = { output = { properties = { hostName = "existing.example.com" } } }
  }
  override_data {
    target = data.azapi_resource.redis_database
    values = { output = { properties = { port = 10000, clusteringPolicy = "UnknownPolicy", clientProtocol = "Encrypted", accessKeysAuthentication = "Enabled", evictionPolicy = "NoEviction" } } }
  }
  expect_failures = [data.azapi_resource.redis_database]
}
