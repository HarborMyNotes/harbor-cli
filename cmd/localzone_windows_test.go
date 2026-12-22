// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-12-22

package cmd

import (
	"testing"
	"time"
)

// TestSystemZoneWindows verifies that Windows names the zone the clock runs in, and
// by its IANA name.
func TestSystemZoneWindows(t *testing.T) {
	name := systemZone()
	loc, err := time.LoadLocation(name)
	if name == "" || err != nil {
		t.Fatalf("systemZone() = %q (%v), want an IANA zone", name, err)
	}
	now := time.Now()
	_, want := now.Zone()
	if _, got := now.In(loc).Zone(); got != want {
		t.Errorf("systemZone() = %q, %d seconds from UTC, but the clock is at %d", name, got, want)
	}
}
