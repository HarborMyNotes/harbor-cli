// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-11-12

package client

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// memoryServerStore stands in for the config file: it holds names per base URL
// and records every save, so a test can see what would reach the disk.
type memoryServerStore struct {
	mu    sync.Mutex
	names map[string]string
	saves []string // "baseURL=name", in order
}

// useServerStore installs a fresh in-memory store seeded with names, and puts
// back a store-less, empty cache when the test ends.
func useServerStore(t *testing.T, seed map[string]string) *memoryServerStore {
	t.Helper()
	s := &memoryServerStore{names: map[string]string{}}
	for k, v := range seed {
		s.names[k] = v
	}
	SetServerNameStore(s.load, s.save)
	t.Cleanup(func() { SetServerNameStore(nil, nil) })
	return s
}

// load returns the stored name for baseURL.
func (s *memoryServerStore) load(baseURL string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.names[baseURL], nil
}

// save records name for baseURL; "" removes it.
func (s *memoryServerStore) save(baseURL, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saves = append(s.saves, baseURL+"="+name)
	if name == "" {
		delete(s.names, baseURL)
	} else {
		s.names[baseURL] = name
	}
	return nil
}

// get returns the stored name for baseURL.
func (s *memoryServerStore) get(baseURL string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.names[baseURL]
}

// saveCount returns how many saves reached the store.
func (s *memoryServerStore) saveCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.saves)
}

// serverReply is one answer from serverStub: a status, an optional
// X-Harbor-Server value (omit to leave the header off), and a body.
type serverReply struct {
	status int
	name   *string
	body   string
}

// named returns a pointer to name, for serverReply.name.
func named(name string) *string { return &name }

// sentRequest is everything about a request that sending it again must not
// change: all of it but the server name.
type sentRequest struct {
	Method, URI, Body string
	Header            http.Header
}

// serverStub is a stub API that records the X-Harbor-Server header of every
// request and answers from a queue of replies, repeating the last one.
type serverStub struct {
	srv     *httptest.Server
	mu      sync.Mutex
	sent    []string // the X-Harbor-Server each request carried ("" = none)
	seen    []sentRequest
	replies []serverReply
}

// newServerStub starts a serverStub with the given replies.
func newServerStub(t *testing.T, replies ...serverReply) *serverStub {
	t.Helper()
	s := &serverStub{replies: replies}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		header := r.Header.Clone()
		header.Del("X-Harbor-Server")
		s.mu.Lock()
		s.sent = append(s.sent, r.Header.Get("X-Harbor-Server"))
		s.seen = append(s.seen, sentRequest{r.Method, r.RequestURI, string(body), header})
		reply := s.replies[0]
		if len(s.replies) > 1 {
			s.replies = s.replies[1:]
		}
		s.mu.Unlock()
		if reply.name != nil {
			w.Header().Set("X-Harbor-Server", *reply.name)
		}
		w.WriteHeader(reply.status)
		_, _ = w.Write([]byte(reply.body))
	}))
	t.Cleanup(s.srv.Close)
	return s
}

// headers returns the X-Harbor-Server values the stub has received so far.
func (s *serverStub) headers() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.sent...)
}

// requests returns the requests the stub has received so far.
func (s *serverStub) requests() []sentRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]sentRequest(nil), s.seen...)
}

// wrongServerBody is the error body of a 421 from a server that does not hold
// the account.
const wrongServerBody = `{"error":{"code":"wrong_server","message":"This request reached the wrong server."}}`

// wrongServer is that 421 as a stub reply. It names the server that refused,
// which the client must never learn.
func wrongServer() serverReply {
	return serverReply{status: 421, name: named("server-wrong"), body: wrongServerBody}
}

// transportCase is one way the client sends a request to the API.
type transportCase struct {
	name string
	call func(c *Client) error
}

