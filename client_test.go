package airilyio_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/airilyio/go-airilyio"
)

const (
	testID    = "ins_0123456789abcdef0123456789abcdef"
	attemptID = "01978776-b7b8-742d-b428-cfbfcbe0fb7a"
	instance  = `{"id":"` + testID + `","account_id":"acct","product":"scoplen","offering":"personal","region":"local","availability_zone":"local-a","name":"Work","desired_state":"running","observed_state":"pending"}`
	operation = `{"id":"op_1","instance_id":"` + testID + `","status":"queued","created_at":"2026-02-12T12:00:00Z"}`
)

func setup(t *testing.T, handler http.HandlerFunc) *airilyio.Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	c, err := airilyio.New(server.URL, "example-credential")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func checkError(t *testing.T, err error, code string, uncertain bool) {
	t.Helper()
	var e *airilyio.Error
	if !errors.As(err, &e) || e.Code != code || e.Uncertain != uncertain {
		t.Fatalf("expected %s, uncertain=%v, got %v", code, uncertain, err)
	}
}

func TestOriginAndCredential(t *testing.T) {
	for _, origin := range []string{"", "//invalid", "http://example.invalid", "http://127.0.0.1.example.invalid", "https://user@api.invalid", "https://api.invalid/path", "https://api.invalid?", "https://api.invalid#", "https://api.invalid:65536", "https://api.invalid:0", "https://api.invalid//", "ftp://127.0.0.1"} {
		_, err := airilyio.New(origin, "example")
		checkError(t, err, "INVALID_ARGUMENT", false)
	}
	for _, token := range []string{"", "a b", "a\nb", strings.Repeat("a", 8193)} {
		_, err := airilyio.New("https://api.invalid", token)
		checkError(t, err, "INVALID_ARGUMENT", false)
	}
	for _, origin := range []string{"https://api.invalid/", "http://[::1]:8000", "http://127.0.0.1:8070"} {
		c, err := airilyio.New(origin, "example")
		if err != nil || strings.Contains(fmt.Sprintf("%#v %v", c, *c), "example") {
			t.Fatal("invalid origin handling or unsafe client formatting")
		}
	}
}

func TestResources(t *testing.T) {
	ctx := t.Context()
	c := setup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer example-credential" {
			t.Error("missing credential")
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/accounts":
			if r.URL.RawQuery != "after=first&limit=5" {
				t.Error("incorrect cursor")
			}
			io.WriteString(w, `{"data":{"accounts":[{"id":"acct","kind":"personal","name":"A"}],"next_cursor":"acct"}}`)
		case "GET /api/v1/accounts/acct/instances":
			fmt.Fprintf(w, `{"data":{"instances":[%s]}}`, instance)
		case "POST /api/v1/accounts/acct/instances":
			body, err := io.ReadAll(r.Body)
			if err != nil || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Idempotency-Key") != "work-1" ||
				string(body) != `{"product":"scoplen","offering":"personal","region":"local","name":"Work"}` {
				t.Error("incorrect creation request")
			}
			w.WriteHeader(202)
			fmt.Fprintf(w, `{"data":{"instance":%s,"operation":%s}}`, instance, operation)
		case "GET /api/v1/accounts/acct/instances/" + testID:
			fmt.Fprintf(w, `{"data":%s}`, instance)
		case "GET /api/v1/accounts/acct/operations/op_1":
			fmt.Fprintf(w, `{"data":%s}`, operation)
		case "GET /api/v1/accounts/acct/usage":
			if r.URL.Query().Get("event_id") != "A_1" || r.URL.Query().Get("instance_id") != testID || r.URL.Query().Get("from") != "2026-02-12T12:00:00Z" {
				t.Error("incorrect usage filter")
			}
			fmt.Fprintf(w, `{"data":{"events":[{"account_id":"acct","instance_id":"%s","product":"scoplen","source":"compute","event_id":"A_1","meter":"uptime","quantity":"0.000000001","unit":"seconds","interval_start":"2026-02-12T12:00:00Z","interval_end":"2026-02-12T12:01:00Z","occurred_at":"2026-02-12T12:01:01Z","schema_version":1}]}}`, testID)
		case "GET /api/v1/accounts/acct/billing/ledger":
			io.WriteString(w, `{"data":{"account_id":"acct","entry_count":0,"book":"test","currency":"USD","available":"0.000000000000000001","reserved":"0","balance":"0.000000000000000001","entries":[]}}`)
		default:
			t.Error("unexpected operation")
			w.WriteHeader(404)
		}
	})
	page, err := c.ListAccounts(ctx, airilyio.PageOptions{After: "first", Limit: 5})
	if err != nil || len(page.Accounts) != 1 || page.NextCursor != "acct" {
		t.Fatal("unexpected accounts page", err)
	}
	sub, err := c.CreateInstance(ctx, "acct", "work-1", airilyio.CreateInstanceRequest{Product: "scoplen", Offering: "personal", Region: "local", Name: "Work"})
	if err != nil || sub.Instance.ID != testID || sub.Operation.ID != "op_1" {
		t.Fatal("missing receipt", err)
	}
	instances, err := c.ListInstances(ctx, "acct", airilyio.PageOptions{})
	if err != nil || len(instances.Instances) != 1 {
		t.Fatal("unexpected instance page", err)
	}
	current, err := c.GetInstance(ctx, "acct", testID)
	if err != nil || current.ID != testID {
		t.Fatal("missing instance", err)
	}
	op, err := c.GetOperation(ctx, "acct", "op_1")
	if err != nil || op.Status != "queued" {
		t.Fatal("unexpected operation status", err)
	}
	usage, err := c.ListUsageEvents(ctx, "acct", airilyio.UsageOptions{InstanceID: testID, From: "2026-02-12T12:00:00Z", Source: "compute", EventID: "A_1"})
	if err != nil || len(usage.Events) != 1 || usage.Events[0].Quantity != "0.000000001" {
		t.Fatal("quantity changed", err)
	}
	ledger, err := c.GetBillingLedger(ctx, "acct", airilyio.PageOptions{})
	if err != nil || ledger.Balance != "0.000000000000000001" {
		t.Fatal("balance changed", err)
	}
}

