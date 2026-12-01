package client

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	externalEonSdkAPI "github.com/eon-io/eon-sdk-go"
)

// MockEonClient implements the EonClient interface with mock data
type MockEonClient struct {
	// Mutex for thread safety
	mu sync.RWMutex

	// Storage for mock data
	BackupPolicies        map[string]*externalEonSdkAPI.BackupPolicy
	BackupPostureControls map[string]*externalEonSdkAPI.BackupPostureControl
	IdpGroups             map[string]*externalEonSdkAPI.IdpGroup
	Idps                  map[string]*externalEonSdkAPI.Idp
	Roles                 map[string]*externalEonSdkAPI.Role
	Permissions           []externalEonSdkAPI.Permission
	ResourceExclusions    map[string]bool
	DataClassesOverrides  map[string][]string
	EnvironmentOverrides  map[string]string
	InventoryResources    map[string]*externalEonSdkAPI.InventoryResource
	ResourceSnapshots     map[string][]externalEonSdkAPI.Snapshot
	FindingExclusions     map[string]*externalEonSdkAPI.FindingExclusion
	NotificationPolicies  map[string]*externalEonSdkAPI.NotificationPolicy
	S3Buckets             map[string][]externalEonSdkAPI.S3Bucket
	AwsInstanceTypes      map[string]*externalEonSdkAPI.ListInstanceTypesResponse
	AwsSecurityGroups     map[string]*externalEonSdkAPI.RestoreSecurityGroups
	AwsSubnets            map[string]*externalEonSdkAPI.ListSubnetsResponseV2
	AwsVpcs               map[string]*externalEonSdkAPI.ListAwsVpcsResponse
	EncryptionKeys        map[string]*externalEonSdkAPI.EncryptionKeys

	// Behavior controls
	ShouldFailCreate bool
	ShouldFailRead   bool
	ShouldFailUpdate bool
	ShouldFailDelete bool
	ShouldFailList   bool
	// IDP group behavior (when set, IDP group methods return error)
	ShouldFailIdpGroupList   bool
	ShouldFailIdpGroupCreate bool
	ShouldFailIdpGroupRead   bool
	ShouldFailIdpGroupUpdate bool
	ShouldFailIdpGroupDelete bool
	// Backup posture control behavior
	ShouldFailBackupPostureControlCreate bool
	ShouldFailBackupPostureControlRead   bool
	ShouldFailBackupPostureControlUpdate bool
	ShouldFailBackupPostureControlDelete bool
	ShouldFailBackupPostureControlList   bool
	// IdP list behavior
	ShouldFailIdpList bool
	// Permissions / resource override behavior
	ShouldFailPermissionsList           bool
	ShouldFailExcludeResource           bool
	ShouldFailCancelResourceExclusion   bool
	ShouldFailOverrideDataClasses       bool
	ShouldFailRemoveDataClassesOverride bool
	ShouldFailOverrideEnvironment       bool
	ShouldFailRemoveEnvironmentOverride bool
	ShouldFailListResourceSnapshots     bool
	ShouldFailGetResource               bool
	ShouldFailListS3Buckets             bool
	ShouldFailListAwsInstanceTypes      bool
	ShouldFailListAwsSecurityGroups     bool
	ShouldFailListAwsSubnets            bool
	ShouldFailListAwsVpcs               bool
	ShouldFailListEncryptionKeys        bool
	// Finding exclusion behavior
	ShouldFailFindingExclusionCreate bool
	ShouldFailFindingExclusionRead   bool
	ShouldFailFindingExclusionUpdate bool
	ShouldFailFindingExclusionDelete bool
	ShouldFailFindingExclusionList   bool
	// Notification policy behavior
	ShouldFailNotificationPolicyCreate bool
	ShouldFailNotificationPolicyRead   bool
	ShouldFailNotificationPolicyUpdate bool
	ShouldFailNotificationPolicyDelete bool
	ShouldFailNotificationPolicyList   bool

	// Call tracking
	CreateCalls                     int
	ReadCalls                       int
	UpdateCalls                     int
	DeleteCalls                     int
	ListCalls                       int
	IdpGroupListCalls               int
	IdpGroupCreateCalls             int
	IdpGroupReadCalls               int
	IdpGroupUpdateCalls             int
	IdpGroupDeleteCalls             int
	BackupPostureControlCreateCalls int
	BackupPostureControlReadCalls   int
	BackupPostureControlUpdateCalls int
	BackupPostureControlDeleteCalls int
	BackupPostureControlListCalls   int
	IdpListCalls                    int
	PermissionsListCalls            int
	ExcludeResourceCalls            int
	CancelResourceExclusionCalls    int
	OverrideDataClassesCalls        int
	RemoveDataClassesOverrideCalls  int
	OverrideEnvironmentCalls        int
	RemoveEnvironmentOverrideCalls  int
	ListResourceSnapshotsCalls      int
	GetResourceCalls                int
	ListS3BucketsCalls              int
	ListAwsInstanceTypesCalls       int
	ListAwsSecurityGroupsCalls      int
	ListAwsSubnetsCalls             int
	ListAwsVpcsCalls                int
	ListEncryptionKeysCalls         int
	FindingExclusionCreateCalls     int
	FindingExclusionReadCalls       int
	FindingExclusionUpdateCalls     int
	FindingExclusionDeleteCalls     int
	FindingExclusionListCalls       int
	NotificationPolicyCreateCalls   int
	NotificationPolicyReadCalls     int
	NotificationPolicyUpdateCalls   int
	NotificationPolicyDeleteCalls   int
	NotificationPolicyListCalls     int

	// Mock configuration
	ProjectID string
}

