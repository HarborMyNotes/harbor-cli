// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-12-22

//go:build !windows

package cmd

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// setLocal makes this process run in loc for one test.
func setLocal(t *testing.T, loc *time.Location) {
	t.Helper()
	real := time.Local
	time.Local = loc
	t.Cleanup(func() { time.Local = real })
}

// mustLoad loads a zone or fails the test.
func mustLoad(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// TestSystemZoneFromTZ verifies that a zone Go took from TZ is used by name, and
// that the UTC Go falls back to for a bad TZ never becomes a zone to save.
func TestSystemZoneFromTZ(t *testing.T) {
	setLocal(t, mustLoad(t, "Asia/Tokyo"))
	if got := systemZone(); got != "Asia/Tokyo" {
		t.Errorf("systemZone() = %q, want Asia/Tokyo", got)
	}
	setLocal(t, time.UTC)
	if got := computerTimeZone(); got != "" {
		t.Errorf("computerTimeZone() in UTC = %q, want nothing", got)
	}
}

// TestZoneFromFiles covers how each system stores its zone: a link into the zone
// database, a link to that link, and Debian's plain copy with a name beside it.
func TestZoneFromFiles(t *testing.T) {
	setLocal(t, mustLoad(t, "America/Denver"))
	cases := []struct {
		name  string
		setup func(t *testing.T, dir string)
		want  string
	}{
		{"macOS link", func(t *testing.T, dir string) {
			link(t, "/var/db/timezone/zoneinfo/America/Denver", filepath.Join(dir, "localtime"))
		}, "America/Denver"},
		{"Linux relative link", func(t *testing.T, dir string) {
			link(t, "../usr/share/zoneinfo/America/Denver", filepath.Join(dir, "localtime"))
		}, "America/Denver"},
		{"link to a link", func(t *testing.T, dir string) {
			zones := filepath.Join(dir, "zoneinfo", "America")
			if err := os.MkdirAll(zones, 0o755); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(zones, "Denver"), "")
			link(t, filepath.Join(zones, "Denver"), filepath.Join(dir, "current"))
			link(t, filepath.Join(dir, "current"), filepath.Join(dir, "localtime"))
		}, "America/Denver"},
		{"the link wins over the timezone file", func(t *testing.T, dir string) {
			link(t, "/usr/share/zoneinfo/America/Denver", filepath.Join(dir, "localtime"))
			write(t, filepath.Join(dir, "timezone"), "Europe/Paris\n")
		}, "America/Denver"},
		{"copy with a timezone file", func(t *testing.T, dir string) {
			write(t, filepath.Join(dir, "localtime"), "TZif")
			write(t, filepath.Join(dir, "timezone"), "America/Denver\n")
		}, "America/Denver"},
		{"timezone file that is out of date", func(t *testing.T, dir string) {
			write(t, filepath.Join(dir, "localtime"), "TZif")
			write(t, filepath.Join(dir, "timezone"), "Europe/Paris\n")
		}, ""},
		{"timezone file that differs only in summer", func(t *testing.T, dir string) {
			write(t, filepath.Join(dir, "localtime"), "TZif")
			write(t, filepath.Join(dir, "timezone"), "America/Phoenix\n")
		}, ""},
		{"timezone file with junk", func(t *testing.T, dir string) {
			write(t, filepath.Join(dir, "localtime"), "TZif")
			write(t, filepath.Join(dir, "timezone"), "not a zone\n")
		}, ""},
		{"copy with no name", func(t *testing.T, dir string) {
			write(t, filepath.Join(dir, "localtime"), "TZif")
		}, ""},
		{"no files", func(t *testing.T, dir string) {}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tc.setup(t, dir)
			got := ianaZone(zoneFromFiles(filepath.Join(dir, "localtime"), filepath.Join(dir, "timezone")))
			if got != tc.want {
				t.Errorf("zone = %q, want %q", got, tc.want)
			}
		})
	}
}

// link makes a symbolic link or fails the test.
func link(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

// write makes a file or fails the test.
func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