// apiTransports lists every way the client reaches the API: each verb through
// requestWithStatus, the streamed download through rawRequest, the ENEX export
// through rawPostWithRefresh, and a root-level probe on the API's origin.
func apiTransports() []transportCase {
	return []transportCase{
		{"doGet", func(c *Client) error { _, e := c.doGet("/notes", nil); return e }},
		{"doGetQuery", func(c *Client) error {
			_, e := c.doGetQuery("/notebooks", url.Values{"parent_id": {""}})
			return e
		}},
		{"doPost", func(c *Client) error { _, e := c.doPost("/notes", map[string]any{"title": "x"}); return e }},
		{"doPatch", func(c *Client) error { _, e := c.doPatch("/notes/n1", map[string]any{"title": "x"}); return e }},
		{"doPut", func(c *Client) error { _, e := c.doPut("/notes/n1/tags/t1", nil); return e }},
		{"doDelete", func(c *Client) error { _, e := c.doDelete("/notes/n1", nil); return e }},
		{"doMultipart", func(c *Client) error {
			_, e := c.doMultipart("/files/upload", nil, "file", "a.txt", strings.NewReader("file bytes"))
			return e
		}},
		{"doGetRaw", func(c *Client) error {
			resp, e := c.doGetRaw("/files/abc/raw", nil)
			if e == nil {
				resp.Body.Close()
			}
			return e
		}},
		{"rawPost (ENEX export)", func(c *Client) error {
			resp, e := c.ExportENEX("nb1", nil, false)
			if e == nil {
				resp.Body.Close()
			}
			return e
		}},
		{"health probe", func(c *Client) error { _, e := c.Health(); return e }},
	}
}

// TestServerNameSentOnEveryTransportOnceCached proves every transport learns
// the name from a response and sends it back on the next request, and that the
// first request, with nothing cached, carries no header at all.
func TestServerNameSentOnEveryTransportOnceCached(t *testing.T) {
	for _, tc := range apiTransports() {
		t.Run(tc.name, func(t *testing.T) {
			store := useServerStore(t, nil)
			stub := newServerStub(t, serverReply{status: 200, name: named("app-harbor-my-02"), body: `{"data":{}}`})
			c := NewClient(stub.srv.URL+"/api/v1", "at_x")

			for i := 0; i < 2; i++ {
				if err := tc.call(c); err != nil {
					t.Fatalf("call %d: %v", i+1, err)
				}
			}
			got := stub.headers()
			if len(got) != 2 || got[0] != "" || got[1] != "app-harbor-my-02" {
				t.Errorf("X-Harbor-Server per request = %q, want [\"\" \"app-harbor-my-02\"]", got)
			}
			if name := store.get(stub.srv.URL + "/api/v1"); name != "app-harbor-my-02" {
				t.Errorf("stored name = %q, want app-harbor-my-02", name)
			}
		})
	}
}

// TestServerNameLoadedFromStoreOnFirstRequest is the "new command" case: the
// name saved by an earlier process goes out on the very first request, keyed by
// the client's own base URL, so another API's name is never sent.
func TestServerNameLoadedFromStoreOnFirstRequest(t *testing.T) {
	stub := newServerStub(t, serverReply{status: 200, body: `{}`})
	other := newServerStub(t, serverReply{status: 200, body: `{}`})
	useServerStore(t, map[string]string{stub.srv.URL + "/api/v1": "app-harbor-my-01"})

	if _, err := NewClient(stub.srv.URL+"/api/v1/", "at_x").doGet("/notes", nil); err != nil {
		t.Fatalf("doGet: %v", err)
	}
	if _, err := NewClient(other.srv.URL+"/api/v1", "at_x").doGet("/notes", nil); err != nil {
		t.Fatalf("doGet: %v", err)
	}
	if got := stub.headers(); got[0] != "app-harbor-my-01" {
		t.Errorf("first request carried %q, want the saved app-harbor-my-01", got[0])
	}
	if got := other.headers(); got[0] != "" {
		t.Errorf("a different API got %q, want no header", got[0])
	}
}

