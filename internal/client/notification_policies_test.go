package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	externalEonSdkAPI "github.com/eon-io/eon-sdk-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const notificationPoliciesPath = "/api/v1/projects/project-1/notification-policies"
const notificationPolicyPath = "/api/v1/projects/project-1/notification-policies/np-1"

const notificationPolicyResponse = `{
	"notificationPolicy": {
		"id": "np-1",
		"name": "SOC Slack alerts",
		"enabled": true,
		"destination": {"type": "SLACK", "slack": {"channel": "C0123456789"}},
		"events": [{"type": "BACKUP_JOB_FAILED"}, {"type": "RESTORE_JOB_FAILED"}]
	}
}`

const notificationPoliciesListResponse = `{
	"notificationPolicies": [
		{
			"id": "np-1",
			"name": "SOC Slack alerts",
			"enabled": true,
			"destination": {"type": "EMAIL", "email": {"emails": ["soc@example.com"]}},
			"events": [{"type": "BACKUP_JOB_FAILED"}]
		}
	],
	"totalCount": 1
}`

func notificationPolicyDestination() externalEonSdkAPI.NullableNotificationPolicyDestination {
	slack := externalEonSdkAPI.NewNotificationPolicyDestinationSlack("C0123456789")
	slack.SetToken("xoxb-secret")
	dest := externalEonSdkAPI.NewNotificationPolicyDestination(externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SLACK)
	dest.SetSlack(*slack)
	return *externalEonSdkAPI.NewNullableNotificationPolicyDestination(dest)
}

func jsonResponse(statusCode int, body string) *http.Response {
	return &http.Response{
		StatusCode: statusCode,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestCreateNotificationPolicy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		statusCode int
		body       string
		wantErr    bool
	}{
		{name: "success", statusCode: http.StatusOK, body: notificationPolicyResponse},
		{name: "created", statusCode: http.StatusCreated, body: notificationPolicyResponse},
		{name: "empty body", statusCode: http.StatusOK, body: `{"notificationPolicy":null}`, wantErr: true},
		{name: "bad request", statusCode: http.StatusBadRequest, body: `{"message":"invalid"}`, wantErr: true},
		{name: "conflict", statusCode: http.StatusConflict, body: `{"message":"already exists"}`, wantErr: true},
		{name: "server error", statusCode: http.StatusInternalServerError, body: `{"message":"boom"}`, wantErr: true},
		{name: "unexpected status", statusCode: http.StatusAccepted, body: notificationPolicyResponse, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c := newTestClient(roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, notificationPoliciesPath, r.URL.Path)

				var sent externalEonSdkAPI.CreateNotificationPolicyRequest
				require.NoError(t, json.NewDecoder(r.Body).Decode(&sent))
				assert.Equal(t, "SOC Slack alerts", sent.GetName())
				assert.True(t, sent.GetEnabled())
				assert.Equal(t, []externalEonSdkAPI.NotificationPolicyEvent{*externalEonSdkAPI.NewNotificationPolicyEvent(externalEonSdkAPI.NOTIFICATION_EVENT_TYPE_BACKUP_JOB_FAILED)}, sent.GetEvents())
				sentDest := sent.GetDestination()
				assert.Equal(t, externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SLACK, sentDest.GetType())
				sentSlack := sentDest.GetSlack()
				assert.Equal(t, "xoxb-secret", sentSlack.GetToken())

				return jsonResponse(tt.statusCode, tt.body), nil
			}))

			req := externalEonSdkAPI.NewCreateNotificationPolicyRequest(
				"SOC Slack alerts",
				notificationPolicyDestination(),
				[]externalEonSdkAPI.NotificationPolicyEvent{*externalEonSdkAPI.NewNotificationPolicyEvent(externalEonSdkAPI.NOTIFICATION_EVENT_TYPE_BACKUP_JOB_FAILED)},
			)

			policy, err := c.CreateNotificationPolicy(context.Background(), *req)
			if tt.wantErr {
				assert.Error(t, err)
				assert.Nil(t, policy)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "np-1", policy.GetId())
			assert.Equal(t, "SOC Slack alerts", policy.GetName())
			assert.True(t, policy.GetEnabled())
			assert.Len(t, policy.GetEvents(), 2)
		})
	}
}