func TestTeamBinding(t *testing.T) {
	path := "/api/v1/accounts/acct/instances/" + testID + "/organization-binding"
	var retries atomic.Int32
	c := setup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength != 0 || r.Header.Get("Content-Type") != "" {
			t.Error("expected empty request")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET " + path:
			io.WriteString(w, `{"data":null}`)
		case "POST " + path + "s":
			if r.Header.Get("Idempotency-Key") != "link-1" {
				t.Error("missing idempotency key")
			}
			w.WriteHeader(201)
			fmt.Fprintf(w, `{"data":{"id":"%s","cloud_origin":"https://service.invalid","deployment_origin":"https://native.invalid","allocation_id":"%s","cloud_account_id":"acct","expires_at":"2026-02-12T12:00:00Z","console_url":"https://service.invalid/scoplen/instances/%s"}}`, attemptID, testID, testID)
		case "POST " + path + "s/" + attemptID + "/complete":
			if r.Header.Get("Idempotency-Key") != "" {
				t.Error("completion must use the attempt ID only")
			}
			if retries.Add(1) == 1 {
				w.WriteHeader(202)
				io.WriteString(w, `{"data":{"status":"pending"}}`)
				return
			}
			fmt.Fprintf(w, `{"data":{"instance_id":"%s","cloud_account_id":"acct","deployment_origin":"https://native.invalid","attempt_id":"%s","organization_id":"01978776-b7b8-742d-b428-cfbfcbe0fb7d","redeemed_at":"2026-02-12T12:00:00Z","bound_at":"2026-02-12T12:00:01Z"}}`, testID, attemptID)
		default:
			t.Error("unexpected path")
			w.WriteHeader(404)
		}
	})
	ctx := t.Context()
	b, err := c.GetTeamOrganizationBinding(ctx, "acct", testID)
	if err != nil || b != nil {
		t.Fatal("expected unbound", err)
	}
	attempt, err := c.StartTeamOrganizationBinding(ctx, "acct", testID, "link-1")
	if err != nil || attempt.ID != attemptID || strings.Contains(fmt.Sprintf("%#v", attempt), "/scoplen/instances/") {
		t.Fatal("invalid or unsafe attempt", err)
	}
	pending, err := c.CompleteTeamOrganizationBinding(ctx, "acct", testID, attemptID)
	if err != nil || pending.Status != "pending" {
		t.Fatal("expected pending", err)
	}
	done, err := c.CompleteTeamOrganizationBinding(ctx, "acct", testID, attemptID)
	if err != nil || done.AttemptID != attemptID || done.OrganizationID == "" {
		t.Fatal("expected association", err)
	}
}

func TestTeamBindingRequiresCloudInstanceURL(t *testing.T) {
	const cloud = "https://service.invalid"
	const native = "https://native.invalid"
	const path = "/scoplen/instances/" + testID
	for _, tc := range []struct{ origin, deployment, target string }{
		{cloud, native, native + "/bind-team#" + attemptID},
		{cloud, native, cloud + "/scoplen/instances/other"},
		{"http://127.0.0.1", native, "http://127.0.0.1" + path},
		{cloud, "http://[::1]", cloud + path},
		{cloud, "https://native.invalid:443", cloud + path},
		{cloud, "https://Native.invalid", cloud + path},
		{cloud, "https://native..invalid", cloud + path},
		{cloud, "https://127.1", cloud + path},
		{cloud, "https://[::ffff:192.0.2.1]", cloud + path},
	} {
		c := setup(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(201)
			fmt.Fprintf(w, `{"data":{"id":"%s","cloud_origin":"%s","deployment_origin":"%s","allocation_id":"%s","cloud_account_id":"acct","expires_at":"2026-02-12T12:00:00Z","console_url":"%s"}}`, attemptID, tc.origin, tc.deployment, testID, tc.target)
		})
		_, err := c.StartTeamOrganizationBinding(t.Context(), "acct", testID, "link-1")
		checkError(t, err, "INVALID_RESPONSE", true)
	}
}

