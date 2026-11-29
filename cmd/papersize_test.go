// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-11-29

package cmd

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// paperSizeTestCmd builds a bare command carrying --paper-size, so the PDF flag
// reader can be checked without running a real command.
func paperSizeTestCmd() *cobra.Command {
	c := &cobra.Command{Use: "pdf"}
	c.Flags().String("paper-size", "", "")
	return c
}

// TestPaperSizesMatchTheirNames keeps the ordered list and the name table in
// step: a size in one but not the other would be accepted but shown raw, or
// shown but refused.
func TestPaperSizesMatchTheirNames(t *testing.T) {
	if len(paperSizes) != len(paperSizeNames) {
		t.Fatalf("%d sizes but %d names", len(paperSizes), len(paperSizeNames))
	}
	for _, size := range paperSizes {
		if _, ok := paperSizeNames[size]; !ok {
			t.Errorf("size %q has no name", size)
		}
	}
	if got := strings.Join(paperSizes, "|"); got != "letter|legal|a3|a4|a5|b5" {
		t.Errorf("sizes = %s, want the apps' order letter|legal|a3|a4|a5|b5", got)
	}
}

// TestPDFPaperSize covers the PDF commands' flag: unset sends nothing, each size
// is accepted in any case, and anything else (Automatic included) is refused
// with the list.
func TestPDFPaperSize(t *testing.T) {
	if got, err := pdfPaperSize(paperSizeTestCmd()); err != nil || got != "" {
		t.Errorf("unset = %q, %v; want \"\", nil", got, err)
	}

	accepted := map[string]string{
		"letter": "letter", "legal": "legal", "a3": "a3", "a4": "a4", "a5": "a5", "b5": "b5",
		"A4": "a4", " Letter ": "letter", "B5": "b5",
	}
	for value, want := range accepted {
		cmd := paperSizeTestCmd()
		if err := cmd.Flags().Set("paper-size", value); err != nil {
			t.Fatal(err)
		}
		got, err := pdfPaperSize(cmd)
		if err != nil || got != want {
			t.Errorf("%q = %q, %v; want %q", value, got, err, want)
		}
	}

	for _, value := range []string{"", "auto", "a6", "tabloid", "us-letter", "a 4"} {
		cmd := paperSizeTestCmd()
		if err := cmd.Flags().Set("paper-size", value); err != nil {
			t.Fatal(err)
		}
		_, err := pdfPaperSize(cmd)
		if err == nil || !strings.Contains(err.Error(), "--paper-size must be one of letter|legal|a3|a4|a5|b5") {
			t.Errorf("%q: err = %v, want the list of sizes", value, err)
		}
	}
}

// TestSettingsPaperSize covers 'settings set --paper-size': auto (or automatic)
// stores "" (the server's Automatic), a size stores itself, and anything else is
// refused with the list that includes auto.
func TestSettingsPaperSize(t *testing.T) {
	accepted := map[string]string{
		"auto": "", "AUTO": "", " auto ": "", "automatic": "", "Automatic": "",
		"letter": "letter", "legal": "legal", "a3": "a3", "a4": "a4", "a5": "a5", "b5": "b5", "A5": "a5",
	}
	for value, want := range accepted {
		got, err := settingsPaperSize(value)
		if err != nil || got != want {
			t.Errorf("%q = %q, %v; want %q", value, got, err, want)
		}
	}
	for _, value := range []string{"", "autom", "a6", "null", "Letter (8.5 × 11 in)"} {
		_, err := settingsPaperSize(value)
		if err == nil || !strings.Contains(err.Error(), "--paper-size must be one of auto|letter|legal|a3|a4|a5|b5") {
			t.Errorf("%q: err = %v, want the list with auto", value, err)
		}
	}
}

// TestPaperSizeSettingLabel pins the labels 'settings get' shows, which match
// the web app's picker: the short name for a size, Automatic with the size the
// server resolves it to, and plain Automatic when the server does not say or
// sends a value the CLI does not know.
func TestPaperSizeSettingLabel(t *testing.T) {
	cases := []struct {
		size, auto, want string
	}{
		{"a4", "letter", "A4"},
		{"letter", "a4", "Letter"},
		{"b5", "", "B5"},
		{"", "a4", "Automatic (A4)"},
		{"", "letter", "Automatic (Letter)"},
		{"", "", "Automatic"},
		{"", "tabloid", "Automatic"},
		{"tabloid", "a4", "Automatic (A4)"},
		{"tabloid", "", "Automatic"},
	}
	for _, tc := range cases {
		if got := paperSizeSettingLabel(tc.size, tc.auto); got != tc.want {
			t.Errorf("(%q, %q) = %q, want %q", tc.size, tc.auto, got, tc.want)
		}
	}
}