// TestInvalidSavedServerNameIsNotSent proves a damaged entry in the file is
// treated as no name. Sending it would fail every request: Go refuses a header
// value with a control character, and the server would see junk otherwise.
func TestInvalidSavedServerNameIsNotSent(t *testing.T) {
	for _, bad := range []string{"app\n1", "app 1", strings.Repeat("a", 65)} {
		stub := newServerStub(t, serverReply{status: 200, body: `{}`})
		useServerStore(t, map[string]string{stub.srv.URL: bad})
		if _, err := NewClient(stub.srv.URL, "at_x").doGet("/notes", nil); err != nil {
			t.Fatalf("saved name %q: request failed: %v", bad, err)
		}
		if got := stub.headers(); got[0] != "" {
			t.Errorf("saved name %q: request carried %q, want no header", bad, got[0])
		}
	}
}

// TestServerNameSharedAcrossClients covers the short-lived clients (sign-in,
// whoami, the upload-limits probe): a name one client learns, a new client for
// the same API sends.
func TestServerNameSharedAcrossClients(t *testing.T) {
	useServerStore(t, nil)
	stub := newServerStub(t, serverReply{status: 200, name: named("app-1"), body: `{}`})

	if _, err := NewClient(stub.srv.URL, "").doPost("/oauth/token", nil); err != nil {
		t.Fatalf("sign-in: %v", err)
	}
	if _, err := NewClient(stub.srv.URL, "at_x").doGet("/profile", nil); err != nil {
		t.Fatalf("profile: %v", err)
	}
	if got := stub.headers(); got[1] != "app-1" {
		t.Errorf("the second client sent %q, want app-1", got[1])
	}
}

// TestServerNameReplacedByNewName proves a different valid name replaces the
// cached one, and that an unchanged name is not written again.
func TestServerNameReplacedByNewName(t *testing.T) {
	store := useServerStore(t, nil)
	stub := newServerStub(t,
		serverReply{status: 200, name: named("app-1"), body: `{}`},
		serverReply{status: 200, name: named("app-1"), body: `{}`},
		serverReply{status: 200, name: named("app-2"), body: `{}`},
	)
	c := NewClient(stub.srv.URL, "at_x")
	for i := 0; i < 4; i++ {
		if _, err := c.doGet("/notes", nil); err != nil {
			t.Fatalf("call %d: %v", i+1, err)
		}
	}
	want := []string{"", "app-1", "app-1", "app-2"}
	if got := stub.headers(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("X-Harbor-Server per request = %q, want %q", got, want)
	}
	if n := store.saveCount(); n != 2 {
		t.Errorf("saves = %v, want 2 (app-1 once, then app-2)", store.saves)
	}
}

// TestMissingOrInvalidHeaderKeepsName proves a response without a usable name
// (Caddy's maintenance page, a malformed value) leaves the cached name alone,
// and that such a response of any status is read the same way.
func TestMissingOrInvalidHeaderKeepsName(t *testing.T) {
	cases := []struct {
		name  string
		reply serverReply
	}{
		{"missing", serverReply{status: 200, body: `{}`}},
		{"missing on a 503", serverReply{status: 503, body: `maintenance`}},
		{"has a space", serverReply{status: 200, name: named("app 1"), body: `{}`}},
		{"has a slash", serverReply{status: 200, name: named("app/1"), body: `{}`}},
		{"65 characters", serverReply{status: 200, name: named(strings.Repeat("a", 65)), body: `{}`}},
		{"not ASCII", serverReply{status: 200, name: named("app-é"), body: `{}`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := useServerStore(t, nil)
			stub := newServerStub(t, serverReply{status: 200, name: named("app-1"), body: `{}`}, tc.reply)
			c := NewClient(stub.srv.URL, "at_x")
			_, _ = c.doGet("/notes", nil)
			_, _ = c.doGet("/notes", nil)
			_, _ = c.doGet("/notes", nil)

			if got := stub.headers(); got[2] != "app-1" {
				t.Errorf("after a %s header the request carried %q, want app-1", tc.name, got[2])
			}
			if store.get(stub.srv.URL) != "app-1" || store.saveCount() != 1 {
				t.Errorf("saves = %v, want only app-1", store.saves)
			}
		})
	}
}

