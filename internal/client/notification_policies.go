package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// The notification policy operations are not in eon-sdk-go yet: the SDK is
// published only after eon-service deploys the API. Until then the client calls
// the public endpoints directly with the types below, which mirror the public
// OpenAPI schemas (NotificationPolicy*, *NotificationPolicyRequest/Response).
// Switch to the SDK types once a release that contains them is available.

// Notification policy destination types.
const (
	NotificationPolicyDestinationTypeSlack      = "SLACK"
	NotificationPolicyDestinationTypeEmail      = "EMAIL"
	NotificationPolicyDestinationTypeSns        = "SNS"
	NotificationPolicyDestinationTypeSplunk     = "SPLUNK"
	NotificationPolicyDestinationTypeWebhook    = "WEBHOOK"
	NotificationPolicyDestinationTypeServiceNow = "SERVICE_NOW"
	NotificationPolicyDestinationTypeDatadog    = "DATADOG"
)

// ServiceNow authentication methods.
const (
	NotificationPolicyServiceNowAuthMethodBasic                  = "BASIC"
	NotificationPolicyServiceNowAuthMethodOAuthClientCredentials = "OAUTH_CLIENT_CREDENTIALS" // #nosec G101 -- auth method name, not a credential
)

// NotificationPolicy is a notification policy as the API returns it. Credentials
// are write-only, so they are never set on a policy read from the API.
type NotificationPolicy struct {
	Id          string                        `json:"id"`
	Name        string                        `json:"name"`
	Enabled     bool                          `json:"enabled"`
	Destination NotificationPolicyDestination `json:"destination"`
	Events      []NotificationPolicyEvent     `json:"events"`
}

// NotificationPolicyEvent is an event that triggers a notification. Each type
// can appear only once in a policy. Per-event settings, such as filters, will be
// added to this object later.
type NotificationPolicyEvent struct {
	Type string `json:"type"`
}

// NotificationPolicyDestination says where notifications are sent. Type selects
// the destination, and only the object that matches it is set.
type NotificationPolicyDestination struct {
	Type       string                                   `json:"type"`
	Slack      *NotificationPolicyDestinationSlack      `json:"slack,omitempty"`
	Email      *NotificationPolicyDestinationEmail      `json:"email,omitempty"`
	Sns        *NotificationPolicyDestinationSns        `json:"sns,omitempty"`
	Splunk     *NotificationPolicyDestinationSplunk     `json:"splunk,omitempty"`
	Webhook    *NotificationPolicyDestinationWebhook    `json:"webhook,omitempty"`
	ServiceNow *NotificationPolicyDestinationServiceNow `json:"serviceNow,omitempty"`
	Datadog    *NotificationPolicyDestinationDatadog    `json:"datadog,omitempty"`
}

type NotificationPolicyDestinationSlack struct {
	Channel string  `json:"channel"`
	Token   *string `json:"token,omitempty"`
}

type NotificationPolicyDestinationEmail struct {
	Emails []string `json:"emails"`
}

type NotificationPolicyDestinationSns struct {
	TopicArn string `json:"topicArn"`
}

type NotificationPolicyDestinationSplunk struct {
	Url   string  `json:"url"`
	Token *string `json:"token,omitempty"`
}

type NotificationPolicyDestinationWebhook struct {
	Url     string                            `json:"url"`
	Headers []NotificationPolicyWebhookHeader `json:"headers,omitempty"`
}

// NotificationPolicyWebhookHeader is a custom webhook header. The API returns the
// name only. On update, a header without a value keeps its stored value.
type NotificationPolicyWebhookHeader struct {
	Name  string  `json:"name"`
	Value *string `json:"value,omitempty"`
}

type NotificationPolicyDestinationServiceNow struct {
	InstanceUrl            string                                              `json:"instanceUrl"`
	AuthMethod             *string                                             `json:"authMethod,omitempty"`
	Basic                  *NotificationPolicyServiceNowBasicCredentials       `json:"basic,omitempty"`
	OAuthClientCredentials *NotificationPolicyServiceNowOAuthClientCredentials `json:"oauthClientCredentials,omitempty"`
}

type NotificationPolicyServiceNowBasicCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type NotificationPolicyServiceNowOAuthClientCredentials struct {
	ClientId     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

type NotificationPolicyDestinationDatadog struct {
	Site   string  `json:"site"`
	ApiKey *string `json:"apiKey,omitempty"`
}

// NotificationPolicyRequest is the body of the create and update operations.
// Update replaces the whole policy, except that omitted credentials keep their
// stored values. Event filters are internal to Eon and are not sent, so an
// update clears filters that were set in the console.
type NotificationPolicyRequest struct {
	Name        string                        `json:"name"`
	Enabled     *bool                         `json:"enabled,omitempty"`
	Destination NotificationPolicyDestination `json:"destination"`
	Events      []NotificationPolicyEvent     `json:"events"`
}

type notificationPolicyResponse struct {
	NotificationPolicy *NotificationPolicy `json:"notificationPolicy"`
}

type listNotificationPoliciesResponse struct {
	NotificationPolicies []NotificationPolicy `json:"notificationPolicies"`
	NextToken            string               `json:"nextToken"`
}

func (c *EonClient) notificationPoliciesURL(suffix string) string {
	baseURL := c.client.GetConfig().Servers[0].URL
	return fmt.Sprintf("%s/v1/projects/%s/notification-policies%s", baseURL, url.PathEscape(c.projectID), suffix)
}

// doNotificationPolicyRequest sends a JSON request and returns the response.
// The caller must close the response body.
func (c *EonClient) doNotificationPolicyRequest(ctx context.Context, method, requestURL string, body any, action string) (*http.Response, error) {
	if err := c.tokenRefresher.EnsureValidToken(); err != nil {
		return nil, fmt.Errorf("failed to ensure valid token: %w", err)
	}

	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("%s: failed to marshal request: %w", action, err)
		}
		reader = bytes.NewReader(encoded)
	}

	httpReq, err := http.NewRequestWithContext(ctx, method, requestURL, reader)
	if err != nil {
		return nil, fmt.Errorf("%s: failed to create request: %w", action, err)
	}
	if body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	httpReq.Header.Set("Accept", "application/json")
	for key, value := range c.client.GetConfig().DefaultHeader {
		httpReq.Header.Set(key, value)
	}

	httpResp, err := c.client.GetConfig().HTTPClient.Do(httpReq) // #nosec G704 -- URL is built from trusted server configuration, not user input
	if apiErr := c.handleAPIError(err, httpResp, action); apiErr != nil {
		return nil, apiErr
	}
	return httpResp, nil
}

func unexpectedStatusError(httpResp *http.Response) error {
	body, _ := io.ReadAll(httpResp.Body)
	return &APIError{StatusCode: httpResp.StatusCode, Message: string(body)}
}

func decodeNotificationPolicy(httpResp *http.Response, action string) (*NotificationPolicy, error) {
	var resp notificationPolicyResponse
	if err := json.NewDecoder(httpResp.Body).Decode(&resp); err != nil {
		return nil, fmt.Errorf("%s: failed to decode response: %w", action, err)
	}
	if resp.NotificationPolicy == nil {
		return nil, fmt.Errorf("%s: response has no notification policy", action)
	}
	return resp.NotificationPolicy, nil
}

// CreateNotificationPolicy creates a notification policy via
// POST /v1/projects/{projectId}/notification-policies.
func (c *EonClient) CreateNotificationPolicy(ctx context.Context, req NotificationPolicyRequest) (*NotificationPolicy, error) {
	const action = "failed to create notification policy"
	httpResp, err := c.doNotificationPolicyRequest(ctx, http.MethodPost, c.notificationPoliciesURL(""), req, action)
	if err != nil {
		return nil, err
	}
	defer func() { _ = httpResp.Body.Close() }()

	if httpResp.StatusCode != http.StatusOK && httpResp.StatusCode != http.StatusCreated {
		return nil, unexpectedStatusError(httpResp)
	}
	return decodeNotificationPolicy(httpResp, action)
}

