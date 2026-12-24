// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-06-22

// Package client is a stateless HTTP client for the Harbor API. It speaks the
// Harbor wire contract: JSON request/response bodies, the standard response
// envelopes, and the typed error model. See docs/conventions.md in the API
// repo for the authoritative contract.
package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Client talks to a single Harbor API base URL using a bearer access token.
// The zero value is not usable; construct one with NewClient.
type Client struct {
	// BaseURL includes the /api/v1 prefix (e.g. https://app.harbor.my/api/v1).
	// Domain method paths are relative to it.
	BaseURL string

	// AccessToken is the bearer token sent on protected requests. It may be
	// empty for public endpoints (login, password reset, public share, ops).
	AccessToken string

	// HTTPClient performs the requests. Defaults to a 30s-timeout client. A
	// streamed download uses it without that timeout (see sendStreaming).
	HTTPClient *http.Client

	// StorageHTTPClient performs direct-to-storage transfers: the presigned part
	// PUTs of a large import, presigned file uploads, and presigned downloads
	// (FetchURL). It is separate from HTTPClient because that one's 30-second
	// timeout is sized for small JSON calls and a big file on an ordinary
	// connection takes longer than that. It carries no overall timeout: a part
	// upload is bounded by the request context (Ctrl-C) and by the presigned URL's
	// own expiry, and a file upload or a download by the stall timeout.
	StorageHTTPClient *http.Client

	// StallTimeout is how long a streamed transfer may go without moving a byte
	// before it is given up. Zero means one minute.
	StallTimeout time.Duration

	// Verbose, when true, makes callers surface request ids / HTTP status.
	Verbose bool

	// OnUnauthorized, when set, is invoked once when a protected request fails
	// with 401 invalid_token. It should refresh the token, persist the rotated
	// pair, and return the new access token. ok=false aborts the retry. This is
	// how transparent token refresh is wired without a config import cycle.
	OnUnauthorized func() (newAccessToken string, ok bool)

	// LastRequestID holds the X-Request-Id of the most recent response, for
	// verbose error reporting.
	LastRequestID string

	// refreshMu serializes refresh attempts so two requests can never rotate
	// the same refresh token concurrently (which would revoke the family).
	refreshMu sync.Mutex
}

// clientPlatform identifies this client to the API via the X-Harbor-Platform
// header on every request. The backend uses it to attribute in-app Contact
// Support requests (and analytics) to the platform they originated from.
//
// The exact string matters. The server's supportedPlatforms allowlist
// (internal/analytics/analytics.go) is CLOSED: it maps "cli" → "cli", and
// silently drops anything else to the "api" fallback rather than rejecting the
// request. So a plausible-looking near-miss like "harbor-cli" would leave every
// CLI request indistinguishable from a generic API call while looking correct
// from this side. TestPlatformHeaderOnEveryTransport asserts the literal value
// for that reason.
//
// There is deliberately no version alongside it: no Harbor client sends one, and
// the server defines no version header. Client version reaches the server in the
// support request body as app_version (see cmd/support.go), not on the wire.
const clientPlatform = "cli"

// NewClient creates a Harbor API client for the given base URL and access
// token. The base URL is trimmed of any trailing slash.
func NewClient(baseURL, accessToken string) *Client {
	return &Client{
		BaseURL:     strings.TrimRight(baseURL, "/"),
		AccessToken: accessToken,
		HTTPClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		StorageHTTPClient: &http.Client{},
	}
}

// storageClient returns the client used for direct-to-storage transfers,
// falling back to the request client when a hand-built Client left it nil so a
// zero-value field can never nil-panic mid-upload.
func (c *Client) storageClient() *http.Client {
	if c.StorageHTTPClient != nil {
		return c.StorageHTTPClient
	}
	return c.HTTPClient
}

// Origin returns the scheme+host root of the API by stripping the trailing
// /api/v1 suffix from the base URL. The root-level operational probes
// (/health, /ready, /version) live there rather than under /api/v1.
func (c *Client) Origin() string {
	base := strings.TrimRight(c.BaseURL, "/")
	return strings.TrimSuffix(base, "/api/v1")
}

// buildURL joins the base URL with a path and encodes non-empty query params.
func (c *Client) buildURL(path string, params map[string]string) (string, error) {
	u, err := url.Parse(c.BaseURL + path)
	if err != nil {
		return "", fmt.Errorf("invalid URL: %w", err)
	}
	if len(params) > 0 {
		q := u.Query()
		for k, v := range params {
			if v != "" {
				q.Set(k, v)
			}
		}
		u.RawQuery = q.Encode()
	}
	return u.String(), nil
}

