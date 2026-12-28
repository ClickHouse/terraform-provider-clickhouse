package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Effects a stored notification setting can report. The update endpoint accepts a
// third value, NotificationEffectInherit, which deletes the setting instead of
// storing a state, so a read never reports it.
const (
	NotificationEffectEnabled  = "enabled"
	NotificationEffectDisabled = "disabled"
	NotificationEffectInherit  = "inherit"
)

// NotificationRuleEffects are the effects an update rule may ask for.
var NotificationRuleEffects = []string{
	NotificationEffectEnabled,
	NotificationEffectDisabled,
	NotificationEffectInherit,
}

// Largest request the update endpoint accepts: rules in the body, and settings
// the rules expand to. A rule expands to one setting per notification type,
// resource and channel it names, so a short body can address many.
const (
	NotificationSettingsMaxRules  = 100
	NotificationSettingsMaxWrites = 1000
)

// NotificationSetting is one stored setting: whether a member receives one
// notification type, about one resource, on one channel.
type NotificationSetting struct {
	Type         string `json:"type"`
	ResourceType string `json:"resourceType"`
	ResourceID   string `json:"resourceId"`
	ChannelType  string `json:"channelType"`
	Effect       string `json:"effect"`
}

// NotificationSettingRule applies one effect to every combination of the
// notification types, resources and channels it names. An empty Channels is
// omitted from the request, which the API reads as every channel a member can
// hold; callers that care name the channels explicitly.
type NotificationSettingRule struct {
	Effect        string   `json:"effect"`
	Notifications []string `json:"notifications"`
	Resources     []string `json:"resources"`
	Channels      []string `json:"channels,omitempty"`
}

// NotificationType describes one entry of the notification registry. Name is a
// stable identifier, never renamed or reused; the set of names grows over time.
type NotificationType struct {
	Name           string `json:"name"`
	Title          string `json:"title"`
	Description    string `json:"description"`
	Category       string `json:"category"`
	Severity       string `json:"severity"`
	ResourceType   string `json:"resourceType"`
	IsConfigurable bool   `json:"isConfigurable"`
	IsAvailable    bool   `json:"isAvailable"`
}

type notificationSettingsUpdateRequest struct {
	Rules []NotificationSettingRule `json:"rules"`
}

type notificationSettingsUpdateResponse struct {
	Settings []NotificationSetting `json:"settings"`
}

func (c *ClientImpl) memberNotificationSettingsPath(userID string) string {
	return c.getOrgPath(fmt.Sprintf("/members/%s/notificationSettings", userID))
}

// ListMemberNotificationSettings returns every setting a member has explicitly
// chosen, following the cursor until the server reports no further page. An
// empty result means the member follows the platform default everywhere, not
// that their notifications are off.
func (c *ClientImpl) ListMemberNotificationSettings(ctx context.Context, userID string) ([]NotificationSetting, error) {
	return listAll[NotificationSetting](ctx, c, c.memberNotificationSettingsPath(userID), nil)
}

// UpdateMemberNotificationSettings applies rules to a member's settings and
// returns the settings they address afterwards. The request either applies
// completely or changes nothing, and a rule asking for
// NotificationEffectInherit removes its settings, so those are absent from the
// response.
func (c *ClientImpl) UpdateMemberNotificationSettings(ctx context.Context, userID string, rules []NotificationSettingRule) ([]NotificationSetting, error) {
	rb, err := json.Marshal(notificationSettingsUpdateRequest{Rules: rules})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest(http.MethodPatch, c.memberNotificationSettingsPath(userID), bytes.NewReader(rb))
	if err != nil {
		return nil, err
	}

	body, err := c.doRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	response := ResponseWithResult[notificationSettingsUpdateResponse]{}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("unmarshal notification settings update: %w", err)
	}

	return response.Result.Settings, nil
}

// ListNotificationTypes returns the notification registry for the organization.
// Types the organization is not entitled to are omitted; a type the caller may
// not use is returned with IsAvailable false rather than dropped.
func (c *ClientImpl) ListNotificationTypes(ctx context.Context) ([]NotificationType, error) {
	req, err := http.NewRequest(http.MethodGet, c.getOrgPath("/notificationTypes"), nil)
	if err != nil {
		return nil, err
	}

	body, err := c.doRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	response := ResponseWithResult[[]NotificationType]{}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("unmarshal notification types: %w", err)
	}

	return response.Result, nil
}

