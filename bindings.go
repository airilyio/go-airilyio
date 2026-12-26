package airilyio

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"time"
)

var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

type TeamOrganizationBindingAttempt struct {
	ID               string    `json:"id"`
	CloudOrigin      string    `json:"cloud_origin"`
	DeploymentOrigin string    `json:"deployment_origin"`
	AllocationID     string    `json:"allocation_id"`
	CloudAccountID   string    `json:"cloud_account_id"`
	ExpiresAt        time.Time `json:"expires_at"`
	// Share this airily.io Console link privately with the organization owner.
	ConsoleURL string `json:"console_url,omitempty"`
}

func (TeamOrganizationBindingAttempt) Format(state fmt.State, _ rune) {
	_, _ = io.WriteString(state, "airilyio.TeamOrganizationBindingAttempt")
}

// TeamOrganizationBinding has Status "pending" while owner confirmation
// is outstanding. Otherwise it contains the recorded association.
type TeamOrganizationBinding struct {
	Status           string    `json:"status,omitempty"`
	InstanceID       string    `json:"instance_id,omitempty"`
	CloudAccountID   string    `json:"cloud_account_id,omitempty"`
	AttemptID        string    `json:"attempt_id,omitempty"`
	DeploymentOrigin string    `json:"deployment_origin,omitempty"`
	OrganizationID   string    `json:"organization_id,omitempty"`
	RedeemedAt       time.Time `json:"redeemed_at,omitzero"`
	BoundAt          time.Time `json:"bound_at,omitzero"`
}

func (b TeamOrganizationBinding) valid(account, instance string) bool {
	return b.Status == "" && b.InstanceID == instance && b.CloudAccountID == account && uuid.MatchString(b.AttemptID) &&
		uuid.MatchString(b.OrganizationID) && validOrigin(b.DeploymentOrigin) && !b.RedeemedAt.IsZero() && !b.BoundAt.IsZero()
}

// GetTeamOrganizationBinding returns nil, nil for an unbound allocation.
func (c *Client) GetTeamOrganizationBinding(ctx context.Context, account, instance string) (*TeamOrganizationBinding, error) {
	if !identifier.MatchString(account) || !instanceID.MatchString(instance) {
		return nil, invalid()
	}
	r := request{path: accounts + "/" + account + "/instances/" + instance + "/organization-binding"}
	return call(ctx, c, r, func(b *TeamOrganizationBinding, _ int) bool { return b == nil || b.valid(account, instance) })
}

func (c *Client) StartTeamOrganizationBinding(ctx context.Context, account, instance, key string) (TeamOrganizationBindingAttempt, error) {
	if !identifier.MatchString(account) || !instanceID.MatchString(instance) || !identifier.MatchString(key) {
		return TeamOrganizationBindingAttempt{}, invalid()
	}
	r := request{path: accounts + "/" + account + "/instances/" + instance + "/organization-bindings", key: key, accepted: 201}
	return call(ctx, c, r, func(a TeamOrganizationBindingAttempt, _ int) bool {
		return uuid.MatchString(a.ID) && validOrigin(a.CloudOrigin) && validOrigin(a.DeploymentOrigin) && a.AllocationID == instance &&
			a.CloudAccountID == account && !a.ExpiresAt.IsZero() && a.ConsoleURL == a.CloudOrigin+"/scoplen/instances/"+instance
	})
}

func (c *Client) CompleteTeamOrganizationBinding(ctx context.Context, account, instance, attempt string) (TeamOrganizationBinding, error) {
	if !identifier.MatchString(account) || !instanceID.MatchString(instance) || !uuid.MatchString(attempt) {
		return TeamOrganizationBinding{}, invalid()
	}
	r := request{path: accounts + "/" + account + "/instances/" + instance + "/organization-bindings/" + attempt + "/complete", accepted: 200}
	return call(ctx, c, r, func(b TeamOrganizationBinding, status int) bool {
		if status == 202 {
			return b == (TeamOrganizationBinding{Status: "pending"})
		}
		return b.valid(account, instance) && b.AttemptID == attempt
	})
}
