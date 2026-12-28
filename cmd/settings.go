// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-06-22

package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/HarborMyNotes/harbor-cli/client"
	"github.com/spf13/cobra"
)

// settingsCmd is the parent for account-level user preferences (theme, default
// notebook, sort, locale, timezone, week start, paper size, offline icons,
// notification and editor preferences). Run on its own it shows them, like
// 'harbor settings get'.
var settingsCmd = &cobra.Command{
	Use:     "settings",
	Aliases: []string{"prefs", "preferences"},
	Short:   "View and update your account preferences",
	GroupID: groupAccount,
	RunE:    runSettingsGet,
	Long: `View and update your account-level preferences.

Run 'harbor settings' on its own to see them (the same as 'harbor settings get').

Settings cover your theme, default notebook, default note sort, locale, timezone,
week start, paper size, offline icons on shortcuts and stacks, notification
preferences, and editor preferences. They are account metadata (not note data) and
are NOT part of the sync stream — last write wins across devices.

'set' is a partial update: only the flags you actually pass are sent (your first
save can add this computer's timezone, see 'harbor settings set --help'), and the
server deep-merges the nested notification/editor preferences, so you can change
a single field without disturbing the rest.`,
}

// settingsGetCmd shows the current effective settings.
var settingsGetCmd = &cobra.Command{
	Use:   "get",
	Short: "Show your current settings",
	Long:  "Show the effective settings for your account (stored values overlaid on the built-in defaults, so the view is always complete even before your first change).",
	Example: `  harbor settings get
  harbor settings get --json | jq .data.theme`,
	RunE: runSettingsGet,
}

// runSettingsGet fetches and prints the effective settings. Both 'harbor
// settings' and 'harbor settings get' run it, so the two always show the same.
func runSettingsGet(cmd *cobra.Command, args []string) error {
	c, _, err := loadClientFromConfig()
	if err != nil {
		return err
	}
	data, err := c.GetSettings()
	if err != nil {
		return err
	}
	printResult(data, displaySettings)
	return nil
}