// NewMockEonClient creates a new mock client with default behavior
func NewMockEonClient() *MockEonClient {
	return &MockEonClient{
		BackupPolicies:        make(map[string]*externalEonSdkAPI.BackupPolicy),
		BackupPostureControls: make(map[string]*externalEonSdkAPI.BackupPostureControl),
		IdpGroups:             make(map[string]*externalEonSdkAPI.IdpGroup),
		Idps:                  make(map[string]*externalEonSdkAPI.Idp),
		Roles:                 make(map[string]*externalEonSdkAPI.Role),
		Permissions:           []externalEonSdkAPI.Permission{},
		ResourceExclusions:    make(map[string]bool),
		DataClassesOverrides:  make(map[string][]string),
		EnvironmentOverrides:  make(map[string]string),
		InventoryResources:    make(map[string]*externalEonSdkAPI.InventoryResource),
		ResourceSnapshots:     make(map[string][]externalEonSdkAPI.Snapshot),
		FindingExclusions:     make(map[string]*externalEonSdkAPI.FindingExclusion),
		NotificationPolicies:  make(map[string]*externalEonSdkAPI.NotificationPolicy),
		S3Buckets:             make(map[string][]externalEonSdkAPI.S3Bucket),
		AwsInstanceTypes:      make(map[string]*externalEonSdkAPI.ListInstanceTypesResponse),
		AwsSecurityGroups:     make(map[string]*externalEonSdkAPI.RestoreSecurityGroups),
		AwsSubnets:            make(map[string]*externalEonSdkAPI.ListSubnetsResponseV2),
		AwsVpcs:               make(map[string]*externalEonSdkAPI.ListAwsVpcsResponse),
		EncryptionKeys:        make(map[string]*externalEonSdkAPI.EncryptionKeys),
		ProjectID:             "mock-project-id",
	}
}

// CreateBackupPolicy mocks creating a backup policy
func (m *MockEonClient) CreateBackupPolicy(ctx context.Context, req externalEonSdkAPI.CreateBackupPolicyRequest) (*externalEonSdkAPI.BackupPolicy, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.CreateCalls++

	if m.ShouldFailCreate {
		return nil, fmt.Errorf("mock create error")
	}

	// Generate mock ID
	id := fmt.Sprintf("mock-policy-%d", m.CreateCalls)

	// Create mock policy with only the fields that exist in the actual EON SDK
	policy := &externalEonSdkAPI.BackupPolicy{
		Id:      id,
		Name:    req.Name,
		Enabled: req.GetEnabled(),
	}

	// Store in mock storage
	m.BackupPolicies[id] = policy

	return policy, nil
}

// ReadBackupPolicy mocks reading a backup policy
func (m *MockEonClient) ReadBackupPolicy(ctx context.Context, id string) (*externalEonSdkAPI.BackupPolicy, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.ReadCalls++

	if m.ShouldFailRead {
		return nil, fmt.Errorf("mock read error")
	}

	policy, exists := m.BackupPolicies[id]
	if !exists {
		return nil, fmt.Errorf("backup policy not found: %s", id)
	}

	return policy, nil
}

// UpdateBackupPolicy mocks updating a backup policy
func (m *MockEonClient) UpdateBackupPolicy(ctx context.Context, id string, req externalEonSdkAPI.UpdateBackupPolicyRequest) (*externalEonSdkAPI.BackupPolicy, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.UpdateCalls++

	if m.ShouldFailUpdate {
		return nil, fmt.Errorf("mock update error")
	}

	policy, exists := m.BackupPolicies[id]
	if !exists {
		return nil, fmt.Errorf("backup policy not found: %s", id)
	}

	// Update the policy with the correct field access
	policy.Name = req.Name
	if req.Enabled != nil {
		policy.Enabled = *req.Enabled
	}

	// Store updated policy
	m.BackupPolicies[id] = policy

	return policy, nil
}

// DeleteBackupPolicy mocks deleting a backup policy
func (m *MockEonClient) DeleteBackupPolicy(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.DeleteCalls++

	if m.ShouldFailDelete {
		return fmt.Errorf("mock delete error")
	}

	_, exists := m.BackupPolicies[id]
	if !exists {
		return fmt.Errorf("backup policy not found: %s", id)
	}

	delete(m.BackupPolicies, id)
	return nil
}

// ListBackupPolicies mocks listing backup policies
func (m *MockEonClient) ListBackupPolicies(ctx context.Context) ([]externalEonSdkAPI.BackupPolicy, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.ListCalls++

	if m.ShouldFailList {
		return nil, fmt.Errorf("mock list error")
	}

	policies := make([]externalEonSdkAPI.BackupPolicy, 0)
	for _, policy := range m.BackupPolicies {
		policies = append(policies, *policy)
	}

	// Sort policies by ID for consistent ordering
	sort.Slice(policies, func(i, j int) bool {
		return policies[i].Id < policies[j].Id
	})

	return policies, nil
}

// GetBackupPolicy mocks getting a backup policy (alias for ReadBackupPolicy)
func (m *MockEonClient) GetBackupPolicy(ctx context.Context, id string) (*externalEonSdkAPI.BackupPolicy, error) {
	return m.ReadBackupPolicy(ctx, id)
}

