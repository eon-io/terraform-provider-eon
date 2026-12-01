data "eon_notification_policies" "all" {}

output "enabled_notification_policy_names" {
  value = [for policy in data.eon_notification_policies.all.policies : policy.name if policy.enabled]
}