// TestValidServerName pins the accepted shape: 1 to 64 characters from
// A-Z a-z 0-9 . _ -.
func TestValidServerName(t *testing.T) {
	for name, want := range map[string]bool{
		"app-harbor-my-02":      true,
		"A.b_c-9":               true,
		strings.Repeat("x", 64): true,
		"":                      false,
		strings.Repeat("x", 65): false,
		"app harbor":            false,
		"app:1":                 false,
		"app\n1":                false,
	} {
		if got := validServerName(name); got != want {
			t.Errorf("validServerName(%q) = %v, want %v", name, got, want)
		}
	}
}

// TestWrongServerIsSentOnceMoreWithoutTheName proves a 421 wrong_server on every
// transport is followed by the same request, body included, without the name,
// and that the name in the second answer is cached and sent from then on.
func TestWrongServerIsSentOnceMoreWithoutTheName(t *testing.T) {
	for _, tc := range apiTransports() {
		t.Run(tc.name, func(t *testing.T) {
			stub := newServerStub(t, wrongServer(), serverReply{status: 200, name: named("server-b"), body: `{"data":{}}`})
			base := stub.srv.URL + "/api/v1"
			store := useServerStore(t, map[string]string{base: "server-a"})
			c := NewClient(base, "at_x")
			c.OnUnauthorized = func() (string, bool) {
				t.Error("a 421 must not trigger a token refresh")
				return "", false
			}

			if err := tc.call(c); err != nil {
				t.Fatalf("call: %v", err)
			}
			if got, want := stub.headers(), []string{"server-a", ""}; !reflect.DeepEqual(got, want) {
				t.Fatalf("X-Harbor-Server per request = %q, want %q", got, want)
			}
			if seen := stub.requests(); !reflect.DeepEqual(seen[0], seen[1]) {
				t.Errorf("the second request differs from the first:\n%+v\n%+v", seen[0], seen[1])
			}
			// The 421 clears the saved name before the second answer sets it.
			if want := []string{base + "=", base + "=server-b"}; !reflect.DeepEqual(store.saves, want) {
				t.Errorf("saves = %q, want %q", store.saves, want)
			}

			if err := tc.call(c); err != nil {
				t.Fatalf("next call: %v", err)
			}
			if got := stub.headers(); len(got) != 3 || got[2] != "server-b" {
				t.Errorf("X-Harbor-Server per request = %q, want the next call to send server-b once", got)
			}
		})
	}
}

// TestSecondWrongServerIsAnError proves a 421 on the second try is returned as
// the ordinary *APIError after exactly two requests, and leaves no name cached.
func TestSecondWrongServerIsAnError(t *testing.T) {
	for _, tc := range apiTransports() {
		t.Run(tc.name, func(t *testing.T) {
			stub := newServerStub(t, wrongServer())
			base := stub.srv.URL + "/api/v1"
			store := useServerStore(t, map[string]string{base: "server-a"})

			err := tc.call(NewClient(base, "at_x"))
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.Status != 421 || apiErr.Code != "wrong_server" {
				t.Fatalf("err = %v, want the 421 wrong_server APIError", err)
			}
			if got, want := stub.headers(), []string{"server-a", ""}; !reflect.DeepEqual(got, want) {
				t.Errorf("X-Harbor-Server per request = %q, want %q", got, want)
			}
			if name := store.get(base); name != "" {
				t.Errorf("stored name = %q after a 421, want it cleared", name)
			}
		})
	}
}