// settingsSetCmd applies a partial update. Only the flags the user explicitly
// set are sent; the nested notification_prefs / editor_prefs objects carry ONLY
// their changed sub-fields and the server deep-merges them.
var settingsSetCmd = &cobra.Command{
	Use:   "set",
	Short: "Update settings (only the flags you pass are changed)",
	Long: `Update your account preferences. Only the flags you pass are modified.

The nested notification and editor preferences are deep-merged on the server, so
changing one (for example --editor-font-size) leaves every other preference
untouched.

Your first save also sets your timezone to this computer's, if it is still UTC.
Pass --timezone to choose another, or to keep UTC.

The default notebook is handled three ways:
  --default-notebook <id>     adopt that notebook (it must exist)
  --clear-default-notebook    clear it (no default notebook)
  (neither)                   leave it unchanged

--checked-color sets the color of a ticked checklist box in your own notes:
default (Harbor's accent color) or grey. Print, exports and shared pages always use the
default.

Four settings lay out the note editor in the apps. They change only how your notes
look to you, never the notes, shared pages or exports. Printing from an app follows
the line and paragraph spacing, not the other two:
  --editor-line-length        how wide the text can get: narrow, medium, wide or
                              full (the default, no limit); phones ignore it
  --editor-line-spacing       space between lines: compact, normal (the default),
                              relaxed or double
  --editor-paragraph-spacing  extra space after each paragraph: none (the default),
                              small, medium or large
  --editor-bottom-space       room under a note's last line: none, small (the
                              default), medium or large

--editor-show-line-breaks turns the "Show line breaks" setting on or off (off by
default). When it is on, the note editor in the apps marks where a line ends without
starting a new paragraph. The marks are only on screen, never in print, PDFs or the
note itself.

--editor-inline-tags turns the "Tag with #" setting on (the default) or off. When it
is off, typing # in a note in the apps no longer opens the tag list, and a closing #
no longer makes a tag. Tags already in your notes stay.

--editor-slash-anywhere turns the "Slash menu anywhere" setting on or off (off by
default). When it is on, typing / after a space opens the insert menu anywhere in
a line in the apps, not only on an empty line.

--note-date picks which date notes show in the apps: updated (the date a note was
last changed, the default) or created. The CLI's own date columns do not change.

--week-start picks the first day of the week in the apps' calendars: sunday or
monday. auto (Automatic, the default) picks the day from your timezone; 'harbor
settings get' shows which, as "Automatic (Monday)". Due dates, reminders and
search do not change.

--paper-size sets the page size of every PDF Harbor makes: letter, legal, a3, a4,
a5 or b5. auto (Automatic, the default) picks Letter or A4 from your timezone;
'harbor settings get' shows which, as "Automatic (A4)".
Printing is not affected. A single PDF can use another size with its own
--paper-size flag.

--offline-icons-on-shortcuts-and-stacks adds the offline icon to Shortcuts and
folded stacks in the apps' sidebars. It is off by default.

The security-email preference cannot be disabled, so there is no flag for it.`,
	Example: `  harbor settings set --theme dark
  harbor settings set --editor-font-size 18 --editor-show-word-count
  harbor settings set --editor-line-length medium --editor-line-spacing relaxed
  harbor settings set --editor-paragraph-spacing small --editor-bottom-space large
  harbor settings set --editor-show-list-guides=false
  harbor settings set --editor-show-line-breaks
  harbor settings set --editor-hide-checked
  harbor settings set --editor-inline-tags=false
  harbor settings set --editor-slash-anywhere=true
  harbor settings set --checked-color grey
  harbor settings set --note-date created
  harbor settings set --week-start monday
  harbor settings set --week-start auto
  harbor settings set --paper-size a4
  harbor settings set --paper-size auto
  harbor settings set --offline-icons-on-shortcuts-and-stacks=true
  harbor settings set --default-notebook 5b1f2c9a-... --default-sort title
  harbor settings set --clear-default-notebook --email-product-news=false`,
	RunE: func(cmd *cobra.Command, args []string) error {
		// The body is built (and checked) before the client loads, so a bad value
		// fails the same way whether or not you are signed in.
		body, err := settingsBuildSetBody(cmd)
		if err != nil {
			return err
		}
		if len(body) == 0 {
			return errors.New("nothing to update — pass at least one flag (see 'harbor settings set --help')")
		}
		c, _, err := loadClientFromConfig()
		if err != nil {
			return err
		}
		zone, err := settingsFirstSaveZone(c, body)
		if err != nil {
			return err
		}
		if zone != "" {
			body["timezone"] = zone
		}
		data, err := c.UpdateSettings(body)
		if err != nil {
			return err
		}
		if zone != "" {
			fmt.Fprintln(os.Stderr, dim(fmt.Sprintf(settingsZoneNotice, zone)))
		}
		printResult(data, displaySettings)
		return nil
	},
}

// settingsZoneNotice tells the person that their first save also set the time zone.
const settingsZoneNotice = "Time zone set to %s, from this computer. Use --timezone to change it."

// settingsFirstSaveZone returns the time zone to send with this save, or "" for none.
//
// Until the first save the apps show dates in the device's own zone. The first save
// ends that: without a zone in it the server stores UTC as if the person chose it.
// So that save also carries this computer's zone. It does so only while the server
// reports UTC: a zone from sign-up or the profile shows here even before the first
// save, and the server keeps it by itself.
//
// A failed read stops the save, because saving without the answer could store UTC.
func settingsFirstSaveZone(c *client.Client, body map[string]any) (string, error) {
	if _, sent := body["timezone"]; sent {
		return "", nil
	}
	zone := computerTimeZone()
	if zone == "" {
		return "", nil
	}
	data, err := c.GetSettings()
	if err != nil {
		return "", err
	}
	current := parseJSON(client.UnwrapData(data))
	// Only an explicit null means "never saved"; a missing key says nothing.
	updated, known := current["updated_at"]
	if !known || updated != nil || str(current, "timezone") != "UTC" {
		return "", nil
	}
	return zone, nil
}

