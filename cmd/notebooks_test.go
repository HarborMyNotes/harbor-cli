// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-06-22

package cmd

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HarborMyNotes/harbor-cli/client"
)

func TestDisplayNotebooks(t *testing.T) {
	data := []byte(`{"data":[
		{"id":"nb1","name":"Work","stack":"Projects","is_default":false,"default_encrypt":false,"is_public":false,"usn":42,"updated_at":1750000000000},
		{"id":"nb2","name":"Inbox","is_default":true,"usn":1,"updated_at":1750000000000}
	],"paging":{"limit":100,"offset":0,"total":2,"has_more":false}}`)
	out := captureStdout(t, func() { displayNotebooks(data) })
	if !strings.Contains(out, "Work") || !strings.Contains(out, "Inbox") {
		t.Errorf("missing notebook names:\n%s", out)
	}
	if !strings.Contains(out, "★") {
		t.Errorf("default notebook star missing:\n%s", out)
	}
	if !strings.Contains(out, "showing 1–2 of 2") {
		t.Errorf("paging footer missing:\n%s", out)
	}
}

func TestDisplayNotebookDetail(t *testing.T) {
	data := []byte(`{"id":"nb1","name":"Work","stack":"Projects","is_default":false,"usn":42,"updated_at":1750000000000,"created_at":1749000000000}`)
	out := captureStdout(t, func() { displayNotebook(data) })
	if !strings.Contains(out, "nb1") || !strings.Contains(out, "Work") {
		t.Errorf("detail view missing fields:\n%s", out)
	}
}

func TestMapNotebookError(t *testing.T) {
	cases := map[string]string{
		"notebook_name_exists":  "already exists",
		"cannot_delete_default": "cannot be deleted",
		"cannot_unset_default":  "always be a default",
	}
	for code, sub := range cases {
		got := mapNotebookError(apiErr(code))
		if !strings.Contains(got.Error(), sub) {
			t.Errorf("mapNotebookError(%s) = %q, want substring %q", code, got.Error(), sub)
		}
	}
}

