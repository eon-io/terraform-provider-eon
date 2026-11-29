data "eon_notification_policies" "all" {}

output "slack_notification_policy_ids" {
  value = [for policy in data.eon_notification_policies.all.policies : policy.id if policy.destination.type == "SLACK"]
}
