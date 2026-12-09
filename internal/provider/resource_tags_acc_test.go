package provider

import (
	"fmt"
	"maps"
	"regexp"
	"strings"
	"testing"

	externalEonSdkAPI "github.com/eon-io/eon-sdk-go"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func tagsVaultConfig(metadata string) string {
	return fmt.Sprintf(`
resource "eon_vault" "test" {
  name           = "tagged vault"
  region         = "us-east-1"
  cloud_provider = "AWS"
%s
}
`, metadata)
}

func tagsPolicyConfig(metadata string) string {
	return fmt.Sprintf(`
resource "eon_backup_policy" "test" {
  name    = "tagged policy"
  enabled = true
%s
  resource_selector = {
    resource_selection_mode     = "NONE"
    resource_inclusion_override = ["ws-1"]
  }

  backup_plan = {
    backup_policy_type = "GOOGLE_WORKSPACE"

    google_workspace_plan = {
      vault_id       = "vault-gcp"
      retention_days = 30
    }
  }
}
`, metadata)
}

// checkStoredTags checks the tags the fake API holds for the resource in state.
func checkStoredTags(resourceName string, stored func(id string) map[string]string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("%s not in state", resourceName)
		}
		if got := stored(rs.Primary.ID); !maps.Equal(got, want) {
			return fmt.Errorf("stored tags = %v, want %v", got, want)
		}
		return nil
	}
}

// tagsTestSteps runs the same tags lifecycle against a vault or a backup policy: tags only, a value
// change, the deprecated labels (whose new keys get empty values and whose kept keys keep their
// values), back to tags, an empty tags map, and removing both attributes, which clears the tags.
func tagsTestSteps(resourceName string, config func(string) string, stored func(id string) map[string]string) []resource.TestStep {
	return []resource.TestStep{
		{
			Config: config(`  tags = { env = "prod", team = "" }`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(resourceName, "tags.%", "2"),
				resource.TestCheckResourceAttr(resourceName, "tags.env", "prod"),
				resource.TestCheckResourceAttr(resourceName, "tags.team", ""),
				resource.TestCheckResourceAttr(resourceName, "labels.#", "2"),
				resource.TestCheckTypeSetElemAttr(resourceName, "labels.*", "env"),
				resource.TestCheckTypeSetElemAttr(resourceName, "labels.*", "team"),
				checkStoredTags(resourceName, stored, map[string]string{"env": "prod", "team": ""}),
			),
		},
		{
			Config: config(`  tags = { env = "staging" }`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(resourceName, "tags.%", "1"),
				resource.TestCheckResourceAttr(resourceName, "tags.env", "staging"),
				resource.TestCheckResourceAttr(resourceName, "labels.#", "1"),
				resource.TestCheckTypeSetElemAttr(resourceName, "labels.*", "env"),
				checkStoredTags(resourceName, stored, map[string]string{"env": "staging"}),
			),
		},
		{
			Config: config(`  labels = ["env", "legacy"]`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(resourceName, "labels.#", "2"),
				resource.TestCheckResourceAttr(resourceName, "tags.%", "2"),
				resource.TestCheckResourceAttr(resourceName, "tags.env", "staging"),
				resource.TestCheckResourceAttr(resourceName, "tags.legacy", ""),
				checkStoredTags(resourceName, stored, map[string]string{"env": "staging", "legacy": ""}),
			),
		},
		{
			Config: config(`  tags = { owner = "data" }`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(resourceName, "tags.%", "1"),
				resource.TestCheckResourceAttr(resourceName, "tags.owner", "data"),
				resource.TestCheckResourceAttr(resourceName, "labels.#", "1"),
				resource.TestCheckTypeSetElemAttr(resourceName, "labels.*", "owner"),
				checkStoredTags(resourceName, stored, map[string]string{"owner": "data"}),
			),
		},
		{
			Config: config(`  tags = {}`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(resourceName, "tags.%", "0"),
				resource.TestCheckNoResourceAttr(resourceName, "labels.#"),
				checkStoredTags(resourceName, stored, nil),
			),
		},
		{
			Config: config(`  tags = { owner = "data" }`),
			Check:  checkStoredTags(resourceName, stored, map[string]string{"owner": "data"}),
		},
		{
			Config: config(``),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckNoResourceAttr(resourceName, "tags.%"),
				resource.TestCheckNoResourceAttr(resourceName, "labels.#"),
				checkStoredTags(resourceName, stored, nil),
			),
		},
		{
			Config:      config(`  tags = { env = "prod" }` + "\n" + `  labels = ["env"]`),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`Set either tags or labels, not both`),
		},
		{
			Config:      config(`  tags = { "eon:owner" = "x" }`),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`reserved for Eon`),
		},
	}
}