// settingsBuildSetBody assembles the partial PUT body for 'settings set' from
// the flags the user explicitly changed. Top-level scalars are copied straight
// through; the nested notification_prefs / editor_prefs objects are included
// only when at least one of their sub-fields changed (and then carry ONLY those
// changed sub-fields, so the server deep-merge never clobbers untouched prefs).
// It returns an error for a flag value the server is known to refuse.
func settingsBuildSetBody(cmd *cobra.Command) (map[string]any, error) {
	body := map[string]any{}

	// Top-level scalars — each is sent only when explicitly set.
	addStringIfChanged(cmd, body, "theme", "theme")
	addStringIfChanged(cmd, body, "default-sort", "default_sort")
	addStringIfChanged(cmd, body, "locale", "locale")
	addStringIfChanged(cmd, body, "timezone", "timezone")
	if cmd.Flags().Changed("week-start") {
		day, err := settingsWeekStart(stringFlag(cmd, "week-start"))
		if err != nil {
			return nil, err
		}
		body["week_start"] = day
	}
	if cmd.Flags().Changed("paper-size") {
		size, err := settingsPaperSize(stringFlag(cmd, "paper-size"))
		if err != nil {
			return nil, err
		}
		body["paper_size"] = size
	}
	addBoolIfChanged(cmd, body, "offline-icons-on-shortcuts-and-stacks", "offline_icons_on_shortcuts_and_stacks")

	// default_notebook_id is nullable: --default-notebook adopts an id while
	// --clear-default-notebook sends an explicit JSON null. They are mutually
	// exclusive (enforced via MarkFlagsMutuallyExclusive in init).
	if cmd.Flags().Changed("default-notebook") {
		body["default_notebook_id"] = stringFlag(cmd, "default-notebook")
	}
	if boolFlag(cmd, "clear-default-notebook") {
		body["default_notebook_id"] = nil
	}

	// notification_prefs — build a nested object containing only the changed
	// sub-fields. email_security is intentionally unsupported (the server coerces
	// it back to true), so it has no flag.
	notif := map[string]any{}
	addBoolIfChanged(cmd, notif, "email-reminders", "email_reminders")
	addBoolIfChanged(cmd, notif, "email-product-news", "email_product_news")
	addBoolIfChanged(cmd, notif, "push-reminders", "push_reminders")
	if len(notif) > 0 {
		body["notification_prefs"] = notif
	}

	// editor_prefs — same partial-nested pattern.
	editor := map[string]any{}
	addIntIfChanged(cmd, editor, "editor-font-size", "font_size")
	addStringIfChanged(cmd, editor, "editor-font-family", "font_family")
	for _, pref := range settingsLayoutPrefs {
		if !cmd.Flags().Changed(pref.flag) {
			continue
		}
		step, err := pref.parse(stringFlag(cmd, pref.flag))
		if err != nil {
			return nil, err
		}
		editor[pref.key] = step
	}
	addBoolIfChanged(cmd, editor, "editor-spellcheck", "spellcheck")
	addIntIfChanged(cmd, editor, "editor-autosave", "autosave_seconds")
	addBoolIfChanged(cmd, editor, "editor-show-word-count", "show_word_count")
	addBoolIfChanged(cmd, editor, "editor-show-list-guides", "show_list_guides")
	addBoolIfChanged(cmd, editor, "editor-show-line-breaks", "show_line_breaks")
	addBoolIfChanged(cmd, editor, "editor-hide-checked", "hide_checked")
	addBoolIfChanged(cmd, editor, "editor-inline-tags", "inline_tags")
	addBoolIfChanged(cmd, editor, "editor-slash-anywhere", "slash_anywhere")
	if cmd.Flags().Changed("checked-color") {
		color, err := settingsCheckedColor(stringFlag(cmd, "checked-color"))
		if err != nil {
			return nil, err
		}
		editor["checked_color"] = color
	}
	if cmd.Flags().Changed("note-date") {
		date, err := settingsNoteDate(stringFlag(cmd, "note-date"))
		if err != nil {
			return nil, err
		}
		editor["note_date"] = date
	}
	if len(editor) > 0 {
		body["editor_prefs"] = editor
	}

	return body, nil
}

// settingsLayoutPref is one of the note editor's layout settings: a named step
// stored as a string under editor_prefs.
type settingsLayoutPref struct {
	flag  string   // the 'settings set' flag, without the dashes
	key   string   // the key under editor_prefs
	label string   // the row label the apps show
	usage string   // the flag's help text
	steps []string // the values the server accepts; it answers anything else with a 422
	def   string   // what the server means by a missing key
}