// Kinds of destination a notification can be routed to. Only a custom email
// address can be created over the API: connecting a Slack channel installs an
// app, which a person has to approve in Slack.
const (
	NotificationDestinationTypeSlack       = "slack"
	NotificationDestinationTypeCustomEmail = "custom-email"
)

// NotificationDestination is somewhere an organization's notifications are sent
// to. Email is set on a custom-email destination; Channel and Workspace on a
// Slack one, and Workspace is absent for a connection stored before it was
// recorded.
type NotificationDestination struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Email     string `json:"email,omitempty"`
	Channel   string `json:"channel,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	CreatedAt string `json:"createdAt"`
}

// NotificationRoutingEntry is one stored routing row: whether a destination
// receives one notification type about one resource. A destination is a single
// channel, so a row names no channel of its own.
type NotificationRoutingEntry struct {
	Type         string `json:"type"`
	ResourceType string `json:"resourceType"`
	ResourceID   string `json:"resourceId"`
	Effect       string `json:"effect"`
}

type notificationDestinationCreateRequest struct {
	Type  string `json:"type"`
	Email string `json:"email"`
}

type notificationRoutingUpdateRequest struct {
	Rules []NotificationSettingRule `json:"rules"`
}

type notificationRoutingUpdateResponse struct {
	Routing []NotificationRoutingEntry `json:"routing"`
}

func (c *ClientImpl) notificationDestinationsPath(suffix string) string {
	return c.getOrgPath("/notificationDestinations" + suffix)
}

// ListNotificationDestinations returns the organization's destinations. A
// workspace narrows the result to the Slack channels of that workspace, which
// leaves out every custom-email destination.
func (c *ClientImpl) ListNotificationDestinations(ctx context.Context, workspace string) ([]NotificationDestination, error) {
	var query url.Values
	if workspace != "" {
		query = url.Values{"workspace": []string{workspace}}
	}
	return listAll[NotificationDestination](ctx, c, c.notificationDestinationsPath(""), query)
}

// CreateNotificationDestination adds a custom email address as a destination.
// Adding an address the organization already holds returns the destination it
// already has, rather than a second one.
func (c *ClientImpl) CreateNotificationDestination(ctx context.Context, email string) (*NotificationDestination, error) {
	rb, err := json.Marshal(notificationDestinationCreateRequest{Type: NotificationDestinationTypeCustomEmail, Email: email})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest(http.MethodPost, c.notificationDestinationsPath(""), bytes.NewReader(rb))
	if err != nil {
		return nil, err
	}

	body, err := c.doRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	response := ResponseWithResult[NotificationDestination]{}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("unmarshal notification destination: %w", err)
	}

	return &response.Result, nil
}

// DeleteNotificationDestination removes a destination and the routing that
// pointed at it.
func (c *ClientImpl) DeleteNotificationDestination(ctx context.Context, destinationID string) error {
	req, err := http.NewRequest(http.MethodDelete, c.notificationDestinationsPath("/"+destinationID), nil)
	if err != nil {
		return err
	}

	_, err = c.doRequest(ctx, req)
	return err
}

// ListNotificationRouting returns what a destination receives: one entry per
// notification type and resource an explicit choice was made for. An empty
// result means the destination receives whatever the organization's defaults
// send it.
func (c *ClientImpl) ListNotificationRouting(ctx context.Context, destinationID string) ([]NotificationRoutingEntry, error) {
	return listAll[NotificationRoutingEntry](ctx, c, c.notificationDestinationsPath("/"+destinationID+"/routing"), nil)
}

// UpdateNotificationRouting applies rules to what a destination receives and
// returns the entries they address afterwards. The request either applies
// completely or changes nothing, and a rule asking for
// NotificationEffectInherit removes its entries, so those are absent from the
// response. A rule names no channel: the destination is the channel.
func (c *ClientImpl) UpdateNotificationRouting(ctx context.Context, destinationID string, rules []NotificationSettingRule) ([]NotificationRoutingEntry, error) {
	rb, err := json.Marshal(notificationRoutingUpdateRequest{Rules: rules})
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest(http.MethodPatch, c.notificationDestinationsPath("/"+destinationID+"/routing"), bytes.NewReader(rb))
	if err != nil {
		return nil, err
	}

	body, err := c.doRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	response := ResponseWithResult[notificationRoutingUpdateResponse]{}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("unmarshal notification routing update: %w", err)
	}

	return response.Result.Routing, nil
}
