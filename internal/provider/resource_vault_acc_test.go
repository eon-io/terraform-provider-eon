package provider

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	externalEonSdkAPI "github.com/eon-io/eon-sdk-go"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// fakeVaults is the vault part of fakeEonServer. Tests set the status sequence that GET answers, so they control
// how a created vault moves out of CREATING.
type fakeVaults struct {
	items map[string]*externalEonSdkAPI.BackupVault
	// createStatus is the status of a new vault; empty means the create answer has no status.
	createStatus externalEonSdkAPI.VaultStatus
	// getSteps is consumed one entry per GetVault call: a status to set, or "ERROR" for a failed call.
	getSteps         []string
	failingGetsAhead int
	failureReason    externalEonSdkAPI.BackupVaultCreationFailureReason
	// patchStatus, when set, is the status that a PATCH answer has.
	patchStatus  externalEonSdkAPI.VaultStatus
	conflictBody string
	listCalls    int
	userAgents   []string
}

const fakeVaultGetError = "ERROR"

// The SDK sends a request up to 5 times when the answer is a 5xx, so one failed GetVault call needs 5 failed answers.
const sdkAttemptsPerCall = 5

func (f *fakeEonServer) configureVaults(fn func(v *fakeVaults)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(&f.vaults)
}

func (f *fakeEonServer) vaultState() fakeVaults {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.vaults
}

// handleVaults answers the vault routes and reports whether the path was one of them.
func (f *fakeEonServer) handleVaults(w http.ResponseWriter, r *http.Request, path string) bool {
	prefix := fmt.Sprintf("/v1/projects/%s/vaults", f.projectID)
	if path != prefix && !strings.HasPrefix(path, prefix+"/") {
		return false
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.vaults.userAgents = append(f.vaults.userAgents, r.Header.Get("User-Agent"))
	if f.vaults.items == nil {
		f.vaults.items = make(map[string]*externalEonSdkAPI.BackupVault)
	}

	id := strings.TrimPrefix(path, prefix+"/")
	switch {
	case r.Method == http.MethodPost && path == prefix:
		f.handleCreateVault(w, r)
	case r.Method == http.MethodPost && path == prefix+"/list":
		f.vaults.listCalls++
		vaults := make([]externalEonSdkAPI.BackupVault, 0, len(f.vaults.items))
		for _, id := range slices.Sorted(maps.Keys(f.vaults.items)) {
			vaults = append(vaults, *f.vaults.items[id])
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"vaults": vaults, "totalCount": len(vaults)})
	case r.Method == http.MethodGet:
		f.handleGetVault(w, id)
	case r.Method == http.MethodPatch:
		f.handleUpdateVault(w, r, id)
	default:
		http.NotFound(w, r)
	}
	return true
}

func (f *fakeEonServer) handleCreateVault(w http.ResponseWriter, r *http.Request) {
	if f.vaults.conflictBody != "" {
		http.Error(w, f.vaults.conflictBody, http.StatusConflict)
		return
	}

	var req externalEonSdkAPI.CreateVaultRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	tags, err := fakeResolveTags(req.GetLabels(), req.Tags, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	id := fmt.Sprintf("vault-%d", f.nextID)
	f.nextID++
	vault := externalEonSdkAPI.NewBackupVault(id, "vault-account", "123456789012", req.Name, req.Region, true,
		*externalEonSdkAPI.NewVaultProviderAttributes(req.VaultAttributes.CloudProvider))
	fakeSetVaultTags(vault, tags)
	if f.vaults.createStatus != "" {
		vault.SetStatus(f.vaults.createStatus)
	}
	f.vaults.items[id] = vault
	writeJSON(w, http.StatusCreated, map[string]interface{}{"vault": vault})
}

func (f *fakeEonServer) handleGetVault(w http.ResponseWriter, id string) {
	vault, ok := f.vaults.items[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}

	if f.vaults.failingGetsAhead > 0 {
		f.vaults.failingGetsAhead--
		http.Error(w, `{"message":"internal error"}`, http.StatusInternalServerError)
		return
	}

	if len(f.vaults.getSteps) > 0 {
		step := f.vaults.getSteps[0]
		f.vaults.getSteps = f.vaults.getSteps[1:]
		if step == fakeVaultGetError {
			f.vaults.failingGetsAhead = sdkAttemptsPerCall - 1
			http.Error(w, `{"message":"internal error"}`, http.StatusInternalServerError)
			return
		}
		vault.SetStatus(externalEonSdkAPI.VaultStatus(step))
		if vault.GetStatus() == externalEonSdkAPI.VAULT_STATUS_CREATION_FAILED {
			vault.SetCreationFailureReason(f.vaults.failureReason)
			vault.SetCreationErrorMessage("fake creation error")
		}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"vault": vault})
}

func (f *fakeEonServer) handleUpdateVault(w http.ResponseWriter, r *http.Request, id string) {
	vault, ok := f.vaults.items[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}

	var req externalEonSdkAPI.UpdateVaultRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// A PATCH: a field the request omits is left unchanged, and an empty tags object removes every tag.
	if req.Tags != nil || len(req.GetLabels()) > 0 {
		tags, err := fakeResolveTags(req.GetLabels(), req.Tags, vault.GetTags())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		fakeSetVaultTags(vault, tags)
	}
	vault.Name = req.Name
	if f.vaults.patchStatus != "" {
		vault.SetStatus(f.vaults.patchStatus)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"vault": vault})
}