// settingsLayoutPrefs are the layout settings, in the order the apps list them.
var settingsLayoutPrefs = []settingsLayoutPref{
	{
		flag:  "editor-line-length",
		key:   "line_length",
		label: "Line length",
		usage: "How wide the text in a note can get: narrow, medium, wide, or full (default full)",
		steps: []string{"narrow", "medium", "wide", "full"},
		def:   "full",
	},
	{
		flag:  "editor-line-spacing",
		key:   "line_spacing",
		label: "Line spacing",
		usage: "Space between lines: compact, normal, relaxed, or double (default normal)",
		steps: []string{"compact", "normal", "relaxed", "double"},
		def:   "normal",
	},
	{
		flag:  "editor-paragraph-spacing",
		key:   "paragraph_spacing",
		label: "Paragraph spacing",
		usage: "Extra space after each paragraph: none, small, medium, or large (default none)",
		steps: []string{"none", "small", "medium", "large"},
		def:   "none",
	},
	{
		flag:  "editor-bottom-space",
		key:   "bottom_space",
		label: "Space at the bottom",
		usage: "Room under a note's last line: none, small, medium, or large (default small)",
		steps: []string{"none", "small", "medium", "large"},
		def:   "small",
	},
}

// parse checks a flag value before any request, so a typo fails with the allowed
// list. Case and outer spaces are forgiven because the server only takes the
// lowercase spelling.
func (p settingsLayoutPref) parse(value string) (string, error) {
	step := strings.ToLower(strings.TrimSpace(value))
	for _, valid := range p.steps {
		if step == valid {
			return step, nil
		}
	}
	return "", fmt.Errorf("--%s must be one of %s", p.flag, strings.Join(p.steps, "|"))
}

// row renders the setting's 'settings get' row, with the step as the server sent it,
// so one this build does not know still shows. A missing value reads as the default,
// because that is what the server means by it.
func (p settingsLayoutPref) row(editor map[string]any) [2]string {
	step := str(editor, p.key)
	if step == "" {
		step = p.def
	}
	return [2]string{"  " + p.label, step}
}

// settingsCheckedColors are the values the server accepts for
// editor_prefs.checked_color; it answers anything else with a 422.
var settingsCheckedColors = []string{"default", "grey"}

// settingsCheckedColor checks a --checked-color value before any request, so a
// typo fails with the allowed list. Case and outer spaces are forgiven because
// the server only takes the lowercase spelling.
func settingsCheckedColor(value string) (string, error) {
	color := strings.ToLower(strings.TrimSpace(value))
	for _, valid := range settingsCheckedColors {
		if color == valid {
			return color, nil
		}
	}
	return "", fmt.Errorf("--checked-color must be one of %s", strings.Join(settingsCheckedColors, "|"))
}

// settingsNoteDates are the values the server accepts for
// editor_prefs.note_date; it answers anything else with a 422.
var settingsNoteDates = []string{"updated", "created"}

// settingsNoteDate checks a --note-date value before any request, so a typo
// fails with the allowed list. Case and outer spaces are forgiven because the
// server only takes the lowercase spelling.
func settingsNoteDate(value string) (string, error) {
	date := strings.ToLower(strings.TrimSpace(value))
	for _, valid := range settingsNoteDates {
		if date == valid {
			return date, nil
		}
	}
	return "", fmt.Errorf("--note-date must be one of %s", strings.Join(settingsNoteDates, "|"))
}

// settingsWeekStartNames maps the days the server accepts for week_start, besides
// "" for Automatic, to the names the apps show.
var settingsWeekStartNames = map[string]string{
	"sunday": "Sunday",
	"monday": "Monday",
}

// settingsWeekStart checks a --week-start value before any request and returns
// what to store. The server stores Automatic as "", which reads as a mistake on a
// command line, so the flag takes "auto", or "automatic" as 'settings get' prints
// it. Case and outer spaces are forgiven because the server only takes the
// lowercase spelling.
func settingsWeekStart(value string) (string, error) {
	day := strings.ToLower(strings.TrimSpace(value))
	if day == "auto" || day == "automatic" {
		return "", nil
	}
	if _, ok := settingsWeekStartNames[day]; ok {
		return day, nil
	}
	return "", errors.New("--week-start must be one of auto|sunday|monday")
}

