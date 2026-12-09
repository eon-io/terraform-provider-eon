package provider

import (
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

// fakeTagKeys returns the labels the API derives from tags: their sorted keys, or none.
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

// vaultTags returns the tags the fake API holds for a vault.
func (f *fakeEonServer) vaultTags(id string) map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if vault, ok := f.vaults.items[id]; ok {
		return maps.Clone(vault.GetTags())
	}
	return nil
}

// setVaultTags changes the tags of a vault, as an edit made outside Terraform would.
func (f *fakeEonServer) setVaultTags(id string, tags map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if vault, ok := f.vaults.items[id]; ok {
		fakeSetVaultTags(vault, tags)
	}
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