// Reset clears all mock data and resets counters
func (m *MockEonClient) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.BackupPolicies = make(map[string]*externalEonSdkAPI.BackupPolicy)
	m.BackupPostureControls = make(map[string]*externalEonSdkAPI.BackupPostureControl)
	m.IdpGroups = make(map[string]*externalEonSdkAPI.IdpGroup)
	m.Idps = make(map[string]*externalEonSdkAPI.Idp)
	m.Roles = make(map[string]*externalEonSdkAPI.Role)
	m.Permissions = []externalEonSdkAPI.Permission{}
	m.ResourceExclusions = make(map[string]bool)
	m.DataClassesOverrides = make(map[string][]string)
	m.EnvironmentOverrides = make(map[string]string)
	m.InventoryResources = make(map[string]*externalEonSdkAPI.InventoryResource)
	m.ResourceSnapshots = make(map[string][]externalEonSdkAPI.Snapshot)
	m.FindingExclusions = make(map[string]*externalEonSdkAPI.FindingExclusion)
	m.NotificationPolicies = make(map[string]*externalEonSdkAPI.NotificationPolicy)
	m.CreateCalls = 0
	m.ReadCalls = 0
	m.UpdateCalls = 0
	m.DeleteCalls = 0
	m.ListCalls = 0
	m.IdpGroupListCalls = 0
	m.IdpGroupCreateCalls = 0
	m.IdpGroupReadCalls = 0
	m.IdpGroupUpdateCalls = 0
	m.IdpGroupDeleteCalls = 0
	m.BackupPostureControlCreateCalls = 0
	m.BackupPostureControlReadCalls = 0
	m.BackupPostureControlUpdateCalls = 0
	m.BackupPostureControlDeleteCalls = 0
	m.BackupPostureControlListCalls = 0
	m.IdpListCalls = 0
	m.PermissionsListCalls = 0
	m.ExcludeResourceCalls = 0
	m.CancelResourceExclusionCalls = 0
	m.OverrideDataClassesCalls = 0
	m.RemoveDataClassesOverrideCalls = 0
	m.OverrideEnvironmentCalls = 0
	m.RemoveEnvironmentOverrideCalls = 0
	m.ListResourceSnapshotsCalls = 0
	m.GetResourceCalls = 0
	m.FindingExclusionCreateCalls = 0
	m.FindingExclusionReadCalls = 0
	m.FindingExclusionUpdateCalls = 0
	m.FindingExclusionDeleteCalls = 0
	m.FindingExclusionListCalls = 0
	m.NotificationPolicyCreateCalls = 0
	m.NotificationPolicyReadCalls = 0
	m.NotificationPolicyUpdateCalls = 0
	m.NotificationPolicyDeleteCalls = 0
	m.NotificationPolicyListCalls = 0
	m.ShouldFailCreate = false
	m.ShouldFailRead = false
	m.ShouldFailUpdate = false
	m.ShouldFailDelete = false
	m.ShouldFailList = false
	m.ShouldFailIdpGroupList = false
	m.ShouldFailIdpGroupCreate = false
	m.ShouldFailIdpGroupRead = false
	m.ShouldFailIdpGroupUpdate = false
	m.ShouldFailIdpGroupDelete = false
	m.ShouldFailBackupPostureControlCreate = false
	m.ShouldFailBackupPostureControlRead = false
	m.ShouldFailBackupPostureControlUpdate = false
	m.ShouldFailBackupPostureControlDelete = false
	m.ShouldFailBackupPostureControlList = false
	m.ShouldFailIdpList = false
	m.ShouldFailPermissionsList = false
	m.ShouldFailExcludeResource = false
	m.ShouldFailCancelResourceExclusion = false
	m.ShouldFailOverrideDataClasses = false
	m.ShouldFailRemoveDataClassesOverride = false
	m.ShouldFailOverrideEnvironment = false
	m.ShouldFailRemoveEnvironmentOverride = false
	m.ShouldFailListResourceSnapshots = false
	m.ShouldFailGetResource = false
	m.ShouldFailFindingExclusionCreate = false
	m.ShouldFailFindingExclusionRead = false
	m.ShouldFailFindingExclusionUpdate = false
	m.ShouldFailFindingExclusionDelete = false
	m.ShouldFailFindingExclusionList = false
	m.ShouldFailNotificationPolicyCreate = false
	m.ShouldFailNotificationPolicyRead = false
	m.ShouldFailNotificationPolicyUpdate = false
	m.ShouldFailNotificationPolicyDelete = false
	m.ShouldFailNotificationPolicyList = false
}

// AddMockPolicy adds a pre-defined mock policy for testing
func (m *MockEonClient) AddMockPolicy(policy *externalEonSdkAPI.BackupPolicy) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.BackupPolicies[policy.Id] = policy
}

// GetMockPolicy retrieves a mock policy for testing
func (m *MockEonClient) GetMockPolicy(id string) (*externalEonSdkAPI.BackupPolicy, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	policy, exists := m.BackupPolicies[id]
	return policy, exists
}

// ListIdpGroups mocks listing IDP groups
func (m *MockEonClient) ListIdpGroups(ctx context.Context) ([]externalEonSdkAPI.IdpGroup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.IdpGroupListCalls++

	if m.ShouldFailIdpGroupList {
		return nil, fmt.Errorf("mock idp group list error")
	}

	groups := make([]externalEonSdkAPI.IdpGroup, 0, len(m.IdpGroups))
	for _, g := range m.IdpGroups {
		groups = append(groups, *g)
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Id < groups[j].Id })
	return groups, nil
}

// GetIdpGroup mocks getting an IDP group by ID
func (m *MockEonClient) GetIdpGroup(ctx context.Context, groupId string) (*externalEonSdkAPI.IdpGroup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.IdpGroupReadCalls++

	if m.ShouldFailIdpGroupRead {
		return nil, fmt.Errorf("mock idp group read error")
	}

	g, exists := m.IdpGroups[groupId]
	if !exists {
		return nil, fmt.Errorf("idp group not found: %s", groupId)
	}
	return g, nil
}

// CreateIdpGroup mocks creating an IDP group
func (m *MockEonClient) CreateIdpGroup(ctx context.Context, req externalEonSdkAPI.CreateIdpGroupRequest) (*externalEonSdkAPI.IdpGroup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.IdpGroupCreateCalls++

	if m.ShouldFailIdpGroupCreate {
		return nil, fmt.Errorf("mock idp group create error")
	}

	id := fmt.Sprintf("mock-idp-group-%d", m.IdpGroupCreateCalls)
	group := &externalEonSdkAPI.IdpGroup{
		Id:              id,
		IdpId:           req.GetIdpId(),
		ProviderGroupId: req.GetProviderGroupId(),
		RoleIds:         req.GetRoleIds(),
	}
	m.IdpGroups[id] = group
	return group, nil
}