// nbGuardServer stands in for the API when the guard needs to read a notebook's
// current state. It records whether the GET happened, so the tests can prove the
// no-fetch cases really do not spend a request.
func nbGuardServer(t *testing.T, isDefault, defaultEncrypt bool, fetched *int) *client.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*fetched++
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"nb1","name":"Work","is_default":%t,"default_encrypt":%t}`, isDefault, defaultEncrypt)
	}))
	t.Cleanup(srv.Close)
	return client.NewClient(srv.URL, "at_test")
}

// TestGuardRefusesBothDirections pins the rule in both directions: turning
// encryption on for the current default, and promoting a notebook that already
// encrypts. Either way the CLI refuses before spending a request on a 422.
func TestGuardRefusesBothDirections(t *testing.T) {
	cases := []struct {
		name           string
		isDefault      bool
		defaultEncrypt bool
		body           map[string]any
		wantRefused    bool
	}{
		{"encrypt-on for the current default", true, false,
			map[string]any{"default_encrypt": true}, true},
		{"promote a notebook that encrypts", false, true,
			map[string]any{"is_default": true}, true},
		{"encrypt-on for a non-default notebook", false, false,
			map[string]any{"default_encrypt": true}, false},
		{"promote a notebook that does not encrypt", false, false,
			map[string]any{"is_default": true}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fetched := 0
			c := nbGuardServer(t, tc.isDefault, tc.defaultEncrypt, &fetched)
			err := guardDefaultNotebookEncrypt(c, "nb1", tc.body)
			if tc.wantRefused && err == nil {
				t.Fatal("the banned pair was allowed through")
			}
			if !tc.wantRefused && err != nil {
				t.Fatalf("a legal update was refused: %v", err)
			}
			if err != nil && !strings.Contains(err.Error(), "encrypt a different notebook instead") {
				t.Errorf("refusal is not the server's wording: %v", err)
			}
		})
	}
}

// TestGuardJudgesTheResultingState is the case the issue calls out explicitly:
// one request carrying BOTH fields legally promotes a notebook while switching
// encryption off. Judging on "does the request mention both flags" would block
// the single command that fixes an encrypting notebook someone wants as default.
func TestGuardJudgesTheResultingState(t *testing.T) {
	fetched := 0
	c := nbGuardServer(t, false, true, &fetched)

	// Promote while switching encryption OFF — legal, and decided with no fetch.
	if err := guardDefaultNotebookEncrypt(c, "nb1", map[string]any{"is_default": true, "default_encrypt": false}); err != nil {
		t.Fatalf("promoting while turning encryption off was refused: %v", err)
	}
	if fetched != 0 {
		t.Errorf("the resulting state was fully stated, but the guard still fetched %d time(s)", fetched)
	}

	// Both ON in one request — refused, also with no fetch.
	if err := guardDefaultNotebookEncrypt(c, "nb1", map[string]any{"is_default": true, "default_encrypt": true}); err == nil {
		t.Fatal("setting both flags true in one request was allowed")
	}
	if fetched != 0 {
		t.Errorf("a request stating both fields needs no round trip, but the guard fetched %d time(s)", fetched)
	}
}

// TestGuardDoesNotFetchWhenIrrelevant proves the guard costs nothing on the
// updates that cannot produce the pair — renames, stack moves, and any request
// that turns encryption off.
func TestGuardDoesNotFetchWhenIrrelevant(t *testing.T) {
	for name, body := range map[string]map[string]any{
		"rename only":     {"name": "Work — Active"},
		"encryption off":  {"default_encrypt": false},
		"off and renamed": {"default_encrypt": false, "name": "x"},
	} {
		fetched := 0
		c := nbGuardServer(t, true, true, &fetched)
		if err := guardDefaultNotebookEncrypt(c, "nb1", body); err != nil {
			t.Errorf("%s was refused: %v", name, err)
		}
		if fetched != 0 {
			t.Errorf("%s should need no round trip, but the guard fetched %d time(s)", name, fetched)
		}
	}
}

// TestGuardFailsOpenOnAnUnreadableNotebook proves a transient read error does not
// become a refusal to write. The server enforces the same rule, so letting the
// write through costs a 422 at worst; refusing here would block a legal update
// because an unrelated GET failed.
func TestGuardFailsOpenOnAnUnreadableNotebook(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	if err := guardDefaultNotebookEncrypt(client.NewClient(srv.URL, "at_test"), "nb1", map[string]any{"default_encrypt": true}); err != nil {
		t.Fatalf("an unreadable notebook should not block the write: %v", err)
	}
}

// TestDefaultCannotEncryptServerMessageIsNotParaphrased pins that the server's
// 422 reaches the user in the server's own words.
//
// The message is user-facing copy shared with the web app, and the issue asks for
// it verbatim. mapNotebookError paraphrases the other notebook codes, so the risk
// is somebody "helpfully" adding a case for this one; the CLI's default renderer
// already prints an APIError's message, so the correct handling is to leave it
// alone. This fails if a mapping is ever added.
func TestDefaultCannotEncryptServerMessageIsNotParaphrased(t *testing.T) {
	const serverMessage = "The default notebook can't encrypt notes by default — forwarded email, imports, and notes with no notebook land there; encrypt a different notebook instead."
	apiError := &client.APIError{Code: "default_notebook_cannot_encrypt", Message: serverMessage, Status: 422}

	got := mapNotebookError(apiError)
	if got.Error() != apiError.Error() {
		t.Fatalf("the server's message was rewritten locally:\n got: %s\nwant: %s", got.Error(), apiError.Error())
	}
	var still *client.APIError
	if !errors.As(got, &still) {
		t.Fatal("the APIError was replaced, so the renderer can no longer print its message and details")
	}
}

// TestLocalRefusalMatchesTheServerWording keeps the refusal the CLI raises on its
// own in step with the sentence the server would have sent. Two wordings for one
// rule is how a user learns to distrust one of them.
func TestLocalRefusalMatchesTheServerWording(t *testing.T) {
	const serverMessage = "The default notebook can't encrypt notes by default — forwarded email, imports, and notes with no notebook land there; encrypt a different notebook instead."
	// Lower only the FIRST character. Lowercasing the whole sentence would demand
	// the CLI mangle a proper noun if the server copy ever gains one.
	normalized := strings.TrimSuffix(strings.ToLower(serverMessage[:1])+serverMessage[1:], ".")
	if defaultCannotEncryptMessage != normalized {
		t.Errorf("the local refusal has drifted from the server's copy:\n local: %s\nserver: %s", defaultCannotEncryptMessage, normalized)
	}
}

// TestNotebooksCreateSendsMetadata covers --meta on create.
func TestNotebooksCreateSendsMetadata(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"POST /api/v1/notebooks": {Status: 201, Body: `{"id":"nb1","name":"Portfolio","metadata":{"gallery":true}}`},
	})
	if _, err := runCLI(t, m, "notebooks", "create", "--name", "Portfolio", "--meta", "gallery=true"); err != nil {
		t.Fatalf("notebooks create: %v", err)
	}
	if got := m.rawBodyOf(t, "POST /api/v1/notebooks"); got != `{"metadata":{"gallery":true},"name":"Portfolio"}` {
		t.Errorf("body = %s", got)
	}
}

// TestNotebooksUpdateMetadataOnly proves metadata alone skips the notebook's
// own PATCH.
func TestNotebooksUpdateMetadataOnly(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"PUT /api/v1/notebooks/nb1/metadata": {Status: 200, Body: `{"metadata":{"client":"acme"}}`},
	})
	if _, err := runCLI(t, m, "notebooks", "update", "nb1", "--meta-json", `{"client":"acme"}`); err != nil {
		t.Fatalf("notebooks update: %v", err)
	}
	if calls := strings.Join(m.calls(), ", "); calls != "PUT /api/v1/notebooks/nb1/metadata" {
		t.Errorf("calls = %s", calls)
	}
}

// TestNotebooksUpdateFieldsThenClear covers a rename plus --clear-meta: the
// PATCH, then a DELETE, and the printed notebook shows no metadata.
func TestNotebooksUpdateFieldsThenClear(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"PATCH /api/v1/notebooks/nb1":           {Status: 200, Body: `{"id":"nb1","name":"Renamed","metadata":{"old":1}}`},
		"DELETE /api/v1/notebooks/nb1/metadata": {Status: 204, Body: ``},
	})
	out, err := runCLI(t, m, "notebooks", "update", "nb1", "--name", "Renamed", "--clear-meta", "--json")
	if err != nil {
		t.Fatalf("notebooks update: %v", err)
	}
	if calls := strings.Join(m.calls(), ", "); calls != "PATCH /api/v1/notebooks/nb1, DELETE /api/v1/notebooks/nb1/metadata" {
		t.Errorf("calls = %s", calls)
	}
	if !strings.Contains(out, `"metadata": {}`) || strings.Contains(out, `"old"`) {
		t.Errorf("printed notebook still shows the old metadata:\n%s", out)
	}
}

// TestNotebooksListForwardsMetaFilters pins the list query.
func TestNotebooksListForwardsMetaFilters(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"GET /api/v1/notebooks": {Status: 200, Body: `{"data":[],"paging":{"total":0}}`},
	})
	if _, err := runCLI(t, m, "notebooks", "list", "--stack", "Projects", "--meta-eq", "gallery=true"); err != nil {
		t.Fatalf("notebooks list: %v", err)
	}
	q := m.queryOf(t, "GET /api/v1/notebooks")
	if q.Get("stack") != "Projects" || q.Get("meta.gallery") != "true" {
		t.Errorf("query = %v", q)
	}
}

// TestDisplayNotebookShowsMetadata covers the detail view's Metadata row.
func TestDisplayNotebookShowsMetadata(t *testing.T) {
	out := captureStdout(t, func() {
		displayNotebook([]byte(`{"id":"nb1","name":"Work","metadata":{"gallery":true}}`))
	})
	if !strings.Contains(out, "gallery=true") {
		t.Errorf("metadata row missing:\n%s", out)
	}
}

// TestDisplayNotebooksShowsColorName covers the COLOR column and the Color row.
func TestDisplayNotebooksShowsColorName(t *testing.T) {
	out := captureStdout(t, func() {
		displayNotebooks([]byte(`{"data":[{"id":"nb1","name":"Ideas","color":"#a855f7"},{"id":"nb2","name":"Plain","color":""}],"paging":{"total":2}}`))
	})
	if !strings.Contains(out, "COLOR") || !strings.Contains(out, "purple") {
		t.Errorf("color column missing:\n%s", out)
	}
	out = captureStdout(t, func() {
		displayNotebook([]byte(`{"id":"nb1","name":"Ideas","color":"#14b8a6"}`))
	})
	if !strings.Contains(out, "Color") || !strings.Contains(out, "teal") {
		t.Errorf("color row missing:\n%s", out)
	}
}

// TestNotebooksCreateSendsColor covers --color on create.
func TestNotebooksCreateSendsColor(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"POST /api/v1/notebooks": {Status: 201, Body: `{"id":"nb1","name":"Ideas","color":"#a855f7"}`},
	})
	if _, err := runCLI(t, m, "notebooks", "create", "--name", "Ideas", "--color", "purple"); err != nil {
		t.Fatalf("notebooks create: %v", err)
	}
	if got := m.rawBodyOf(t, "POST /api/v1/notebooks"); got != `{"color":"#a855f7","name":"Ideas"}` {
		t.Errorf("body = %s", got)
	}
}

// TestNotebooksWithoutColorSendNoColorKey proves neither create nor a rename
// sends a color key unless --color is given.
func TestNotebooksWithoutColorSendNoColorKey(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"POST /api/v1/notebooks":      {Status: 201, Body: `{"id":"nb1","name":"Work"}`},
		"PATCH /api/v1/notebooks/nb1": {Status: 200, Body: `{"id":"nb1","name":"Renamed"}`},
	})
	if _, err := runCLI(t, m, "notebooks", "create", "--name", "Work", "--stack", "Projects"); err != nil {
		t.Fatalf("notebooks create: %v", err)
	}
	if _, err := runCLI(t, m, "notebooks", "update", "nb1", "--name", "Renamed"); err != nil {
		t.Fatalf("notebooks update: %v", err)
	}
	if _, ok := m.bodyOf(t, "POST /api/v1/notebooks")["color"]; ok {
		t.Errorf("a create without --color sent a color key")
	}
	if got := m.rawBodyOf(t, "PATCH /api/v1/notebooks/nb1"); got != `{"name":"Renamed"}` {
		t.Errorf("rename body = %s", got)
	}
}

// TestNotebooksUpdateColorOnly covers --color as the only flag: it goes to the
// notebook's own PATCH, not the metadata route, and none sends "".
func TestNotebooksUpdateColorOnly(t *testing.T) {
	for in, want := range map[string]string{
		"Slate": `{"color":"#64748b"}`,
		"none":  `{"color":""}`,
	} {
		m := newAPIMock(t, map[string]mockReply{
			"PATCH /api/v1/notebooks/nb1": {Status: 200, Body: `{"id":"nb1","name":"Work"}`},
		})
		if _, err := runCLI(t, m, "notebooks", "update", "nb1", "--color", in); err != nil {
			t.Fatalf("notebooks update --color %s: %v", in, err)
		}
		if calls := strings.Join(m.calls(), ", "); calls != "PATCH /api/v1/notebooks/nb1" {
			t.Errorf("--color %s: calls = %s", in, calls)
		}
		if got := m.rawBodyOf(t, "PATCH /api/v1/notebooks/nb1"); got != want {
			t.Errorf("--color %s: body = %s, want %s", in, got, want)
		}
	}
}

// TestNotebooksBadColorFailsBeforeAnyRequest covers a value outside the palette
// on create and update.
func TestNotebooksBadColorFailsBeforeAnyRequest(t *testing.T) {
	for _, args := range [][]string{
		{"notebooks", "create", "--name", "Ideas", "--color", "#000000"},
		{"notebooks", "update", "nb1", "--color", "#000000"},
	} {
		m := newAPIMock(t, map[string]mockReply{})
		_, err := runCLI(t, m, args...)
		if err == nil || !strings.Contains(err.Error(), "slate") {
			t.Errorf("%v: err = %v", args, err)
		}
		if calls := m.calls(); len(calls) != 0 {
			t.Errorf("%v: a bad color still sent %v", args, calls)
		}
	}
}

// TestNotebooksCreateSendsSort covers --sort on create, including a value that
// starts with a dash.
func TestNotebooksCreateSendsSort(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"POST /api/v1/notebooks": {Status: 201, Body: `{"id":"nb1","name":"Inbox","note_sort":"-created_at"}`},
	})
	if _, err := runCLI(t, m, "notebooks", "create", "--name", "Inbox", "--sort", "-created_at"); err != nil {
		t.Fatalf("notebooks create: %v", err)
	}
	if got := m.rawBodyOf(t, "POST /api/v1/notebooks"); got != `{"name":"Inbox","note_sort":"-created_at"}` {
		t.Errorf("body = %s", got)
	}
}

// TestNotebooksUpdateSortOnly covers --sort as the only flag: it goes to the
// notebook's own PATCH, and default sends "" to clear the sort.
func TestNotebooksUpdateSortOnly(t *testing.T) {
	for in, want := range map[string]string{
		"-created_at": `{"note_sort":"-created_at"}`,
		"Title":       `{"note_sort":"title"}`,
		"default":     `{"note_sort":""}`,
	} {
		m := newAPIMock(t, map[string]mockReply{
			"PATCH /api/v1/notebooks/nb1": {Status: 200, Body: `{"id":"nb1","name":"Inbox"}`},
		})
		if _, err := runCLI(t, m, "notebooks", "update", "nb1", "--sort", in); err != nil {
			t.Fatalf("notebooks update --sort %s: %v", in, err)
		}
		if calls := strings.Join(m.calls(), ", "); calls != "PATCH /api/v1/notebooks/nb1" {
			t.Errorf("--sort %s: calls = %s", in, calls)
		}
		if got := m.rawBodyOf(t, "PATCH /api/v1/notebooks/nb1"); got != want {
			t.Errorf("--sort %s: body = %s, want %s", in, got, want)
		}
	}
}

// TestNotebooksUpdateSortWithRename proves --sort rides in the same PATCH as
// the other fields.
func TestNotebooksUpdateSortWithRename(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"PATCH /api/v1/notebooks/nb1": {Status: 200, Body: `{"id":"nb1","name":"Inbox"}`},
	})
	if _, err := runCLI(t, m, "notebooks", "update", "nb1", "--name", "Inbox", "--sort=-title"); err != nil {
		t.Fatalf("notebooks update: %v", err)
	}
	if got := m.rawBodyOf(t, "PATCH /api/v1/notebooks/nb1"); got != `{"name":"Inbox","note_sort":"-title"}` {
		t.Errorf("body = %s", got)
	}
}

// TestNotebooksWithoutSortSendNoSortKey proves neither create nor a rename
// sends note_sort unless --sort is given, so a stored sort is kept.
func TestNotebooksWithoutSortSendNoSortKey(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"POST /api/v1/notebooks":      {Status: 201, Body: `{"id":"nb1","name":"Work"}`},
		"PATCH /api/v1/notebooks/nb1": {Status: 200, Body: `{"id":"nb1","name":"Renamed"}`},
	})
	if _, err := runCLI(t, m, "notebooks", "create", "--name", "Work", "--color", "teal"); err != nil {
		t.Fatalf("notebooks create: %v", err)
	}
	if _, err := runCLI(t, m, "notebooks", "update", "nb1", "--name", "Renamed", "--color", "none"); err != nil {
		t.Fatalf("notebooks update: %v", err)
	}
	if _, ok := m.bodyOf(t, "POST /api/v1/notebooks")["note_sort"]; ok {
		t.Errorf("a create without --sort sent a note_sort key")
	}
	if _, ok := m.bodyOf(t, "PATCH /api/v1/notebooks/nb1")["note_sort"]; ok {
		t.Errorf("an update without --sort sent a note_sort key")
	}
}

// TestNotebooksBadSortFailsBeforeAnyRequest covers a value outside the six on
// create and update, and an empty value, which must not clear the sort.
func TestNotebooksBadSortFailsBeforeAnyRequest(t *testing.T) {
	for _, args := range [][]string{
		{"notebooks", "create", "--name", "Inbox", "--sort", "newest"},
		{"notebooks", "update", "nb1", "--sort", "newest"},
		{"notebooks", "update", "nb1", "--name", "Inbox", "--sort", "name"},
		{"notebooks", "update", "nb1", "--sort", ""},
	} {
		m := newAPIMock(t, map[string]mockReply{})
		_, err := runCLI(t, m, args...)
		if err == nil || !strings.Contains(err.Error(), noteSortValues()) {
			t.Errorf("%v: err = %v", args, err)
		}
		if calls := m.calls(); len(calls) != 0 {
			t.Errorf("%v: a bad sort still sent %v", args, calls)
		}
	}
}

// TestNotebooksSortIsCheckedBeforeLogin proves a bad --sort is reported even
// with no saved session, rather than "not logged in".
func TestNotebooksSortIsCheckedBeforeLogin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HARBOR_TOKEN", "")
	t.Setenv("HARBOR_API_URL", "http://127.0.0.1:1/api/v1")
	for _, args := range [][]string{
		{"notebooks", "create", "--name", "Inbox", "--sort", "newest"},
		{"notebooks", "update", "nb1", "--sort", "newest"},
	} {
		resetCommandState(t)
		prepareCommandTree()
		rootCmd.SetArgs(args)
		var err error
		captureStdout(t, func() { err = rootCmd.Execute() })
		if err == nil || !strings.Contains(err.Error(), "invalid --sort") {
			t.Errorf("%v: err = %v, want the --sort error", args, err)
		}
	}
}

// TestDisplayNotebookShowsSort covers the Sort row: the Settings label for a
// sort, and Default when the value is empty, missing (an older server) or
// unknown.
func TestDisplayNotebookShowsSort(t *testing.T) {
	for body, want := range map[string]string{
		`{"id":"nb1","name":"Inbox","note_sort":"-created_at"}`:         "Date created (newest)",
		`{"id":"nb1","name":"Inbox","note_sort":"title"}`:               "Title (A–Z)",
		`{"id":"nb1","name":"Inbox","note_sort":"-title"}`:              "Title (Z–A)",
		`{"id":"nb1","name":"Inbox","note_sort":""}`:                    "Default",
		`{"id":"nb1","name":"Inbox"}`:                                   "Default",
		`{"id":"nb1","name":"Inbox","note_sort":"-pinned_at"}`:          "Default",
		`{"data":{"id":"nb1","name":"Inbox","note_sort":"updated_at"}}`: "Date updated (oldest)",
	} {
		out := captureStdout(t, func() { displayNotebook([]byte(body)) })
		if !hasSortRow(out, want) {
			t.Errorf("%s: want a Sort row reading %q:\n%s", body, want, out)
		}
	}
}

// hasSortRow reports whether a detail view has a Sort row whose value is want.
// The whole row is matched, with the table's borders dropped, so the
// default-notebook row ("Default") cannot satisfy it.
func hasSortRow(out, want string) bool {
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(strings.ReplaceAll(line, "│", " "))
		if len(fields) > 1 && fields[0] == "Sort" && strings.Join(fields[1:], " ") == want {
			return true
		}
	}
	return false
}

// TestNotebooksShowPrintsSort covers 'notebooks show' (an alias of get): the
// table has the Sort row, and --json passes note_sort through unchanged.
func TestNotebooksShowPrintsSort(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"GET /api/v1/notebooks/nb1": {Status: 200, Body: `{"id":"nb1","name":"Inbox","note_sort":"-created_at"}`},
	})
	out, err := runCLI(t, m, "notebooks", "show", "nb1")
	if err != nil {
		t.Fatalf("notebooks show: %v", err)
	}
	if !hasSortRow(out, "Date created (newest)") {
		t.Errorf("Sort row missing:\n%s", out)
	}
	out, err = runCLI(t, m, "notebooks", "show", "nb1", "--json")
	if err != nil {
		t.Fatalf("notebooks show --json: %v", err)
	}
	if !strings.Contains(out, `"note_sort": "-created_at"`) {
		t.Errorf("--json lost note_sort:\n%s", out)
	}
}

// TestNotebooksCreateSortDefault proves create --sort default sends "", the
// server's spelling of "follow the account's default sort".
func TestNotebooksCreateSortDefault(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"POST /api/v1/notebooks": {Status: 201, Body: `{"id":"nb1","name":"Inbox","note_sort":""}`},
	})
	if _, err := runCLI(t, m, "notebooks", "create", "--name", "Inbox", "--sort", "default"); err != nil {
		t.Fatalf("notebooks create: %v", err)
	}
	if got := m.rawBodyOf(t, "POST /api/v1/notebooks"); got != `{"name":"Inbox","note_sort":""}` {
		t.Errorf("body = %s", got)
	}
}

// TestNotebooksWarnWhenTheServerDropsTheSort covers a server without
// note_sort: it answers success and leaves the field out, so the CLI warns on
// stderr. A reply that carries the field, or a command without --sort, gets no
// warning.
func TestNotebooksWarnWhenTheServerDropsTheSort(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reply string
		args  []string
		warn  bool
	}{
		{"create, old server", `{"id":"nb1","name":"Inbox"}`, []string{"notebooks", "create", "--name", "Inbox", "--sort", "title"}, true},
		{"update, old server", `{"id":"nb1","name":"Inbox"}`, []string{"notebooks", "update", "nb1", "--sort", "default"}, true},
		{"update, wrapped reply, old server", `{"data":{"id":"nb1","name":"Inbox"}}`, []string{"notebooks", "update", "nb1", "--sort", "title", "--json"}, true},
		{"update, new server", `{"id":"nb1","name":"Inbox","note_sort":""}`, []string{"notebooks", "update", "nb1", "--sort", "default"}, false},
		{"create, new server", `{"id":"nb1","name":"Inbox","note_sort":"title"}`, []string{"notebooks", "create", "--name", "Inbox", "--sort", "title"}, false},
		{"rename, old server", `{"id":"nb1","name":"Inbox"}`, []string{"notebooks", "update", "nb1", "--name", "Inbox"}, false},
	} {
		m := newAPIMock(t, map[string]mockReply{
			"POST /api/v1/notebooks":      {Status: 201, Body: tc.reply},
			"PATCH /api/v1/notebooks/nb1": {Status: 200, Body: tc.reply},
		})
		var err error
		stderr := captureStderr(t, func() { _, err = runCLI(t, m, tc.args...) })
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := strings.Contains(stderr, noteSortIgnoredWarning); got != tc.warn {
			t.Errorf("%s: warned = %v, want %v (stderr %q)", tc.name, got, tc.warn, stderr)
		}
	}
}
