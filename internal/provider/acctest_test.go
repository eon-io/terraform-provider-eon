package provider

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	externalEonSdkAPI "github.com/eon-io/eon-sdk-go"
	"github.com/eon-io/terraform-provider-eon/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

const (
	testAccProjectID    = "test-project"
	testAccClientID     = "test-client-id"
	testAccClientSecret = "test-client-secret"
)

// testAccProtoV6ProviderFactories are used to instantiate a provider during
// acceptance testing. The factory function will be invoked for every Terraform
// CLI command executed to create a provider server that Terraform can connect to.
var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"eon": providerserver.NewProtocol6WithError(New("test", client.NewClient)()),
}

func testAccPreCheck(t *testing.T) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless TF_ACC=1")
	}
}

// testAccRealEnvPreCheck requires live Eon credentials. Optionally also require
// EON_TEST_RESOURCE_ID when the test mutates/reads a specific inventory resource.
func testAccRealEnvPreCheck(t *testing.T, requireResourceID bool) {
	t.Helper()
	testAccPreCheck(t)

	required := []string{
		"EON_ENDPOINT",
		"EON_CLIENT_ID",
		"EON_CLIENT_SECRET",
		"EON_PROJECT_ID",
	}
	if requireResourceID {
		required = append(required, "EON_TEST_RESOURCE_ID")
	}
	for _, key := range required {
		if os.Getenv(key) == "" {
			t.Skipf("%s must be set for real-environment acceptance tests", key)
		}
	}
}

func testAccRealProviderConfig() string {
	return fmt.Sprintf(`
provider "eon" {
  endpoint      = %q
  client_id     = %q
  client_secret = %q
  project_id    = %q
}
`, os.Getenv("EON_ENDPOINT"), os.Getenv("EON_CLIENT_ID"), os.Getenv("EON_CLIENT_SECRET"), os.Getenv("EON_PROJECT_ID"))
}

// fakeEonServer is an in-memory Eon API used by acceptance tests.
type fakeEonServer struct {
	server    *httptest.Server
	mu        sync.Mutex
	projectID string

	controls             map[string]*externalEonSdkAPI.BackupPostureControl
	backupPolicies       map[string]*externalEonSdkAPI.BackupPolicy
	vaults               map[string]*externalEonSdkAPI.BackupVault
	vaultCreateConflict  bool
	idps                 map[string]*externalEonSdkAPI.Idp
	permissions          []externalEonSdkAPI.Permission
	resources            map[string]*externalEonSdkAPI.InventoryResource
	snapshots            map[string][]externalEonSdkAPI.Snapshot
	snapshotsByID        map[string]*externalEonSdkAPI.Snapshot
	metricsConfigs       map[string]*externalEonSdkAPI.RestoreAccountMetricsConfig
	sourceMetricsConfigs map[string]*externalEonSdkAPI.SourceAccountMetricsConfig
	actionApprovalRules  map[string]*externalEonSdkAPI.ActionApprovalRule
	findingExclusions    map[string]*externalEonSdkAPI.FindingExclusion
	notificationPolicies map[string]*externalEonSdkAPI.NotificationPolicy
	// notifPolicyDests keeps each destination as received, credentials included; notificationPolicies holds the
	// scrubbed copy the API returns.
	notifPolicyDests     map[string]*externalEonSdkAPI.NotificationPolicyDestination
	restoreJobs          map[string]*externalEonSdkAPI.RestoreJob
	s3Buckets            map[string][]externalEonSdkAPI.S3Bucket
	awsInstanceTypes     map[string]*externalEonSdkAPI.ListInstanceTypesResponse
	awsSecurityGroups    map[string]*externalEonSdkAPI.RestoreSecurityGroups
	awsSubnets           map[string]*externalEonSdkAPI.ListSubnetsResponseV2
	awsVpcs              map[string]*externalEonSdkAPI.ListAwsVpcsResponse
	encryptionKeys       map[string]*externalEonSdkAPI.EncryptionKeys
	encryptionKeyQueries []string
	nextID               int
}

func newFakeEonServer(t *testing.T) *fakeEonServer {
	t.Helper()
	f := &fakeEonServer{
		projectID:            testAccProjectID,
		controls:             make(map[string]*externalEonSdkAPI.BackupPostureControl),
		backupPolicies:       make(map[string]*externalEonSdkAPI.BackupPolicy),
		vaults:               make(map[string]*externalEonSdkAPI.BackupVault),
		idps:                 make(map[string]*externalEonSdkAPI.Idp),
		permissions:          []externalEonSdkAPI.Permission{},
		resources:            make(map[string]*externalEonSdkAPI.InventoryResource),
		snapshots:            make(map[string][]externalEonSdkAPI.Snapshot),
		snapshotsByID:        make(map[string]*externalEonSdkAPI.Snapshot),
		metricsConfigs:       make(map[string]*externalEonSdkAPI.RestoreAccountMetricsConfig),
		sourceMetricsConfigs: make(map[string]*externalEonSdkAPI.SourceAccountMetricsConfig),
		actionApprovalRules:  make(map[string]*externalEonSdkAPI.ActionApprovalRule),
		findingExclusions:    make(map[string]*externalEonSdkAPI.FindingExclusion),
		notificationPolicies: make(map[string]*externalEonSdkAPI.NotificationPolicy),
		notifPolicyDests:     make(map[string]*externalEonSdkAPI.NotificationPolicyDestination),
		restoreJobs:          make(map[string]*externalEonSdkAPI.RestoreJob),
		s3Buckets:            make(map[string][]externalEonSdkAPI.S3Bucket),
		awsInstanceTypes:     make(map[string]*externalEonSdkAPI.ListInstanceTypesResponse),
		awsSecurityGroups:    make(map[string]*externalEonSdkAPI.RestoreSecurityGroups),
		awsSubnets:           make(map[string]*externalEonSdkAPI.ListSubnetsResponseV2),
		awsVpcs:              make(map[string]*externalEonSdkAPI.ListAwsVpcsResponse),
		encryptionKeys:       make(map[string]*externalEonSdkAPI.EncryptionKeys),
		nextID:               1,
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeEonServer) URL() string {
	return f.server.URL
}

func (f *fakeEonServer) providerConfig() string {
	return fmt.Sprintf(`
provider "eon" {
  endpoint      = %q
  client_id     = %q
  client_secret = %q
  project_id    = %q
}
`, f.URL(), testAccClientID, testAccClientSecret, f.projectID)
}

func (f *fakeEonServer) DeleteControl(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.controls, id)
}

