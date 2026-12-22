// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-12-22

//go:build !windows

package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// systemZone returns the zone this process runs in, as a name or a zone file path.
// Go knows the name only when TZ sets it. Otherwise it says "Local", and the name
// has to come from the files that hold the system's setting.
func systemZone() string {
	if name := time.Local.String(); name != "Local" {
		return name
	}
	return zoneFromFiles("/etc/localtime", "/etc/timezone")
}

// zoneFromFiles finds the zone's name from the system's files. localtime is a link
// into the zone database on macOS and most Linux systems. Where it is a plain copy,
// Debian's timezone file has the name, but it can be out of date, so it counts only
// when it agrees with the clock.
func zoneFromFiles(localtime, timezone string) string {
	// The first link is read before the final file, because one zone's file can
	// itself be a link to another zone's.
	if target, err := os.Readlink(localtime); err == nil && strings.Contains(target, "zoneinfo/") {
		return target
	}
	if target, err := filepath.EvalSymlinks(localtime); err == nil && strings.Contains(target, "zoneinfo/") {
		return target
	}
	data, err := os.ReadFile(timezone)
	if err != nil {
		return ""
	}
	name := strings.TrimSpace(string(data))
	loc, err := time.LoadLocation(name)
	if err != nil || !sameClock(loc, time.Local) {
		return ""
	}
	return name
}

// sameClock reports whether two zones show the same time all through this year. It
// looks at every month, so two zones that differ only in summer time do not match.
func sameClock(a, b *time.Location) bool {
	year := time.Now().Year()
	for month := time.January; month <= time.December; month++ {
		at := time.Date(year, month, 1, 12, 0, 0, 0, time.UTC)
		_, offsetA := at.In(a).Zone()
		_, offsetB := at.In(b).Zone()
		if offsetA != offsetB {
			return false
		}
	}
	return true
}
