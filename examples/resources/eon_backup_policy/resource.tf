terraform {
  required_providers {
    eon = {
      source = "eon-io/eon"
    }
  }
}

# Example: Basic backup policy with daily schedule
resource "eon_backup_policy" "daily_backup" {
  name    = "Daily Production Backup"
  enabled = true

  # Key-value tags are for filtering and search only; they don't affect what gets backed up.
  tags = {
    environment = "production"
    tier        = "1"
  }

  resource_selector = {
    resource_selection_mode = "ALL"
  }

  backup_plan = {
    backup_policy_type = "STANDARD"
    standard_plan = {
      # Run every schedule window at the same local hour in each resource's own
      # region time zone (e.g. 02:00 in both us-east-1 and eu-central-1).
      # Omit or set "UTC" to run at a fixed UTC hour instead.
      schedule_timezone = "RESOURCE"
      backup_schedules = [
        {
          vault_id       = "vault-12345678-1234-1234-1234-123456789012"
          retention_days = 30
          schedule_config = {
            frequency = "DAILY"
            daily_config = {
              time_of_day_hour     = 2
              time_of_day_minutes  = 0
              start_window_minutes = 240
            }
          }
        }
      ]
    }
  }
}

# Example: RDS-scoped standard policy
# Scoping the plan to a resource type applies that type's minimum retention
# (for example an account-level 3-day minimum for AWS_RDS). Omit resource_types
# to keep the policy's existing scope; set it to [] to make it unrestricted.
resource "eon_backup_policy" "rds_short_retention" {
  name    = "RDS Short Retention"
  enabled = true

  resource_selector = {
    resource_selection_mode = "ALL"
  }

  backup_plan = {
    backup_policy_type = "STANDARD"
    standard_plan = {
      resource_types = ["AWS_RDS"]
      backup_schedules = [
        {
          vault_id       = "vault-12345678-1234-1234-1234-123456789012"
          retention_days = 3
          schedule_config = {
            frequency = "DAILY"
            daily_config = {
              time_of_day_hour     = 2
              time_of_day_minutes  = 0
              start_window_minutes = 240
            }
          }
        }
      ]
    }
  }
}

# Example: S3 buckets backed up to the vault's cold tier
# vault_storage_tier = "COLD" keeps all snapshot data in the cold tier. Use
# "FROM_SOURCE_STORAGE_CLASS" instead to place each object by its S3 storage class
# (S3 Standard in the standard tier, infrequent-access classes in the cold tier).
# Both apply to S3 only, and retention_days must be at least the account's cold-tier
# minimum retention. Without resource_types, Eon scopes the policy to AWS_S3.
resource "eon_backup_policy" "s3_cold_tier" {
  name    = "S3 Cold Tier"
  enabled = true

  resource_selector = {
    resource_selection_mode = "ALL"
  }

  backup_plan = {
    backup_policy_type = "STANDARD"
    standard_plan = {
      resource_types     = ["AWS_S3"]
      vault_storage_tier = "COLD"
      backup_schedules = [
        {
          vault_id       = "vault-12345678-1234-1234-1234-123456789012"
          retention_days = 365
          schedule_config = {
            frequency = "DAILY"
            daily_config = {
              time_of_day_hour     = 2
              time_of_day_minutes  = 0
              start_window_minutes = 240
            }
          }
        }
      ]
    }
  }
}

# Example: Weekly backup policy
resource "eon_backup_policy" "weekly_backup" {
  name    = "Weekly Production Backup"
  enabled = true
  resource_selector = {
    resource_selection_mode = "ALL"
  }

  backup_plan = {
    backup_policy_type = "STANDARD"
    standard_plan = {
      backup_schedules = [
        {
          vault_id       = "vault-12345678-1234-1234-1234-123456789012"
          retention_days = 90
          schedule_config = {
            frequency = "WEEKLY"
            weekly_config = {
              day_of_week          = "SUN"
              time_of_day_hour     = 3
              time_of_day_minutes  = 0
              start_window_minutes = 240
            }
          }
        }
      ]
    }
  }
}

