// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-11-29

package cmd

import (
	"strings"
	"testing"
)

// TestNotesPinAndUnpin covers both commands end to end: the note is read with
// deleted=true, then one PATCH carries "pinned" and nothing else, and the
// confirmation uses the words the Harbor apps show.
func TestNotesPinAndUnpin(t *testing.T) {
	for _, tc := range []struct {
		command, wantBody, wantOut string
	}{
		{"pin", `{"pinned":true}`, "Pinned to the top"},
		{"unpin", `{"pinned":false}`, "Unpinned"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			m := newAPIMock(t, map[string]mockReply{
				"GET /api/v1/notes/n1":   {Status: 200, Body: `{"id":"n1","title":"T","in_trash":false}`},
				"PATCH /api/v1/notes/n1": {Status: 200, Body: `{"note":{"id":"n1","title":"T","pinned_at":1795999036807},"usn":7}`},
			})
			out, err := runCLI(t, m, "notes", tc.command, "n1")
			if err != nil {
				t.Fatalf("notes %s: %v", tc.command, err)
			}
			if calls := strings.Join(m.calls(), ", "); calls != "GET /api/v1/notes/n1, PATCH /api/v1/notes/n1" {
				t.Errorf("calls = %s", calls)
			}
			if got := m.queryOf(t, "GET /api/v1/notes/n1").Get("deleted"); got != "true" {
				t.Errorf("read deleted = %q, want true", got)
			}
			if got := m.rawBodyOf(t, "PATCH /api/v1/notes/n1"); got != tc.wantBody {
				t.Errorf("body = %s, want %s", got, tc.wantBody)
			}
			if strings.TrimSpace(out) != tc.wantOut {
				t.Errorf("output = %q, want %q", out, tc.wantOut)
			}
		})
	}
}

// TestNotesPinRefusesTrash covers a note in the Trash: neither command writes,
// and the error says how to get the note back.
func TestNotesPinRefusesTrash(t *testing.T) {
	for _, tc := range []struct{ command, verb string }{
		{"pin", "cannot be pinned"},
		{"unpin", "cannot be unpinned"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			m := newAPIMock(t, map[string]mockReply{
				"GET /api/v1/notes/n1": {Status: 200, Body: `{"id":"n1","title":"T","in_trash":true}`},
			})
			_, err := runCLI(t, m, "notes", tc.command, "n1")
			if err == nil {
				t.Fatalf("notes %s on a trashed note succeeded", tc.command)
			}
			for _, want := range []string{"in the Trash", tc.verb, "harbor trash restore n1"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not say %q", err, want)
				}
			}
			if calls := strings.Join(m.calls(), ", "); calls != "GET /api/v1/notes/n1" {
				t.Errorf("calls = %s, want only the read", calls)
			}
		})
	}
}

// TestNotesPinMissingNote covers an id the server does not know: the read's
// error comes back and nothing is written.
func TestNotesPinMissingNote(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"GET /api/v1/notes/nope": {Status: 404, Body: `{"error":{"code":"not_found","message":"note not found"}}`},
	})
	if _, err := runCLI(t, m, "notes", "pin", "nope"); err == nil {
		t.Fatal("pin of a missing note succeeded")
	}
	if calls := strings.Join(m.calls(), ", "); calls != "GET /api/v1/notes/nope" {
		t.Errorf("calls = %s, want only the read", calls)
	}
}

// TestNotesPinJSON covers --json: the PATCH answer is printed as it came,
// pinned_at included, with no confirmation line mixed in.
func TestNotesPinJSON(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"GET /api/v1/notes/n1":   {Status: 200, Body: `{"id":"n1","title":"T","in_trash":false}`},
		"PATCH /api/v1/notes/n1": {Status: 200, Body: `{"note":{"id":"n1","title":"T","pinned_at":1795999036807},"usn":7}`},
	})
	out, err := runCLI(t, m, "notes", "pin", "n1", "--json")
	if err != nil {
		t.Fatalf("notes pin --json: %v", err)
	}
	if !strings.Contains(out, `"pinned_at": 1795999036807`) {
		t.Errorf("JSON has no pinned_at:\n%s", out)
	}
	if strings.Contains(out, "Pinned to the top") {
		t.Errorf("JSON output carries the confirmation line:\n%s", out)
	}
}

// TestPinnedMark covers the list cell: "yes" only for a positive pinned_at.
func TestPinnedMark(t *testing.T) {
	if got := pinnedMark(map[string]any{"pinned_at": float64(1795999036807)}); got != "yes" {
		t.Errorf("pinned = %q, want yes", got)
	}
	for _, n := range []map[string]any{{"pinned_at": nil}, {"pinned_at": float64(0)}, {}} {
		if got := pinnedMark(n); got == "yes" {
			t.Errorf("%v reads as pinned", n)
		}
	}
}

// TestPinnedDetail covers the detail value: the pin time, or "no".
func TestPinnedDetail(t *testing.T) {
	if got, want := pinnedDetail(map[string]any{"pinned_at": float64(1795999036807)}), epochMS(1795999036807); got != want {
		t.Errorf("pinned = %q, want %q", got, want)
	}
	for _, n := range []map[string]any{{"pinned_at": nil}, {"pinned_at": float64(0)}, {}} {
		if got := pinnedDetail(n); got != "no" {
			t.Errorf("%v = %q, want no", n, got)
		}
	}
}
