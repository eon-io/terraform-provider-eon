variable "slack_bot_token" {
  type      = string
  sensitive = true
}

variable "webhook_auth_header" {
  type      = string
  sensitive = true
}

# Send failed backup and restore jobs to a Slack channel
resource "eon_notification_policy" "soc_slack" {
  name = "SOC Slack alerts"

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

# Email the backup team when a backup policy changes
resource "eon_notification_policy" "policy_changes" {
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
    type = "EMAIL"
    email = {
      emails = ["backup-team@example.com"]
    }
  }
}

# Send ransomware detections to a webhook with an authorization header.
# Header values are write-only: Eon never returns them.
resource "eon_notification_policy" "ransomware_webhook" {
  name    = "Ransomware webhook"
  enabled = true
  event {
    type = "RANSOMWARE_DETECTED_IN_RESOURCE"
  }
  event {
    type = "RANSOMWARE_DETECTED_IN_SNAPSHOT"
  }

  destination = {
    type = "WEBHOOK"
    webhook = {
      url = "https://hooks.example.com/eon"
      headers = [
        {
          name  = "Authorization"
          value = var.webhook_auth_header
        },
      ]
    }
  }
}