# Example: Monthly backup policy
resource "eon_backup_policy" "monthly_backup" {
  name    = "Monthly Archive Backup"
  enabled = true
  resource_selector = {
    resource_selection_mode = "ALL"
  }

  backup_plan = {
    backup_policy_type = "STANDARD"
    standard_plan = {
      backup_schedules = [
        {
          vault_id       = "vault-12345678-1234-1234-1234-123456789012"
          retention_days = 365
          schedule_config = {
            frequency = "MONTHLY"
            monthly_config = {
              day_of_month         = 1
              time_of_day_hour     = 1
              time_of_day_minutes  = 0
              start_window_minutes = 240
            }
          }
        }
      ]
    }
  }
}

# Example: Annual backup policy
resource "eon_backup_policy" "annually_backup" {
  name    = "Annual Compliance Backup"
  enabled = true
  resource_selector = {
    resource_selection_mode = "ALL"
  }

  backup_plan = {
    backup_policy_type = "STANDARD"
    standard_plan = {
      backup_schedules = [
        {
          vault_id       = "vault-12345678-1234-1234-1234-123456789012"
          retention_days = 2555 # 7 years for compliance
          schedule_config = {
            frequency = "ANNUALLY"
            annually_config = {
              month                = "JANUARY"
              day_of_month         = 1
              time_of_day_hour     = 0
              time_of_day_minutes  = 0
              start_window_minutes = 240
            }
          }
        }
      ]
    }
  }
}

# Example: Interval backup policy
resource "eon_backup_policy" "interval_backup" {
  name    = "Frequent Interval Backup"
  enabled = true
  resource_selector = {
    resource_selection_mode = "ALL"
  }

  backup_plan = {
    backup_policy_type = "STANDARD"
    standard_plan = {
      backup_schedules = [
        {
          vault_id       = "vault-12345678-1234-1234-1234-123456789012"
          retention_days = 14
          schedule_config = {
            frequency = "INTERVAL"
            interval_config = {
              interval_minutes     = 360 # Every 6 hours
              start_window_minutes = 60
            }
          }
        }
      ]
    }
  }
}

# Example: High frequency backup policy
resource "eon_backup_policy" "high_frequency_backup" {
  name    = "High Frequency Critical Data Backup"
  enabled = true
  resource_selector = {
    resource_selection_mode = "ALL"
  }

  backup_plan = {
    backup_policy_type = "HIGH_FREQUENCY"
    high_frequency_plan = {
      resource_types = ["AWS_S3", "AWS_DYNAMO_DB", "GCP_CLOUD_STORAGE_BUCKET"]
      backup_schedules = [
        {
          vault_id       = "e19a6ad1-6a97-49a1-b7c9-9620977ea018"
          retention_days = 7
          schedule_config = {
            frequency = "INTERVAL"
            interval_config = {
              interval_minutes = 30
            }
          }
        }
      ]
    }
  }
}

# Example: AWS Native PITR backup policy for RDS/Aurora continuous backups
resource "eon_backup_policy" "aws_native_pitr_backup" {
  name    = "RDS Production - PITR 7 days"
  enabled = true
  resource_selector = {
    resource_selection_mode = "CONDITIONAL"

    expression = {
      group = {
        operator = "AND"
        operands = [
          {
            resource_type = {
              operator       = "IN"
              resource_types = ["AWS_RDS"]
            }
          },
          {
            tag_key_values = {
              operator = "CONTAINS_ANY_OF"
              tag_key_values = [
                {
                  key   = "env"
                  value = "prod"
                }
              ]
            }
          }
        ]
      }
    }
  }

  backup_plan = {
    backup_policy_type = "AWS_NATIVE_PITR"

    aws_native_pitr_plan = {
      retention_days = 7
      resource_type  = "AWS_RDS"
    }
  }
}