// GetNotificationPolicy retrieves a notification policy via
// GET /v1/projects/{projectId}/notification-policies/{notificationPolicyId}.
// Returns an *APIError with StatusCode 404 when the policy does not exist.
func (c *EonClient) GetNotificationPolicy(ctx context.Context, policyId string) (*NotificationPolicy, error) {
	const action = "failed to get notification policy"
	httpResp, err := c.doNotificationPolicyRequest(ctx, http.MethodGet, c.notificationPoliciesURL("/"+url.PathEscape(policyId)), nil, action)
	if err != nil {
		return nil, err
	}
	defer func() { _ = httpResp.Body.Close() }()

	if httpResp.StatusCode != http.StatusOK {
		return nil, unexpectedStatusError(httpResp)
	}
	return decodeNotificationPolicy(httpResp, action)
}

// UpdateNotificationPolicy replaces a notification policy via
// PUT /v1/projects/{projectId}/notification-policies/{notificationPolicyId}.
// When an action approval policy covers the operation, the API answers 201 and
// creates an action approval request instead; this returns an error with its ID.
func (c *EonClient) UpdateNotificationPolicy(ctx context.Context, policyId string, req NotificationPolicyRequest) (*NotificationPolicy, error) {
	const action = "failed to update notification policy"
	httpResp, err := c.doNotificationPolicyRequest(ctx, http.MethodPut, c.notificationPoliciesURL("/"+url.PathEscape(policyId)), req, action)
	if err != nil {
		return nil, err
	}
	defer func() { _ = httpResp.Body.Close() }()

	switch httpResp.StatusCode {
	case http.StatusOK:
		return decodeNotificationPolicy(httpResp, action)
	case http.StatusCreated:
		return nil, mpaRequiredError(action, mpaRequestIDFromBody(httpResp.Body))
	default:
		return nil, unexpectedStatusError(httpResp)
	}
}

// DeleteNotificationPolicy deletes a notification policy via
// DELETE /v1/projects/{projectId}/notification-policies/{notificationPolicyId}.
// When an action approval policy covers the operation, the API answers 201 and
// creates an action approval request instead; this returns an error with its ID.
func (c *EonClient) DeleteNotificationPolicy(ctx context.Context, policyId string) error {
	const action = "failed to delete notification policy"
	httpResp, err := c.doNotificationPolicyRequest(ctx, http.MethodDelete, c.notificationPoliciesURL("/"+url.PathEscape(policyId)), nil, action)
	if err != nil {
		return err
	}
	defer func() { _ = httpResp.Body.Close() }()

	switch httpResp.StatusCode {
	case http.StatusOK, http.StatusNoContent:
		return nil
	case http.StatusCreated:
		return mpaRequiredError(action, mpaRequestIDFromBody(httpResp.Body))
	default:
		return unexpectedStatusError(httpResp)
	}
}

// ListNotificationPolicies retrieves all notification policies in the project via
// POST /v1/projects/{projectId}/notification-policies/list, following every page.
func (c *EonClient) ListNotificationPolicies(ctx context.Context) ([]NotificationPolicy, error) {
	const action = "failed to list notification policies"
	var all []NotificationPolicy
	pageToken := ""

	for {
		requestURL := c.notificationPoliciesURL("/list")
		if pageToken != "" {
			requestURL += "?" + url.Values{"pageToken": []string{pageToken}}.Encode()
		}

		page, err := c.listNotificationPoliciesPage(ctx, requestURL, action)
		if err != nil {
			return nil, err
		}
		all = append(all, page.NotificationPolicies...)

		if page.NextToken == "" || page.NextToken == pageToken {
			break
		}
		pageToken = page.NextToken
	}

	return all, nil
}

func (c *EonClient) listNotificationPoliciesPage(ctx context.Context, requestURL, action string) (*listNotificationPoliciesResponse, error) {
	httpResp, err := c.doNotificationPolicyRequest(ctx, http.MethodPost, requestURL, struct{}{}, action)
	if err != nil {
		return nil, err
	}
	defer func() { _ = httpResp.Body.Close() }()

	if httpResp.StatusCode != http.StatusOK {
		return nil, unexpectedStatusError(httpResp)
	}

	var page listNotificationPoliciesResponse
	if err := json.NewDecoder(httpResp.Body).Decode(&page); err != nil {
		return nil, fmt.Errorf("%s: failed to decode response: %w", action, err)
	}
	return &page, nil
}
