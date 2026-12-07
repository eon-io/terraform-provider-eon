# Example: Create a basic AWS vault with Eon-managed encryption
resource "eon_vault" "production_us_east" {
  name           = "Production US East 1"
  region         = "us-east-1"
  cloud_provider = "AWS"
}

# Example: Wait up to 30 minutes for the vault to become active (the default is 20 minutes)
resource "eon_vault" "production_us_east_2" {
  name           = "Production US East 2"
  region         = "us-east-2"
  cloud_provider = "AWS"

  timeouts {
    create = "30m"
  }
}

# Example: Create an AWS vault with customer-managed KMS key
resource "eon_vault" "production_eu_central_cmk" {
  name            = "Production EU Central with CMK"
  region          = "eu-central-1"
  cloud_provider  = "AWS"
  aws_kms_key_arn = "arn:aws:kms:eu-central-1:123456789012:key/12345678-1234-1234-1234-123456789012"
}

# Example: Create a vault with key-value tags for filtering, search and reporting.
# Tags don't affect backup behavior, access control, or the tags Eon sets on your cloud resources.
# A tag value can be empty. Removing `tags` from the configuration removes all tags from the vault.
resource "eon_vault" "production_tagged" {
  name           = "Production US West 2"
  region         = "us-west-2"
  cloud_provider = "AWS"

  tags = {
    environment = "production"
    tier        = "1"
    cost-center = "platform"
  }
}

# Example: Create vaults in multiple regions using for_each
resource "eon_vault" "multi_region" {
  for_each = toset(["us-east-1", "us-west-2", "eu-west-1"])

  name           = "Production ${each.value}"
  region         = each.value
  cloud_provider = "AWS"
}

# Output: Vault details
output "production_vault_id" {
  description = "ID of the production vault"
  value       = eon_vault.production_us_east.id
}

output "cmk_vault_details" {
  description = "Complete details of the CMK-encrypted vault"
  value = {
    id                  = eon_vault.production_eu_central_cmk.id
    name                = eon_vault.production_eu_central_cmk.name
    region              = eon_vault.production_eu_central_cmk.region
    vault_account_id    = eon_vault.production_eu_central_cmk.vault_account_id
    provider_account_id = eon_vault.production_eu_central_cmk.provider_account_id
    is_managed_by_eon   = eon_vault.production_eu_central_cmk.is_managed_by_eon
  }
}

output "multi_region_vault_ids" {
  description = "Map of region to vault ID for multi-region vaults"
  value = {
    for region, vault in eon_vault.multi_region :
    region => vault.id
  }
}

# NOTES:
# - Create waits until the vault is active. If the vault creation fails, the apply fails and Terraform marks
#   the vault as tainted. If the wait time ends first, Terraform saves the vault and shows a warning.
# - 'terraform destroy' removes a vault from Terraform state only. To delete the vault, use the Eon console.
# - Each apply creates a new vault for a resource that is not in state. To manage an existing vault,
#   import it with 'terraform import' or an import block.