func TestTeamBindingCanonicalOrigins(t *testing.T) {
	for _, origin := range []string{"https://[::1]:8443", "https://[::ffff:c000:201]", "https://127.0.0.1", "https://native.invalid"} {
		c := setup(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"data":{"instance_id":"%s","cloud_account_id":"acct","deployment_origin":"%s","attempt_id":"%s","organization_id":"01978776-b7b8-742d-b428-cfbfcbe0fb7d","redeemed_at":"2026-02-12T12:00:00Z","bound_at":"2026-02-12T12:00:01Z"}}`, testID, origin, attemptID)
		})
		v, err := c.GetTeamOrganizationBinding(t.Context(), "acct", testID)
		if err != nil || v == nil || v.DeploymentOrigin != origin {
			t.Error("valid hosted origin rejected", err)
		}
	}
}

func TestBindingReauthorizationMayFollowNativeWork(t *testing.T) {
	for _, status := range []int{401, 404, 409} {
		c := setup(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			io.WriteString(w, `{"error":{"code":"NOT_FOUND"}}`)
		})
		_, err := c.StartTeamOrganizationBinding(t.Context(), "acct", testID, "link-1")
		checkError(t, err, "NOT_FOUND", true)
		_, err = c.CompleteTeamOrganizationBinding(t.Context(), "acct", testID, attemptID)
		checkError(t, err, "NOT_FOUND", true)
		_, err = c.GetTeamOrganizationBinding(t.Context(), "acct", testID)
		checkError(t, err, "NOT_FOUND", false)
	}
}

func TestNoRequestForInvalidInputs(t *testing.T) {
	c := setup(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	ctx := t.Context()
	_, err := c.ListInstances(ctx, "../a", airilyio.PageOptions{})
	checkError(t, err, "INVALID_ARGUMENT", false)
	_, err = c.GetOperation(ctx, "acct", "op_1?test")
	checkError(t, err, "INVALID_ARGUMENT", false)
	_, err = c.CreateInstance(ctx, "acct", "", airilyio.CreateInstanceRequest{Product: "auth", Offering: "instance", Region: "local", Name: "A"})
	checkError(t, err, "INVALID_ARGUMENT", false)
	_, err = c.ListAccounts(ctx, airilyio.PageOptions{Limit: 51})
	checkError(t, err, "INVALID_ARGUMENT", false)
	for _, q := range []airilyio.UsageOptions{{Source: "compute"}, {EventID: "abc"}, {From: "2026-02-12T12:00:00+08:00"}, {From: "2026-02-12T12:00:00Z", To: "2026-02-12T12:00:00Z"}} {
		_, err := c.ListUsageEvents(ctx, "acct", q)
		checkError(t, err, "INVALID_ARGUMENT", false)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = c.ListAccounts(canceled, airilyio.PageOptions{})
	if !errors.Is(err, context.Canceled) {
		t.Fatal("expected cancellation")
	}
}

func TestSafeErrorsAndNoWriteReplay(t *testing.T) {
	for _, tc := range []struct {
		status  int
		body    string
		code    string
		unknown bool
	}{
		{401, `{"error":{"code":"UNAUTHENTICATED"}}`, "UNAUTHENTICATED", false},
		{403, "unknown response", "HTTP_ERROR", true},
		{429, `{"error":{"code":"PERSONAL_ACTIVATION_RATE_LIMITED"}}`, "PERSONAL_ACTIVATION_RATE_LIMITED", false},
		{307, "", "HTTP_ERROR", true},
		{503, `{"error":{"code":"example-credential"}}`, "HTTP_ERROR", true},
		{202, `{"data":null}`, "INVALID_RESPONSE", true},
		{202, `{"data":{"instance":{},"operation":{}}}`, "INVALID_RESPONSE", true},
		{202, strings.Repeat("x", 4<<20+1), "INVALID_RESPONSE", true},
	} {
		t.Run(tc.code, func(t *testing.T) {
			var calls atomic.Int32
			c := setup(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Location", "/unexpected")
				if tc.status == 429 {
					w.Header().Set("Retry-After", "17")
				}
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			})
			_, err := c.CreateInstance(t.Context(), "acct", "work-1", airilyio.CreateInstanceRequest{Product: "scoplen", Offering: "personal", Region: "local", Name: "Work"})
			checkError(t, err, tc.code, tc.unknown)
			if tc.status == 429 && err.(*airilyio.Error).RetryAfterSeconds != 17 {
				t.Error("missing delay")
			}
			if calls.Load() != 1 || strings.Contains(err.Error(), "credential") {
				t.Error("retried the write or echoed private data")
			}
		})
	}
}
