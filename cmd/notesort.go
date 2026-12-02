// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-12-02

package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/HarborMyNotes/harbor-cli/client"
	"github.com/spf13/cobra"
)

// noteSort is one of Harbor's note sorts: the value the API stores and the
// label the apps' Settings screen shows for it.
type noteSort struct {
	Value string
	Label string
}

// noteSorts are the six sorts a notebook can keep, in the order the server
// lists them. The API answers any other value with 422 invalid_note_sort.
var noteSorts = []noteSort{
	{Value: "-updated_at", Label: "Date updated (newest)"},
	{Value: "updated_at", Label: "Date updated (oldest)"},
	{Value: "-created_at", Label: "Date created (newest)"},
	{Value: "created_at", Label: "Date created (oldest)"},
	{Value: "title", Label: "Title (A–Z)"},
	{Value: "-title", Label: "Title (Z–A)"},
}

// noteSortDefault is the --sort word for "follow the account's default sort".
// The server stores it as "", which reads as a mistake on a command line.
const noteSortDefault = "default"

// noteSortDefaultLabel is how a notebook with no sort of its own reads.
const noteSortDefaultLabel = "Default"

// notebookCreateSortHelp is the --sort paragraph in the long help of notebooks
// create. It names 'harbor notes list --order' because the CLI's own list does
// not follow a notebook's sort.
const notebookCreateSortHelp = `--sort gives the notebook its own note sort, the same on every device:
-updated_at, updated_at, -created_at, created_at, title or -title. A leading -
means newest first for a date, and Z to A for the title. Leave --sort out (or
pass default) and the notebook follows your account's default sort ('harbor
settings set --default-sort'). The Harbor apps list the notebook's notes in this
order; 'harbor notes list' still takes --order.`

// notebookUpdateSortHelp is the --sort paragraph in the long help of notebooks
// update.
const notebookUpdateSortHelp = `--sort sets the notebook's own note sort, the same on every device:
-updated_at, updated_at, -created_at, created_at, title or -title. A leading -
means newest first for a date, and Z to A for the title. default puts the
notebook back on your account's default sort ('harbor settings set
--default-sort'). Leave --sort out and the sort is kept. The Harbor apps list
the notebook's notes in this order; 'harbor notes list' still takes --order.`

// noteSortIgnoredWarning is printed when the server saved the notebook but not
// its sort.
const noteSortIgnoredWarning = "⚠ this Harbor server does not support a notebook's own sort yet, so --sort was not saved"

// noteSortValues lists the six values, comma-separated, for help text and
// error messages.
func noteSortValues() string {
	values := make([]string, len(noteSorts))
	for i, s := range noteSorts {
		values[i] = s.Value
	}
	return strings.Join(values, ", ")
}

// parseNotebookSort turns a --sort value into what the API stores: one of the
// six sorts, or "" for default. Case and outer spaces are forgiven because the
// server only takes the lowercase spelling. An empty value is refused rather
// than read as default, so `--sort "$UNSET_VAR"` cannot wipe a stored sort.
func parseNotebookSort(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == noteSortDefault {
		return "", nil
	}
	for _, s := range noteSorts {
		if v == s.Value {
			return s.Value, nil
		}
	}
	return "", fmt.Errorf("invalid --sort %q — use one of %s, or %s to follow your account's default sort", raw, noteSortValues(), noteSortDefault)
}

// noteSortLabel is how a stored note_sort reads in the detail view. An empty
// or missing value is "Default". A value this build does not know (one from a
// newer server) also reads as "Default", because every Harbor app falls back
// to the default sort for it; --json still shows the stored value.
func noteSortLabel(stored string) string {
	v := strings.TrimSpace(stored)
	for _, s := range noteSorts {
		if v == s.Value {
			return s.Label
		}
	}
	return noteSortDefaultLabel
}

// addNotebookSortFlag registers --sort on notebooks create and update.
func addNotebookSortFlag(cmd *cobra.Command) {
	cmd.Flags().String("sort", "", "Note sort in this notebook: "+noteSortValues()+", or "+noteSortDefault+" to follow your account's default sort")
}

// addNotebookSortIfChanged puts the parsed --sort into body["note_sort"], but
// only when the user passed the flag. Leaving the key out is what keeps a
// stored sort on an update, so a rename must never send it.
func addNotebookSortIfChanged(cmd *cobra.Command, body map[string]any) error {
	if !cmd.Flags().Changed("sort") {
		return nil
	}
	sort, err := parseNotebookSort(stringFlag(cmd, "sort"))
	if err != nil {
		return err
	}
	body["note_sort"] = sort
	return nil
}

// warnIfSortIgnored prints a warning on stderr when --sort was sent but the
// reply has no note_sort. A server without the field ignores keys it does not
// know and answers success, so the reply is the only sign the sort was dropped.
func warnIfSortIgnored(body map[string]any, reply []byte) {
	if _, sent := body["note_sort"]; !sent {
		return
	}
	nb := parseJSON(client.UnwrapData(reply))
	if nb == nil {
		return
	}
	if _, ok := nb["note_sort"]; ok {
		return
	}
	fmt.Fprintln(os.Stderr, dim(noteSortIgnoredWarning))
}