// doGet performs a GET request with optional query parameters and returns the
// response body.
func (c *Client) doGet(path string, params map[string]string) ([]byte, error) {
	full, err := c.buildURL(path, params)
	if err != nil {
		return nil, err
	}
	return c.request(http.MethodGet, full, nil, "", true)
}

// doGetQuery is like doGet but takes a pre-built url.Values, so callers can
// send an explicitly-empty parameter (e.g. parent_id= to mean "top-level
// only") — buildURL's map form intentionally drops empty values.
func (c *Client) doGetQuery(path string, q url.Values) ([]byte, error) {
	full := c.BaseURL + path
	if enc := q.Encode(); enc != "" {
		full += "?" + enc
	}
	return c.request(http.MethodGet, full, nil, "", true)
}

// doPost performs a POST request with a JSON-encoded body.
func (c *Client) doPost(path string, body any) ([]byte, error) {
	return c.doJSON(http.MethodPost, path, body)
}

// doPatch performs a PATCH request with a JSON-encoded body.
func (c *Client) doPatch(path string, body any) ([]byte, error) {
	return c.doJSON(http.MethodPatch, path, body)
}

// doPut performs a PUT request with a JSON-encoded body.
func (c *Client) doPut(path string, body any) ([]byte, error) {
	return c.doJSON(http.MethodPut, path, body)
}

// doDelete performs a DELETE request with optional query parameters.
func (c *Client) doDelete(path string, params map[string]string) ([]byte, error) {
	full, err := c.buildURL(path, params)
	if err != nil {
		return nil, err
	}
	return c.request(http.MethodDelete, full, nil, "", true)
}

// doJSON marshals body (when non-nil) and performs a request with the given
// method and a JSON content type.
func (c *Client) doJSON(method, path string, body any) ([]byte, error) {
	full, err := c.buildURL(path, nil)
	if err != nil {
		return nil, err
	}
	var raw []byte
	if body != nil {
		raw, err = json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("failed to encode request body: %w", err)
		}
	}
	return c.request(method, full, raw, "application/json", true)
}

// doMultipart performs a multipart/form-data POST: extra text fields plus one
// file part. The whole body is buffered so the request can be safely retried
// after a transparent token refresh, which is why it only carries an empty file
// (see uploadEmpty). Anything with real bytes goes straight to storage.
func (c *Client) doMultipart(path string, fields map[string]string, fileField, filename string, fileContent io.Reader) ([]byte, error) {
	full, err := c.buildURL(path, nil)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			return nil, fmt.Errorf("failed to write form field %q: %w", k, err)
		}
	}
	if fileContent != nil {
		fw, err := w.CreateFormFile(fileField, filename)
		if err != nil {
			return nil, fmt.Errorf("failed to create file part: %w", err)
		}
		if _, err := io.Copy(fw, fileContent); err != nil {
			return nil, fmt.Errorf("failed to copy file content: %w", err)
		}
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("failed to finalize multipart body: %w", err)
	}

	return c.request(http.MethodPost, full, buf.Bytes(), w.FormDataContentType(), true)
}

// doGetRaw performs a GET and returns the raw *http.Response for streaming
// (downloads, ENEX export). The caller MUST close the response body. It honors
// a single transparent refresh on 401. Non-2xx responses are decoded into an
// APIError and the body is closed before returning.
func (c *Client) doGetRaw(path string, params map[string]string) (*http.Response, error) {
	full, err := c.buildURL(path, params)
	if err != nil {
		return nil, err
	}
	return c.rawRequest(http.MethodGet, full, true)
}

// request sends a request and returns just the body, discarding the status.
// Most callers want this; use requestWithStatus when the 2xx code matters
// (e.g. attach-tag's 200-existing vs 201-created).
func (c *Client) request(method, fullURL string, body []byte, contentType string, allowRefresh bool) ([]byte, error) {
	data, _, err := c.requestWithStatus(method, fullURL, body, contentType, allowRefresh)
	return data, err
}

// requestWithStatus sends a request with a buffered body so it can be rebuilt
// for a retry, and returns the response body and HTTP status. On a 401
// invalid_token with a refresh hook set, it refreshes once and retries the
// original request exactly once.
func (c *Client) requestWithStatus(method, fullURL string, body []byte, contentType string, allowRefresh bool) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, fullURL, reader)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to create request: %w", err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	c.setCommonHeaders(req)

	resp, err := c.sendAPI(req, c.apiClient().Do)
	if err != nil {
		return nil, 0, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("failed to read response body: %w", err)
	}
	c.LastRequestID = resp.Header.Get("X-Request-Id")

	if succeeded(resp) {
		return respBody, resp.StatusCode, nil
	}

	apiErr := responseError(resp, respBody, c.LastRequestID)
	if allowRefresh && resp.StatusCode == http.StatusUnauthorized && apiErr.Code == "invalid_token" && c.OnUnauthorized != nil {
		if newTok, ok := c.refresh(); ok {
			c.AccessToken = newTok
			return c.requestWithStatus(method, fullURL, body, contentType, false)
		}
	}
	return nil, resp.StatusCode, apiErr
}

