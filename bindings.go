package airilyio

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
var bindingHostLabel = regexp.MustCompile(`^[a-z0-9_][a-z0-9_-]{0,62}$`)
var numericSuffix = regexp.MustCompile(`^(?:[0-9]+|0x[0-9a-f]*)$`)

// Hosted links must use canonical HTTPS origins, even when the SDK itself
// talks to a loopback API. Do not let a browser reinterpret an address.
func validBindingOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 253 || raw != "https://"+u.Host || strings.HasSuffix(raw, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 || n == 443 || port != strconv.FormatUint(n, 10) {
			return false
		}
	}
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); err == nil {
		if strings.HasPrefix(u.Host, "[") != ip.Is6() {
			return false
		}
		if ip.Is4In6() {
			v4 := ip.Unmap().As4()
			return host == fmt.Sprintf("::ffff:%x:%x", binary.BigEndian.Uint16(v4[:2]), binary.BigEndian.Uint16(v4[2:]))
		}
		return host == ip.String()
	}
	labels := strings.Split(strings.TrimSuffix(host, "."), ".")
	if strings.HasPrefix(u.Host, "[") || numericSuffix.MatchString(labels[len(labels)-1]) {
		return false
	}
	for _, label := range labels {
		if !bindingHostLabel.MatchString(label) || strings.HasSuffix(label, "-") {
			return false
		}
	}
	return true
}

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
		uuid.MatchString(b.OrganizationID) && validBindingOrigin(b.DeploymentOrigin) && !b.RedeemedAt.IsZero() && !b.BoundAt.IsZero()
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
		return uuid.MatchString(a.ID) && validBindingOrigin(a.CloudOrigin) && validBindingOrigin(a.DeploymentOrigin) && a.AllocationID == instance &&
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
