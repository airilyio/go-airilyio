// Package airilyio provides a client for the airily.io v1 developer API.
// Give each client the intended deployment origin and a short-lived platform
// access token. All methods are safe for concurrent use.
package airilyio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const Version = "0.1.0"
const maxBody = 4 << 20

// Client has no ambient account or implicit credential discovery.
type Client struct {
	origin string
	token  string
}

func (Client) Format(state fmt.State, _ rune) { _, _ = io.WriteString(state, "airilyio.Client") }

// Error excludes request headers, URLs, response text and credential material.
// Uncertain means an operation could already have taken effect.
type Error struct {
	Code              string `json:"code"`
	Status            int    `json:"status"`
	Uncertain         bool   `json:"uncertain"`
	RetryAfterSeconds int    `json:"retry_after_seconds,omitempty"`
	cause             error
}

func (e *Error) Error() string {
	if e.Uncertain {
		return "airily.io: " + e.Code + " (write outcome unknown)"
	}
	return "airily.io: " + e.Code
}

func (e *Error) Unwrap() error { return e.cause }

func invalid() *Error { return &Error{Code: "INVALID_ARGUMENT"} }

var bearer = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)

func validOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || strings.ContainsAny(raw, "?#%\\") || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if u.Port() != "" {
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || port == 0 {
			return false
		}
	}
	return u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")
}

// New accepts an HTTPS origin without a path. Local development may use an
// HTTP loopback IP address. Each request has a 20 second upper bound.
func New(origin, token string) (*Client, error) {
	origin = strings.TrimSuffix(origin, "/")
	if !validOrigin(origin) || len(token) > 8192 || !bearer.MatchString(token) {
		return nil, invalid()
	}
	return &Client{origin: origin, token: token}, nil
}

// Go's HTTP transport may replay requests carrying an Idempotency-Key on
// connection failure. Use a fresh, non-multiplexed connection for writes.
func transport(write bool) *http.Transport {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetHTTP2(!write)
	return &http.Transport{Protocols: protocols, DisableKeepAlives: write, IdleConnTimeout: 30 * time.Second,
		MaxResponseHeaderBytes: 64 << 10, TLSHandshakeTimeout: 10 * time.Second}
}

var reads, writes = transport(false), transport(true)

func responseCode(body []byte) string {
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &envelope) == nil {
		switch code := envelope.Error.Code; code {
		case "INVALID_QUERY", "INVALID_CURSOR", "INVALID_REQUEST", "INVALID_AVAILABILITY_ZONE",
			"UNAUTHENTICATED", "NOT_FOUND", "IDEMPOTENCY_CONFLICT", "ORGANIZATION_BINDING_CONFLICT", "RETIREMENT_CONFLICT",
			"OFFERING_UNAVAILABLE", "PERSONAL_ALREADY_ALLOCATED", "PERSONAL_CAPACITY_EXHAUSTED",
			"PERSONAL_ACTIVATION_RATE_LIMITED", "UNAVAILABLE":
			return code
		}
	}
	return "HTTP_ERROR"
}

type request struct {
	path  string
	query url.Values
	key   string
	input any
	// A nonzero status specifies the expected write response.
	accepted int
}

// Each operation checks its success response before returning it. A completion
// can also return 202 pending. Only a binding lookup can return a null result.
func call[T any](ctx context.Context, c *Client, r request, valid func(T, int) bool) (T, error) {
	var zero T
	if c == nil || c.token == "" || ctx == nil {
		return zero, invalid()
	}
	write := r.accepted != 0
	method, tx := http.MethodGet, reads
	if write {
		method, tx = http.MethodPost, writes
	}
	var body io.Reader
	if r.input != nil {
		payload, err := json.Marshal(r.input)
		if err != nil {
			return zero, invalid()
		}
		body = bytes.NewReader(payload)
	}
	target := c.origin + r.path
	if len(r.query) > 0 {
		target += "?" + r.query.Encode()
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return zero, invalid()
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "airilyio-go/"+Version)
	if r.key != "" {
		req.Header.Set("Idempotency-Key", r.key)
	}
	if r.input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// RoundTrip performs one exchange and does not follow redirects.
	resp, err := tx.RoundTrip(req)
	if err != nil {
		return zero, &Error{Code: "TRANSPORT_ERROR", Uncertain: write, cause: ctx.Err()}
	}
	defer resp.Body.Close()
	status := resp.StatusCode
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(data) > maxBody {
		return zero, &Error{Status: status, Code: "INVALID_RESPONSE", Uncertain: write, cause: ctx.Err()}
	}
	if status < 200 || status >= 300 {
		seconds, _ := strconv.ParseUint(resp.Header.Get("Retry-After"), 10, 31)
		// A binding write can reach the native service before a second
		// authorization or consistency check fails on the platform.
		binding := write && r.input == nil
		code := responseCode(data)
		uncertain := write && (code == "HTTP_ERROR" || status < 400 || status == 408 || status >= 500) ||
			binding && (status == 401 || status == 404 || status == 409)
		return zero, &Error{Status: status, Code: code, Uncertain: uncertain, RetryAfterSeconds: int(seconds)}
	}
	contentType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	var envelope struct {
		Data  json.RawMessage `json:"data"`
		Error json.RawMessage `json:"error"`
	}
	var result T
	pendingBinding := r.input == nil && r.accepted == http.StatusOK && status == http.StatusAccepted
	if (!write && status != http.StatusOK) || (write && status != r.accepted && !pendingBinding) ||
		contentType != "application/json" || json.Unmarshal(data, &envelope) != nil || envelope.Error != nil ||
		json.Unmarshal(envelope.Data, &result) != nil || !valid(result, status) {
		return zero, &Error{Code: "INVALID_RESPONSE", Status: status, Uncertain: write}
	}
	return result, nil
}