// succeeded reports whether an API response is a real success: a 2xx that did
// not come from the downtime page.
func succeeded(resp *http.Response) bool {
	return resp.StatusCode >= 200 && resp.StatusCode < 300 && !isMaintenanceResponse(resp)
}

// rawRequest is request's streaming sibling for downloads. On success it
// returns the live response (caller closes the body); on error it drains and
// closes the body and returns an APIError, optionally retrying once after a
// refresh.
func (c *Client) rawRequest(method, fullURL string, allowRefresh bool) (*http.Response, error) {
	req, err := http.NewRequest(method, fullURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	c.setCommonHeaders(req)

	resp, err := c.sendAPI(req, func(r *http.Request) (*http.Response, error) {
		return c.sendStreaming(c.streamClient(), r)
	})
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	if succeeded(resp) {
		c.LastRequestID = resp.Header.Get("X-Request-Id")
		return resp, nil
	}

	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	c.LastRequestID = resp.Header.Get("X-Request-Id")
	apiErr := responseError(resp, body, c.LastRequestID)
	if allowRefresh && resp.StatusCode == http.StatusUnauthorized && apiErr.Code == "invalid_token" && c.OnUnauthorized != nil {
		if newTok, ok := c.refresh(); ok {
			c.AccessToken = newTok
			return c.rawRequest(method, fullURL, false)
		}
	}
	return nil, apiErr
}

// defaultStallTimeout is how long a streamed transfer may move nothing before it
// is given up. It limits a stall, not a size: a big file on a slow line keeps
// going while bytes keep moving.
const defaultStallTimeout = 60 * time.Second

// StallError is a streamed transfer that moved nothing for the stall timeout.
// It reports itself as a network timeout, so the CLI gives it the network exit
// code: the same command can work on a better connection.
type StallError struct {
	After time.Duration

	// Upload is true when the stalled request was sending a body, so the
	// message does not talk about data arriving.
	Upload bool
}

// Error says how long the transfer waited.
func (e *StallError) Error() string {
	what := "no data arrived for "
	if e.Upload {
		what = "no data moved for "
	}
	if e.After >= time.Second && e.After%time.Second == 0 {
		return fmt.Sprintf("%s%d seconds", what, int(e.After/time.Second))
	}
	return what + e.After.String()
}

// Timeout reports true, which makes StallError a net.Error timeout.
func (e *StallError) Timeout() bool { return true }

// Temporary reports true: a stall says nothing about the request itself.
func (e *StallError) Temporary() bool { return true }

// apiClient returns a copy of HTTPClient with the API's redirect policy (see
// checkRedirect). It is applied on every request, not once in NewClient, so a
// caller that swaps in its own HTTPClient cannot lose it.
func (c *Client) apiClient() *http.Client {
	hc := *c.HTTPClient
	hc.CheckRedirect = c.checkRedirect
	return &hc
}

// streamClient returns the API client without its overall timeout, for a
// response that is read as a stream. That timeout is sized for small JSON calls
// and would cut a large download off part way; sendStreaming bounds a stall
// instead.
func (c *Client) streamClient() *http.Client {
	hc := c.apiClient()
	hc.Timeout = 0
	return hc
}

// sendStreaming sends req on hc and gives up when the response, or the next
// bytes of its body, take longer than the stall timeout. Only time spent waiting
// inside Read counts, so a slow reader (a pipe into a pager) never trips it.
// The caller must close the body.
func (c *Client) sendStreaming(hc *http.Client, req *http.Request) (*http.Response, error) {
	return c.sendWatched(hc, req, false, 0)
}

// sendUpload is sendStreaming for a request whose body is a big upload. Every
// read the transport makes from the body restarts the stall timer, and the last
// one gives the server the full stall timeout to answer. When the network stops
// taking bytes the transport stops reading, and the timer fires.
func (c *Client) sendUpload(hc *http.Client, req *http.Request) (*http.Response, error) {
	return c.sendWatched(hc, req, true, 0)
}

// sendWatched is the body of sendStreaming and sendUpload. watchBody makes reads
// of the request body count as progress. minWait raises the stall timeout for a
// request whose server is allowed to work longer than that before it answers.
func (c *Client) sendWatched(hc *http.Client, req *http.Request, watchBody bool, minWait time.Duration) (*http.Response, error) {
	after := c.StallTimeout
	if after <= 0 {
		after = defaultStallTimeout
	}
	if minWait > after {
		after = minWait
	}
	watchBody = watchBody && req.Body != nil && req.Body != http.NoBody
	stall := &StallError{After: after, Upload: watchBody}
	ctx, cancel := context.WithCancelCause(req.Context())
	timer := time.AfterFunc(after, func() { cancel(stall) })

	sent := req.WithContext(ctx)
	var upload *stallUpload
	if watchBody {
		upload = &stallUpload{body: sent.Body, timer: timer, after: after}
		sent.Body = upload
		// A rewound body from GetBody would bypass the timer. Without it the
		// transport cannot resend on its own; the caller retries instead.
		sent.GetBody = nil
	}
	resp, err := hc.Do(sent)
	if upload != nil {
		upload.finish()
	}
	timer.Stop()
	if err != nil {
		cancel(nil)
		if errors.Is(context.Cause(ctx), stall) {
			return nil, stall
		}
		return nil, err
	}
	resp.Body = &stallBody{body: resp.Body, ctx: ctx, cancel: cancel, timer: timer, after: after, stall: stall}
	return resp, nil
}

// stallUpload is a request body whose every read restarts the stall timer.
//
// The transport can still read from it after the response has arrived (a
// server may answer before the whole body is sent). finish stops that from
// re-arming a timer the response body now owns, which is why the reset and the
// flag share a lock.
type stallUpload struct {
	body  io.ReadCloser
	timer *time.Timer
	after time.Duration

	mu       sync.Mutex
	finished bool
}

// Read passes the read through and restarts the timer, because the transport
// only reads when the network has taken the bytes it already had.
func (u *stallUpload) Read(p []byte) (int, error) {
	n, err := u.body.Read(p)
	u.mu.Lock()
	if !u.finished {
		u.timer.Reset(u.after)
	}
	u.mu.Unlock()
	return n, err
}

// Close closes the underlying body.
func (u *stallUpload) Close() error { return u.body.Close() }

// finish stops later reads from touching the timer.
func (u *stallUpload) finish() {
	u.mu.Lock()
	u.finished = true
	u.mu.Unlock()
}

// stallBody is a response body whose every Read must make progress within the
// stall timeout. Its context is the request's, so cancelling it aborts the read.
type stallBody struct {
	body   io.ReadCloser
	ctx    context.Context
	cancel context.CancelCauseFunc
	timer  *time.Timer
	after  time.Duration
	stall  *StallError
}

// Read starts the stall timer, reads, and stops it, so only the wait for the
// network counts. A read the timer cut short returns the StallError rather than
// a bare "context canceled".
func (b *stallBody) Read(p []byte) (int, error) {
	b.timer.Reset(b.after)
	n, err := b.body.Read(p)
	b.timer.Stop()
	if err != nil && err != io.EOF && errors.Is(context.Cause(b.ctx), b.stall) {
		return n, b.stall
	}
	return n, err
}

// Close stops the timer, closes the body and releases the request's context.
func (b *stallBody) Close() error {
	b.timer.Stop()
	err := b.body.Close()
	b.cancel(nil)
	return err
}

// setCommonHeaders applies Accept, Authorization (when a token is present), the
// platform, a generated X-Request-Id, and the cached server name (when there is
// one and the request goes to the API's host) to a request.
func (c *Client) setCommonHeaders(req *http.Request) {
	req.Header.Set("Accept", "application/json")
	if c.AccessToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.AccessToken)
	}
	req.Header.Set("X-Harbor-Platform", clientPlatform)
	req.Header.Set("X-Request-Id", generateRequestID())
	if name := c.serverName(); name != "" && c.onAPIOrigin(req.URL) {
		req.Header.Set(serverHeader, name)
	}
}

// refresh invokes the OnUnauthorized hook under a lock so concurrent callers
// never rotate the same single-use refresh token twice.
func (c *Client) refresh() (string, bool) {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	if c.OnUnauthorized == nil {
		return "", false
	}
	return c.OnUnauthorized()
}

// generateRequestID returns a client-supplied correlation id of the form
// req_<hex>. It uses crypto/rand but falls back to a static suffix if the
// system RNG is unavailable (the server will replace an invalid id anyway).
func generateRequestID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "req_cli"
	}
	return "req_" + hex.EncodeToString(b)
}

// PrettyJSON pretty-prints raw JSON bytes with two-space indentation. Used for
// the --json output mode on every command.
//
// It re-indents the server's bytes rather than decoding and re-encoding them.
// A decode turns every number into a float64, so a 64-bit id stored in metadata
// would come out rounded, and a re-encode would also rewrite `<` in a note body
// as \u003c. --json promises the server's answer, so it prints exactly that.
func PrettyJSON(data []byte) (string, error) {
	var buf bytes.Buffer
	if err := json.Indent(&buf, data, "", "  "); err != nil {
		return "", err
	}
	return strings.TrimSpace(buf.String()), nil
}