func TestGetNotificationPolicy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		statusCode   int
		body         string
		wantErr      bool
		wantNotFound bool
	}{
		{name: "success", statusCode: http.StatusOK, body: notificationPolicyResponse},
		{name: "not found", statusCode: http.StatusNotFound, body: `{"message":"not found"}`, wantErr: true, wantNotFound: true},
		{name: "null policy treated as not found", statusCode: http.StatusOK, body: `{"notificationPolicy":null}`, wantErr: true, wantNotFound: true},
		{name: "server error", statusCode: http.StatusInternalServerError, body: `{"message":"boom"}`, wantErr: true},
		{name: "unexpected status", statusCode: http.StatusAccepted, body: notificationPolicyResponse, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c := newTestClient(roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				assert.Equal(t, http.MethodGet, r.Method)
				assert.Equal(t, notificationPolicyPath, r.URL.Path)
				return jsonResponse(tt.statusCode, tt.body), nil
			}))

			policy, err := c.GetNotificationPolicy(context.Background(), "np-1")
			if tt.wantErr {
				require.Error(t, err)
				assert.Nil(t, policy)
				var apiErr *APIError
				if tt.wantNotFound {
					require.True(t, errors.As(err, &apiErr), "expected *APIError, got %T", err)
					assert.Equal(t, http.StatusNotFound, apiErr.StatusCode)
				}
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "np-1", policy.GetId())
			destination := policy.GetDestination()
			assert.Equal(t, externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SLACK, destination.GetType())
			slack := destination.GetSlack()
			assert.Equal(t, "C0123456789", slack.GetChannel())
		})
	}
}

func TestUpdateNotificationPolicy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		statusCode int
		body       string
		wantErr    bool
		wantMPA    bool
	}{
		{name: "success", statusCode: http.StatusOK, body: notificationPolicyResponse},
		{name: "empty body", statusCode: http.StatusOK, body: `{}`, wantErr: true},
		{name: "intercepted by MPA", statusCode: http.StatusCreated, body: mpaInterceptedBody, wantErr: true, wantMPA: true},
		{name: "bad request", statusCode: http.StatusBadRequest, body: `{"message":"invalid"}`, wantErr: true},
		{name: "not found", statusCode: http.StatusNotFound, body: `{"message":"not found"}`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c := newTestClient(roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				assert.Equal(t, http.MethodPut, r.Method)
				assert.Equal(t, notificationPolicyPath, r.URL.Path)

				var sent externalEonSdkAPI.UpdateNotificationPolicyRequest
				require.NoError(t, json.NewDecoder(r.Body).Decode(&sent))
				assert.Equal(t, "renamed", sent.GetName())
				assert.False(t, sent.GetEnabled())

				return jsonResponse(tt.statusCode, tt.body), nil
			}))

			req := externalEonSdkAPI.NewUpdateNotificationPolicyRequest(
				"renamed",
				notificationPolicyDestination(),
				[]externalEonSdkAPI.NotificationPolicyEvent{*externalEonSdkAPI.NewNotificationPolicyEvent(externalEonSdkAPI.NOTIFICATION_EVENT_TYPE_BACKUP_JOB_FAILED)},
			)
			req.SetEnabled(false)

			policy, err := c.UpdateNotificationPolicy(context.Background(), "np-1", *req)
			if tt.wantErr {
				require.Error(t, err)
				assert.Nil(t, policy)
				if tt.wantMPA {
					assert.Contains(t, err.Error(), mpaRequiredMessage)
				}
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "np-1", policy.GetId())
		})
	}
}

