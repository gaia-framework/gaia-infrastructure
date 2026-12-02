mock_provider "azurerm" {}
mock_provider "azapi" {}
variables {
  subscription_id     = "11111111-1111-1111-1111-111111111111"
  resource_group_name = "example-services"
  location            = "eastus"
}
run "default_has_no_storage" {
  command = plan
  assert {
    condition     = output.media_blob == null
    error_message = "Recording storage must be opt-in."
  }
}
run "new_storage" {
  command = plan
  variables { media_blob = { account_name = "examplerecordings", container_name = "captures" } }
  assert {
    condition     = output.media_blob.container_name == "captures"
    error_message = "Keep the operator's container name."
  }
}
run "container_in_operator_account" {
  command = plan
  variables {
    media_blob = {
      existing_account_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/operator/providers/Microsoft.Storage/storageAccounts/operatorstore"
      container_name      = "capture-buffer"
    }
  }
  assert {
    condition     = output.media_blob.account_name == "operatorstore" && output.media_blob.container_name == "capture-buffer"
    error_message = "Use the specified account."
  }
}

run "existing_account_is_never_managed" {
  command = plan
  module { source = "../../modules/media-blob" }
  variables {
    storage = {
      existing_account_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/operator/providers/Microsoft.Storage/storageAccounts/operatorstore"
      container_name      = "capture-buffer"
    }
    resource_group_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/example-services"
    tags              = {}
  }
  assert {
    condition     = length(azapi_resource.account) == 0 && azapi_resource.container.body.properties.publicAccess == "None"
    error_message = "The existing account must stay outside this state and its new container must be private."
  }
}