func (f *fakeEonServer) AddIdp(idp *externalEonSdkAPI.Idp) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.idps[idp.Id] = idp
}

func (f *fakeEonServer) AddPermission(permission *externalEonSdkAPI.Permission) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.permissions = append(f.permissions, *permission)
}

func (f *fakeEonServer) AddResource(resource *externalEonSdkAPI.InventoryResource) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resources[resource.Id] = resource
}

func (f *fakeEonServer) CancelResourceExclusion(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if res, ok := f.resources[id]; ok {
		res.BackupStatus = externalEonSdkAPI.PROTECTED
	}
}

func (f *fakeEonServer) RemoveDataClassesOverride(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if res, ok := f.resources[id]; ok && res.Classifications != nil {
		details := externalEonSdkAPI.NewDataClassesDetails()
		details.SetIsOverridden(false)
		details.SetDataClasses([]string{})
		res.Classifications.SetDataClassesDetails(*details)
	}
}

func (f *fakeEonServer) RemoveEnvironmentOverride(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if res, ok := f.resources[id]; ok && res.Classifications != nil {
		details := externalEonSdkAPI.NewEnvironmentDetails()
		details.SetIsOverridden(false)
		res.Classifications.SetEnvironmentDetails(*details)
	}
}

func (f *fakeEonServer) AddSnapshot(resourceID string, snapshot *externalEonSdkAPI.Snapshot) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snapshots[resourceID] = append(f.snapshots[resourceID], *snapshot)
	f.snapshotsByID[snapshot.Id] = snapshot
}

func (f *fakeEonServer) DeleteMetricsConfig(accountID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.metricsConfigs, accountID)
}

func (f *fakeEonServer) DeleteSourceMetricsConfig(accountID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.sourceMetricsConfigs, accountID)
}

func (f *fakeEonServer) DeleteActionApprovalRule(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.actionApprovalRules, id)
}

func (f *fakeEonServer) DeleteFindingExclusion(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.findingExclusions, id)
}

func (f *fakeEonServer) DeleteNotificationPolicy(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.notificationPolicies, id)
	delete(f.notifPolicyDests, id)
}

// NotificationPolicyDestination returns the destination as last sent to the API, credentials included.
func (f *fakeEonServer) NotificationPolicyDestination(id string) (*externalEonSdkAPI.NotificationPolicyDestination, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	dest, ok := f.notifPolicyDests[id]
	return dest, ok
}

func (f *fakeEonServer) RemoveHold(snapshotID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if snap, ok := f.snapshotsByID[snapshotID]; ok {
		snap.SetOnHold(false)
		snap.HoldDescription = nil
	}
}

func (f *fakeEonServer) DeleteRestoreJob(jobID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.restoreJobs, jobID)
}

// fakeAwsRegionKey builds the compound key used to scope region-level fake server data by account and region.
func fakeAwsRegionKey(accountID, region string) string {
	return accountID + "|" + region
}

func (f *fakeEonServer) SetS3Buckets(accountID string, buckets []externalEonSdkAPI.S3Bucket) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.s3Buckets[accountID] = buckets
}

func (f *fakeEonServer) SetAwsInstanceTypes(accountID, region string, resp *externalEonSdkAPI.ListInstanceTypesResponse) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.awsInstanceTypes[fakeAwsRegionKey(accountID, region)] = resp
}

func (f *fakeEonServer) SetAwsSecurityGroups(accountID, region string, resp *externalEonSdkAPI.RestoreSecurityGroups) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.awsSecurityGroups[fakeAwsRegionKey(accountID, region)] = resp
}

func (f *fakeEonServer) SetAwsSubnets(accountID, region string, resp *externalEonSdkAPI.ListSubnetsResponseV2) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.awsSubnets[fakeAwsRegionKey(accountID, region)] = resp
}

func (f *fakeEonServer) SetAwsVpcs(accountID, region string, resp *externalEonSdkAPI.ListAwsVpcsResponse) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.awsVpcs[fakeAwsRegionKey(accountID, region)] = resp
}

func (f *fakeEonServer) SetEncryptionKeys(accountID, region string, resp *externalEonSdkAPI.EncryptionKeys) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.encryptionKeys[fakeAwsRegionKey(accountID, region)] = resp
}

// EncryptionKeyQueries returns the includeAwsManagedKeys query value of every list-encryption-keys request received.
func (f *fakeEonServer) EncryptionKeyQueries() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.encryptionKeyQueries...)
}

