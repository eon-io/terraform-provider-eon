package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	externalEonSdkAPI "github.com/eon-io/eon-sdk-go"
)

// fakeResolveTags mirrors how the API stores tags and labels. Tags win; labels may be sent with them
// only when they equal the tag keys. A labels-only write replaces the key set: retained keys keep
// their current value and new keys get an empty one. With neither field, the result has no tags.
func fakeResolveTags(labels []string, tags *map[string]string, current map[string]string) (map[string]string, error) {
	if tags != nil {
		keys := slices.Sorted(maps.Keys(*tags))
		if len(labels) > 0 && !slices.Equal(slices.Sorted(slices.Values(labels)), keys) {
			return nil, errors.New(`{"message":"set either tags or labels, not both"}`)
		}
		for _, key := range keys {
			if strings.HasPrefix(strings.ToLower(key), reservedTagKeyPrefix) {
				return nil, fmt.Errorf(`{"message":"tag key %q is reserved"}`, key)
			}
		}
		return maps.Clone(*tags), nil
	}

	resolved := make(map[string]string, len(labels))
	for _, label := range labels {
		resolved[label] = current[label]
	}
	return resolved, nil
}

func fakeTagKeys(tags map[string]string) []string {
	if len(tags) == 0 {
		return nil
	}
	return slices.Sorted(maps.Keys(tags))
}

func fakeSetPolicyTags(policy *externalEonSdkAPI.BackupPolicy, tags map[string]string) {
	policy.Labels = fakeTagKeys(tags)
	policy.Tags = nil
	if len(tags) > 0 {
		policy.SetTags(tags)
	}
}

func fakeSetVaultTags(vault *externalEonSdkAPI.BackupVault, tags map[string]string) {
	vault.Labels = fakeTagKeys(tags)
	vault.Tags = nil
	if len(tags) > 0 {
		vault.SetTags(tags)
	}
}

// AddVault stores a vault as if it existed before the test, for example to exercise import or the
// create-time "already exists" path.
func (f *fakeEonServer) AddVault(vault *externalEonSdkAPI.BackupVault) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.vaults[vault.Id] = vault
}

// RejectVaultCreate makes every vault create fail with 409 Conflict, as when an Eon-managed vault
// already exists for the region.
func (f *fakeEonServer) RejectVaultCreate() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.vaultCreateConflict = true
}

// Vault returns a copy of a stored vault.
func (f *fakeEonServer) Vault(id string) (externalEonSdkAPI.BackupVault, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	vault, ok := f.vaults[id]
	if !ok {
		return externalEonSdkAPI.BackupVault{}, false
	}
	return *vault, true
}

// handleVaults serves the vault endpoints and reports whether the request was one of them.
func (f *fakeEonServer) handleVaults(w http.ResponseWriter, r *http.Request, path string) bool {
	prefix := fmt.Sprintf("/v1/projects/%s/vaults", f.projectID)
	switch {
	case r.Method == http.MethodPost && path == prefix:
		f.handleCreateVault(w, r)
	case r.Method == http.MethodPost && path == prefix+"/list":
		f.handleListVaults(w)
	case strings.HasPrefix(path, prefix+"/"):
		id := strings.TrimPrefix(path, prefix+"/")
		switch r.Method {
		case http.MethodGet:
			f.handleGetVault(w, id)
		case http.MethodPatch:
			f.handleUpdateVault(w, r, id)
		default:
			http.NotFound(w, r)
		}
	default:
		return false
	}
	return true
}

func (f *fakeEonServer) handleCreateVault(w http.ResponseWriter, r *http.Request) {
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

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.vaultCreateConflict {
		http.Error(w, `{"message":"vault already exists"}`, http.StatusConflict)
		return
	}
	id := fmt.Sprintf("vault-%d", f.nextID)
	f.nextID++
	attributes := externalEonSdkAPI.VaultProviderAttributes{CloudProvider: req.VaultAttributes.CloudProvider}
	vault := externalEonSdkAPI.NewBackupVault(id, "vault-account", "provider-account", req.GetName(), req.GetRegion(), true, attributes)
	fakeSetVaultTags(vault, tags)
	f.vaults[id] = vault
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewCreateVaultResponse(*vault))
}

func (f *fakeEonServer) handleGetVault(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	vault, ok := f.vaults[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewGetVaultResponse(*vault))
}

// handleUpdateVault is a PATCH: a field the request omits is left unchanged, and an empty tags object
// removes every tag.
func (f *fakeEonServer) handleUpdateVault(w http.ResponseWriter, r *http.Request, id string) {
	var req externalEonSdkAPI.UpdateVaultRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	vault, ok := f.vaults[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}

	if req.Tags != nil || len(req.GetLabels()) > 0 {
		tags, err := fakeResolveTags(req.GetLabels(), req.Tags, vault.GetTags())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		fakeSetVaultTags(vault, tags)
	}
	vault.Name = req.GetName()
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewUpdateVaultResponse(*vault))
}

func (f *fakeEonServer) handleListVaults(w http.ResponseWriter) {
	f.mu.Lock()
	defer f.mu.Unlock()
	vaults := make([]externalEonSdkAPI.BackupVault, 0, len(f.vaults))
	for _, id := range slices.Sorted(maps.Keys(f.vaults)) {
		vaults = append(vaults, *f.vaults[id])
	}
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewListBackupVaultResponse(vaults, int32(len(vaults))))
}

func (f *fakeEonServer) handleListBackupPolicies(w http.ResponseWriter) {
	f.mu.Lock()
	defer f.mu.Unlock()
	policies := make([]externalEonSdkAPI.BackupPolicy, 0, len(f.backupPolicies))
	for _, id := range slices.Sorted(maps.Keys(f.backupPolicies)) {
		policies = append(policies, *f.backupPolicies[id])
	}
	resp := externalEonSdkAPI.NewListBackupPoliciesResponse()
	resp.SetBackupPolicies(policies)
	writeJSON(w, http.StatusOK, resp)
}
