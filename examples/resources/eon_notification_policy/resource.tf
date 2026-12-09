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
  name = "Job failures to Slack"

  event {
    type = "BACKUP_JOB_FAILED"
  }
  event {
    type = "RESTORE_JOB_FAILED"
  }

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
  name    = "Ransomware alerts"
  enabled = true

  event {
    type = "RANSOMWARE_DETECTED_IN_RESOURCE"
  }
  event {
    type = "RANSOMWARE_DETECTED_IN_SNAPSHOT"
  }

  destination = {
    type = "EMAIL"
    email = {
      emails = ["security@example.com", "oncall@example.com"]
    }
  }
}

# Send backup policy changes to a webhook with an authorization header
resource "eon_notification_policy" "policy_changes_webhook" {
  name = "Backup policy changes"

  event {
    type = "BACKUP_POLICY_CREATED"
  }
  event {
    type = "BACKUP_POLICY_UPDATED"
  }
  event {
    type = "BACKUP_POLICY_DELETED"
  }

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
