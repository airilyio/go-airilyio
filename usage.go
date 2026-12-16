package airilyio

import (
	"context"
	"regexp"
	"time"
)

var (
	usageCursor  = regexp.MustCompile(`^use_[a-f0-9]{32}$`)
	ledgerCursor = regexp.MustCompile(`^ble_[a-f0-9]{32}$`)
	label        = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	eventID      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,95}$`)
	decimal      = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]{1,18})?$`)
	timestamp    = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,6})?Z$`)
)

// UsageOptions filters observations in [From, To). Use RFC3339 UTC strings
// with at most six fractional digits. Supply both Source and EventID or neither.
type UsageOptions struct {
	PageOptions
	InstanceID, Product, Meter, Source, EventID, From, To string
}

func usageTime(value string) (time.Time, bool) {
	if value == "" {
		return time.Time{}, true
	}
	t, err := time.Parse(time.RFC3339Nano, value)
	return t, err == nil && t.Year() > 0 && timestamp.MatchString(value)
}

type UsageEvent struct {
	Source        string    `json:"source"`
	EventID       string    `json:"event_id"`
	AccountID     string    `json:"account_id"`
	InstanceID    string    `json:"instance_id"`
	Product       string    `json:"product"`
	Meter         string    `json:"meter"`
	Quantity      string    `json:"quantity"`
	Unit          string    `json:"unit"`
	OccurredAt    time.Time `json:"occurred_at"`
	IntervalStart time.Time `json:"interval_start"`
	IntervalEnd   time.Time `json:"interval_end"`
	SchemaVersion int       `json:"schema_version"`
}

type UsagePage struct {
	Events     []UsageEvent `json:"events"`
	NextCursor string       `json:"next_cursor,omitempty"`
}

func (c *Client) ListUsageEvents(ctx context.Context, account string, opts UsageOptions) (UsagePage, error) {
	q := opts.query(usageCursor)
	from, fromOK := usageTime(opts.From)
	to, toOK := usageTime(opts.To)
	if !identifier.MatchString(account) || q == nil || !fromOK || !toOK ||
		opts.From != "" && opts.To != "" && !from.Before(to) ||
		opts.Product != "" && opts.Product != "scoplen" && opts.Product != "auth" ||
		opts.InstanceID != "" && !instanceID.MatchString(opts.InstanceID) ||
		opts.Meter != "" && !label.MatchString(opts.Meter) ||
		(opts.Source != "" || opts.EventID != "") && (!label.MatchString(opts.Source) || !eventID.MatchString(opts.EventID)) {
		return UsagePage{}, invalid()
	}
	for field, val := range map[string]string{"product": opts.Product, "meter": opts.Meter, "instance_id": opts.InstanceID, "source": opts.Source, "event_id": opts.EventID, "from": opts.From, "to": opts.To} {
		if val != "" {
			q.Set(field, val)
		}
	}
	r := request{path: accounts + "/" + account + "/usage", query: q}
	return call(ctx, c, r, func(page UsagePage, _ int) bool {
		for _, e := range page.Events {
			if e.AccountID != account || !instanceID.MatchString(e.InstanceID) || e.SchemaVersion != 1 || !decimal.MatchString(e.Quantity) ||
				!label.MatchString(e.Source) || !eventID.MatchString(e.EventID) || e.Product == "" || !label.MatchString(e.Unit) || !label.MatchString(e.Meter) ||
				e.OccurredAt.IsZero() || e.IntervalStart.IsZero() || e.IntervalEnd.IsZero() {
				return false
			}
		}
		return page.Events != nil && (page.NextCursor == "" || usageCursor.MatchString(page.NextCursor))
	})
}

// BillingLedger describes a test statement. All amounts and quantities are
// decimal strings so consumers can retain the exact values reported.
type BillingLedger struct {
	AccountID          string              `json:"account_id"`
	Book               string              `json:"book"`
	Currency           string              `json:"currency"`
	EntryCount         int64               `json:"entry_count"`
	Balance            string              `json:"balance"`
	Reserved           string              `json:"reserved"`
	Available          string              `json:"available"`
	Entries            []BillingEntry      `json:"entries"`
	NextCursor         string              `json:"next_cursor,omitempty"`
	ReservationWarning *ReservationWarning `json:"reservation_warning,omitempty"`
}

type ReservationWarning struct {
	Count        int64 `json:"count"`
	Reservations []struct {
		BudgetID   string `json:"budget_id"`
		InstanceID string `json:"instance_id"`
		Amount     string `json:"amount"`
		Shortfall  string `json:"shortfall"`
	} `json:"reservations"`
}

type BillingEntry struct {
	ID              string           `json:"id"`
	Kind            string           `json:"kind"`
	Reference       string           `json:"reference"`
	Amount          string           `json:"amount"`
	RecordedAt      time.Time        `json:"recorded_at"`
	ReversesID      string           `json:"reverses_id,omitempty"`
	InstanceID      string           `json:"instance_id,omitempty"`
	BudgetID        string           `json:"budget_id,omitempty"`
	Source          string           `json:"source,omitempty"`
	EventID         string           `json:"event_id,omitempty"`
	PriceVersionID  string           `json:"price_version_id,omitempty"`
	Pricing         *BillingPrice    `json:"pricing,omitempty"`
	LeaseSettlement *LeaseSettlement `json:"lease_settlement,omitempty"`
	LeaseOverrun    *LeaseOverrun    `json:"lease_overrun,omitempty"`
}

type BillingPrice struct {
	Product       string    `json:"product"`
	Offering      string    `json:"offering"`
	Region        string    `json:"region"`
	Meter         string    `json:"meter"`
	Unit          string    `json:"unit"`
	UnitPrice     string    `json:"unit_price"`
	Quantity      string    `json:"quantity"`
	EffectiveAt   time.Time `json:"effective_at"`
	IntervalStart time.Time `json:"interval_start,omitzero"`
	IntervalEnd   time.Time `json:"interval_end,omitzero"`
}

type LeaseSettlement struct {
	LeaseID         string `json:"lease_id"`
	PrimaryBudgetID string `json:"primary_budget_id"`
	Position        int    `json:"position"`
	RunCount        int    `json:"run_count"`
	ExactAmount     string `json:"exact_amount"`
}

type LeaseOverrun struct {
	LeaseID               string            `json:"lease_id"`
	ObservedQuantity      string            `json:"observed_quantity"`
	ObservedIntervalStart time.Time         `json:"observed_interval_start"`
	ObservedIntervalEnd   time.Time         `json:"observed_interval_end"`
	UnbilledSeconds       string            `json:"unbilled_seconds"`
	PlatformExposure      *PlatformExposure `json:"platform_exposure,omitempty"`
}

type PlatformExposure struct {
	Currency                   string `json:"currency"`
	ExactAmount                string `json:"exact_amount"`
	PeakUnitPrice              string `json:"peak_unit_price"`
	ObservedUpperBound         string `json:"observed_upper_bound"`
	ExpiryToObservationSeconds string `json:"expiry_to_observation_seconds"`
	Segments                   []struct {
		IntervalStart    time.Time `json:"interval_start"`
		IntervalEnd      time.Time `json:"interval_end"`
		Seconds          string    `json:"seconds"`
		PriceVersionID   string    `json:"price_version_id"`
		PriceEffectiveAt time.Time `json:"price_effective_at"`
		UnitPrice        string    `json:"unit_price"`
		ExactAmount      string    `json:"exact_amount"`
	} `json:"segments"`
}

// GetBillingLedger is available only on deployments with test billing.
func (c *Client) GetBillingLedger(ctx context.Context, account string, opts PageOptions) (BillingLedger, error) {
	q := opts.query(ledgerCursor)
	if !identifier.MatchString(account) || q == nil {
		return BillingLedger{}, invalid()
	}
	return call(ctx, c, request{path: accounts + "/" + account + "/billing/ledger", query: q}, func(b BillingLedger, _ int) bool {
		return b.AccountID == account && b.Book == "test" && b.Currency == "USD" && b.EntryCount >= int64(len(b.Entries)) && b.Entries != nil &&
			decimal.MatchString(b.Balance) && decimal.MatchString(b.Reserved) && decimal.MatchString(b.Available) &&
			(b.NextCursor == "" || ledgerCursor.MatchString(b.NextCursor))
	})
}
