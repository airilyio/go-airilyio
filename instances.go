package airilyio

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const accounts = "/api/v1/accounts"

var (
	identifier = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,95}$`)
	instanceID = regexp.MustCompile(`^(ins_[a-f0-9]{32}|i-spl-[st][a-z0-9]{17}|i-spl-ha[a-z0-9]{16})$`)
	locationID = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
)

// PageOptions selects a single page. Zero Limit requests the server default.
// Pass NextCursor back unchanged with the same account and filters.
type PageOptions struct {
	Limit int
	After string
}

func (p PageOptions) query(cursor *regexp.Regexp) url.Values {
	q := make(url.Values)
	if p.Limit < 0 || p.Limit > 50 || p.After != "" && !cursor.MatchString(p.After) {
		return nil
	}
	if p.After != "" {
		q.Set("after", p.After)
	}
	if p.Limit > 0 {
		q.Set("limit", strconv.Itoa(p.Limit))
	}
	return q
}

type Account struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type AccountPage struct {
	Accounts   []Account `json:"accounts"`
	NextCursor string    `json:"next_cursor,omitempty"`
}

type Instance struct {
	ID               string `json:"id"`
	IUI              string `json:"iui,omitempty"`
	AccountID        string `json:"account_id"`
	Product          string `json:"product"`
	Offering         string `json:"offering"`
	Region           string `json:"region"`
	AvailabilityZone string `json:"availability_zone"`
	Name             string `json:"name"`
	DesiredState     string `json:"desired_state"`
	ObservedState    string `json:"observed_state"`
	Endpoint         string `json:"endpoint,omitempty"`
	RuntimeImage     string `json:"runtime_image,omitempty"`
}

func (i Instance) valid(account string) bool {
	return instanceID.MatchString(i.ID) && i.AccountID == account && i.Product != "" && i.Offering != "" &&
		i.Name != "" && i.Region != "" && i.AvailabilityZone != "" && i.DesiredState != "" && i.ObservedState != ""
}

type InstancePage struct {
	Instances  []Instance `json:"instances"`
	NextCursor string     `json:"next_cursor,omitempty"`
}

type CreateInstanceRequest struct {
	Product          string `json:"product"`
	Offering         string `json:"offering"`
	Region           string `json:"region"`
	AvailabilityZone string `json:"availability_zone,omitempty"`
	Name             string `json:"name"`
}

func (r CreateInstanceRequest) valid() bool {
	product := r.Product == "scoplen" && (r.Offering == "personal" || r.Offering == "team") ||
		r.Product == "auth" && r.Offering == "instance"
	return product && len(r.Region) <= 63 && locationID.MatchString(r.Region) &&
		(r.AvailabilityZone == "" || len(r.AvailabilityZone) <= 63 && locationID.MatchString(r.AvailabilityZone)) &&
		r.Name != "" && len(r.Name) <= 120 && utf8.ValidString(r.Name) && strings.TrimSpace(r.Name) == r.Name && !strings.ContainsFunc(r.Name, unicode.IsControl)
}

type Operation struct {
	ID         string    `json:"id"`
	InstanceID string    `json:"instance_id"`
	Status     string    `json:"status"`
	ErrorCode  string    `json:"error_code,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

func (o Operation) valid() bool {
	return identifier.MatchString(o.ID) && instanceID.MatchString(o.InstanceID) && o.Status != "" && !o.CreatedAt.IsZero()
}

type Submission struct {
	Instance  Instance  `json:"instance"`
	Operation Operation `json:"operation"`
}

func (c *Client) ListAccounts(ctx context.Context, opts PageOptions) (AccountPage, error) {
	q := opts.query(identifier)
	if q == nil {
		return AccountPage{}, invalid()
	}
	return call(ctx, c, request{path: accounts, query: q}, func(page AccountPage, _ int) bool {
		for _, a := range page.Accounts {
			if !identifier.MatchString(a.ID) || a.Name == "" || a.Kind == "" {
				return false
			}
		}
		return page.Accounts != nil && (page.NextCursor == "" || identifier.MatchString(page.NextCursor))
	})
}

func (c *Client) ListInstances(ctx context.Context, account string, opts PageOptions) (InstancePage, error) {
	q := opts.query(identifier)
	if !identifier.MatchString(account) || q == nil {
		return InstancePage{}, invalid()
	}
	return call(ctx, c, request{path: accounts + "/" + account + "/instances", query: q}, func(page InstancePage, _ int) bool {
		for _, i := range page.Instances {
			if !i.valid(account) {
				return false
			}
		}
		return page.Instances != nil && (page.NextCursor == "" || identifier.MatchString(page.NextCursor))
	})
}

func (c *Client) GetInstance(ctx context.Context, account, id string) (Instance, error) {
	if !identifier.MatchString(account) || !instanceID.MatchString(id) {
		return Instance{}, invalid()
	}
	return call(ctx, c, request{path: accounts + "/" + account + "/instances/" + id}, func(i Instance, _ int) bool {
		return i.valid(account) && (i.ID == id || i.IUI == id)
	})
}

// CreateInstance submits one request. A successful response is a receipt.
// Inspect Operation.Status before treating the instance as running.
func (c *Client) CreateInstance(ctx context.Context, account, key string, in CreateInstanceRequest) (Submission, error) {
	if !identifier.MatchString(account) || !identifier.MatchString(key) || !in.valid() {
		return Submission{}, invalid()
	}
	r := request{path: accounts + "/" + account + "/instances", key: key, input: &in, accepted: 202}
	return call(ctx, c, r, func(s Submission, _ int) bool {
		return s.Instance.valid(account) && s.Operation.valid() && s.Instance.ID == s.Operation.InstanceID &&
			s.Instance.Product == in.Product && s.Instance.Offering == in.Offering
	})
}

func (c *Client) GetOperation(ctx context.Context, account, id string) (Operation, error) {
	if !identifier.MatchString(account) || !identifier.MatchString(id) {
		return Operation{}, invalid()
	}
	return call(ctx, c, request{path: accounts + "/" + account + "/operations/" + id}, func(o Operation, _ int) bool {
		return o.valid() && o.ID == id
	})
}