// UpdateIdpGroup mocks updating an IDP group's role assignments
func (m *MockEonClient) UpdateIdpGroup(ctx context.Context, groupId string, req externalEonSdkAPI.UpdateIdpGroupRequest) (*externalEonSdkAPI.IdpGroup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.IdpGroupUpdateCalls++

	if m.ShouldFailIdpGroupUpdate {
		return nil, fmt.Errorf("mock idp group update error")
	}

	g, exists := m.IdpGroups[groupId]
	if !exists {
		return nil, fmt.Errorf("idp group not found: %s", groupId)
	}
	g.RoleIds = req.GetRoleIds()
	m.IdpGroups[groupId] = g
	return g, nil
}

// DeleteIdpGroup mocks deleting an IDP group
func (m *MockEonClient) DeleteIdpGroup(ctx context.Context, groupId string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.IdpGroupDeleteCalls++

	if m.ShouldFailIdpGroupDelete {
		return fmt.Errorf("mock idp group delete error")
	}

	_, exists := m.IdpGroups[groupId]
	if !exists {
		return fmt.Errorf("idp group not found: %s", groupId)
	}
	delete(m.IdpGroups, groupId)
	return nil
}

// AddMockIdpGroup adds a pre-defined mock IDP group for testing
func (m *MockEonClient) AddMockIdpGroup(group *externalEonSdkAPI.IdpGroup) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.IdpGroups[group.Id] = group
}

// ListRoles mocks listing roles
func (m *MockEonClient) ListRoles(ctx context.Context) ([]externalEonSdkAPI.Role, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	roles := make([]externalEonSdkAPI.Role, 0, len(m.Roles))
	for _, r := range m.Roles {
		roles = append(roles, *r)
	}
	sort.Slice(roles, func(i, j int) bool { return roles[i].Id < roles[j].Id })
	return roles, nil
}

// GetRole mocks getting a role by ID
func (m *MockEonClient) GetRole(ctx context.Context, roleId string) (*externalEonSdkAPI.Role, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, exists := m.Roles[roleId]
	if !exists {
		return nil, fmt.Errorf("role not found: %s", roleId)
	}
	return r, nil
}

// CreateRole mocks creating a role
func (m *MockEonClient) CreateRole(ctx context.Context, req externalEonSdkAPI.CreateRoleRequest) (*externalEonSdkAPI.Role, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	id := fmt.Sprintf("mock-role-%d", len(m.Roles)+1)
	role := &externalEonSdkAPI.Role{
		Id:               id,
		Name:             req.GetName(),
		IsBuiltInRole:    false,
		PermissionGrants: permissionGrantInputToGrant(req.GetPermissionGrants()),
	}
	if req.AccessConditions != nil {
		role.AccessConditions = req.AccessConditions
	}
	if req.HasRestoreDestinationLimits() {
		rdl := req.GetRestoreDestinationLimits()
		role.RestoreDestinationLimits = *externalEonSdkAPI.NewNullableRestoreDestinationLimits(&rdl)
	}
	m.Roles[id] = role
	return role, nil
}

func permissionGrantInputToGrant(in []externalEonSdkAPI.PermissionGrantInput) []externalEonSdkAPI.PermissionGrant {
	out := make([]externalEonSdkAPI.PermissionGrant, 0, len(in))
	for _, p := range in {
		g := externalEonSdkAPI.PermissionGrant{Permission: p.Permission, AccessConditionId: p.AccessConditionId}
		out = append(out, g)
	}
	return out
}

// UpdateRole mocks updating a role
func (m *MockEonClient) UpdateRole(ctx context.Context, roleId string, req externalEonSdkAPI.UpdateRoleRequest) (*externalEonSdkAPI.Role, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, exists := m.Roles[roleId]
	if !exists {
		return nil, fmt.Errorf("role not found: %s", roleId)
	}
	r.Name = req.GetName()
	r.PermissionGrants = permissionGrantInputToGrant(req.GetPermissionGrants())
	r.AccessConditions = req.AccessConditions
	if req.HasRestoreDestinationLimits() {
		rdl := req.GetRestoreDestinationLimits()
		r.RestoreDestinationLimits = *externalEonSdkAPI.NewNullableRestoreDestinationLimits(&rdl)
	} else {
		r.RestoreDestinationLimits.Unset()
	}
	m.Roles[roleId] = r
	return r, nil
}

// DeleteRole mocks deleting a role
func (m *MockEonClient) DeleteRole(ctx context.Context, roleId string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	_, exists := m.Roles[roleId]
	if !exists {
		return fmt.Errorf("role not found: %s", roleId)
	}
	delete(m.Roles, roleId)
	return nil
}

// ExcludeVolumeFromBackup mocks excluding a volume from backup
func (m *MockEonClient) ExcludeVolumeFromBackup(ctx context.Context, resourceId, volumeId string) error {
	return nil
}

// CancelVolumeBackupExclusion mocks cancelling a volume backup exclusion
func (m *MockEonClient) CancelVolumeBackupExclusion(ctx context.Context, resourceId, volumeId string) error {
	return nil
}

// CreateBackupPostureControl mocks creating a backup posture control.
func (m *MockEonClient) CreateBackupPostureControl(ctx context.Context, req externalEonSdkAPI.CreateBackupPostureControlRequest) (*externalEonSdkAPI.BackupPostureControl, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.BackupPostureControlCreateCalls++
	if m.ShouldFailBackupPostureControlCreate {
		return nil, fmt.Errorf("mock create backup posture control error")
	}

	id := fmt.Sprintf("mock-bpc-%d", m.BackupPostureControlCreateCalls)
	control := &externalEonSdkAPI.BackupPostureControl{
		Id:               id,
		Name:             req.GetName(),
		Severity:         req.GetSeverity(),
		ResourceSelector: req.ResourceSelector,
		Rules:            req.Rules,
	}
	m.BackupPostureControls[id] = control
	return control, nil
}