// TestOnlyAWrongServerAnswerIsSentAgain proves every other failure reaches the
// server once and comes back with its own code: another status, even with the
// same code, a 421 for another reason, and a 421 to a request that named no
// server, whose second try would be the same request.
func TestOnlyAWrongServerAnswerIsSentAgain(t *testing.T) {
	cases := []struct {
		name  string
		sent  string // the cached name
		reply serverReply
		code  string
	}{
		{"400", "server-a", serverReply{status: 400, body: wrongServerBody}, "wrong_server"},
		{"401", "server-a", serverReply{status: 401, body: wrongServerBody}, "wrong_server"},
		{"404", "server-a", serverReply{status: 404, body: wrongServerBody}, "wrong_server"},
		{"409", "server-a", serverReply{status: 409, body: wrongServerBody}, "wrong_server"},
		{"429", "server-a", serverReply{status: 429, body: wrongServerBody}, "wrong_server"},
		{"500", "server-a", serverReply{status: 500, body: wrongServerBody}, "wrong_server"},
		{"421 with another code", "server-a",
			serverReply{status: 421, body: `{"error":{"code":"other","message":"No."}}`}, "other"},
		{"421 without an error body", "server-a", serverReply{status: 421, body: `misdirected`}, "error"},
		{"421 with no name sent", "", wrongServer(), "wrong_server"},
	}
	for _, tc := range cases {
		for _, tr := range apiTransports() {
			t.Run(tc.name+"/"+tr.name, func(t *testing.T) {
				stub := newServerStub(t, tc.reply)
				base := stub.srv.URL + "/api/v1"
				useServerStore(t, map[string]string{base: tc.sent})

				err := tr.call(NewClient(base, "at_x"))
				var apiErr *APIError
				if !errors.As(err, &apiErr) || apiErr.Status != tc.reply.status || apiErr.Code != tc.code {
					t.Errorf("err = %#v, want status %d code %s", err, tc.reply.status, tc.code)
				}
				if got := stub.headers(); len(got) != 1 || got[0] != tc.sent {
					t.Errorf("X-Harbor-Server per request = %q, want one request with %q", got, tc.sent)
				}
			})
		}
	}
}

// TestTokenRefreshSurvivesWrongServer proves a token refresh that reaches the
// wrong server still gets its new tokens. The refresh token is single-use, so
// this also relies on the first try having spent nothing.
func TestTokenRefreshSurvivesWrongServer(t *testing.T) {
	stub := newServerStub(t, wrongServer(),
		serverReply{status: 200, name: named("server-b"), body: `{"access_token":"at_new","refresh_token":"rt_new"}`})
	useServerStore(t, map[string]string{stub.srv.URL: "server-a"})

	_, tok, err := NewClient(stub.srv.URL, "").RefreshGrant("harbor-cli", "rt_old", "")
	if err != nil || tok.AccessToken != "at_new" {
		t.Fatalf("RefreshGrant = %+v, %v, want the new tokens", tok, err)
	}
	if seen := stub.requests(); len(seen) != 2 || !strings.Contains(seen[1].Body, "rt_old") {
		t.Errorf("requests = %+v, want the refresh token sent twice", seen)
	}
}

// TestExpiredTokenAfterWrongServerStillRefreshes proves the two retries work
// together: the second answer's 401 goes through the usual token refresh.
func TestExpiredTokenAfterWrongServerStillRefreshes(t *testing.T) {
	stub := newServerStub(t, wrongServer(),
		serverReply{status: 401, name: named("server-b"), body: `{"error":{"code":"invalid_token","message":"expired"}}`},
		serverReply{status: 200, body: `{}`})
	useServerStore(t, map[string]string{stub.srv.URL: "server-a"})
	c := NewClient(stub.srv.URL, "at_old")
	c.OnUnauthorized = func() (string, bool) { return "at_new", true }

	if _, err := c.doPost("/notes", map[string]any{"title": "x"}); err != nil {
		t.Fatalf("doPost: %v", err)
	}
	if got, want := stub.headers(), []string{"server-a", "", "server-b"}; !reflect.DeepEqual(got, want) {
		t.Errorf("X-Harbor-Server per request = %q, want %q", got, want)
	}
}

// readerFunc is an io.Reader made from a function.
type readerFunc func(p []byte) (int, error)