// ===========================================================================
// Display
// ===========================================================================

// displaySettings renders the full effective settings as a grouped key/value
// detail view (top-level scalars, then notification and editor preferences).
func displaySettings(data []byte) {
	s := parseJSON(client.UnwrapData(data))
	if s == nil {
		fmt.Println(string(data))
		return
	}

	pairs := [][2]string{
		{"Theme", str(s, "theme")},
		{"Default notebook", settingsDefaultNotebook(s)},
		{"Default sort", str(s, "default_sort")},
		{"Locale", str(s, "locale")},
		{"Timezone", str(s, "timezone")},
		{"Week starts on", settingsWeekStartLabel(str(s, "week_start"), str(s, "week_start_auto"))},
		{"Paper size", paperSizeSettingLabel(str(s, "paper_size"), str(s, "paper_size_auto"))},
		{"Show offline icons on shortcuts and stacks", boolMark(boolean(s, "offline_icons_on_shortcuts_and_stacks"))},
	}

	// Notification preferences (nested).
	if n := nested(s, "notification_prefs"); n != nil {
		pairs = append(pairs,
			[2]string{dim("Notifications"), ""},
			[2]string{"  Email reminders", boolMark(boolean(n, "email_reminders"))},
			[2]string{"  Email product news", boolMark(boolean(n, "email_product_news"))},
			[2]string{"  Email security", boolMark(boolean(n, "email_security"))},
			[2]string{"  Push reminders", boolMark(boolean(n, "push_reminders"))},
		)
	}

	// Editor preferences (nested).
	if e := nested(s, "editor_prefs"); e != nil {
		pairs = append(pairs,
			[2]string{dim("Editor"), ""},
			[2]string{"  Font size", str(e, "font_size")},
			[2]string{"  Font family", str(e, "font_family")},
		)
		for _, pref := range settingsLayoutPrefs {
			pairs = append(pairs, pref.row(e))
		}
		pairs = append(pairs,
			[2]string{"  Spellcheck", boolMark(boolean(e, "spellcheck"))},
			[2]string{"  Autosave (seconds)", str(e, "autosave_seconds")},
			[2]string{"  Show word count", boolMark(boolean(e, "show_word_count"))},
			[2]string{"  Show list guide lines", boolMark(boolean(e, "show_list_guides"))},
			[2]string{"  Show line breaks", boolMark(boolean(e, "show_line_breaks"))},
			[2]string{"  Hide checked items", boolMark(boolean(e, "hide_checked"))},
			[2]string{"  Checked box color", settingsCheckedColorLabel(e)},
			[2]string{"  Tag with #", boolMark(settingsInlineTags(e))},
			// A missing value reads as off, because that is what the server means by it.
			[2]string{"  Slash menu anywhere", boolMark(boolean(e, "slash_anywhere"))},
			[2]string{"  Note date", settingsNoteDateLabel(e)},
		)
	}

	pairs = append(pairs, [2]string{"Updated", epochMS(num(s, "updated_at"))})
	printKV(pairs)
}

// settingsWeekStartLabel renders the saved week start the way the web app's picker
// does: "Monday" for a day, and "Automatic (Monday)" for Automatic, with auto being
// the server's week_start_auto. A day it does not know reads as Automatic, which is
// how the apps treat it, and a missing or unknown week_start_auto (an older server)
// leaves plain "Automatic".
func settingsWeekStartLabel(day, auto string) string {
	if name, ok := settingsWeekStartNames[day]; ok {
		return name
	}
	if name, ok := settingsWeekStartNames[auto]; ok {
		return "Automatic (" + name + ")"
	}
	return "Automatic"
}

// settingsCheckedColorLabel renders editor_prefs.checked_color as the value you
// would pass to --checked-color. A missing value reads as "default", because
// that is what the server means by it.
func settingsCheckedColorLabel(editor map[string]any) string {
	if color := str(editor, "checked_color"); color != "" {
		return color
	}
	return "default"
}

