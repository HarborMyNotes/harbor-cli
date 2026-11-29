// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-11-29

package cmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// paperSizes are the page sizes a Harbor PDF can be built on, in the order every
// Harbor app lists them. The server answers any other value with a 422.
var paperSizes = []string{"letter", "legal", "a3", "a4", "a5", "b5"}

// paperSizeNames are the short names the apps show for each size, so the CLI
// says "A4" where the web app says "A4".
var paperSizeNames = map[string]string{
	"letter": "Letter",
	"legal":  "Legal",
	"a3":     "A3",
	"a4":     "A4",
	"a5":     "A5",
	"b5":     "B5",
}

// paperSizeAuto is the --paper-size word for Automatic on 'settings set'. The
// server stores Automatic as "", which no one can type as a flag value.
const paperSizeAuto = "auto"

// normalizePaperSize forgives case and outer spaces, because the server only
// takes the lowercase spelling.
func normalizePaperSize(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

// isPaperSize reports whether size is one of the six real sizes.
func isPaperSize(size string) bool {
	_, ok := paperSizeNames[size]
	return ok
}

// pdfPaperSize reads --paper-size on a PDF command. An unset flag returns "", and
// the client then leaves paper_size off the request so the server uses the saved
// setting. "auto" is refused: on a request, "" means the saved setting, not
// Automatic, so the CLI has nothing honest to send for it.
func pdfPaperSize(cmd *cobra.Command) (string, error) {
	if !cmd.Flags().Changed("paper-size") {
		return "", nil
	}
	size := normalizePaperSize(stringFlag(cmd, "paper-size"))
	if isPaperSize(size) {
		return size, nil
	}
	return "", fmt.Errorf("--paper-size must be one of %s (leave it off to use your saved paper size)", strings.Join(paperSizes, "|"))
}

// settingsPaperSize checks a 'settings set --paper-size' value and returns what to
// store: "auto" becomes "" (Automatic), and a size is stored as itself.
func settingsPaperSize(value string) (string, error) {
	size := normalizePaperSize(value)
	if size == paperSizeAuto {
		return "", nil
	}
	if isPaperSize(size) {
		return size, nil
	}
	return "", fmt.Errorf("--paper-size must be one of %s|%s", paperSizeAuto, strings.Join(paperSizes, "|"))
}

// paperSizeName is the short name for a size. An unknown value is shown as the
// server sent it, so a size added on the server later still reads sensibly.
func paperSizeName(size string) string {
	if name, ok := paperSizeNames[size]; ok {
		return name
	}
	return size
}

// paperSizeSettingLabel renders the saved paper size the way the apps' picker
// does: "A4" for a size, and "Automatic (A4)" for Automatic, with auto being the
// server's paper_size_auto. With no paper_size_auto (an older server) Automatic
// is plain "Automatic".
func paperSizeSettingLabel(size, auto string) string {
	if size != "" {
		return paperSizeName(size)
	}
	if auto == "" {
		return "Automatic"
	}
	return "Automatic (" + paperSizeName(auto) + ")"
}