// GetBackupPostureControl mocks getting a backup posture control.
func (m *MockEonClient) GetBackupPostureControl(ctx context.Context, controlId string) (*externalEonSdkAPI.BackupPostureControl, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.BackupPostureControlReadCalls++
	if m.ShouldFailBackupPostureControlRead {
		return nil, fmt.Errorf("mock read backup posture control error")
	}
	c, exists := m.BackupPostureControls[controlId]
	if !exists {
		return nil, fmt.Errorf("backup posture control not found: %s", controlId)
	}
	return c, nil
}

// UpdateBackupPostureControl mocks updating a backup posture control.
func (m *MockEonClient) UpdateBackupPostureControl(ctx context.Context, controlId string, req externalEonSdkAPI.UpdateBackupPostureControlRequest) (*externalEonSdkAPI.BackupPostureControl, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.BackupPostureControlUpdateCalls++
	if m.ShouldFailBackupPostureControlUpdate {
		return nil, fmt.Errorf("mock update backup posture control error")
	}
	c, exists := m.BackupPostureControls[controlId]
	if !exists {
		return nil, fmt.Errorf("backup posture control not found: %s", controlId)
	}
	c.Name = req.GetName()
	c.Severity = req.GetSeverity()
	c.ResourceSelector = req.ResourceSelector
	c.Rules = req.Rules
	m.BackupPostureControls[controlId] = c
	return c, nil
}

// DeleteBackupPostureControl mocks deleting a backup posture control.
func (m *MockEonClient) DeleteBackupPostureControl(ctx context.Context, controlId string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.BackupPostureControlDeleteCalls++
	if m.ShouldFailBackupPostureControlDelete {
		return fmt.Errorf("mock delete backup posture control error")
	}
	if _, exists := m.BackupPostureControls[controlId]; !exists {
		return fmt.Errorf("backup posture control not found: %s", controlId)
	}
	delete(m.BackupPostureControls, controlId)
	return nil
}

// ListBackupPostureControls mocks listing backup posture controls.
func (m *MockEonClient) ListBackupPostureControls(ctx context.Context) ([]externalEonSdkAPI.BackupPostureControl, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.BackupPostureControlListCalls++
	if m.ShouldFailBackupPostureControlList {
		return nil, fmt.Errorf("mock list backup posture controls error")
	}
	out := make([]externalEonSdkAPI.BackupPostureControl, 0, len(m.BackupPostureControls))
	for _, c := range m.BackupPostureControls {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Id < out[j].Id })
	return out, nil
}

// AddMockBackupPostureControl adds a pre-defined mock backup posture control.
func (m *MockEonClient) AddMockBackupPostureControl(control *externalEonSdkAPI.BackupPostureControl) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.BackupPostureControls[control.Id] = control
}

// ListIdps mocks listing identity providers.
func (m *MockEonClient) ListIdps(ctx context.Context) ([]externalEonSdkAPI.Idp, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.IdpListCalls++
	if m.ShouldFailIdpList {
		return nil, fmt.Errorf("mock list identity providers error")
	}
	out := make([]externalEonSdkAPI.Idp, 0, len(m.Idps))
	for _, idp := range m.Idps {
		out = append(out, *idp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Id < out[j].Id })
	return out, nil
}

// AddMockIdp adds a pre-defined mock identity provider.
func (m *MockEonClient) AddMockIdp(idp *externalEonSdkAPI.Idp) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Idps[idp.Id] = idp
}

// ListPermissions mocks listing permissions.
func (m *MockEonClient) ListPermissions(ctx context.Context) ([]externalEonSdkAPI.Permission, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.PermissionsListCalls++
	if m.ShouldFailPermissionsList {
		return nil, fmt.Errorf("mock list permissions error")
	}
	out := make([]externalEonSdkAPI.Permission, len(m.Permissions))
	copy(out, m.Permissions)
	return out, nil
}

// AddMockPermission adds a pre-defined mock permission.
func (m *MockEonClient) AddMockPermission(permission *externalEonSdkAPI.Permission) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Permissions = append(m.Permissions, *permission)
}

// ExcludeResourceFromBackup mocks excluding a resource from backup.
func (m *MockEonClient) ExcludeResourceFromBackup(ctx context.Context, resourceId string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.ExcludeResourceCalls++
	if m.ShouldFailExcludeResource {
		return fmt.Errorf("mock exclude resource error")
	}
	m.ResourceExclusions[resourceId] = true
	if res, ok := m.InventoryResources[resourceId]; ok {
		res.BackupStatus = externalEonSdkAPI.EXCLUDED_FROM_BACKUP
	}
	return nil
}

// CancelResourceBackupExclusion mocks cancelling a resource backup exclusion.
func (m *MockEonClient) CancelResourceBackupExclusion(ctx context.Context, resourceId string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.CancelResourceExclusionCalls++
	if m.ShouldFailCancelResourceExclusion {
		return fmt.Errorf("mock cancel resource exclusion error")
	}
	delete(m.ResourceExclusions, resourceId)
	if res, ok := m.InventoryResources[resourceId]; ok {
		res.BackupStatus = externalEonSdkAPI.PROTECTED
	}
	return nil
}

// OverrideDataClasses mocks overriding data classes.
func (m *MockEonClient) OverrideDataClasses(ctx context.Context, resourceId string, dataClasses []string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.OverrideDataClassesCalls++
	if m.ShouldFailOverrideDataClasses {
		return nil, fmt.Errorf("mock override data classes error")
	}
	copied := append([]string{}, dataClasses...)
	m.DataClassesOverrides[resourceId] = copied
	if res, ok := m.InventoryResources[resourceId]; ok {
		details := externalEonSdkAPI.NewDataClassesDetails()
		details.SetDataClasses(copied)
		details.SetIsOverridden(true)
		if res.Classifications == nil {
			res.Classifications = externalEonSdkAPI.NewClassifications()
		}
		res.Classifications.SetDataClassesDetails(*details)
	}
	return copied, nil
}