# Example: AWS source-account backups, the only destination available for EFS and FSx
resource "eon_backup_policy" "aws_native_standard_backup" {
  name    = "EFS Production - Source Account Backups"
  enabled = true
  resource_selector = {
    resource_selection_mode = "CONDITIONAL"

    expression = {
      group = {
        operator = "AND"
        operands = [
          {
            resource_type = {
              operator       = "IN"
              resource_types = ["AWS_EFS"]
            }
          }
        ]
      }
    }
  }

  backup_plan = {
    backup_policy_type = "AWS_NATIVE_STANDARD"

    aws_native_standard_plan = {
      backup_schedules = [
        {
          # Omit target_region to keep each backup in its resource's own region.
          target_region  = "us-east-1"
          retention_days = 30
          schedule_config = {
            frequency = "DAILY"
            daily_config = {
              time_of_day_hour     = 2
              time_of_day_minutes  = 0
              start_window_minutes = 240
            }
          }
        },
        {
          retention_days = 7
          schedule_config = {
            frequency = "INTERVAL"
            interval_config = {
              interval_hours = 4
            }
          }
        }
      ]
    }
  }
}

# Example: Conditional backup policy using new condition types
resource "eon_backup_policy" "conditional_backup" {
  name    = "Conditional Production Backup"
  enabled = true
  resource_selector = {
    resource_selection_mode = "CONDITIONAL"

    expression = {
      group = {
        operator = "AND"
        operands = [
          {
            resource_type = {
              operator       = "IN"
              resource_types = ["AWS_EC2", "AWS_RDS"]
            }
          },
          {
            environment = {
              operator     = "IN"
              environments = ["PROD"]
            }
          },
          {
            tag_keys = {
              operator = "CONTAINS_ANY_OF"
              tag_keys = ["Environment", "Owner"]
            }
          },
          {
            tag_key_values = {
              operator = "CONTAINS_ANY_OF"
              tag_key_values = [
                {
                  key   = "Environment"
                  value = "Production"
                },
                {
                  key   = "Critical"
                  value = "true"
                }
              ]
            }
          }
        ]
      }
    }
  }

  backup_plan = {
    backup_policy_type = "STANDARD"
    standard_plan = {
      backup_schedules = [
        {
          vault_id       = "e19a6ad1-6a97-49a1-b7c9-9620977ea018"
          retention_days = 60
          schedule_config = {
            frequency = "DAILY"
            daily_config = {
              time_of_day_hour     = 2
              time_of_day_minutes  = 0
              start_window_minutes = 240
            }
          }
        }
      ]
    }
  }
}
# Example: Comprehensive condition types demonstration
resource "eon_backup_policy" "all_condition_types" {
  name    = "All Condition Types Demo"
  enabled = true
  resource_selector = {
    resource_selection_mode = "CONDITIONAL"

    expression = {
      group = {
        operator = "AND"
        operands = [
          {
            resource_type = {
              operator       = "IN"
              resource_types = ["AWS_EC2", "AWS_RDS"]
            }
          },
          {
            environment = {
              operator     = "IN"
              environments = ["PROD"]
            }
          },
          {
            tag_keys = {
              operator = "CONTAINS_ANY_OF"
              tag_keys = ["Environment", "Owner"]
            }
          },
          {
            data_classes = {
              operator     = "CONTAINS_ANY_OF"
              data_classes = ["PII", "PHI"]
            }
          },
          {
            cloud_provider = {
              operator        = "IN"
              cloud_providers = ["AWS", "AZURE"]
            }
          },
          {
            apps = {
              operator = "CONTAINS_ANY_OF"
              apps     = ["web-app", "database"]
            }
          },
          {
            account_id = {
              operator    = "IN"
              account_ids = ["123456789012"]
            }
          },
          {
            source_region = {
              operator       = "IN"
              source_regions = ["us-east-1", "us-west-2"]
            }
          },
          {
            vpc = {
              operator = "IN"
              vpcs     = ["vpc-production"]
            }
          },
          {
            subnets = {
              operator = "CONTAINS_NONE_OF"
              subnets  = ["subnet-web-tier", "subnet-db-tier"]
            }
          },
          {
            resource_group_name = {
              operator             = "IN"
              resource_group_names = ["production-rg"]
            }
          },
          {
            resource_name = {
              operator       = "STARTS_WITH"
              resource_names = ["prod-", "critical-"]
            }
          },
          {
            resource_id = {
              operator     = "IN"
              resource_ids = ["i-123456789abcdef0"]
            }
          },
          {
            tag_key_values = {
              operator = "CONTAINS_ANY_OF"
              tag_key_values = [
                {
                  key   = "Environment"
                  value = "Production"
                },
                {
                  key   = "Critical"
                  value = "true"
                }
              ]
            }
          }
        ]
      }
    }
  }

  backup_plan = {
    backup_policy_type = "STANDARD"
    standard_plan = {
      backup_schedules = [
        {
          vault_id       = "e19a6ad1-6a97-49a1-b7c9-9620977ea018"
          retention_days = 60
          schedule_config = {
            frequency = "DAILY"
            daily_config = {
              time_of_day_hour     = 2
              time_of_day_minutes  = 0
              start_window_minutes = 240
            }
          }
        }
      ]
    }
  }
}