// useFastVaultPolling shortens the status poll interval for one test. Tests that call it must not run in parallel.
func useFastVaultPolling(t *testing.T) {
	t.Helper()
	previous := vaultStatusPollInterval
	vaultStatusPollInterval = 10 * time.Millisecond
	t.Cleanup(func() { vaultStatusPollInterval = previous })
}

func vaultConfig(server *fakeEonServer, name, extra string) string {
	return server.providerConfig() + fmt.Sprintf(`
resource "eon_vault" "test" {
  name           = %q
  region         = "us-east-1"
  cloud_provider = "AWS"
%s
}
`, name, extra)
}

func TestAccVault_waitsForActive(t *testing.T) {
	testAccPreCheck(t)
	useFastVaultPolling(t)

	server := newFakeEonServer(t)
	server.configureVaults(func(v *fakeVaults) {
		v.createStatus = externalEonSdkAPI.VAULT_STATUS_CREATING
		v.getSteps = []string{"CREATING", "ACTIVE"}
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: vaultConfig(server, "wait", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("eon_vault.test", "status", "ACTIVE"),
					resource.TestCheckNoResourceAttr("eon_vault.test", "creation_failure_reason"),
					func(_ *terraform.State) error {
						for _, ua := range server.vaultState().userAgents {
							if ua != "terraform-provider-eon/test" {
								return fmt.Errorf("vault request User-Agent = %q, want terraform-provider-eon/test", ua)
							}
						}
						return nil
					},
				),
			},
		},
	})
}

func TestAccVault_creationFailedTaintsResource(t *testing.T) {
	testAccPreCheck(t)
	useFastVaultPolling(t)

	server := newFakeEonServer(t)
	server.configureVaults(func(v *fakeVaults) {
		v.createStatus = externalEonSdkAPI.VAULT_STATUS_CREATING
		// The failed read must be retried; a wait that stops at it would end with a warning and no error.
		v.getSteps = []string{fakeVaultGetError, "CREATION_FAILED"}
		v.failureReason = externalEonSdkAPI.BACKUP_VAULT_CREATION_FAILURE_REASON_ACCESS_DENIED
	})
	config := vaultConfig(server, "failed", "")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`(?s)Vault Creation Failed.*ACCESS_DENIED.*Eon console`),
			},
			{
				// A replace, not a create, shows that the vault ID is in state and that the resource is tainted.
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPreRefresh: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("eon_vault.test", plancheck.ResourceActionReplace),
					},
				},
			},
		},
	})
}

func TestAccVault_timeoutKeepsState(t *testing.T) {
	testAccPreCheck(t)
	useFastVaultPolling(t)

	server := newFakeEonServer(t)
	server.configureVaults(func(v *fakeVaults) {
		v.createStatus = externalEonSdkAPI.VAULT_STATUS_CREATING
	})
	shortTimeout := `
  timeouts {
    create = "1s"
  }`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: vaultConfig(server, "slow", shortTimeout),
				Check:  resource.TestCheckResourceAttr("eon_vault.test", "status", "CREATING"),
			},
			{
				// The vault became active later: refresh reads the status, and the resource is not replaced.
				PreConfig: func() {
					server.configureVaults(func(v *fakeVaults) { v.getSteps = []string{"ACTIVE"} })
				},
				Config:   vaultConfig(server, "slow", shortTimeout),
				PlanOnly: true,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("eon_vault.test", plancheck.ResourceActionNoop),
						plancheck.ExpectKnownValue("eon_vault.test", tfjsonpath.New("status"), knownvalue.StringExact("ACTIVE")),
					},
				},
			},
			{
				// The status changes between plan (CREATING) and the update answer (ACTIVE).
				PreConfig: func() {
					server.configureVaults(func(v *fakeVaults) {
						v.getSteps = []string{"CREATING"}
						v.patchStatus = externalEonSdkAPI.VAULT_STATUS_ACTIVE
					})
				},
				Config: vaultConfig(server, "renamed", shortTimeout),
				Check:  resource.TestCheckResourceAttr("eon_vault.test", "status", "ACTIVE"),
			},
			{
				// An update without an API call must not leave the status unknown.
				Config: vaultConfig(server, "renamed", `
  timeouts {
    create = "2s"
  }`),
				Check: resource.TestCheckResourceAttr("eon_vault.test", "status", "ACTIVE"),
			},
		},
	})
}

func TestAccVault_conflictDoesNotImport(t *testing.T) {
	testAccPreCheck(t)

	server := newFakeEonServer(t)
	server.configureVaults(func(v *fakeVaults) {
		v.conflictBody = `{"message":"A vault already exists in the 'us-east-1' region with the same encryption key."}`
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      vaultConfig(server, "conflict", ""),
				ExpectError: regexp.MustCompile(`(?s)same encryption key.*terraform import`),
			},
		},
	})

	if calls := server.vaultState().listCalls; calls != 0 {
		t.Fatalf("vault list calls = %d, want 0: a 409 must not look up a vault to import", calls)
	}
}