func (f *fakeEonServer) handle(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	path = strings.TrimPrefix(path, "/api")

	switch {
	case r.Method == http.MethodPost && path == "/v1/token":
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"accessToken":       "test-token",
			"expirationSeconds": 43200,
		})
		return
	case r.Method == http.MethodPost && path == "/v1/oauth2/token":
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"access_token": "test-token",
			"expires_in":   43200,
			"token_type":   "Bearer",
		})
		return
	}

	if f.handleVaults(w, r, path) {
		return
	}

	policiesPrefix := fmt.Sprintf("/v1/projects/%s/backup-policies", f.projectID)
	switch {
	case r.Method == http.MethodPost && path == policiesPrefix:
		f.handleCreateBackupPolicy(w, r)
		return
	case r.Method == http.MethodPost && path == policiesPrefix+"/list":
		f.handleListBackupPolicies(w)
		return
	case strings.HasPrefix(path, policiesPrefix+"/"):
		id := strings.TrimPrefix(path, policiesPrefix+"/")
		if id == "" || strings.Contains(id, "/") {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet:
			f.handleGetBackupPolicy(w, id)
		case http.MethodPut, http.MethodPatch:
			f.handleUpdateBackupPolicy(w, r, id)
		case http.MethodDelete:
			f.handleDeleteBackupPolicy(w, id)
		default:
			http.NotFound(w, r)
		}
		return
	}

	prefix := fmt.Sprintf("/v1/projects/%s/backup-posture-controls", f.projectID)
	switch {
	case r.Method == http.MethodPost && path == prefix:
		f.handleCreateControl(w, r)
		return
	case r.Method == http.MethodPost && path == prefix+"/list":
		f.handleListControls(w, r)
		return
	case strings.HasPrefix(path, prefix+"/"):
		id := strings.TrimPrefix(path, prefix+"/")
		if id == "" || strings.Contains(id, "/") {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet:
			f.handleGetControl(w, id)
		case http.MethodPut:
			f.handleUpdateControl(w, r, id)
		case http.MethodDelete:
			f.handleDeleteControl(w, id)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	case r.Method == http.MethodPost && path == "/v1/idps/list":
		f.handleListIdps(w, r)
		return
	case r.Method == http.MethodGet && path == "/v1/permissions":
		f.handleListPermissions(w, r)
		return
	}

	restoreAccountsPrefix := fmt.Sprintf("/v1/projects/%s/restore-accounts/", f.projectID)
	if strings.HasPrefix(path, restoreAccountsPrefix) {
		rest := strings.TrimPrefix(path, restoreAccountsPrefix)
		parts := strings.Split(rest, "/")
		if len(parts) == 2 && parts[1] == "metrics-config" {
			switch r.Method {
			case http.MethodGet:
				f.handleGetMetricsConfig(w, parts[0])
				return
			case http.MethodPut:
				f.handleEnableMetricsConfig(w, r, parts[0])
				return
			case http.MethodDelete:
				f.handleDisableMetricsConfig(w, parts[0])
				return
			}
		}
	}

	// The AWS restore-account lookup endpoints (S3 buckets, instance types, security groups, subnets,
	// VPCs, encryption keys) were
	// added to the SDK without a "/v1" path prefix, unlike every other restore-account route.
	restoreAccountsLookupPrefix := fmt.Sprintf("/projects/%s/restore-accounts/", f.projectID)
	if r.Method == http.MethodGet && strings.HasPrefix(path, restoreAccountsLookupPrefix) {
		rest := strings.TrimPrefix(path, restoreAccountsLookupPrefix)
		parts := strings.Split(rest, "/")
		switch {
		case len(parts) == 3 && parts[1] == "aws" && parts[2] == "s3-buckets":
			f.handleListS3Buckets(w, parts[0])
			return
		case len(parts) == 4 && parts[1] == "regions" && parts[3] == "aws-instance-types":
			f.handleListAwsInstanceTypes(w, r, parts[0], parts[2])
			return
		case len(parts) == 4 && parts[1] == "regions" && parts[3] == "aws-security-groups":
			f.handleListAwsSecurityGroups(w, r, parts[0], parts[2])
			return
		case len(parts) == 4 && parts[1] == "regions" && parts[3] == "aws-subnets-v2":
			f.handleListAwsSubnets(w, parts[0], parts[2])
			return
		case len(parts) == 4 && parts[1] == "regions" && parts[3] == "aws-vpcs":
			f.handleListAwsVpcs(w, parts[0], parts[2])
			return
		case len(parts) == 4 && parts[1] == "regions" && parts[3] == "encryption-keys":
			f.handleListEncryptionKeys(w, r, parts[0], parts[2])
			return
		}
	}

	sourceAccountsPrefix := fmt.Sprintf("/v1/projects/%s/source-accounts/", f.projectID)
	if strings.HasPrefix(path, sourceAccountsPrefix) {
		rest := strings.TrimPrefix(path, sourceAccountsPrefix)
		parts := strings.Split(rest, "/")
		if len(parts) == 2 && parts[1] == "metrics-config" {
			switch r.Method {
			case http.MethodGet:
				f.handleGetSourceMetricsConfig(w, parts[0])
				return
			case http.MethodPut:
				f.handleEnableSourceMetricsConfig(w, r, parts[0])
				return
			case http.MethodDelete:
				f.handleDisableSourceMetricsConfig(w, parts[0])
				return
			}
		}
	}

	actionApprovalRulesPrefix := fmt.Sprintf("/v1/projects/%s/action-approvals/rules", f.projectID)
	switch {
	case r.Method == http.MethodPost && path == actionApprovalRulesPrefix:
		f.handleCreateActionApprovalRule(w, r)
		return
	case r.Method == http.MethodPost && path == actionApprovalRulesPrefix+"/list":
		f.handleListActionApprovalRules(w, r)
		return
	case strings.HasPrefix(path, actionApprovalRulesPrefix+"/"):
		id := strings.TrimPrefix(path, actionApprovalRulesPrefix+"/")
		if id == "" || strings.Contains(id, "/") {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet:
			f.handleGetActionApprovalRule(w, id)
		case http.MethodPatch:
			f.handleUpdateActionApprovalRule(w, r, id)
		case http.MethodDelete:
			f.handleDeleteActionApprovalRule(w, id)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}

	findingExclusionsPrefix := fmt.Sprintf("/v1/projects/%s/finding-exclusions", f.projectID)
	switch {
	case r.Method == http.MethodPost && path == findingExclusionsPrefix:
		f.handleCreateFindingExclusion(w, r)
		return
	case r.Method == http.MethodPost && path == findingExclusionsPrefix+"/list":
		f.handleListFindingExclusions(w, r)
		return
	case strings.HasPrefix(path, findingExclusionsPrefix+"/"):
		id := strings.TrimPrefix(path, findingExclusionsPrefix+"/")
		if id == "" || strings.Contains(id, "/") {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet:
			f.handleGetFindingExclusion(w, id)
		case http.MethodPut:
			f.handleUpdateFindingExclusion(w, r, id)
		case http.MethodDelete:
			f.handleDeleteFindingExclusion(w, id)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}

	notificationPoliciesPrefix := fmt.Sprintf("/v1/projects/%s/notification-policies", f.projectID)
	switch {
	case r.Method == http.MethodPost && path == notificationPoliciesPrefix:
		f.handleCreateNotificationPolicy(w, r)
		return
	case r.Method == http.MethodPost && path == notificationPoliciesPrefix+"/list":
		f.handleListNotificationPolicies(w, r)
		return
	case strings.HasPrefix(path, notificationPoliciesPrefix+"/"):
		id := strings.TrimPrefix(path, notificationPoliciesPrefix+"/")
		if id == "" || strings.Contains(id, "/") {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet:
			f.handleGetNotificationPolicy(w, id)
		case http.MethodPut:
			f.handleUpdateNotificationPolicy(w, r, id)
		case http.MethodDelete:
			f.handleDeleteNotificationPolicy(w, id)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}

	snapshotsPrefix := fmt.Sprintf("/v1/projects/%s/snapshots/", f.projectID)
	if strings.HasPrefix(path, snapshotsPrefix) {
		rest := strings.TrimPrefix(path, snapshotsPrefix)
		parts := strings.Split(rest, "/")
		if len(parts) == 1 && r.Method == http.MethodGet {
			f.handleGetSnapshot(w, parts[0])
			return
		}
		if len(parts) == 2 && parts[1] == "hold" && r.Method == http.MethodPatch {
			f.handleHoldSnapshot(w, r, parts[0])
			return
		}
		if len(parts) == 2 && parts[1] == "remove-hold" && r.Method == http.MethodPatch {
			f.handleRemoveSnapshotHold(w, parts[0])
			return
		}
	}

	restoreJobsPrefix := fmt.Sprintf("/v1/projects/%s/restore-jobs/", f.projectID)
	if strings.HasPrefix(path, restoreJobsPrefix) && r.Method == http.MethodGet {
		jobID := strings.TrimPrefix(path, restoreJobsPrefix)
		if jobID != "" && !strings.Contains(jobID, "/") {
			f.handleGetRestoreJob(w, jobID)
			return
		}
	}

	resourcesPrefix := fmt.Sprintf("/v1/projects/%s/resources/", f.projectID)
	if strings.HasPrefix(path, resourcesPrefix) {
		rest := strings.TrimPrefix(path, resourcesPrefix)
		parts := strings.Split(rest, "/")
		if len(parts) == 1 && r.Method == http.MethodGet {
			f.handleGetResource(w, parts[0])
			return
		}
		if len(parts) == 2 && parts[1] == "exclude" && r.Method == http.MethodPatch {
			f.handleExcludeResource(w, parts[0])
			return
		}
		if len(parts) == 2 && parts[1] == "include" && r.Method == http.MethodPatch {
			f.handleIncludeResource(w, parts[0])
			return
		}
		if len(parts) == 2 && parts[1] == "data-classifications" {
			switch r.Method {
			case http.MethodPatch:
				f.handleOverrideDataClasses(w, r, parts[0])
				return
			case http.MethodDelete:
				f.handleRemoveDataClassesOverride(w, parts[0])
				return
			}
		}
		if len(parts) == 2 && parts[1] == "environments" {
			switch r.Method {
			case http.MethodPatch:
				f.handleOverrideEnvironment(w, r, parts[0])
				return
			case http.MethodDelete:
				f.handleRemoveEnvironmentOverride(w, parts[0])
				return
			}
		}
		if len(parts) == 2 && parts[1] == "snapshots" && r.Method == http.MethodPost {
			f.handleListResourceSnapshots(w, r, parts[0])
			return
		}
		if len(parts) == 4 && parts[1] == "snapshots" && r.Method == http.MethodPost {
			f.handleStartRestore(w, r, parts[0], parts[2], parts[3])
			return
		}
	}

	http.NotFound(w, r)
}

func (f *fakeEonServer) handleCreateControl(w http.ResponseWriter, r *http.Request) {
	var req externalEonSdkAPI.CreateBackupPostureControlRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	id := fmt.Sprintf("bpc-%d", f.nextID)
	f.nextID++
	control := &externalEonSdkAPI.BackupPostureControl{
		Id:               id,
		Name:             req.GetName(),
		Severity:         req.GetSeverity(),
		ResourceSelector: req.ResourceSelector,
		Rules:            req.Rules,
	}
	f.controls[id] = control
	writeJSON(w, http.StatusCreated, control)
}

func (f *fakeEonServer) handleGetControl(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	control, ok := f.controls[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, control)
}

func (f *fakeEonServer) handleUpdateControl(w http.ResponseWriter, r *http.Request, id string) {
	var req externalEonSdkAPI.UpdateBackupPostureControlRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	control, ok := f.controls[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	control.Name = req.GetName()
	control.Severity = req.GetSeverity()
	control.ResourceSelector = req.ResourceSelector
	control.Rules = req.Rules
	f.controls[id] = control
	writeJSON(w, http.StatusOK, control)
}

func (f *fakeEonServer) handleDeleteControl(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.controls[id]; !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	delete(f.controls, id)
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeEonServer) handleListControls(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)

	f.mu.Lock()
	defer f.mu.Unlock()
	items := make([]externalEonSdkAPI.BackupPostureControl, 0, len(f.controls))
	for _, c := range f.controls {
		items = append(items, *c)
	}
	writeJSON(w, http.StatusOK, externalEonSdkAPI.ListBackupPostureControlsResponse{
		BackupPostureControls: items,
	})
}

func (f *fakeEonServer) handleListIdps(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)

	f.mu.Lock()
	defer f.mu.Unlock()
	items := make([]externalEonSdkAPI.Idp, 0, len(f.idps))
	for _, idp := range f.idps {
		items = append(items, *idp)
	}
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewListIdpsResponse(items, int32(len(items))))
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (f *fakeEonServer) handleListPermissions(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	items := make([]externalEonSdkAPI.Permission, len(f.permissions))
	copy(items, f.permissions)
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewListPermissionsResponse(items))
}

func (f *fakeEonServer) handleGetResource(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	res, ok := f.resources[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewGetResourceResponse(*res))
}

func (f *fakeEonServer) handleExcludeResource(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	res, ok := f.resources[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	res.BackupStatus = externalEonSdkAPI.EXCLUDED_FROM_BACKUP
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewExcludeFromBackupResponse(true))
}

func (f *fakeEonServer) handleIncludeResource(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	res, ok := f.resources[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	res.BackupStatus = externalEonSdkAPI.PROTECTED
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewCancelExclusionFromBackupResponse(true))
}

func (f *fakeEonServer) handleOverrideDataClasses(w http.ResponseWriter, r *http.Request, id string) {
	var req externalEonSdkAPI.OverrideDataClassificationsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	res, ok := f.resources[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	dataClasses := req.GetDataClasses()
	if dataClasses == nil {
		dataClasses = []string{}
	}
	details := externalEonSdkAPI.NewDataClassesDetails()
	details.SetDataClasses(dataClasses)
	details.SetIsOverridden(true)
	if res.Classifications == nil {
		res.Classifications = externalEonSdkAPI.NewClassifications()
	}
	res.Classifications.SetDataClassesDetails(*details)
	resp := externalEonSdkAPI.NewOverrideDataClassificationsResponse()
	resp.SetDataClasses(dataClasses)
	writeJSON(w, http.StatusOK, resp)
}

func (f *fakeEonServer) handleRemoveDataClassesOverride(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	res, ok := f.resources[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	details := externalEonSdkAPI.NewDataClassesDetails()
	details.SetIsOverridden(false)
	details.SetDataClasses([]string{})
	if res.Classifications == nil {
		res.Classifications = externalEonSdkAPI.NewClassifications()
	}
	res.Classifications.SetDataClassesDetails(*details)
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeEonServer) handleOverrideEnvironment(w http.ResponseWriter, r *http.Request, id string) {
	var req externalEonSdkAPI.OverrideEnvironmentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	res, ok := f.resources[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	environment := req.GetEnvironment()
	details := externalEonSdkAPI.NewEnvironmentDetails()
	details.SetEnvironment(environment)
	details.SetIsOverridden(true)
	if res.Classifications == nil {
		res.Classifications = externalEonSdkAPI.NewClassifications()
	}
	res.Classifications.SetEnvironmentDetails(*details)
	resp := externalEonSdkAPI.NewOverrideEnvironmentResponse()
	resp.SetEnvironment(environment)
	writeJSON(w, http.StatusOK, resp)
}

func (f *fakeEonServer) handleRemoveEnvironmentOverride(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	res, ok := f.resources[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	details := externalEonSdkAPI.NewEnvironmentDetails()
	details.SetIsOverridden(false)
	if res.Classifications == nil {
		res.Classifications = externalEonSdkAPI.NewClassifications()
	}
	res.Classifications.SetEnvironmentDetails(*details)
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeEonServer) handleListResourceSnapshots(w http.ResponseWriter, r *http.Request, id string) {
	_, _ = io.Copy(io.Discard, r.Body)

	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.resources[id]; !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	items := append([]externalEonSdkAPI.Snapshot{}, f.snapshots[id]...)
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewListInventorySnapshotsResponse(items, int32(len(items))))
}

func (f *fakeEonServer) handleGetMetricsConfig(w http.ResponseWriter, accountID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	config, ok := f.metricsConfigs[accountID]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewGetRestoreAccountMetricsConfigResponse(*config))
}

func (f *fakeEonServer) handleEnableMetricsConfig(w http.ResponseWriter, r *http.Request, accountID string) {
	var req externalEonSdkAPI.EnableRestoreAccountMetricsConfigRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	destination := externalEonSdkAPI.NewAccountMetricsDestination()
	if req.HasAws() {
		destination.SetAws(req.GetAws())
	}

	config := externalEonSdkAPI.NewRestoreAccountMetricsConfig(accountID, true, *destination)
	f.mu.Lock()
	f.metricsConfigs[accountID] = config
	f.mu.Unlock()

	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewEnableRestoreAccountMetricsConfigResponse(*config))
}

func (f *fakeEonServer) handleDisableMetricsConfig(w http.ResponseWriter, accountID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.metricsConfigs[accountID]; !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	delete(f.metricsConfigs, accountID)
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeEonServer) handleListS3Buckets(w http.ResponseWriter, accountID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	buckets := f.s3Buckets[accountID]
	if buckets == nil {
		buckets = []externalEonSdkAPI.S3Bucket{}
	}
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewS3Buckets(buckets))
}

func (f *fakeEonServer) handleListAwsInstanceTypes(w http.ResponseWriter, r *http.Request, accountID, region string) {
	if r.URL.Query().Get("subnetId") == "" {
		http.Error(w, `{"message":"subnetId is required"}`, http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	resp, ok := f.awsInstanceTypes[fakeAwsRegionKey(accountID, region)]
	if !ok {
		resp = externalEonSdkAPI.NewListInstanceTypesResponse()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (f *fakeEonServer) handleListAwsSecurityGroups(w http.ResponseWriter, r *http.Request, accountID, region string) {
	_, _ = io.Copy(io.Discard, r.Body)

	f.mu.Lock()
	defer f.mu.Unlock()
	resp, ok := f.awsSecurityGroups[fakeAwsRegionKey(accountID, region)]
	if !ok {
		resp = externalEonSdkAPI.NewRestoreSecurityGroups(region, []externalEonSdkAPI.RestoreSecurityGroupsSecurityGroupsInner{})
	}
	writeJSON(w, http.StatusOK, resp)
}

func (f *fakeEonServer) handleListAwsSubnets(w http.ResponseWriter, accountID, region string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	resp, ok := f.awsSubnets[fakeAwsRegionKey(accountID, region)]
	if !ok {
		resp = externalEonSdkAPI.NewListSubnetsResponseV2([]externalEonSdkAPI.ListSubnetsResponseV2SubnetsInner{})
	}
	writeJSON(w, http.StatusOK, resp)
}

func (f *fakeEonServer) handleListAwsVpcs(w http.ResponseWriter, accountID, region string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	resp, ok := f.awsVpcs[fakeAwsRegionKey(accountID, region)]
	if !ok {
		resp = externalEonSdkAPI.NewListAwsVpcsResponse([]externalEonSdkAPI.ListAwsVpcsResponseVpcsInner{})
	}
	writeJSON(w, http.StatusOK, resp)
}

func (f *fakeEonServer) handleListEncryptionKeys(w http.ResponseWriter, r *http.Request, accountID, region string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.encryptionKeyQueries = append(f.encryptionKeyQueries, r.URL.Query().Get("includeAwsManagedKeys"))
	resp, ok := f.encryptionKeys[fakeAwsRegionKey(accountID, region)]
	if !ok {
		resp = externalEonSdkAPI.NewEncryptionKeys([]externalEonSdkAPI.EncryptionKey{})
	}
	writeJSON(w, http.StatusOK, resp)
}

func (f *fakeEonServer) handleGetSnapshot(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	snap, ok := f.snapshotsByID[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewGetSnapshotResponse(*snap))
}

func (f *fakeEonServer) handleHoldSnapshot(w http.ResponseWriter, r *http.Request, id string) {
	var req externalEonSdkAPI.HoldSnapshotRequest
	_ = json.NewDecoder(r.Body).Decode(&req)

	f.mu.Lock()
	defer f.mu.Unlock()
	snap, ok := f.snapshotsByID[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	snap.SetOnHold(true)
	if req.HasDescription() {
		snap.SetHoldDescription(req.GetDescription())
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{})
}

func (f *fakeEonServer) handleRemoveSnapshotHold(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	snap, ok := f.snapshotsByID[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	snap.SetOnHold(false)
	snap.HoldDescription = nil
	writeJSON(w, http.StatusOK, map[string]interface{}{})
}

func (f *fakeEonServer) handleGetRestoreJob(w http.ResponseWriter, jobID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	job, ok := f.restoreJobs[jobID]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewGetRestoreJobResponse(*job))
}

func (f *fakeEonServer) handleStartRestore(w http.ResponseWriter, r *http.Request, resourceID, snapshotID, action string) {
	_, _ = io.Copy(io.Discard, r.Body)

	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.resources[resourceID]; !ok {
		http.Error(w, `{"message":"resource not found"}`, http.StatusNotFound)
		return
	}
	if _, ok := f.snapshotsByID[snapshotID]; !ok {
		http.Error(w, `{"message":"snapshot not found"}`, http.StatusNotFound)
		return
	}

	switch action {
	case "restore-dynamo-db-table",
		"restore-azure-disk",
		"restore-azure-vm-instance",
		"restore-azure-sql-database",
		"convert-ec2-ebs-snapshot",
		"restore-ec2-ebs-volume",
		"restore-ec2-instance",
		"restore-rds-instance",
		"restore-bucket",
		"restore-files",
		"restore-gcp-vm-instance",
		"restore-gcp-disk",
		"restore-gcp-cloudsql",
		"restore-bigquery-dataset":
		// accepted restore actions for the fake server
	default:
		http.Error(w, fmt.Sprintf(`{"message":"unsupported restore action %s"}`, action), http.StatusNotFound)
		return
	}

	jobID := fmt.Sprintf("job-%d", f.nextID)
	f.nextID++
	details := externalEonSdkAPI.NewJobExecutionDetails(jobID, externalEonSdkAPI.JOB_COMPLETED, time.Now().UTC())
	destination := externalEonSdkAPI.NewDestinationDetails("restore-acct-1", "123456789012", externalEonSdkAPI.AWS, "us-east-1")
	job := externalEonSdkAPI.NewRestoreJob(*details, *destination, externalEonSdkAPI.AWS_DYNAMO_DB_TABLE_RESTORE)
	f.restoreJobs[jobID] = job
	writeJSON(w, http.StatusAccepted, map[string]interface{}{
		"jobId":                 jobID,
		"actionApprovalRequest": nil,
	})
}

func newTestInventoryResource(id string) *externalEonSdkAPI.InventoryResource {
	return externalEonSdkAPI.NewInventoryResource(
		id,
		externalEonSdkAPI.PROTECTED,
		"i-1234567890abcdef0",
		"demo-resource",
		"123456789012",
		*externalEonSdkAPI.NewSnapshotStorage(),
		*externalEonSdkAPI.NewSourceStorage(),
		map[string]string{},
		externalEonSdkAPI.AWS,
		externalEonSdkAPI.AWS_EC2,
		"us-east-1",
	)
}

func newTestIdp(id, name string) *externalEonSdkAPI.Idp {
	return externalEonSdkAPI.NewIdp(id, name)
}

func (f *fakeEonServer) handleGetSourceMetricsConfig(w http.ResponseWriter, accountID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	config, ok := f.sourceMetricsConfigs[accountID]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewGetSourceAccountMetricsConfigResponse(*config))
}

func (f *fakeEonServer) handleEnableSourceMetricsConfig(w http.ResponseWriter, r *http.Request, accountID string) {
	var req externalEonSdkAPI.EnableSourceAccountMetricsConfigRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	destination := externalEonSdkAPI.NewAccountMetricsDestination()
	if req.HasAws() {
		destination.SetAws(req.GetAws())
	}

	config := externalEonSdkAPI.NewSourceAccountMetricsConfig(accountID, true, *destination)
	f.mu.Lock()
	f.sourceMetricsConfigs[accountID] = config
	f.mu.Unlock()

	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewEnableSourceAccountMetricsConfigResponse(*config))
}

func (f *fakeEonServer) handleDisableSourceMetricsConfig(w http.ResponseWriter, accountID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.sourceMetricsConfigs[accountID]; !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	delete(f.sourceMetricsConfigs, accountID)
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeEonServer) handleCreateActionApprovalRule(w http.ResponseWriter, r *http.Request) {
	var req externalEonSdkAPI.CreateActionApprovalRuleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	id := fmt.Sprintf("aar-%d", f.nextID)
	f.nextID++
	requiredApprovals := int32(1)
	if req.HasRequiredApprovals() {
		requiredApprovals = req.GetRequiredApprovals()
	}
	rule := externalEonSdkAPI.NewActionApprovalRule(
		id,
		f.projectID,
		req.GetOperation(),
		requiredApprovals,
		req.GetApprovalWindowHours(),
		req.GetExecutionWindowHours(),
	)
	if req.HasDescription() {
		rule.SetDescription(req.GetDescription())
	}
	if req.HasExemptApiCredentials() {
		rule.SetExemptApiCredentials(req.GetExemptApiCredentials())
	} else {
		rule.SetExemptApiCredentials(false)
	}
	if req.HasApproverIdpId() {
		rule.SetApproverIdpId(req.GetApproverIdpId())
	}
	if req.HasApproverProviderGroupId() {
		rule.SetApproverProviderGroupId(req.GetApproverProviderGroupId())
	}
	if req.HasResourceSelector() {
		rule.SetResourceSelector(req.GetResourceSelector())
	}
	f.actionApprovalRules[id] = rule
	f.mu.Unlock()

	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewCreateActionApprovalRuleResponse(*externalEonSdkAPI.NewNullableActionApprovalRule(rule)))
}

func (f *fakeEonServer) handleGetActionApprovalRule(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rule, ok := f.actionApprovalRules[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewGetActionApprovalRuleResponse(*externalEonSdkAPI.NewNullableActionApprovalRule(rule)))
}

func (f *fakeEonServer) handleUpdateActionApprovalRule(w http.ResponseWriter, r *http.Request, id string) {
	var req externalEonSdkAPI.UpdateActionApprovalRuleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	rule, ok := f.actionApprovalRules[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}

	if req.HasRequiredApprovals() {
		rule.SetRequiredApprovals(req.GetRequiredApprovals())
	}
	if req.HasApprovalWindowHours() {
		rule.SetApprovalWindowHours(req.GetApprovalWindowHours())
	}
	if req.HasExecutionWindowHours() {
		rule.SetExecutionWindowHours(req.GetExecutionWindowHours())
	}
	if req.HasDescription() {
		rule.SetDescription(req.GetDescription())
	}
	if req.HasExemptApiCredentials() {
		rule.SetExemptApiCredentials(req.GetExemptApiCredentials())
	}
	if req.HasApproverIdpId() {
		if idp := req.ApproverIdpId.Get(); idp != nil {
			rule.SetApproverIdpId(*idp)
		} else {
			rule.SetApproverIdpIdNil()
		}
	}
	if req.HasApproverProviderGroupId() {
		if group := req.ApproverProviderGroupId.Get(); group != nil {
			rule.SetApproverProviderGroupId(*group)
		} else {
			rule.SetApproverProviderGroupIdNil()
		}
	}
	if req.HasResourceSelector() {
		if selector := req.ResourceSelector.Get(); selector != nil {
			rule.SetResourceSelector(*selector)
		} else {
			rule.SetResourceSelectorNil()
		}
	}

	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewUpdateActionApprovalRuleResponse(*externalEonSdkAPI.NewNullableActionApprovalRule(rule)))
}

func (f *fakeEonServer) handleDeleteActionApprovalRule(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.actionApprovalRules[id]; !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	delete(f.actionApprovalRules, id)
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeEonServer) handleListActionApprovalRules(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	rules := make([]externalEonSdkAPI.ActionApprovalRule, 0, len(f.actionApprovalRules))
	for _, rule := range f.actionApprovalRules {
		rules = append(rules, *rule)
	}
	resp := externalEonSdkAPI.NewListActionApprovalRulesResponse(rules, int32(len(rules)))
	writeJSON(w, http.StatusOK, resp)
}

// fakeFindingExclusionUpdatedAt is fixed so the state Terraform imports matches the state it applied.
var fakeFindingExclusionUpdatedAt = time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)

func (f *fakeEonServer) handleCreateFindingExclusion(w http.ResponseWriter, r *http.Request) {
	var req externalEonSdkAPI.CreateFindingExclusionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.GetScope() == externalEonSdkAPI.FINDING_EXCLUSION_SCOPE_RESOURCE && !req.HasProviderResourceId() {
		http.Error(w, `{"message":"providerResourceId is required for RESOURCE scope"}`, http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	id := fmt.Sprintf("fe-%d", f.nextID)
	f.nextID++
	exclusion := externalEonSdkAPI.NewFindingExclusion(
		id,
		req.GetScope(),
		req.GetValue(),
		req.GetType(),
		req.GetDetector(),
		fakeFindingExclusionUpdatedAt,
	)
	if req.HasProviderResourceId() {
		exclusion.SetProviderResourceId(req.GetProviderResourceId())
	}
	f.findingExclusions[id] = exclusion
	f.mu.Unlock()

	writeJSON(w, http.StatusCreated, externalEonSdkAPI.NewCreateFindingExclusionResponse(*externalEonSdkAPI.NewNullableFindingExclusion(exclusion)))
}

func (f *fakeEonServer) handleGetFindingExclusion(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	exclusion, ok := f.findingExclusions[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewGetFindingExclusionResponse(*externalEonSdkAPI.NewNullableFindingExclusion(exclusion)))
}

func (f *fakeEonServer) handleUpdateFindingExclusion(w http.ResponseWriter, r *http.Request, id string) {
	var req externalEonSdkAPI.UpdateFindingExclusionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.GetScope() == externalEonSdkAPI.FINDING_EXCLUSION_SCOPE_RESOURCE && !req.HasProviderResourceId() {
		http.Error(w, `{"message":"providerResourceId is required for RESOURCE scope"}`, http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	exclusion, ok := f.findingExclusions[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}

	exclusion.SetScope(req.GetScope())
	exclusion.SetValue(req.GetValue())
	exclusion.SetType(req.GetType())
	exclusion.SetDetector(req.GetDetector())
	if req.HasProviderResourceId() {
		exclusion.SetProviderResourceId(req.GetProviderResourceId())
	} else {
		exclusion.ProviderResourceId = nil
	}
	exclusion.SetUpdatedAt(fakeFindingExclusionUpdatedAt.Add(time.Hour))

	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewUpdateFindingExclusionResponse(*externalEonSdkAPI.NewNullableFindingExclusion(exclusion)))
}

func (f *fakeEonServer) handleDeleteFindingExclusion(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.findingExclusions[id]; !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	delete(f.findingExclusions, id)
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeEonServer) handleListFindingExclusions(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)

	f.mu.Lock()
	defer f.mu.Unlock()
	items := make([]externalEonSdkAPI.FindingExclusion, 0, len(f.findingExclusions))
	for _, exclusion := range f.findingExclusions {
		items = append(items, *exclusion)
	}
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewListFindingExclusionsResponse(items, int32(len(items))))
}

// scrubNotificationPolicyDestination returns what the API gives back for a destination: everything except
// credentials. It also reports the first credential the API requires but the request left out.
func scrubNotificationPolicyDestination(dest *externalEonSdkAPI.NotificationPolicyDestination) (*externalEonSdkAPI.NotificationPolicyDestination, string) {
	out := externalEonSdkAPI.NewNotificationPolicyDestination(dest.GetType())
	switch dest.GetType() {
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SLACK:
		slack := dest.GetSlack()
		if slack.GetToken() == "" {
			return nil, "slack.token is required"
		}
		out.SetSlack(*externalEonSdkAPI.NewNotificationPolicyDestinationSlack(slack.GetChannel()))
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_EMAIL:
		email := dest.GetEmail()
		out.SetEmail(*externalEonSdkAPI.NewNotificationPolicyDestinationEmail(email.GetEmails()))
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SNS:
		sns := dest.GetSns()
		out.SetSns(*externalEonSdkAPI.NewNotificationPolicyDestinationSns(sns.GetTopicArn()))
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SPLUNK:
		splunk := dest.GetSplunk()
		if splunk.GetToken() == "" {
			return nil, "splunk.token is required"
		}
		out.SetSplunk(*externalEonSdkAPI.NewNotificationPolicyDestinationSplunk(splunk.GetUrl()))
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_WEBHOOK:
		webhook := dest.GetWebhook()
		scrubbed := externalEonSdkAPI.NewNotificationPolicyDestinationWebhook(webhook.GetUrl())
		var headers []externalEonSdkAPI.NotificationPolicyWebhookHeader
		for _, h := range webhook.GetHeaders() {
			if h.GetValue() == "" {
				return nil, "webhook header " + h.GetName() + " requires a value"
			}
			headers = append(headers, *externalEonSdkAPI.NewNotificationPolicyWebhookHeader(h.GetName()))
		}
		if len(headers) > 0 {
			scrubbed.SetHeaders(headers)
		}
		out.SetWebhook(*scrubbed)
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SERVICE_NOW:
		serviceNow := dest.GetServiceNow()
		scrubbed := externalEonSdkAPI.NewNotificationPolicyDestinationServiceNow(serviceNow.GetInstanceUrl())
		switch serviceNow.GetAuthMethod() {
		case externalEonSdkAPI.NOTIFICATION_POLICY_SERVICE_NOW_AUTH_METHOD_BASIC:
			if !serviceNow.HasBasic() {
				return nil, "serviceNow.basic is required"
			}
		case externalEonSdkAPI.NOTIFICATION_POLICY_SERVICE_NOW_AUTH_METHOD_OAUTH_CLIENT_CREDENTIALS:
			if !serviceNow.HasOauthClientCredentials() {
				return nil, "serviceNow.oauthClientCredentials is required"
			}
		}
		scrubbed.SetAuthMethod(serviceNow.GetAuthMethod())
		out.SetServiceNow(*scrubbed)
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_DATADOG:
		datadog := dest.GetDatadog()
		if datadog.GetApiKey() == "" {
			return nil, "datadog.apiKey is required"
		}
		out.SetDatadog(*externalEonSdkAPI.NewNotificationPolicyDestinationDatadog(datadog.GetSite()))
	}
	return out, ""
}

func (f *fakeEonServer) handleCreateNotificationPolicy(w http.ResponseWriter, r *http.Request) {
	var req externalEonSdkAPI.CreateNotificationPolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	destination := req.GetDestination()
	scrubbed, problem := scrubNotificationPolicyDestination(&destination)
	if problem != "" {
		http.Error(w, fmt.Sprintf(`{"message":%q}`, problem), http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	id := fmt.Sprintf("np-%d", f.nextID)
	f.nextID++
	policy := externalEonSdkAPI.NewNotificationPolicy(id, req.GetName(), req.GetEnabled(), *externalEonSdkAPI.NewNullableNotificationPolicyDestination(scrubbed), req.GetEvents())
	f.notificationPolicies[id] = policy
	f.notifPolicyDests[id] = &destination
	f.mu.Unlock()

	writeJSON(w, http.StatusCreated, externalEonSdkAPI.NewCreateNotificationPolicyResponse(*externalEonSdkAPI.NewNullableNotificationPolicy(policy)))
}

func (f *fakeEonServer) handleGetNotificationPolicy(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	policy, ok := f.notificationPolicies[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewGetNotificationPolicyResponse(*externalEonSdkAPI.NewNullableNotificationPolicy(policy)))
}

func (f *fakeEonServer) handleUpdateNotificationPolicy(w http.ResponseWriter, r *http.Request, id string) {
	var req externalEonSdkAPI.UpdateNotificationPolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	destination := req.GetDestination()
	scrubbed, problem := scrubNotificationPolicyDestination(&destination)
	if problem != "" {
		http.Error(w, fmt.Sprintf(`{"message":%q}`, problem), http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	policy, ok := f.notificationPolicies[id]
	if !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}

	policy.SetName(req.GetName())
	policy.SetEnabled(req.GetEnabled())
	policy.SetDestination(*scrubbed)
	policy.SetEvents(req.GetEvents())
	f.notifPolicyDests[id] = &destination

	resp := externalEonSdkAPI.NewUpdateNotificationPolicyResponse()
	resp.SetNotificationPolicy(*policy)
	writeJSON(w, http.StatusOK, resp)
}

func (f *fakeEonServer) handleDeleteNotificationPolicy(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.notificationPolicies[id]; !ok {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	delete(f.notificationPolicies, id)
	delete(f.notifPolicyDests, id)
	writeJSON(w, http.StatusOK, externalEonSdkAPI.NewDeleteNotificationPolicyResponse())
}

func (f *fakeEonServer) handleListNotificationPolicies(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)

	f.mu.Lock()
	defer f.mu.Unlock()
	items := make([]externalEonSdkAPI.NotificationPolicy, 0, len(f.notificationPolicies))
	for _, policy := range f.notificationPolicies {
		items = append(items, *policy)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Id < items[j].Id })
	resp := externalEonSdkAPI.NewListNotificationPoliciesResponse(items)
	resp.SetTotalCount(int32(len(items)))
	writeJSON(w, http.StatusOK, resp)
}

// MutateBackupPolicy edits a stored policy behind Terraform's back so tests can exercise drift.
func (f *fakeEonServer) MutateBackupPolicy(id string, mutate func(policy *externalEonSdkAPI.BackupPolicy)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if policy, ok := f.backupPolicies[id]; ok {
		mutate(policy)
	}
}

func (f *fakeEonServer) handleCreateBackupPolicy(w http.ResponseWriter, r *http.Request) {
	var req externalEonSdkAPI.CreateBackupPolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	id := fmt.Sprintf("bp-%d", f.nextID)
	f.nextID++
	tags, err := fakeResolveTags(req.GetLabels(), req.Tags, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	policy := externalEonSdkAPI.NewBackupPolicy(id, req.GetName(), req.GetEnabled(), req.ResourceSelector, req.BackupPlan)
	fakeSetPolicyTags(policy, tags)
	f.backupPolicies[id] = policy
	writeJSON(w, http.StatusOK, map[string]interface{}{"backupPolicy": policy})
}

func (f *fakeEonServer) handleGetBackupPolicy(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	policy, ok := f.backupPolicies[id]
	if !ok {
		http.Error(w, "{\"message\":\"not found\"}", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"backupPolicy": policy})
}

func (f *fakeEonServer) handleUpdateBackupPolicy(w http.ResponseWriter, r *http.Request, id string) {
	var req externalEonSdkAPI.UpdateBackupPolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	policy, ok := f.backupPolicies[id]
	if !ok {
		http.Error(w, "{\"message\":\"not found\"}", http.StatusNotFound)
		return
	}
	// A strict PUT: omitting both tags and labels clears the tags.
	tags, err := fakeResolveTags(req.GetLabels(), req.Tags, policy.GetTags())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	policy.Name = req.GetName()
	policy.Enabled = req.GetEnabled()
	policy.ResourceSelector = req.ResourceSelector
	policy.BackupPlan = req.BackupPlan
	fakeSetPolicyTags(policy, tags)
	writeJSON(w, http.StatusOK, map[string]interface{}{"backupPolicy": policy})
}

func (f *fakeEonServer) handleDeleteBackupPolicy(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.backupPolicies[id]; !ok {
		http.Error(w, "{\"message\":\"not found\"}", http.StatusNotFound)
		return
	}
	delete(f.backupPolicies, id)
	w.WriteHeader(http.StatusNoContent)
}
