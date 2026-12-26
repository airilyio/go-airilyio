package airilyio_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/airilyio/go-airilyio"
)

const (
	retirementPath      = "/api/v1/accounts/acct/instances/" + testID + "/retirement"
	retirementRead      = `{"data":{"instance_id":"` + testID + `","revision":0,"state":"active","deletion_protected":false,"grace_seconds":3600,"can_cancel":false,"can_manage":true}}`
	retirementScheduled = `{"data":{"instance_id":"` + testID + `","revision":1,"state":"scheduled","deletion_protected":false,"grace_seconds":3600,"can_cancel":true,"can_manage":true,"due_at":"2026-02-12T12:00:00Z"}}`
)

func TestGetInstanceRetirement(t *testing.T) {
	for _, body := range []string{retirementRead, strings.Replace(retirementScheduled, `"can_manage":true`, `"can_manage":false`, 1)} {
		c := setup(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.RequestURI != retirementPath || r.Header.Get("Idempotency-Key") != "" || r.ContentLength != 0 {
				t.Error("incorrect retirement lookup")
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, body)
		})
		v, err := c.GetInstanceRetirement(t.Context(), "acct", testID)
		if err != nil || v.InstanceID != testID || v.DeletionProtected || v.GraceSeconds != 3600 {
			t.Fatal("invalid retirement", err)
		}
		if body == retirementRead {
			if v.Revision != 0 || v.State != "active" || !v.CanManage || v.CanCancel || !v.DueAt.IsZero() {
				t.Fatal("unexpected initial state")
			}
		} else if v.Revision != 1 || v.State != "scheduled" || v.CanManage || !v.CanCancel || v.DueAt.IsZero() {
			t.Fatal("incorrect cancellation window or caller authority")
		}
	}
}

func TestChangeInstanceRetirement(t *testing.T) {
	for _, tc := range []struct {
		action, confirmation, payload, response string
		revision                                int64
	}{
		{"schedule", testID, `{"action":"schedule","revision":0,"confirmation":"` + testID + `"}`, retirementScheduled, 0},
		{"unprotect", testID, `{"action":"unprotect","revision":1,"confirmation":"` + testID + `"}`, strings.Replace(retirementRead, `"revision":0`, `"revision":2`, 1), 1},
		{"protect", "", `{"action":"protect","revision":0}`, strings.NewReplacer(`"revision":0`, `"revision":1`, `"deletion_protected":false`, `"deletion_protected":true`).Replace(retirementRead), 0},
		{"cancel", "", `{"action":"cancel","revision":1}`, strings.Replace(retirementRead, `"revision":0`, `"revision":3`, 1), 1},
	} {
		t.Run(tc.action, func(t *testing.T) {
			c := setup(t, func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil || r.Method != "POST" || r.RequestURI != retirementPath || r.Header.Get("Content-Type") != "application/json" ||
					r.Header.Get("Idempotency-Key") != "key-1" || r.Header.Get("Authorization") != "Bearer example-credential" || string(body) != tc.payload {
					t.Error("incorrect retirement request")
				}
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, tc.response)
			})
			v, err := c.ChangeInstanceRetirement(t.Context(), "acct", testID, "key-1", airilyio.ChangeInstanceRetirementRequest{
				Action: tc.action, Revision: tc.revision, Confirmation: tc.confirmation,
			})
			var expected struct{ Data airilyio.InstanceRetirement }
			if err != nil || json.Unmarshal([]byte(tc.response), &expected) != nil || v != expected.Data {
				t.Fatal("unexpected retirement state", err)
			}
		})
	}
}

func TestRetirementInvalidInputs(t *testing.T) {
	c := setup(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected retirement request") })
	_, err := c.GetInstanceRetirement(t.Context(), "acct", "../"+testID)
	checkError(t, err, "INVALID_ARGUMENT", false)
	for _, tc := range []struct {
		account, id, key, action, confirm string
		revision                          int64
	}{
		{"../wrong", testID, "key", "protect", "", 0},
		{"acct", "other", "key", "protect", "", 0},
		{"acct", testID, "", "protect", "", 0},
		{"acct", testID, "key", "cancel", "", -1},
		{"acct", testID, "key", "schedule", "", 0},
		{"acct", testID, "key", "unprotect", testID + " ", 0},
		{"acct", testID, "key", "protect", testID, 0},
		{"acct", testID, "key", "cancel", testID, 0},
		{"acct", testID, "key", "destroy", testID, 0},
	} {
		_, err := c.ChangeInstanceRetirement(t.Context(), tc.account, tc.id, tc.key, airilyio.ChangeInstanceRetirementRequest{
			Action: tc.action, Revision: tc.revision, Confirmation: tc.confirm,
		})
		checkError(t, err, "INVALID_ARGUMENT", false)
	}
}

func TestRetirementRequiresCompleteResponse(t *testing.T) {
	for _, field := range []string{`"can_manage":true,`, `"can_cancel":true,`, `"deletion_protected":false,`, `"revision":1,`, `"grace_seconds":3600,`, `"state":"scheduled",`, testID} {
		c := setup(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, strings.Replace(retirementScheduled, field, "", 1))
		})
		_, err := c.GetInstanceRetirement(t.Context(), "acct", testID)
		checkError(t, err, "INVALID_RESPONSE", false)
	}
}

func TestRetirementWriteFailures(t *testing.T) {
	for _, tc := range []struct {
		status     int
		body, code string
		uncertain  bool
	}{
		{409, `{"error":{"code":"RETIREMENT_CONFLICT"}}`, "RETIREMENT_CONFLICT", false},
		{409, `{"error":{"code":"IDEMPOTENCY_CONFLICT"}}`, "IDEMPOTENCY_CONFLICT", false},
		{503, `{"error":{"code":"UNAVAILABLE"}}`, "UNAVAILABLE", true},
		{202, retirementScheduled, "INVALID_RESPONSE", true},
		{200, retirementRead, "INVALID_RESPONSE", true},
		{200, strings.Replace(retirementScheduled, testID, "ins_1123456789abcdef0123456789abcdef", 1), "INVALID_RESPONSE", true},
	} {
		var calls atomic.Int32
		c := setup(t, func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(tc.status)
			io.WriteString(w, tc.body)
		})
		_, err := c.ChangeInstanceRetirement(t.Context(), "acct", testID, "key-1", airilyio.ChangeInstanceRetirementRequest{Action: "schedule", Confirmation: testID})
		checkError(t, err, tc.code, tc.uncertain)
		if calls.Load() != 1 {
			t.Error("unexpected replay")
		}
	}
}
