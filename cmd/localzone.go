// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-12-22

package cmd

import (
	"strings"
	"time"
)

// computerTimeZone returns this computer's IANA time zone, or "" when it is not
// known for certain. It is a variable so a test can choose the zone.
var computerTimeZone = func() string { return ianaZone(systemZone()) }

// ianaZone turns what the system says about its zone, a name or the path of a zone
// file, into a name that is safe to save on an account. It returns "" for a name
// that means "this machine's setting", because on the server that is another place.
// It also returns "" for UTC and GMT under any of their names: Go reports UTC when it
// cannot read the zone, and servers and containers use both, so they say nothing
// about where the person is.
func ianaZone(name string) string {
	if i := strings.LastIndex(name, "zoneinfo/"); i >= 0 {
		name = name[i+len("zoneinfo/"):]
	}
	// Linux keeps second copies of every zone in these two folders.
	name = strings.TrimPrefix(strings.TrimPrefix(name, "posix/"), "right/")
	switch strings.TrimPrefix(strings.ToLower(name), "etc/") {
	case "", "local", "localtime", "posixrules", "factory":
		return ""
	case "gmt", "gmt0", "gmt+0", "gmt-0", "greenwich":
		// By name, because real places such as London use the abbreviation too.
		return ""
	}
	loc, err := time.LoadLocation(name)
	if err != nil || time.Now().In(loc).Format("MST") == "UTC" {
		return ""
	}
	return name
}
