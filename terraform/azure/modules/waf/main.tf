resource "azurerm_web_application_firewall_policy" "this" {
  name                = var.name
  resource_group_name = var.resource_group_name
  location            = var.location

  tags = var.tags

  policy_settings {
    enabled = var.waf_policy_enabled
    mode    = var.waf_policy_mode
  }

  managed_rules {
    managed_rule_set {
      type    = var.managed_rule_type
      version = var.managed_rule_version
    }
  }

  dynamic "custom_rules" {
    for_each = var.custom_rules
    content {
      name      = custom_rules.value.name
      priority  = custom_rules.value.priority
      rule_type = custom_rules.value.rule_type
      action    = custom_rules.value.action

      dynamic "match_conditions" {
        for_each = custom_rules.value.match_conditions
        content {
          match_variables {
            variable_name = match_conditions.value.match_variables.variable_name
          }
          operator           = match_conditions.value.operator
          negation_condition = try(match_conditions.value.negation_condition, null)
          match_values       = match_conditions.value.match_values
        }
      }
    }
  }
}

resource "azurerm_application_load_balancer_security_policy" "this" {
  count                              = var.gateway == null ? 0 : 1
  name                               = var.gateway.name
  location                           = var.location
  application_load_balancer_id       = var.gateway.id
  web_application_firewall_policy_id = azurerm_web_application_firewall_policy.this.id
}