// RemoveDataClassesOverride mocks removing a data classes override.
func (m *MockEonClient) RemoveDataClassesOverride(ctx context.Context, resourceId string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.RemoveDataClassesOverrideCalls++
	if m.ShouldFailRemoveDataClassesOverride {
		return fmt.Errorf("mock remove data classes override error")
	}
	delete(m.DataClassesOverrides, resourceId)
	if res, ok := m.InventoryResources[resourceId]; ok && res.Classifications != nil {
		details := externalEonSdkAPI.NewDataClassesDetails()
		details.SetIsOverridden(false)
		res.Classifications.SetDataClassesDetails(*details)
	}
	return nil
}

// GetResourceById mocks getting an inventory resource by ID.
func (m *MockEonClient) GetResourceById(ctx context.Context, resourceId string) (*externalEonSdkAPI.InventoryResource, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.GetResourceCalls++
	if m.ShouldFailGetResource {
		return nil, fmt.Errorf("mock get resource error")
	}
	res, ok := m.InventoryResources[resourceId]
	if !ok {
		return nil, &APIError{StatusCode: 404, Message: "resource not found"}
	}
	copied := *res
	return &copied, nil
}

// AddMockInventoryResource adds a pre-defined mock inventory resource.
func (m *MockEonClient) AddMockInventoryResource(resource *externalEonSdkAPI.InventoryResource) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.InventoryResources[resource.Id] = resource
}

// OverrideEnvironment mocks overriding a resource environment.
func (m *MockEonClient) OverrideEnvironment(ctx context.Context, resourceId string, environment string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.OverrideEnvironmentCalls++
	if m.ShouldFailOverrideEnvironment {
		return "", fmt.Errorf("mock override environment error")
	}
	m.EnvironmentOverrides[resourceId] = environment
	if res, ok := m.InventoryResources[resourceId]; ok {
		details := externalEonSdkAPI.NewEnvironmentDetails()
		details.SetEnvironment(externalEonSdkAPI.Environment(environment))
		details.SetIsOverridden(true)
		if res.Classifications == nil {
			res.Classifications = externalEonSdkAPI.NewClassifications()
		}
		res.Classifications.SetEnvironmentDetails(*details)
	}
	return environment, nil
}

// RemoveEnvironmentOverride mocks removing an environment override.
func (m *MockEonClient) RemoveEnvironmentOverride(ctx context.Context, resourceId string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.RemoveEnvironmentOverrideCalls++
	if m.ShouldFailRemoveEnvironmentOverride {
		return fmt.Errorf("mock remove environment override error")
	}
	delete(m.EnvironmentOverrides, resourceId)
	if res, ok := m.InventoryResources[resourceId]; ok && res.Classifications != nil {
		details := externalEonSdkAPI.NewEnvironmentDetails()
		details.SetIsOverridden(false)
		res.Classifications.SetEnvironmentDetails(*details)
	}
	return nil
}

// ListResourceSnapshots mocks listing snapshots for a resource.
func (m *MockEonClient) ListResourceSnapshots(ctx context.Context, resourceId string, filters *externalEonSdkAPI.SnapshotFilterConditions) ([]externalEonSdkAPI.Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.ListResourceSnapshotsCalls++
	if m.ShouldFailListResourceSnapshots {
		return nil, fmt.Errorf("mock list resource snapshots error")
	}
	snapshots := m.ResourceSnapshots[resourceId]
	out := make([]externalEonSdkAPI.Snapshot, len(snapshots))
	copy(out, snapshots)
	return out, nil
}

// AddMockResourceSnapshot adds a pre-defined mock snapshot for a resource.
func (m *MockEonClient) AddMockResourceSnapshot(resourceId string, snapshot *externalEonSdkAPI.Snapshot) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ResourceSnapshots[resourceId] = append(m.ResourceSnapshots[resourceId], *snapshot)
}

// CreateFindingExclusion mocks creating a finding exclusion.
func (m *MockEonClient) CreateFindingExclusion(ctx context.Context, req externalEonSdkAPI.CreateFindingExclusionRequest) (*externalEonSdkAPI.FindingExclusion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.FindingExclusionCreateCalls++
	if m.ShouldFailFindingExclusionCreate {
		return nil, fmt.Errorf("mock create finding exclusion error")
	}

	id := fmt.Sprintf("mock-fe-%d", m.FindingExclusionCreateCalls)
	exclusion := externalEonSdkAPI.NewFindingExclusion(
		id,
		req.GetScope(),
		req.GetValue(),
		req.GetType(),
		req.GetDetector(),
		time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
	)
	if req.HasProviderResourceId() {
		exclusion.SetProviderResourceId(req.GetProviderResourceId())
	}
	m.FindingExclusions[id] = exclusion
	return exclusion, nil
}

// GetFindingExclusion mocks getting a finding exclusion.
func (m *MockEonClient) GetFindingExclusion(ctx context.Context, findingExclusionId string) (*externalEonSdkAPI.FindingExclusion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.FindingExclusionReadCalls++
	if m.ShouldFailFindingExclusionRead {
		return nil, fmt.Errorf("mock read finding exclusion error")
	}
	exclusion, exists := m.FindingExclusions[findingExclusionId]
	if !exists {
		return nil, fmt.Errorf("finding exclusion not found: %s", findingExclusionId)
	}
	return exclusion, nil
}

