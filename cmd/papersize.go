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

// paperSizeNames are the short names the apps put inside "Automatic (…)", used
// by the CLI wherever it names a size.
var paperSizeNames = map[string]string{
	"letter": "Letter",
	"legal":  "Legal",
	"a3":     "A3",
	"a4":     "A4",
	"a5":     "A5",
	"b5":     "B5",
}

// paperSizeAuto is the --paper-size word for Automatic on 'settings set'. The
// server stores Automatic as "", which reads as a mistake on a command line.
const paperSizeAuto = "auto"

// paperSizeAutoAlias is also taken for Automatic, because 'settings get' prints
// the word in full.
const paperSizeAutoAlias = "automatic"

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
// setting. Only the six sizes are taken: "" on a request means the saved setting,
// not Automatic, so "auto" here would need a settings read to learn which size
// Automatic stands for.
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
	if size == paperSizeAuto || size == paperSizeAutoAlias {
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

// paperSizeSettingLabel renders the saved paper size the way the web app's picker
// does: "A4" for a size, and "Automatic (A4)" for Automatic, with auto being the
// server's paper_size_auto. A value it does not know reads as Automatic, which is
// what the server builds on, and a missing or unknown paper_size_auto (an older
// server) leaves plain "Automatic".
func paperSizeSettingLabel(size, auto string) string {
	if isPaperSize(size) {
		return paperSizeNames[size]
	}
	if isPaperSize(auto) {
		return "Automatic (" + paperSizeNames[auto] + ")"
	}
	return "Automatic"
}
