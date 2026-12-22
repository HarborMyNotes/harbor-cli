// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-12-22

package cmd

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// systemZone asks Windows for the computer's zone. Windows has its own zone names
// ("Pacific Standard Time"), which the server refuses. The ICU library that comes
// with Windows gives the IANA name, and it uses the person's region to choose. A
// Windows too old to have it gives "".
func systemZone() string {
	proc := windows.NewLazySystemDLL("icu.dll").NewProc("ucal_getDefaultTimeZone")
	if proc.Find() != nil {
		return ""
	}
	var name [128]uint16
	var status int32
	length, _, _ := proc.Call(
		uintptr(unsafe.Pointer(&name[0])),
		uintptr(len(name)),
		uintptr(unsafe.Pointer(&status)),
	)
	// ICU reports an error as a status above zero; below zero is only a warning.
	if n := int32(length); status > 0 || n <= 0 || int(n) > len(name) {
		return ""
	}
	return windows.UTF16ToString(name[:])
}
