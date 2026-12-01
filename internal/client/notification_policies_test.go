package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const notificationPoliciesPath = "/api/v1/projects/project-1/notification-policies"
const notificationPolicyPath = notificationPoliciesPath + "/np-1"

const notificationPolicyResponseBody = `{
	"notificationPolicy": {
		"id": "np-1",
		"name": "SOC Slack alerts",
		"enabled": true,
		"destination": {"type": "SLACK", "slack": {"channel": "C0123456789"}},
		"events": [{"type": "BACKUP_JOB_FAILED"}, {"type": "SOME_FUTURE_EVENT"}]
	}
}`

const notificationPolicyMPABody = `{"actionApprovalRequest": {"id": "mpa-1"}, "mpaPolicies": {}}`

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func slackRequest() NotificationPolicyRequest {
	token := "xoxb-secret"
	enabled := true
	return NotificationPolicyRequest{
		Name:    "SOC Slack alerts",
		Enabled: &enabled,
		Events:  []NotificationPolicyEvent{{Type: "BACKUP_JOB_FAILED"}},
		Destination: NotificationPolicyDestination{
			Type:  NotificationPolicyDestinationTypeSlack,
			Slack: &NotificationPolicyDestinationSlack{Channel: "C0123456789", Token: &token},
		},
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
		{name: "success", statusCode: http.StatusOK, body: notificationPolicyResponseBody},
		{name: "empty body", statusCode: http.StatusOK, body: `{"notificationPolicy":null}`, wantErr: true},
		{name: "bad request", statusCode: http.StatusBadRequest, body: `{"message":"invalid"}`, wantErr: true},
		{name: "conflict", statusCode: http.StatusConflict, body: `{"message":"already exists"}`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c := newTestClient(roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, notificationPoliciesPath, r.URL.Path)
				assert.Equal(t, "application/json", r.Header.Get("Content-Type"))

				var sent map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&sent))
				assert.Equal(t, "SOC Slack alerts", sent["name"])
				assert.Equal(t, true, sent["enabled"])
				dest := sent["destination"].(map[string]any)
				assert.Equal(t, "SLACK", dest["type"])
				assert.Equal(t, map[string]any{"channel": "C0123456789", "token": "xoxb-secret"}, dest["slack"])
				for _, other := range []string{"email", "sns", "splunk", "webhook", "serviceNow", "datadog"} {
					assert.NotContains(t, dest, other)
				}
				assert.Equal(t, []any{map[string]any{"type": "BACKUP_JOB_FAILED"}}, sent["events"])
				assert.NotContains(t, sent, "eventTypes")
				assert.NotContains(t, sent, "eventFilters")

				return jsonResponse(tt.statusCode, tt.body), nil
			}))

			policy, err := c.CreateNotificationPolicy(context.Background(), slackRequest())
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "np-1", policy.Id)
			assert.Equal(t, "C0123456789", policy.Destination.Slack.Channel)
			assert.Nil(t, policy.Destination.Slack.Token)
			assert.Equal(t, []NotificationPolicyEvent{{Type: "BACKUP_JOB_FAILED"}, {Type: "SOME_FUTURE_EVENT"}}, policy.Events)
		})
	}
}

func TestGetNotificationPolicy(t *testing.T) {
	t.Parallel()

	t.Run("success", func(t *testing.T) {
		t.Parallel()
		c := newTestClient(roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			assert.Equal(t, http.MethodGet, r.Method)
			assert.Equal(t, notificationPolicyPath, r.URL.Path)
			return jsonResponse(http.StatusOK, notificationPolicyResponseBody), nil
		}))

		policy, err := c.GetNotificationPolicy(context.Background(), "np-1")
		require.NoError(t, err)
		assert.Equal(t, "SOC Slack alerts", policy.Name)
	})

	t.Run("not found", func(t *testing.T) {
		t.Parallel()
		c := newTestClient(roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusNotFound, `{"message":"not found"}`), nil
		}))

		_, err := c.GetNotificationPolicy(context.Background(), "np-1")
		var apiErr *APIError
		require.True(t, errors.As(err, &apiErr))
		assert.Equal(t, http.StatusNotFound, apiErr.StatusCode)
	})
}