// UpdateFindingExclusion mocks updating a finding exclusion.
func (m *MockEonClient) UpdateFindingExclusion(ctx context.Context, findingExclusionId string, req externalEonSdkAPI.UpdateFindingExclusionRequest) (*externalEonSdkAPI.FindingExclusion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.FindingExclusionUpdateCalls++
	if m.ShouldFailFindingExclusionUpdate {
		return nil, fmt.Errorf("mock update finding exclusion error")
	}
	exclusion, exists := m.FindingExclusions[findingExclusionId]
	if !exists {
		return nil, fmt.Errorf("finding exclusion not found: %s", findingExclusionId)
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
	exclusion.SetUpdatedAt(exclusion.GetUpdatedAt().Add(time.Minute))
	m.FindingExclusions[findingExclusionId] = exclusion
	return exclusion, nil
}

// DeleteFindingExclusion mocks deleting a finding exclusion.
func (m *MockEonClient) DeleteFindingExclusion(ctx context.Context, findingExclusionId string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.FindingExclusionDeleteCalls++
	if m.ShouldFailFindingExclusionDelete {
		return fmt.Errorf("mock delete finding exclusion error")
	}
	if _, exists := m.FindingExclusions[findingExclusionId]; !exists {
		return fmt.Errorf("finding exclusion not found: %s", findingExclusionId)
	}
	delete(m.FindingExclusions, findingExclusionId)
	return nil
}

// ListFindingExclusions mocks listing finding exclusions.
func (m *MockEonClient) ListFindingExclusions(ctx context.Context) ([]externalEonSdkAPI.FindingExclusion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.FindingExclusionListCalls++
	if m.ShouldFailFindingExclusionList {
		return nil, fmt.Errorf("mock list finding exclusions error")
	}
	out := make([]externalEonSdkAPI.FindingExclusion, 0, len(m.FindingExclusions))
	for _, exclusion := range m.FindingExclusions {
		out = append(out, *exclusion)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Id < out[j].Id })
	return out, nil
}

// AddMockFindingExclusion adds a pre-defined mock finding exclusion.
func (m *MockEonClient) AddMockFindingExclusion(exclusion *externalEonSdkAPI.FindingExclusion) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.FindingExclusions[exclusion.Id] = exclusion
}

// CreateNotificationPolicy mocks creating a notification policy.
func (m *MockEonClient) CreateNotificationPolicy(ctx context.Context, req externalEonSdkAPI.CreateNotificationPolicyRequest) (*externalEonSdkAPI.NotificationPolicy, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.NotificationPolicyCreateCalls++
	if m.ShouldFailNotificationPolicyCreate {
		return nil, fmt.Errorf("mock create notification policy error")
	}

	id := fmt.Sprintf("mock-np-%d", m.NotificationPolicyCreateCalls)
	policy := externalEonSdkAPI.NewNotificationPolicy(id, req.GetName(), req.GetEnabled(), req.Destination, req.GetEventTypes())
	m.NotificationPolicies[id] = policy
	return policy, nil
}

// GetNotificationPolicy mocks getting a notification policy.
func (m *MockEonClient) GetNotificationPolicy(ctx context.Context, policyId string) (*externalEonSdkAPI.NotificationPolicy, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.NotificationPolicyReadCalls++
	if m.ShouldFailNotificationPolicyRead {
		return nil, fmt.Errorf("mock read notification policy error")
	}
	policy, exists := m.NotificationPolicies[policyId]
	if !exists {
		return nil, fmt.Errorf("notification policy not found: %s", policyId)
	}
	return policy, nil
}

// UpdateNotificationPolicy mocks updating a notification policy.
func (m *MockEonClient) UpdateNotificationPolicy(ctx context.Context, policyId string, req externalEonSdkAPI.UpdateNotificationPolicyRequest) (*externalEonSdkAPI.NotificationPolicy, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.NotificationPolicyUpdateCalls++
	if m.ShouldFailNotificationPolicyUpdate {
		return nil, fmt.Errorf("mock update notification policy error")
	}
	policy, exists := m.NotificationPolicies[policyId]
	if !exists {
		return nil, fmt.Errorf("notification policy not found: %s", policyId)
	}
	policy.SetName(req.GetName())
	policy.SetEnabled(req.GetEnabled())
	policy.Destination = req.Destination
	policy.SetEventTypes(req.GetEventTypes())
	return policy, nil
}

// DeleteNotificationPolicy mocks deleting a notification policy.
func (m *MockEonClient) DeleteNotificationPolicy(ctx context.Context, policyId string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.NotificationPolicyDeleteCalls++
	if m.ShouldFailNotificationPolicyDelete {
		return fmt.Errorf("mock delete notification policy error")
	}
	if _, exists := m.NotificationPolicies[policyId]; !exists {
		return fmt.Errorf("notification policy not found: %s", policyId)
	}
	delete(m.NotificationPolicies, policyId)
	return nil
}

// ListNotificationPolicies mocks listing notification policies.
func (m *MockEonClient) ListNotificationPolicies(ctx context.Context) ([]externalEonSdkAPI.NotificationPolicy, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.NotificationPolicyListCalls++
	if m.ShouldFailNotificationPolicyList {
		return nil, fmt.Errorf("mock list notification policies error")
	}
	out := make([]externalEonSdkAPI.NotificationPolicy, 0, len(m.NotificationPolicies))
	for _, policy := range m.NotificationPolicies {
		out = append(out, *policy)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Id < out[j].Id })
	return out, nil
}

// AddMockNotificationPolicy adds a pre-defined mock notification policy.
func (m *MockEonClient) AddMockNotificationPolicy(policy *externalEonSdkAPI.NotificationPolicy) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.NotificationPolicies[policy.Id] = policy
}