// Read calls the function.
func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// TestSecondTryIgnoresANameCachedMeanwhile proves the second try carries no name
// even when another request caches one after the 421 cleared it. The 421's body
// does the caching, because it is read between the two tries. It also reads the
// request body itself, since net/http can rewind one on its own on a reused
// connection and so hide a body that was not put back.
func TestSecondTryIgnoresANameCachedMeanwhile(t *testing.T) {
	const base = "https://api.example.com/api/v1"
	useServerStore(t, map[string]string{base: "server-a"})
	c := NewClient(base, "at_x")
	req, err := http.NewRequest(http.MethodPost, base+"/notes", strings.NewReader("note"))
	if err != nil {
		t.Fatal(err)
	}
	c.setCommonHeaders(req)

	var sent, bodies []string
	resp, err := c.sendAPI(req, func(r *http.Request) (*http.Response, error) {
		sent = append(sent, r.Header.Get("X-Harbor-Server"))
		payload, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(payload))
		if len(sent) > 1 {
			return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
		}
		body := strings.NewReader(wrongServerBody)
		return &http.Response{StatusCode: 421, Body: io.NopCloser(readerFunc(func(p []byte) (int, error) {
			c.setServerName("server-c")
			return body.Read(p)
		}))}, nil
	})
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("sendAPI = %+v, %v, want the 200", resp, err)
	}
	if want := []string{"server-a", ""}; !reflect.DeepEqual(sent, want) {
		t.Errorf("X-Harbor-Server per request = %q, want %q", sent, want)
	}
	if want := []string{"note", "note"}; !reflect.DeepEqual(bodies, want) {
		t.Errorf("body per request = %q, want %q", bodies, want)
	}
	if name := c.serverName(); name != "server-c" {
		t.Errorf("cached name = %q, want server-c left alone", name)
	}
}

// TestBodyThatCannotBeReadAgainIsNotResent proves a request whose body is a
// one-time stream is never sent again with an empty body: the 421 is returned,
// still readable.
func TestBodyThatCannotBeReadAgainIsNotResent(t *testing.T) {
	stub := newServerStub(t, wrongServer())
	useServerStore(t, map[string]string{stub.srv.URL: "server-a"})
	c := NewClient(stub.srv.URL, "at_x")
	req, err := http.NewRequest(http.MethodPost, stub.srv.URL+"/notes", io.NopCloser(strings.NewReader("once")))
	if err != nil {
		t.Fatal(err)
	}
	c.setCommonHeaders(req)

	resp, err := c.sendAPI(req, c.apiClient().Do)
	if err != nil {
		t.Fatalf("sendAPI: %v", err)
	}
	defer resp.Body.Close()
	if body, err := io.ReadAll(resp.Body); err != nil || string(body) != wrongServerBody {
		t.Errorf("body = %q, %v, want the 421's own", body, err)
	}
	if n := len(stub.requests()); n != 1 {
		t.Errorf("requests = %d, want 1", n)
	}
}

// TestWrongServerFromAnotherHostIsNotSentAgain proves the rule is for the Harbor
// API only: storage, and a host the API redirects to, get each request once, and
// their 421 does not clear the name.
func TestWrongServerFromAnotherHostIsNotSentAgain(t *testing.T) {
	other := newServerStub(t, wrongServer())
	api := httptest.NewServer(http.RedirectHandler(other.srv.URL+"/landing", http.StatusTemporaryRedirect))
	t.Cleanup(api.Close)
	store := useServerStore(t, map[string]string{api.URL: "server-a"})
	c := NewClient(api.URL, "at_x")

	calls := []transportCase{
		{"download", func(c *Client) error { _, e := c.FetchURL(other.srv.URL + "/obj?sig=1"); return e }},
		{"import part", func(c *Client) error {
			_, e := c.UploadImportPart(context.Background(), other.srv.URL+"/part?sig=1", strings.NewReader("x"), 1)
			return e
		}},
		{"redirect", func(c *Client) error { _, e := c.doGet("/go", nil); return e }},
	}
	for i, tc := range calls {
		if err := tc.call(c); err == nil {
			t.Errorf("%s: want an error", tc.name)
		}
		if n := len(other.requests()); n != i+1 {
			t.Fatalf("%s: the other host has %d requests, want %d", tc.name, n, i+1)
		}
	}
	if name := store.get(api.URL); name != "server-a" {
		t.Errorf("stored name = %q, want server-a kept", name)
	}
}

