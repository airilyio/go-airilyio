package airilyio

import (
	"context"
	"net/http"
	"time"
)

// InstanceRetirement reports the current state of a hosted Scoplen Personal
// instance. Cancellation requires both CanCancel and CanManage.
type InstanceRetirement struct {
	InstanceID         string    `json:"instance_id"`
	Revision           int64     `json:"revision"`
	DeletionProtected  bool      `json:"deletion_protected"`
	State              string    `json:"state"`
	DueAt              time.Time `json:"due_at,omitzero"`
	ActivationDeadline time.Time `json:"activation_deadline,omitzero"`
	CanCancel          bool      `json:"can_cancel"`
	RetiredAt          time.Time `json:"retired_at,omitzero"`
	GraceSeconds       int64     `json:"grace_seconds"`
	CanManage          bool      `json:"can_manage"`
}

// ChangeInstanceRetirementRequest applies one action to the observed revision.
// Supply the exact instance ID in Confirmation for unprotect and schedule.
// Leave Confirmation empty for protect and cancel.
type ChangeInstanceRetirementRequest struct {
	Action       string `json:"action"`
	Revision     int64  `json:"revision"`
	Confirmation string `json:"confirmation,omitempty"`
}

func (in ChangeInstanceRetirementRequest) valid(instance string) bool {
	if in.Revision < 0 {
		return false
	}
	switch in.Action {
	case "unprotect", "schedule":
		return in.Confirmation == instance
	case "protect", "cancel":
		return in.Confirmation == ""
	}
	return false
}

// Distinguish missing safety fields from an explicit false or revision zero.
type retirementResponse struct {
	InstanceRetirement
	Revision          *int64 `json:"revision"`
	DeletionProtected *bool  `json:"deletion_protected"`
	CanCancel         *bool  `json:"can_cancel"`
	CanManage         *bool  `json:"can_manage"`
}

func (c *Client) retirement(ctx context.Context, account, instance string, r request, after int64) (InstanceRetirement, error) {
	if !identifier.MatchString(account) || !instanceID.MatchString(instance) {
		return InstanceRetirement{}, invalid()
	}
	r.path = accounts + "/" + account + "/instances/" + instance + "/retirement"
	data, err := call(ctx, c, r, func(v retirementResponse, _ int) bool {
		switch v.State {
		case "active", "scheduled", "review", "retired":
			return v.InstanceID == instance && v.Revision != nil && *v.Revision > after &&
				v.CanManage != nil && v.CanCancel != nil && v.DeletionProtected != nil &&
				v.GraceSeconds >= 3600 && v.GraceSeconds <= 31536000
		}
		return false
	})
	if err != nil {
		return InstanceRetirement{}, err
	}
	out := data.InstanceRetirement
	out.Revision, out.DeletionProtected = *data.Revision, *data.DeletionProtected
	out.CanCancel, out.CanManage = *data.CanCancel, *data.CanManage
	return out, nil
}

// GetInstanceRetirement reads protection, deadlines and current authority.
// Use the canonical ID returned by ListInstances or GetInstance.
func (c *Client) GetInstanceRetirement(ctx context.Context, account, instance string) (InstanceRetirement, error) {
	return c.retirement(ctx, account, instance, request{}, -1)
}

// ChangeInstanceRetirement submits a single change using a persisted
// idempotency key. An exact replay returns the latest state of the instance.
func (c *Client) ChangeInstanceRetirement(ctx context.Context, account, instance, key string, in ChangeInstanceRetirementRequest) (InstanceRetirement, error) {
	if !identifier.MatchString(key) || !in.valid(instance) {
		return InstanceRetirement{}, invalid()
	}
	r := request{key: key, input: in, accepted: http.StatusOK}
	return c.retirement(ctx, account, instance, r, in.Revision)
}