// ListS3Buckets mocks listing the S3 buckets available in a restore account.
func (m *MockEonClient) ListS3Buckets(ctx context.Context, accountId string) ([]externalEonSdkAPI.S3Bucket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.ListS3BucketsCalls++
	if m.ShouldFailListS3Buckets {
		return nil, fmt.Errorf("mock list S3 buckets error")
	}
	buckets := m.S3Buckets[accountId]
	out := make([]externalEonSdkAPI.S3Bucket, len(buckets))
	copy(out, buckets)
	return out, nil
}

// AddMockS3Bucket adds a pre-defined mock S3 bucket for a restore account.
func (m *MockEonClient) AddMockS3Bucket(accountId string, bucket externalEonSdkAPI.S3Bucket) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.S3Buckets[accountId] = append(m.S3Buckets[accountId], bucket)
}

// awsRegionKey builds the compound key used to scope region-level mock data by account and region.
func awsRegionKey(accountId, region string) string {
	return accountId + "|" + region
}

// ListAwsInstanceTypes mocks listing the EC2 instance types available for restore.
func (m *MockEonClient) ListAwsInstanceTypes(ctx context.Context, accountId, region, subnetId string, opts ListAwsInstanceTypesOptions) (*externalEonSdkAPI.ListInstanceTypesResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.ListAwsInstanceTypesCalls++
	if m.ShouldFailListAwsInstanceTypes {
		return nil, fmt.Errorf("mock list AWS instance types error")
	}
	resp, exists := m.AwsInstanceTypes[awsRegionKey(accountId, region)]
	if !exists {
		return externalEonSdkAPI.NewListInstanceTypesResponse(), nil
	}
	return resp, nil
}

// SetMockAwsInstanceTypes sets the pre-defined mock instance types response for a restore account region.
func (m *MockEonClient) SetMockAwsInstanceTypes(accountId, region string, resp *externalEonSdkAPI.ListInstanceTypesResponse) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.AwsInstanceTypes[awsRegionKey(accountId, region)] = resp
}

// ListAwsSecurityGroups mocks listing the security groups available in a restore account region.
func (m *MockEonClient) ListAwsSecurityGroups(ctx context.Context, accountId, region string, opts ListAwsSecurityGroupsOptions) (*externalEonSdkAPI.RestoreSecurityGroups, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.ListAwsSecurityGroupsCalls++
	if m.ShouldFailListAwsSecurityGroups {
		return nil, fmt.Errorf("mock list AWS security groups error")
	}
	resp, exists := m.AwsSecurityGroups[awsRegionKey(accountId, region)]
	if !exists {
		return externalEonSdkAPI.NewRestoreSecurityGroups(region, []externalEonSdkAPI.RestoreSecurityGroupsSecurityGroupsInner{}), nil
	}
	return resp, nil
}

// SetMockAwsSecurityGroups sets the pre-defined mock security groups response for a restore account region.
func (m *MockEonClient) SetMockAwsSecurityGroups(accountId, region string, resp *externalEonSdkAPI.RestoreSecurityGroups) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.AwsSecurityGroups[awsRegionKey(accountId, region)] = resp
}

// ListAwsSubnets mocks listing the subnets available in a restore account region.
func (m *MockEonClient) ListAwsSubnets(ctx context.Context, accountId, region string) (*externalEonSdkAPI.ListSubnetsResponseV2, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.ListAwsSubnetsCalls++
	if m.ShouldFailListAwsSubnets {
		return nil, fmt.Errorf("mock list AWS subnets error")
	}
	resp, exists := m.AwsSubnets[awsRegionKey(accountId, region)]
	if !exists {
		return externalEonSdkAPI.NewListSubnetsResponseV2([]externalEonSdkAPI.ListSubnetsResponseV2SubnetsInner{}), nil
	}
	return resp, nil
}

// SetMockAwsSubnets sets the pre-defined mock subnets response for a restore account region.
func (m *MockEonClient) SetMockAwsSubnets(accountId, region string, resp *externalEonSdkAPI.ListSubnetsResponseV2) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.AwsSubnets[awsRegionKey(accountId, region)] = resp
}

// ListAwsVpcs mocks listing the VPCs available in a restore account region.
func (m *MockEonClient) ListAwsVpcs(ctx context.Context, accountId, region string) (*externalEonSdkAPI.ListAwsVpcsResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.ListAwsVpcsCalls++
	if m.ShouldFailListAwsVpcs {
		return nil, fmt.Errorf("mock list AWS VPCs error")
	}
	resp, exists := m.AwsVpcs[awsRegionKey(accountId, region)]
	if !exists {
		return externalEonSdkAPI.NewListAwsVpcsResponse([]externalEonSdkAPI.ListAwsVpcsResponseVpcsInner{}), nil
	}
	return resp, nil
}

// SetMockAwsVpcs sets the pre-defined mock VPCs response for a restore account region.
func (m *MockEonClient) SetMockAwsVpcs(accountId, region string, resp *externalEonSdkAPI.ListAwsVpcsResponse) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.AwsVpcs[awsRegionKey(accountId, region)] = resp
}

// ListEncryptionKeys mocks listing the encryption keys available in a restore account region.
func (m *MockEonClient) ListEncryptionKeys(ctx context.Context, accountId, region string, opts ListEncryptionKeysOptions) (*externalEonSdkAPI.EncryptionKeys, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.ListEncryptionKeysCalls++
	if m.ShouldFailListEncryptionKeys {
		return nil, fmt.Errorf("mock list encryption keys error")
	}
	resp, exists := m.EncryptionKeys[awsRegionKey(accountId, region)]
	if !exists {
		return externalEonSdkAPI.NewEncryptionKeys([]externalEonSdkAPI.EncryptionKey{}), nil
	}
	return resp, nil
}

// SetMockEncryptionKeys sets the pre-defined mock encryption keys response for a restore account region.
func (m *MockEonClient) SetMockEncryptionKeys(accountId, region string, resp *externalEonSdkAPI.EncryptionKeys) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.EncryptionKeys[awsRegionKey(accountId, region)] = resp
}