// TestServerNameSurvivesRefreshRetry proves the name is read from a 401 like
// any response, and that the retry after a token refresh carries it.
func TestServerNameSurvivesRefreshRetry(t *testing.T) {
	useServerStore(t, nil)
	stub := newServerStub(t,
		serverReply{status: 401, name: named("app-1"), body: `{"error":{"code":"invalid_token","message":"expired"}}`},
		serverReply{status: 200, body: `{}`},
	)
	c := NewClient(stub.srv.URL, "at_old")
	c.OnUnauthorized = func() (string, bool) { return "at_new", true }
	if _, err := c.doGet("/notes", nil); err != nil {
		t.Fatalf("doGet: %v", err)
	}
	if got := stub.headers(); len(got) != 2 || got[1] != "app-1" {
		t.Errorf("X-Harbor-Server per request = %q, want the retry to carry app-1", got)
	}
}

// TestServerNameNeverSentToOtherHosts proves a presigned download and an
// import part never carry the name, even with one cached for the API. The file
// upload's PUT is pinned in TestUploadFileUsesThePresignedFlow.
func TestServerNameNeverSentToOtherHosts(t *testing.T) {
	storage := newServerStub(t, serverReply{status: 200, body: `blob`})
	api := newServerStub(t, serverReply{status: 200, body: `{}`})
	useServerStore(t, map[string]string{api.srv.URL: "app-1"})
	c := NewClient(api.srv.URL, "at_x")

	resp, err := c.FetchURL(storage.srv.URL + "/obj?sig=1")
	if err != nil {
		t.Fatalf("FetchURL: %v", err)
	}
	resp.Body.Close()
	// The stub sends no ETag, so the part fails after its one PUT; only the
	// request's headers matter here.
	_, _ = c.UploadImportPart(context.Background(), storage.srv.URL+"/part?sig=1", strings.NewReader("x"), 1)
	if n := len(storage.headers()); n != 2 {
		t.Fatalf("storage got %d requests, want 2 (the download and the part)", n)
	}
	for i, got := range storage.headers() {
		if got != "" {
			t.Errorf("storage request %d carried X-Harbor-Server %q, want none", i+1, got)
		}
	}
}

// TestServerNameStrippedOnRedirectToOtherHost proves a redirect that leaves the
// API's host loses the header (Go copies custom headers to any host), that the
// API itself still got it, and that a name the other host sends is not learned.
// It holds when a caller swaps in its own HTTPClient, as the upload-limits probe
// does, and on the streamed path.
func TestServerNameStrippedOnRedirectToOtherHost(t *testing.T) {
	cases := []struct {
		name    string
		swap    bool
		request func(c *Client) error
	}{
		{"requestWithStatus", false, func(c *Client) error { _, e := c.doGet("/go", nil); return e }},
		{"requestWithStatus, own HTTPClient", true, func(c *Client) error { _, e := c.doGet("/go", nil); return e }},
		{"rawRequest, own HTTPClient", true, func(c *Client) error {
			resp, e := c.doGetRaw("/go", nil)
			if e == nil {
				resp.Body.Close()
			}
			return e
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			elsewhere := newServerStub(t, serverReply{status: 200, name: named("not-harbor"), body: `{}`})
			var mu sync.Mutex
			var apiGot []string
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				apiGot = append(apiGot, r.Header.Get("X-Harbor-Server"))
				mu.Unlock()
				http.Redirect(w, r, elsewhere.srv.URL+"/landing", http.StatusFound)
			}))
			t.Cleanup(api.Close)
			store := useServerStore(t, map[string]string{api.URL: "app-1"})
			c := NewClient(api.URL, "at_x")
			if tc.swap {
				c.HTTPClient = &http.Client{}
			}

			if err := tc.request(c); err != nil {
				t.Fatalf("request: %v", err)
			}
			mu.Lock()
			if len(apiGot) != 1 || apiGot[0] != "app-1" {
				t.Errorf("the API got %q, want [app-1]", apiGot)
			}
			mu.Unlock()
			if got := elsewhere.headers(); got[0] != "" {
				t.Errorf("the other host got X-Harbor-Server %q, want none", got[0])
			}
			if name := store.get(api.URL); name != "app-1" {
				t.Errorf("stored name = %q, want app-1 kept (the other host's name ignored)", name)
			}
		})
	}
}