# Example: Nested groups — exclude specific RDS and DynamoDB names (matches console AND → OR → AND)
# Logic: account/region/tag/type filters AND (
#   (type=RDS AND name does not contain exclude) OR
#   (type=DynamoDB AND name does not contain exclude)
# )
resource "eon_backup_policy" "exclude_by_type_and_name" {
  name    = "Standard Backup Excluding Test Resources"
  enabled = true

  resource_selector = {
    resource_selection_mode = "CONDITIONAL"

    expression = {
      group = {
        operator = "AND"
        operands = [
          {
            account_id = {
              operator    = "IN"
              account_ids = ["123456789012"]
            }
          },
          {
            source_region = {
              operator       = "IN"
              source_regions = ["us-east-1"]
            }
          },
          {
            tag_key_values = {
              operator = "CONTAINS_ANY_OF"
              tag_key_values = [
                {
                  key   = "m_tier"
                  value = "1"
                }
              ]
            }
          },
          {
            resource_type = {
              operator       = "IN"
              resource_types = ["AWS_RDS", "AWS_DYNAMO_DB"]
            }
          },
          {
            # Type-scoped name excludes: nested OR of (type AND name NOT_CONTAINS)
            group = {
              operator = "OR"
              operands = [
                {
                  group = {
                    operator = "AND"
                    operands = [
                      {
                        resource_type = {
                          operator       = "IN"
                          resource_types = ["AWS_RDS"]
                        }
                      },
                      {
                        resource_name = {
                          operator       = "NOT_CONTAINS"
                          resource_names = ["example-rds-instance"]
                        }
                      }
                    ]
                  }
                },
                {
                  group = {
                    operator = "AND"
                    operands = [
                      {
                        resource_type = {
                          operator       = "IN"
                          resource_types = ["AWS_DYNAMO_DB"]
                        }
                      },
                      {
                        resource_name = {
                          operator       = "NOT_CONTAINS"
                          resource_names = ["example-dynamodb-table"]
                        }
                      }
                    ]
                  }
                }
              ]
            }
          }
        ]
      }
    }
  }

  backup_plan = {
    backup_policy_type = "STANDARD"
    standard_plan = {
      schedule_timezone = "RESOURCE"
      backup_schedules = [
        {
          vault_id       = "e19a6ad1-6a97-49a1-b7c9-9620977ea018"
          retention_days = 30
          schedule_config = {
            frequency = "DAILY"
            daily_config = {
              time_of_day_hour     = 2
              time_of_day_minutes  = 0
              start_window_minutes = 240
            }
          }
        }
      ]
    }
  }
}

# Output examples
output "daily_backup_policy_id" {
  description = "ID of the daily backup policy"
  value       = eon_backup_policy.daily_backup.id
}

output "weekly_backup_policy_id" {
  description = "ID of the weekly backup policy"
  value       = eon_backup_policy.weekly_backup.id
}

output "monthly_backup_policy_id" {
  description = "ID of the monthly backup policy"
  value       = eon_backup_policy.monthly_backup.id
}