func TestDeleteNotificationPolicy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		statusCode     int
		body           string
		wantErr        bool
		wantMPA        bool
		wantStatusCode int
	}{
		{name: "success no content", statusCode: http.StatusNoContent, body: ``},
		{name: "success ok", statusCode: http.StatusOK, body: `{}`},
		{name: "intercepted by MPA", statusCode: http.StatusCreated, body: mpaInterceptedBody, wantErr: true, wantMPA: true},
		{name: "not found", statusCode: http.StatusNotFound, body: `{"message":"not found"}`, wantErr: true, wantStatusCode: http.StatusNotFound},
		{name: "server error", statusCode: http.StatusInternalServerError, body: `{"message":"boom"}`, wantErr: true, wantStatusCode: http.StatusInternalServerError},
		{name: "unexpected status", statusCode: http.StatusAccepted, body: `{}`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c := newTestClient(roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				assert.Equal(t, http.MethodDelete, r.Method)
				assert.Equal(t, notificationPolicyPath, r.URL.Path)
				return jsonResponse(tt.statusCode, tt.body), nil
			}))

			err := c.DeleteNotificationPolicy(context.Background(), "np-1")
			if tt.wantErr {
				require.Error(t, err)
				if tt.wantMPA {
					assert.Contains(t, err.Error(), mpaRequiredMessage)
				}
				if tt.wantStatusCode != 0 {
					var apiErr *APIError
					require.True(t, errors.As(err, &apiErr), "expected *APIError, got %T", err)
					assert.Equal(t, tt.wantStatusCode, apiErr.StatusCode)
				}
				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestListNotificationPolicies(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		statusCode int
		body       string
		wantErr    bool
		wantLen    int
	}{
		{name: "success", statusCode: http.StatusOK, body: notificationPoliciesListResponse, wantLen: 1},
		{name: "empty", statusCode: http.StatusOK, body: `{"notificationPolicies":[],"totalCount":0}`, wantLen: 0},
		{name: "failure", statusCode: http.StatusInternalServerError, body: `{"message":"boom"}`, wantErr: true},
		{name: "unexpected status", statusCode: http.StatusAccepted, body: notificationPoliciesListResponse, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c := newTestClient(roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, notificationPoliciesPath+"/list", r.URL.Path)
				assert.Equal(t, "100", r.URL.Query().Get("pageSize"))
				return jsonResponse(tt.statusCode, tt.body), nil
			}))

			policies, err := c.ListNotificationPolicies(context.Background())
			if tt.wantErr {
				assert.Error(t, err)
				assert.Nil(t, policies)
				return
			}
			require.NoError(t, err)
			assert.NotNil(t, policies)
			assert.Len(t, policies, tt.wantLen)
		})
	}
}

func TestListNotificationPoliciesPaginates(t *testing.T) {
	t.Parallel()

	pages := map[string]string{
		"":       `{"notificationPolicies":[{"id":"np-1","name":"a","enabled":true,"destination":{"type":"SNS","sns":{"topicArn":"arn:aws:sns:us-east-1:123456789012:a"}},"events":[{"type":"BACKUP_JOB_FAILED"}]}],"totalCount":2,"nextToken":"page-2"}`,
		"page-2": `{"notificationPolicies":[{"id":"np-2","name":"b","enabled":false,"destination":{"type":"SNS","sns":{"topicArn":"arn:aws:sns:us-east-1:123456789012:b"}},"events":[{"type":"BACKUP_JOB_FAILED"}]}],"totalCount":2}`,
	}

	c := newTestClient(roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		body, ok := pages[r.URL.Query().Get("pageToken")]
		require.True(t, ok, "unexpected page token %q", r.URL.Query().Get("pageToken"))
		return jsonResponse(http.StatusOK, body), nil
	}))

	policies, err := c.ListNotificationPolicies(context.Background())
	require.NoError(t, err)
	require.Len(t, policies, 2)
	assert.Equal(t, "np-1", policies[0].GetId())
	assert.Equal(t, "np-2", policies[1].GetId())
}

func TestListNotificationPoliciesSecondPageFailure(t *testing.T) {
	t.Parallel()

	c := newTestClient(roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Query().Get("pageToken") == "" {
			return jsonResponse(http.StatusOK, `{"notificationPolicies":[],"nextToken":"page-2"}`), nil
		}
		return jsonResponse(http.StatusInternalServerError, `{"message":"boom"}`), nil
	}))

	policies, err := c.ListNotificationPolicies(context.Background())
	require.Error(t, err)
	assert.Nil(t, policies)
}
