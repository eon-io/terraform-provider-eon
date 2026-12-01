variable "slack_bot_token" {
  type      = string
  sensitive = true
}

variable "webhook_token" {
  type      = string
  sensitive = true
}

# Post failed backup and restore jobs to a Slack channel
resource "eon_notification_policy" "slack_failures" {
  name        = "Job failures to Slack"
  event_types = ["BACKUP_JOB_FAILED", "RESTORE_JOB_FAILED"]

  destination = {
    type = "SLACK"
    slack = {
      channel = "C0123456789"
      token   = var.slack_bot_token
    }
  }
}

# Email the security team when ransomware is detected
resource "eon_notification_policy" "ransomware_email" {
  name        = "Ransomware alerts"
  enabled     = true
  event_types = ["RANSOMWARE_DETECTED_IN_RESOURCE", "RANSOMWARE_DETECTED_IN_SNAPSHOT"]

  destination = {
    type = "EMAIL"
    email = {
      emails = ["security@example.com", "oncall@example.com"]
    }
  }
}

# Send backup policy changes to a webhook with an authorization header
resource "eon_notification_policy" "policy_changes_webhook" {
  name        = "Backup policy changes"
  event_types = ["BACKUP_POLICY_CREATED", "BACKUP_POLICY_UPDATED", "BACKUP_POLICY_DELETED"]

  destination = {
    type = "WEBHOOK"
    webhook = {
      url = "https://hooks.example.com/eon"
      headers = [
        {
          name  = "Authorization"
          value = "Bearer ${var.webhook_token}"
        },
      ]
    }
  }
}