// settingsInlineTags reports editor_prefs.inline_tags. A missing value reads
// as on, because that is what the server means by it.
func settingsInlineTags(editor map[string]any) bool {
	if on, ok := editor["inline_tags"].(bool); ok {
		return on
	}
	return true
}

// settingsNoteDateLabel renders editor_prefs.note_date as the server sent it.
// A missing value reads as "updated", because that is what the server means by
// it.
func settingsNoteDateLabel(editor map[string]any) string {
	if date := str(editor, "note_date"); date != "" {
		return date
	}
	return "updated"
}

// settingsDefaultNotebook renders the default notebook id, or a dim placeholder
// when none is set (the JSON value is null).
func settingsDefaultNotebook(s map[string]any) string {
	if id := str(s, "default_notebook_id"); id != "" {
		return bold(id)
	}
	return dim("(none)")
}

func init() {
	// set — top-level scalar flags.
	settingsSetCmd.Flags().String("theme", "", "Color theme: system, light, or dark")
	settingsSetCmd.Flags().String("default-notebook", "", "Set the default notebook by id")
	settingsSetCmd.Flags().Bool("clear-default-notebook", false, "Clear the default notebook (no default)")
	settingsSetCmd.Flags().String("default-sort", "", "Default note sort: -updated_at, updated_at, -created_at, created_at, title, or -title")
	settingsSetCmd.Flags().String("locale", "", "Locale as a BCP-47 tag (e.g. en-US)")
	settingsSetCmd.Flags().String("timezone", "", "IANA timezone (e.g. America/New_York)")
	settingsSetCmd.Flags().String("week-start", "", "First day of the week in the apps' calendars: auto, sunday, or monday")
	settingsSetCmd.Flags().String("paper-size", "", "Page size of every PDF: auto, letter, legal, a3, a4, a5, or b5")
	settingsSetCmd.Flags().Bool("offline-icons-on-shortcuts-and-stacks", false, "Show offline icons on Shortcuts and folded stacks in the apps; =false turns it off")

	// set — editor preferences.
	settingsSetCmd.Flags().Int("editor-font-size", 0, "Editor font size (10–32)")
	settingsSetCmd.Flags().String("editor-font-family", "", "Editor font family: sans, serif, or mono")
	for _, pref := range settingsLayoutPrefs {
		settingsSetCmd.Flags().String(pref.flag, "", pref.usage)
	}
	settingsSetCmd.Flags().Bool("editor-spellcheck", false, "Enable editor spellcheck")
	settingsSetCmd.Flags().Int("editor-autosave", 0, "Editor autosave interval in seconds (1–60)")
	settingsSetCmd.Flags().Bool("editor-show-word-count", false, "Show the editor word count")
	settingsSetCmd.Flags().Bool("editor-show-list-guides", false, "Show list guide lines beside nested list items")
	settingsSetCmd.Flags().Bool("editor-show-line-breaks", false, "Mark each line break in the note editor (on screen only)")
	settingsSetCmd.Flags().Bool("editor-hide-checked", false, "Hide ticked checklist items in the note editor")
	settingsSetCmd.Flags().Bool("editor-inline-tags", false, "Open the tag list when you type # in a note (Tag with #); =false turns it off")
	settingsSetCmd.Flags().Bool("editor-slash-anywhere", false, "Open the insert menu when you type / after a space anywhere in a line (Slash menu anywhere); off by default, =true turns it on")
	settingsSetCmd.Flags().String("checked-color", "", "Color of a ticked checklist box: default or grey")
	settingsSetCmd.Flags().String("note-date", "", "Date notes show in the apps: updated or created")

	// set — notification preferences (email_security is omitted on purpose).
	settingsSetCmd.Flags().Bool("email-reminders", false, "Email me about reminders")
	settingsSetCmd.Flags().Bool("email-product-news", false, "Email me product news (opt-in)")
	settingsSetCmd.Flags().Bool("push-reminders", false, "Push-notify me about reminders")

	// Adopting and clearing the default notebook are contradictory.
	settingsSetCmd.MarkFlagsMutuallyExclusive("default-notebook", "clear-default-notebook")

	settingsCmd.AddCommand(settingsGetCmd, settingsSetCmd)
	rootCmd.AddCommand(settingsCmd)
}