// TestServerNameKeptOnSameHostRedirect proves a redirect within the API keeps
// the header, and that the redirect limit still holds.
func TestServerNameKeptOnSameHostRedirect(t *testing.T) {
	var got []string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("X-Harbor-Server"))
		if r.URL.Path == "/loop" {
			http.Redirect(w, r, srv.URL+"/loop", http.StatusFound)
			return
		}
		if r.URL.Path == "/old" {
			http.Redirect(w, r, srv.URL+"/new", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	useServerStore(t, map[string]string{srv.URL: "app-1"})
	c := NewClient(srv.URL, "at_x")

	if _, err := c.doGet("/old", nil); err != nil {
		t.Fatalf("doGet: %v", err)
	}
	if len(got) != 2 || got[1] != "app-1" {
		t.Errorf("X-Harbor-Server per hop = %q, want app-1 on the redirected request", got)
	}
	if _, err := c.doGet("/loop", nil); err == nil || !strings.Contains(err.Error(), "stopped after 10 redirects") {
		t.Errorf("redirect loop err = %v, want the 10-redirect limit", err)
	}
}

// TestServerNameConcurrentRequests runs many requests at once against a server
// whose name changes, so `go test -race` catches unguarded access to the cache.
func TestServerNameConcurrentRequests(t *testing.T) {
	useServerStore(t, nil)
	var n int
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		n++
		w.Header().Set("X-Harbor-Server", []string{"app-1", "app-2"}[n%2])
		mu.Unlock()
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := NewClient(srv.URL, "at_x").doGet("/notes", nil); err != nil {
				t.Errorf("doGet: %v", err)
			}
		}()
	}
	wg.Wait()
	if name := NewClient(srv.URL, "").serverName(); name != "app-1" && name != "app-2" {
		t.Errorf("cached name = %q, want one the server sent", name)
	}
}

// TestForgetServerNamesRereadsTheStore proves ForgetServerNames drops only the
// in-memory copy: the next request reads the store, so a name logout removed
// from disk is gone, and one still on disk comes back.
func TestForgetServerNamesRereadsTheStore(t *testing.T) {
	stub := newServerStub(t, serverReply{status: 200, body: `{}`})
	store := useServerStore(t, map[string]string{stub.srv.URL: "app-1"})
	c := NewClient(stub.srv.URL, "at_x")
	_, _ = c.doGet("/notes", nil)

	_ = store.save(stub.srv.URL, "")
	ForgetServerNames()
	_, _ = c.doGet("/notes", nil)

	if got := stub.headers(); got[0] != "app-1" || got[1] != "" {
		t.Errorf("X-Harbor-Server per request = %q, want [app-1 \"\"]", got)
	}
}

// TestSetCommonHeadersSendsNameOnlyToTheAPIOrigin proves the name goes on a
// request for the API's scheme and host, a root-level path included, and on
// nothing else, whatever URL a caller hands the request builders.
func TestSetCommonHeadersSendsNameOnlyToTheAPIOrigin(t *testing.T) {
	useServerStore(t, map[string]string{"https://api.example.com/api/v1": "app-1"})
	c := NewClient("https://api.example.com/api/v1", "at_x")

	for target, want := range map[string]string{
		"https://api.example.com/api/v1/notes": "app-1",
		"https://API.example.com/health":       "app-1",
		"https://storage.example.com/obj":      "",
		"http://api.example.com/api/v1/notes":  "",
		"https://api.example.com:8443/api/v1":  "",
	} {
		req, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		c.setCommonHeaders(req)
		if got := req.Header.Get("X-Harbor-Server"); got != want {
			t.Errorf("%s: X-Harbor-Server = %q, want %q", target, got, want)
		}
	}
}