func TestAccVault_Tags(t *testing.T) {
	testAccPreCheck(t)

	server := newFakeEonServer(t)
	resourceName := "eon_vault.test"
	config := func(metadata string) string { return server.providerConfig() + tagsVaultConfig(metadata) }
	stored := server.vaultTags

	steps := tagsTestSteps(resourceName, config, stored)
	steps = append(steps,
		resource.TestStep{Config: config(`  tags = { env = "prod", team = "" }`)},
		resource.TestStep{
			ResourceName:            resourceName,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateVerifyIgnore: []string{"timeouts"},
		},
		resource.TestStep{
			Config: config(`  tags = { env = "prod", team = "" }`) + `
data "eon_vaults" "all" {
  depends_on = [eon_vault.test]
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.eon_vaults.all", "vaults.0.tags.%", "2"),
				resource.TestCheckResourceAttr("data.eon_vaults.all", "vaults.0.tags.env", "prod"),
			),
		},
	)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

// TestAccVault_TagsDrift checks that tags changed outside Terraform show up in the plan and that
// removing the tags from the configuration of a vault is applied as an empty tags object, since the
// vault update leaves omitted fields unchanged.
func TestAccVault_TagsDrift(t *testing.T) {
	testAccPreCheck(t)

	server := newFakeEonServer(t)
	resourceName := "eon_vault.test"
	config := func(metadata string) string { return server.providerConfig() + tagsVaultConfig(metadata) }
	var vaultID string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(`  tags = { env = "prod" }`),
				Check: func(s *terraform.State) error {
					vaultID = s.RootModule().Resources[resourceName].Primary.ID
					return nil
				},
			},
			{
				PreConfig:          func() { server.setVaultTags(vaultID, map[string]string{"env": "prod", "extra": "x"}) },
				Config:             config(`  tags = { env = "prod" }`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config(``),
				Check:  checkStoredTags(resourceName, server.vaultTags, nil),
			},
		},
	})
}

func TestAccBackupPolicy_Tags(t *testing.T) {
	testAccPreCheck(t)

	server := newFakeEonServer(t)
	resourceName := "eon_backup_policy.test"
	config := func(metadata string) string { return server.providerConfig() + tagsPolicyConfig(metadata) }
	stored := server.policyTags

	steps := tagsTestSteps(resourceName, config, stored)
	steps = append(steps,
		resource.TestStep{Config: config(`  tags = { env = "prod" }`)},
		resource.TestStep{
			ResourceName:            resourceName,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateVerifyIgnore: []string{"created_at", "updated_at"},
		},
		resource.TestStep{
			Config: config(`  tags = { env = "prod" }`) + `
data "eon_backup_policies" "all" {
  depends_on = [eon_backup_policy.test]
}
`,
			Check: resource.TestCheckResourceAttr("data.eon_backup_policies.all", "policies.0.tags.env", "prod"),
		},
	)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

// renamed changes the resource name in a configuration, to force an update that is not about tags.
func renamed(config string) string {
	config = strings.Replace(config, `"tagged vault"`, `"renamed vault"`, 1)
	return strings.Replace(config, `"tagged policy"`, `"renamed policy"`, 1)
}

// ignoreChangesTestSteps checks that an unrelated update writes the planned tags, not the ignored edit
// in the configuration.
func ignoreChangesTestSteps(resourceName string, config func(string) string, stored func(id string) map[string]string) []resource.TestStep {
	return []resource.TestStep{
		{
			Config: config(`  tags = { env = "prod" }` + "\n" + `  lifecycle { ignore_changes = [tags] }`),
			Check:  checkStoredTags(resourceName, stored, map[string]string{"env": "prod"}),
		},
		{
			Config: renamed(config(`  tags = { env = "dev" }` + "\n" + `  lifecycle { ignore_changes = [tags] }`)),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(resourceName, "tags.env", "prod"),
				checkStoredTags(resourceName, stored, map[string]string{"env": "prod"}),
			),
		},
	}
}

func TestAccVault_TagsIgnoreChanges(t *testing.T) {
	testAccPreCheck(t)

	server := newFakeEonServer(t)
	resourceName := "eon_vault.test"
	config := func(metadata string) string { return server.providerConfig() + tagsVaultConfig(metadata) }

	steps := ignoreChangesTestSteps(resourceName, config, server.vaultTags)
	// The same with the deprecated labels.
	steps = append(steps,
		resource.TestStep{
			Config: config(`  labels = ["a"]`),
			Check:  checkStoredTags(resourceName, server.vaultTags, map[string]string{"a": ""}),
		},
		resource.TestStep{
			Config: renamed(config(`  labels = ["b"]` + "\n" + `  lifecycle { ignore_changes = [labels] }`)),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(resourceName, "name", "renamed vault"),
				checkStoredTags(resourceName, server.vaultTags, map[string]string{"a": ""}),
			),
		},
	)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

func TestAccBackupPolicy_TagsIgnoreChanges(t *testing.T) {
	testAccPreCheck(t)

	server := newFakeEonServer(t)
	resourceName := "eon_backup_policy.test"
	config := func(metadata string) string { return server.providerConfig() + tagsPolicyConfig(metadata) }

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps:                    ignoreChangesTestSteps(resourceName, config, server.policyTags),
	})
}

// TestAccBackupPolicy_RemoveTagsAfterImport checks that removing the tags of an imported policy, with
// no other change, applies cleanly: the import leaves created_at null and the update sets it.
func TestAccBackupPolicy_RemoveTagsAfterImport(t *testing.T) {
	testAccPreCheck(t)

	server := newFakeEonServer(t)
	resourceName := "eon_backup_policy.test"
	config := func(metadata string) string { return server.providerConfig() + tagsPolicyConfig(metadata) }

	var policyID string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(`  tags = { env = "prod" }`),
				Check: func(s *terraform.State) error {
					policyID = s.RootModule().Resources[resourceName].Primary.ID
					return nil
				},
			},
			// Forget the policy without destroying it, so it can be imported.
			{
				Config: server.providerConfig() + `
removed {
  from = eon_backup_policy.test
  lifecycle {
    destroy = false
  }
}
`,
			},
			{
				Config:             config(`  tags = { env = "prod" }`),
				ResourceName:       resourceName,
				ImportState:        true,
				ImportStateIdFunc:  func(*terraform.State) (string, error) { return policyID, nil },
				ImportStatePersist: true,
			},
			{
				Config: config(``),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "created_at"),
					checkStoredTags(resourceName, server.policyTags, nil),
				),
			},
		},
	})
}

// policyTags returns the tags the fake API holds for a backup policy.
func (s *fakeEonServer) policyTags(id string) map[string]string {
	var tags map[string]string
	s.MutateBackupPolicy(id, func(policy *externalEonSdkAPI.BackupPolicy) { tags = policy.GetTags() })
	return tags
}
