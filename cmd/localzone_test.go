// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-12-22

package cmd

import (
	"testing"
	_ "time/tzdata"
)

// TestIanaZone pins which system answers become a zone to save. Everything that is
// not a real place's zone must become "", above all "Local".
func TestIanaZone(t *testing.T) {
	cases := map[string]string{
		"America/Los_Angeles": "America/Los_Angeles",
		"Asia/Calcutta":       "Asia/Calcutta",
		"/var/db/timezone/zoneinfo/America/Los_Angeles": "America/Los_Angeles",
		"../usr/share/zoneinfo/America/Indiana/Knox":    "America/Indiana/Knox",
		"/usr/share/zoneinfo/posix/Europe/Paris":        "Europe/Paris",
		"/usr/share/zoneinfo/right/Europe/Paris":        "Europe/Paris",
		"":                                              "",
		"Local":                                         "",
		"localtime":                                     "",
		"/usr/share/zoneinfo/localtime":                 "",
		"/usr/share/zoneinfo/posixrules":                "",
		"UTC":                                           "",
		"Etc/UTC":                                       "",
		"/usr/share/zoneinfo/Etc/UTC":                   "",
		"GMT":                                           "",
		"Etc/GMT":                                       "",
		"Etc/GMT-0":                                     "",
		"Greenwich":                                     "",
		"Factory":                                       "",
		"Europe/London":                                 "Europe/London",
		"Africa/Abidjan":                                "Africa/Abidjan",
		"Zulu":                                          "",
		"Etc/Unknown":                                   "",
		"Pacific Standard Time":                         "",
		"Not/AZone":                                     "",
		"/home/me/my-zone":                              "",
		"../../etc/passwd":                              "",
	}
	for in, want := range cases {
		if got := ianaZone(in); got != want {
			t.Errorf("ianaZone(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestComputerTimeZone runs the real lookup on whatever system runs the tests. The
// answer differs per machine, but it must be "" or a name ianaZone accepts.
func TestComputerTimeZone(t *testing.T) {
	zone := computerTimeZone()
	t.Logf("system says %q, zone %q", systemZone(), zone)
	if zone != "" && ianaZone(zone) != zone {
		t.Errorf("computerTimeZone() = %q, which is not a usable zone", zone)
	}
}
