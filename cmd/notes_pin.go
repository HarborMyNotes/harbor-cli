// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-11-29

package cmd

import (
	"fmt"

	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"
)

// notesPinCmd pins a note to the top of its lists.
var notesPinCmd = &cobra.Command{
	Use:   "pin <id>",
	Short: "Pin a note to the top of its lists",
	Args:  cobra.ExactArgs(1),
	Long: `Pin a note to the top of its lists. The pin belongs to the note, so every
device sees it. In the Harbor apps a pinned note comes first in All notes, its
notebook, its stack and its tags; search, the Trash, Recent and Shortcuts keep
their own order. Here, 'harbor notes list --pinned-first' lists it first.

Pinning is a setting, not an edit: the note's updated time stays the same and no
history version is made. Pinning a note that is already pinned changes nothing.
An encrypted note can be pinned without your passphrase.

A note in the Trash cannot be pinned or unpinned. Restore it first with
'harbor trash restore <id>'; it keeps the pin it had.`,
	Example: `  harbor notes pin 9c2e...
  harbor notes list --notebook 5b1f... --pinned-first`,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runNotePin(args[0], true)
	},
}

// notesUnpinCmd takes a note's pin away, so it goes back to its normal place.
var notesUnpinCmd = &cobra.Command{
	Use:   "unpin <id>",
	Short: "Unpin a note, so it goes back to its normal place in its lists",
	Args:  cobra.ExactArgs(1),
	Long: `Unpin a note. It goes back to its normal place in its lists.

Like pinning, this is a setting, not an edit: the note's updated time stays the
same and no history version is made. A note in the Trash cannot be unpinned;
restore it first with 'harbor trash restore <id>'.`,
	Example: "  harbor notes unpin 9c2e...",
	RunE: func(cmd *cobra.Command, args []string) error {
		return runNotePin(args[0], false)
	},
}

// runNotePin does the work of pin and unpin. It reads the note first because the
// server accepts a pin on a note in the Trash, but the Harbor apps and the MCP
// tools do not offer pinning there, so the CLI refuses it too.
func runNotePin(id string, pinned bool) error {
	c, creds, err := loadClientFromConfig()
	if err != nil {
		return err
	}
	current, err := c.GetNote(id, map[string]string{"deleted": "true"})
	if err != nil {
		return mapNoteError(err)
	}
	if boolean(parseJSON(current), "in_trash") {
		verb := "pinned"
		if !pinned {
			verb = "unpinned"
		}
		return fmt.Errorf("this note is in the Trash, so it cannot be %s. Restore it first with 'harbor trash restore %s'", verb, id)
	}
	data, err := c.SetNotePinned(id, pinned)
	if err != nil {
		return mapNoteError(err)
	}
	data = decryptResult(c, creds, data)
	if pinned {
		printResult(data, displayNotePinned)
	} else {
		printResult(data, displayNoteUnpinned)
	}
	return nil
}

// displayNotePinned confirms a pin with the same words the Harbor apps show.
func displayNotePinned(data []byte) {
	fmt.Println(colorize("Pinned to the top", text.FgGreen, text.Bold))
}

// displayNoteUnpinned confirms an unpin with the same words the Harbor apps show.
func displayNoteUnpinned(data []byte) {
	fmt.Println(colorize("Unpinned", text.FgGreen, text.Bold))
}

// pinnedMark renders a note list's PINNED cell: "yes" for a pinned note. A
// missing or zero pinned_at both mean not pinned.
func pinnedMark(n map[string]any) string {
	if num(n, "pinned_at") > 0 {
		return "yes"
	}
	return dim("·")
}

// pinnedDetail renders the note detail view's Pinned value: when it was pinned,
// or "no".
func pinnedDetail(n map[string]any) string {
	if ms := num(n, "pinned_at"); ms > 0 {
		return epochMS(ms)
	}
	return "no"
}

// init registers pin and unpin under `harbor notes`.
func init() {
	notesCmd.AddCommand(notesPinCmd, notesUnpinCmd)
}