output "annually_backup_policy_id" {
  description = "ID of the annual backup policy"
  value       = eon_backup_policy.annually_backup.id
}

output "interval_backup_policy_id" {
  description = "ID of the interval backup policy"
  value       = eon_backup_policy.interval_backup.id
}

output "high_frequency_backup_policy_id" {
  description = "ID of the high frequency backup policy"
  value       = eon_backup_policy.high_frequency_backup.id
}

output "aws_native_pitr_backup_policy_id" {
  description = "ID of the AWS native PITR backup policy"
  value       = eon_backup_policy.aws_native_pitr_backup.id
}

output "conditional_backup_policy_id" {
  description = "ID of the conditional backup policy"
  value       = eon_backup_policy.conditional_backup.id
}

output "all_condition_types_policy_id" {
  description = "ID of the policy demonstrating all condition types"
  value       = eon_backup_policy.all_condition_types.id
}

output "exclude_by_type_and_name_policy_id" {
  description = "ID of the nested-group exclude-by-type-and-name policy"
  value       = eon_backup_policy.exclude_by_type_and_name.id
}

output "backup_policies_summary" {
  description = "Summary of all backup policies"
  value = {
    daily_backup = {
      id      = eon_backup_policy.daily_backup.id
      name    = eon_backup_policy.daily_backup.name
      enabled = eon_backup_policy.daily_backup.enabled
    }
    weekly_backup = {
      id      = eon_backup_policy.weekly_backup.id
      name    = eon_backup_policy.weekly_backup.name
      enabled = eon_backup_policy.weekly_backup.enabled
    }
    monthly_backup = {
      id      = eon_backup_policy.monthly_backup.id
      name    = eon_backup_policy.monthly_backup.name
      enabled = eon_backup_policy.monthly_backup.enabled
    }
    annually_backup = {
      id      = eon_backup_policy.annually_backup.id
      name    = eon_backup_policy.annually_backup.name
      enabled = eon_backup_policy.annually_backup.enabled
    }
    interval_backup = {
      id      = eon_backup_policy.interval_backup.id
      name    = eon_backup_policy.interval_backup.name
      enabled = eon_backup_policy.interval_backup.enabled
    }
    high_frequency_backup = {
      id      = eon_backup_policy.high_frequency_backup.id
      name    = eon_backup_policy.high_frequency_backup.name
      enabled = eon_backup_policy.high_frequency_backup.enabled
    }
    aws_native_pitr_backup = {
      id      = eon_backup_policy.aws_native_pitr_backup.id
      name    = eon_backup_policy.aws_native_pitr_backup.name
      enabled = eon_backup_policy.aws_native_pitr_backup.enabled
    }
    conditional_backup = {
      id      = eon_backup_policy.conditional_backup.id
      name    = eon_backup_policy.conditional_backup.name
      enabled = eon_backup_policy.conditional_backup.enabled
    }
    all_condition_types = {
      id      = eon_backup_policy.all_condition_types.id
      name    = eon_backup_policy.all_condition_types.name
      enabled = eon_backup_policy.all_condition_types.enabled
    }
    exclude_by_type_and_name = {
      id      = eon_backup_policy.exclude_by_type_and_name.id
      name    = eon_backup_policy.exclude_by_type_and_name.name
      enabled = eon_backup_policy.exclude_by_type_and_name.enabled
    }
  }
}

# Example: Google Workspace backups. Backups run daily into a GCP vault, so only the vault and
# retention are configurable. The policy targets exactly one workspace by its Eon resource ID.
resource "eon_backup_policy" "google_workspace_backup" {
  name    = "Google Workspace - Daily"
  enabled = true
  resource_selector = {
    resource_selection_mode     = "NONE"
    resource_inclusion_override = ["<google-workspace-resource-id>"]
  }

  backup_plan = {
    backup_policy_type = "GOOGLE_WORKSPACE"

    google_workspace_plan = {
      vault_id       = "<gcp-vault-id>"
      retention_days = 30
    }
  }
}
