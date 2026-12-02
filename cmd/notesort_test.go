// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-12-02

package cmd

import (
	"strings"
	"testing"
)

// TestNoteSortsMatchTheAPIList pins the six values, in the server's order, to
// the labels the apps' Settings screen shows.
func TestNoteSortsMatchTheAPIList(t *testing.T) {
	want := []noteSort{
		{"-updated_at", "Date updated (newest)"},
		{"updated_at", "Date updated (oldest)"},
		{"-created_at", "Date created (newest)"},
		{"created_at", "Date created (oldest)"},
		{"title", "Title (A–Z)"},
		{"-title", "Title (Z–A)"},
	}
	if len(noteSorts) != len(want) {
		t.Fatalf("noteSorts has %d entries, want %d", len(noteSorts), len(want))
	}
	for i, w := range want {
		if noteSorts[i] != w {
			t.Errorf("noteSorts[%d] = %+v, want %+v", i, noteSorts[i], w)
		}
	}
	if got := noteSortValues(); got != "-updated_at, updated_at, -created_at, created_at, title, -title" {
		t.Errorf("noteSortValues() = %q", got)
	}
}

// TestParseNotebookSortAccepts covers the six values, default, and the case
// and spaces the parser forgives.
func TestParseNotebookSortAccepts(t *testing.T) {
	for in, want := range map[string]string{
		"-updated_at":   "-updated_at",
		"updated_at":    "updated_at",
		"-created_at":   "-created_at",
		"created_at":    "created_at",
		"title":         "title",
		"-title":        "-title",
		" Title ":       "title",
		"-CREATED_AT":   "-created_at",
		"default":       "",
		"  Default  ":   "",
		"DEFAULT":       "",
		"\t-updated_at": "-updated_at",
	} {
		got, err := parseNotebookSort(in)
		if err != nil {
			t.Errorf("parseNotebookSort(%q) error: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("parseNotebookSort(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestParseNotebookSortRejects covers values the server would refuse, and the
// empty value, which must not quietly clear a stored sort.
func TestParseNotebookSortRejects(t *testing.T) {
	for _, in := range []string{"", "  ", "name", "newest", "updated", "-default", "title,created_at", "none"} {
		_, err := parseNotebookSort(in)
		if err == nil {
			t.Errorf("parseNotebookSort(%q) accepted a bad value", in)
			continue
		}
		msg := err.Error()
		for _, part := range []string{"--sort", "-updated_at, updated_at, -created_at, created_at, title, -title", "default"} {
			if !strings.Contains(msg, part) {
				t.Errorf("parseNotebookSort(%q) error %q does not mention %q", in, msg, part)
			}
		}
	}
}

// TestNoteSortLabel covers each label, Default for an empty value, and Default
// for a value this build does not know.
func TestNoteSortLabel(t *testing.T) {
	for in, want := range map[string]string{
		"-updated_at": "Date updated (newest)",
		"updated_at":  "Date updated (oldest)",
		"-created_at": "Date created (newest)",
		"created_at":  "Date created (oldest)",
		"title":       "Title (A–Z)",
		"-title":      "Title (Z–A)",
		"":            "Default",
		"-pinned_at":  "Default",
	} {
		if got := noteSortLabel(in); got != want {
			t.Errorf("noteSortLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestNotebookSortFlagHelp proves the flag, the long help and the examples on
// create and update all name the choices.
func TestNotebookSortFlagHelp(t *testing.T) {
	for _, c := range []struct {
		name    string
		help    string
		example string
	}{
		{"create", notebookCreateSortHelp, "--sort -created_at"},
		{"update", notebookUpdateSortHelp, "harbor notebooks update 5b1f... --sort -created_at"},
	} {
		cmd, _, err := notebooksCmd.Find([]string{c.name})
		if err != nil {
			t.Fatalf("find notebooks %s: %v", c.name, err)
		}
		flag := cmd.Flags().Lookup("sort")
		if flag == nil {
			t.Fatalf("notebooks %s has no --sort flag", c.name)
		}
		if !strings.Contains(flag.Usage, noteSortValues()) || !strings.Contains(flag.Usage, "default") {
			t.Errorf("notebooks %s --sort usage = %q", c.name, flag.Usage)
		}
		if !strings.Contains(cmd.Long, c.help) {
			t.Errorf("notebooks %s long help is missing the --sort paragraph", c.name)
		}
		if !strings.Contains(cmd.Example, c.example) {
			t.Errorf("notebooks %s examples are missing %q", c.name, c.example)
		}
	}
}