func TestUpdateNotificationPolicy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		statusCode int
		body       string
		wantErr    string
	}{
		{name: "success", statusCode: http.StatusOK, body: notificationPolicyResponseBody},
		{name: "mpa intercepted", statusCode: http.StatusCreated, body: notificationPolicyMPABody, wantErr: `Multi-Party Approval (MPA request ID "mpa-1")`},
		{name: "not found", statusCode: http.StatusNotFound, body: `{"message":"not found"}`, wantErr: "API error 404"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c := newTestClient(roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				assert.Equal(t, http.MethodPut, r.Method)
				assert.Equal(t, notificationPolicyPath, r.URL.Path)
				return jsonResponse(tt.statusCode, tt.body), nil
			}))

			policy, err := c.UpdateNotificationPolicy(context.Background(), "np-1", slackRequest())
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "np-1", policy.Id)
		})
	}
}

func TestDeleteNotificationPolicy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		statusCode int
		body       string
		wantErr    string
		wantStatus int
	}{
		{name: "success", statusCode: http.StatusOK, body: `{}`},
		{name: "no content", statusCode: http.StatusNoContent, body: ``},
		{name: "mpa intercepted", statusCode: http.StatusCreated, body: notificationPolicyMPABody, wantErr: `Multi-Party Approval (MPA request ID "mpa-1")`},
		{name: "not found", statusCode: http.StatusNotFound, body: `{"message":"not found"}`, wantErr: "API error 404", wantStatus: http.StatusNotFound},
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
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
			if tt.wantStatus != 0 {
				var apiErr *APIError
				require.True(t, errors.As(err, &apiErr))
				assert.Equal(t, tt.wantStatus, apiErr.StatusCode)
			}
		})
	}
}

func TestListNotificationPoliciesPaginates(t *testing.T) {
	t.Parallel()

	var calls int
	c := newTestClient(roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, notificationPoliciesPath+"/list", r.URL.Path)

		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		assert.JSONEq(t, `{}`, string(body))

		switch r.URL.Query().Get("pageToken") {
		case "":
			return jsonResponse(http.StatusOK, `{
				"notificationPolicies": [{"id": "np-1", "name": "a", "enabled": true, "destination": {"type": "SNS", "sns": {"topicArn": "arn"}}, "events": [{"type": "BACKUP_JOB_FAILED"}]}],
				"nextToken": "page-2",
				"totalCount": 2
			}`), nil
		case "page-2":
			return jsonResponse(http.StatusOK, `{
				"notificationPolicies": [{"id": "np-2", "name": "b", "enabled": false, "destination": {"type": "EMAIL", "email": {"emails": ["soc@example.com"]}}, "events": [{"type": "RESTORE_JOB_FAILED"}]}],
				"totalCount": 2
			}`), nil
		default:
			t.Fatalf("unexpected page token %q", r.URL.Query().Get("pageToken"))
			return nil, nil
		}
	}))

	policies, err := c.ListNotificationPolicies(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 2, calls)
	require.Len(t, policies, 2)
	assert.Equal(t, "np-1", policies[0].Id)
	assert.Equal(t, "arn", policies[0].Destination.Sns.TopicArn)
	assert.Equal(t, "np-2", policies[1].Id)
	assert.Equal(t, []string{"soc@example.com"}, policies[1].Destination.Email.Emails)
}

func TestNotificationPolicyRequestOmitsUnsetCredentials(t *testing.T) {
	t.Parallel()

	req := NotificationPolicyRequest{
		Name:   "webhook",
		Events: []NotificationPolicyEvent{{Type: "BACKUP_JOB_FAILED"}},
		Destination: NotificationPolicyDestination{
			Type: NotificationPolicyDestinationTypeWebhook,
			Webhook: &NotificationPolicyDestinationWebhook{
				Url:     "https://hooks.example.com",
				Headers: []NotificationPolicyWebhookHeader{{Name: "X-Keep"}},
			},
		},
	}

	encoded, err := json.Marshal(req)
	require.NoError(t, err)
	assert.JSONEq(t, `{
		"name": "webhook",
		"events": [{"type": "BACKUP_JOB_FAILED"}],
		"destination": {"type": "WEBHOOK", "webhook": {"url": "https://hooks.example.com", "headers": [{"name": "X-Keep"}]}}
	}`, string(encoded))
}
