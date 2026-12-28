// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-06-22

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/HarborMyNotes/harbor-cli/client"
	"github.com/spf13/cobra"
)

// settingsTestCmd builds a fresh command carrying the same flag set as
// 'settings set', so the partial-body builder can be exercised in isolation
// (without mutating the shared global command between tests).
func settingsTestCmd() *cobra.Command {
	c := &cobra.Command{Use: "set"}
	c.Flags().String("theme", "", "")
	c.Flags().String("default-notebook", "", "")
	c.Flags().Bool("clear-default-notebook", false, "")
	c.Flags().String("default-sort", "", "")
	c.Flags().String("locale", "", "")
	c.Flags().String("timezone", "", "")
	c.Flags().String("week-start", "", "")
	c.Flags().String("paper-size", "", "")
	c.Flags().Bool("offline-icons-on-shortcuts-and-stacks", false, "")
	c.Flags().Int("editor-font-size", 0, "")
	c.Flags().String("editor-font-family", "", "")
	for _, pref := range settingsLayoutPrefs {
		c.Flags().String(pref.flag, "", "")
	}
	c.Flags().Bool("editor-spellcheck", false, "")
	c.Flags().Int("editor-autosave", 0, "")
	c.Flags().Bool("editor-show-word-count", false, "")
	c.Flags().Bool("editor-show-list-guides", false, "")
	c.Flags().Bool("editor-show-line-breaks", false, "")
	c.Flags().Bool("editor-hide-checked", false, "")
	c.Flags().Bool("editor-inline-tags", false, "")
	c.Flags().Bool("editor-slash-anywhere", false, "")
	c.Flags().String("checked-color", "", "")
	c.Flags().String("note-date", "", "")
	c.Flags().Bool("email-reminders", false, "")
	c.Flags().Bool("email-product-news", false, "")
	c.Flags().Bool("push-reminders", false, "")
	return c
}

// settingsSavedReply is GET /settings for an account that has saved settings, so
// 'settings set' has no reason to add a time zone to its PUT.
var settingsSavedReply = mockReply{Status: 200, Body: `{"data":{"timezone":"UTC","updated_at":1750000000000}}`}

// stubComputerTimeZone makes this computer report zone for one test.
func stubComputerTimeZone(t *testing.T, zone string) {
	t.Helper()
	real := computerTimeZone
	computerTimeZone = func() string { return zone }
	t.Cleanup(func() { computerTimeZone = real })
}

// mustBuildSetBody runs settingsBuildSetBody and fails the test on an error, for
// the cases where every flag value is one the CLI accepts.
func mustBuildSetBody(t *testing.T, cmd *cobra.Command) map[string]any {
	t.Helper()
	body, err := settingsBuildSetBody(cmd)
	if err != nil {
		t.Fatalf("settingsBuildSetBody: %v", err)
	}
	return body
}

// TestSettingsBuildSetBodyPartial verifies that 'set' sends ONLY the flags the
// user actually changed, and that the nested objects carry ONLY their changed
// sub-fields (so the server deep-merge cannot clobber untouched preferences).
func TestSettingsBuildSetBodyPartial(t *testing.T) {
	cmd := settingsTestCmd()
	// Change one top-level scalar and one editor sub-field only.
	if err := cmd.Flags().Set("theme", "dark"); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Flags().Set("editor-font-size", "18"); err != nil {
		t.Fatal(err)
	}

	body := mustBuildSetBody(t, cmd)

	// Exactly two top-level keys: theme and the editor_prefs object.
	if len(body) != 2 {
		t.Fatalf("body has %d top-level keys, want 2: %v", len(body), body)
	}
	if body["theme"] != "dark" {
		t.Errorf("theme = %v, want dark", body["theme"])
	}
	// notification_prefs must be entirely absent (no notification flag changed).
	if _, ok := body["notification_prefs"]; ok {
		t.Errorf("notification_prefs should be absent, body = %v", body)
	}
	// Untouched scalars must be absent too.
	for _, k := range []string{"locale", "timezone", "default_sort", "default_notebook_id", "week_start", "paper_size", "offline_icons_on_shortcuts_and_stacks"} {
		if _, ok := body[k]; ok {
			t.Errorf("%s should be absent, body = %v", k, body)
		}
	}
	// editor_prefs must contain ONLY font_size — not the other four sub-fields.
	editor, ok := body["editor_prefs"].(map[string]any)
	if !ok {
		t.Fatalf("editor_prefs missing/not an object: %v", body["editor_prefs"])
	}
	if len(editor) != 1 || editor["font_size"] != 16+2 {
		t.Errorf("editor_prefs = %v, want only {font_size:18}", editor)
	}
	for _, k := range []string{"font_family", "line_length", "line_spacing", "paragraph_spacing", "bottom_space", "spellcheck", "autosave_seconds", "show_word_count", "show_list_guides", "show_line_breaks", "hide_checked", "inline_tags", "slash_anywhere", "checked_color", "note_date"} {
		if _, ok := editor[k]; ok {
			t.Errorf("editor_prefs.%s should be absent, got %v", k, editor)
		}
	}
}

// TestSettingsBuildSetBodyNotificationSubset verifies a single notification flag
// builds a notification_prefs object holding only that one sub-field.
func TestSettingsBuildSetBodyNotificationSubset(t *testing.T) {
	cmd := settingsTestCmd()
	if err := cmd.Flags().Set("email-product-news", "true"); err != nil {
		t.Fatal(err)
	}
	body := mustBuildSetBody(t, cmd)

	notif, ok := body["notification_prefs"].(map[string]any)
	if !ok {
		t.Fatalf("notification_prefs missing: %v", body)
	}
	if len(notif) != 1 || notif["email_product_news"] != true {
		t.Errorf("notification_prefs = %v, want only {email_product_news:true}", notif)
	}
	if _, ok := body["editor_prefs"]; ok {
		t.Errorf("editor_prefs should be absent, body = %v", body)
	}
}

// TestSettingsBuildSetBodyClearDefaultNotebook verifies --clear-default-notebook
// puts an explicit nil (JSON null) under default_notebook_id.
func TestSettingsBuildSetBodyClearDefaultNotebook(t *testing.T) {
	cmd := settingsTestCmd()
	if err := cmd.Flags().Set("clear-default-notebook", "true"); err != nil {
		t.Fatal(err)
	}
	body := mustBuildSetBody(t, cmd)

	val, present := body["default_notebook_id"]
	if !present {
		t.Fatalf("default_notebook_id should be present (as null), body = %v", body)
	}
	if val != nil {
		t.Errorf("default_notebook_id = %v, want explicit nil", val)
	}
}

// TestSettingsBuildSetBodyAdoptDefaultNotebook verifies --default-notebook sets
// the id string.
func TestSettingsBuildSetBodyAdoptDefaultNotebook(t *testing.T) {
	cmd := settingsTestCmd()
	if err := cmd.Flags().Set("default-notebook", "nb-1"); err != nil {
		t.Fatal(err)
	}
	body := mustBuildSetBody(t, cmd)
	if body["default_notebook_id"] != "nb-1" {
		t.Errorf("default_notebook_id = %v, want nb-1", body["default_notebook_id"])
	}
}

// TestSettingsBuildSetBodyEmpty verifies that passing no flags yields an empty
// body (the command turns this into a friendly "nothing to update" error).
func TestSettingsBuildSetBodyEmpty(t *testing.T) {
	if body := mustBuildSetBody(t, settingsTestCmd()); len(body) != 0 {
		t.Errorf("empty flags should yield empty body, got %v", body)
	}
}

// TestDisplaySettings verifies the detail view renders top-level scalars, the
// grouped nested preferences, and a placeholder when no default notebook is set.
func TestDisplaySettings(t *testing.T) {
	data := []byte(`{"data":{
		"theme":"dark",
		"default_notebook_id":null,
		"default_sort":"-updated_at",
		"locale":"en-US",
		"timezone":"UTC",
		"notification_prefs":{"email_reminders":true,"email_product_news":false,"email_security":true,"push_reminders":true},
		"editor_prefs":{"font_size":18,"font_family":"mono","spellcheck":true,"autosave_seconds":5,"show_word_count":false},
		"updated_at":1750000000000
	}}`)
	out := captureStdout(t, func() { displaySettings(data) })

	for _, want := range []string{"dark", "(none)", "Notifications", "Editor", "mono", "18"} {
		if !strings.Contains(out, want) {
			t.Errorf("display missing %q:\n%s", want, out)
		}
	}
}

// TestSettingsSetListGuidesWireBody runs the real 'settings set' against a mock
// API and pins the exact PUT body, so the flag name, the wire key, and the
// partial-update shape are all checked together.
func TestSettingsSetListGuidesWireBody(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"bare flag turns it on", []string{"--editor-show-list-guides"}, `{"editor_prefs":{"show_list_guides":true}}`},
		{"explicit true", []string{"--editor-show-list-guides=true"}, `{"editor_prefs":{"show_list_guides":true}}`},
		{"explicit false sends false", []string{"--editor-show-list-guides=false"}, `{"editor_prefs":{"show_list_guides":false}}`},
		{"not passed sends nothing for it", []string{"--theme", "dark"}, `{"theme":"dark"}`},
		{"other editor pref leaves it out", []string{"--editor-show-word-count"}, `{"editor_prefs":{"show_word_count":true}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newAPIMock(t, map[string]mockReply{
				"GET /api/v1/settings": settingsSavedReply,
				"PUT /api/v1/settings": {Status: 200, Body: `{"data":{"editor_prefs":{}}}`},
			})
			args := append([]string{"settings", "set"}, tc.args...)
			if _, err := runCLI(t, m, args...); err != nil {
				t.Fatalf("settings set: %v", err)
			}
			if got := m.rawBodyOf(t, "PUT /api/v1/settings"); got != tc.want {
				t.Errorf("body = %s, want %s", got, tc.want)
			}
		})
	}
}

// TestDisplaySettingsListGuides verifies the "Show list guide lines" row follows
// the stored value: a check mark when on, the dim dot when off.
func TestDisplaySettingsListGuides(t *testing.T) {
	cases := []struct {
		name   string
		editor string
		mark   string
	}{
		{"on", `{"show_list_guides":true}`, "✓"},
		{"off", `{"show_list_guides":false}`, "·"},
		{"missing reads as off", `{}`, "·"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(`{"data":{"theme":"system","editor_prefs":` + tc.editor + `}}`)
			out := captureStdout(t, func() { displaySettings(data) })
			line := ""
			for _, l := range strings.Split(out, "\n") {
				if strings.Contains(l, "Show list guide lines") {
					line = l
				}
			}
			if line == "" {
				t.Fatalf("no \"Show list guide lines\" row:\n%s", out)
			}
			if !strings.Contains(line, tc.mark) {
				t.Errorf("row = %q, want mark %q", line, tc.mark)
			}
		})
	}
}

// TestSettingsSetLineBreaksWireBody runs the real 'settings set' against a mock
// API and pins the exact PUT body: the one key, as a JSON boolean, and nothing else.
func TestSettingsSetLineBreaksWireBody(t *testing.T) {
	flag := settingsSetCmd.Flags().Lookup("editor-show-line-breaks")
	if flag == nil {
		t.Fatal("settings set has no --editor-show-line-breaks flag")
	}
	if flag.DefValue != "false" {
		t.Errorf("flag default = %q, want false: --help would show the setting as on by default", flag.DefValue)
	}

	cases := []struct {
		name string
		args []string
		want string
	}{
		{"bare flag turns it on", []string{"--editor-show-line-breaks"}, `{"editor_prefs":{"show_line_breaks":true}}`},
		{"explicit true", []string{"--editor-show-line-breaks=true"}, `{"editor_prefs":{"show_line_breaks":true}}`},
		{"explicit false sends false", []string{"--editor-show-line-breaks=false"}, `{"editor_prefs":{"show_line_breaks":false}}`},
		{"not passed sends nothing for it", []string{"--theme", "dark"}, `{"theme":"dark"}`},
		{"other editor pref leaves it out", []string{"--editor-show-list-guides"}, `{"editor_prefs":{"show_list_guides":true}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newAPIMock(t, map[string]mockReply{
				"GET /api/v1/settings": settingsSavedReply,
				"PUT /api/v1/settings": {Status: 200, Body: `{"data":{"editor_prefs":{}}}`},
			})
			args := append([]string{"settings", "set"}, tc.args...)
			if _, err := runCLI(t, m, args...); err != nil {
				t.Fatalf("settings set: %v", err)
			}
			if got := m.rawBodyOf(t, "PUT /api/v1/settings"); got != tc.want {
				t.Errorf("body = %s, want %s", got, tc.want)
			}
		})
	}
}

// TestDisplaySettingsLineBreaks verifies the "Show line breaks" row follows the
// stored value, reads as off when the server omits the key, and sits right after
// "Show list guide lines". Each case gives the neighbouring list guides setting the
// opposite value, so a row that read the wrong key would fail.
func TestDisplaySettingsLineBreaks(t *testing.T) {
	cases := []struct {
		name   string
		editor string
		mark   string
	}{
		{"on", `{"show_line_breaks":true,"show_list_guides":false}`, "✓"},
		{"off", `{"show_line_breaks":false,"show_list_guides":true}`, "·"},
		{"missing reads as off", `{"show_list_guides":true}`, "·"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(`{"data":{"theme":"system","editor_prefs":` + tc.editor + `}}`)
			out := captureStdout(t, func() { displaySettings(data) })
			lines := strings.Split(out, "\n")
			row, guides := -1, -1
			for i, l := range lines {
				if strings.Contains(l, "Show line breaks") {
					row = i
				}
				if strings.Contains(l, "Show list guide lines") {
					guides = i
				}
			}
			if row == -1 {
				t.Fatalf("no \"Show line breaks\" row:\n%s", out)
			}
			if guides == -1 || row != guides+1 {
				t.Errorf("row %d should come right after \"Show list guide lines\" (row %d):\n%s", row, guides, out)
			}
			if !strings.Contains(lines[row], tc.mark) {
				t.Errorf("row = %q, want mark %q", lines[row], tc.mark)
			}
		})
	}
}

// TestSettingsSetHideCheckedWireBody runs the real 'settings set' against a mock
// API and pins the exact PUT body. The server rejects anything but a JSON
// boolean for this key, so the body must carry true/false, never a string.
func TestSettingsSetHideCheckedWireBody(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"bare flag turns it on", []string{"--editor-hide-checked"}, `{"editor_prefs":{"hide_checked":true}}`},
		{"explicit true", []string{"--editor-hide-checked=true"}, `{"editor_prefs":{"hide_checked":true}}`},
		{"explicit false sends false", []string{"--editor-hide-checked=false"}, `{"editor_prefs":{"hide_checked":false}}`},
		{"not passed sends nothing for it", []string{"--theme", "dark"}, `{"theme":"dark"}`},
		{"other editor pref leaves it out", []string{"--editor-show-list-guides"}, `{"editor_prefs":{"show_list_guides":true}}`},
		{"sent beside another editor pref", []string{"--editor-hide-checked", "--editor-show-word-count=false"}, `{"editor_prefs":{"hide_checked":true,"show_word_count":false}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newAPIMock(t, map[string]mockReply{
				"GET /api/v1/settings": settingsSavedReply,
				"PUT /api/v1/settings": {Status: 200, Body: `{"data":{"editor_prefs":{}}}`},
			})
			args := append([]string{"settings", "set"}, tc.args...)
			if _, err := runCLI(t, m, args...); err != nil {
				t.Fatalf("settings set: %v", err)
			}
			if got := m.rawBodyOf(t, "PUT /api/v1/settings"); got != tc.want {
				t.Errorf("body = %s, want %s", got, tc.want)
			}
		})
	}
}

// TestDisplaySettingsHideChecked verifies the "Hide checked items" row follows
// the stored value and sits right after "Show line breaks".
func TestDisplaySettingsHideChecked(t *testing.T) {
	cases := []struct {
		name   string
		editor string
		mark   string
	}{
		{"on", `{"hide_checked":true}`, "✓"},
		{"off", `{"hide_checked":false}`, "·"},
		{"missing reads as off", `{}`, "·"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(`{"data":{"theme":"system","editor_prefs":` + tc.editor + `}}`)
			out := captureStdout(t, func() { displaySettings(data) })
			lines := strings.Split(out, "\n")
			row, breaks := -1, -1
			for i, l := range lines {
				if strings.Contains(l, "Hide checked items") {
					row = i
				}
				if strings.Contains(l, "Show line breaks") {
					breaks = i
				}
			}
			if row == -1 {
				t.Fatalf("no \"Hide checked items\" row:\n%s", out)
			}
			if breaks == -1 || row != breaks+1 {
				t.Errorf("row %d should come right after \"Show line breaks\" (row %d):\n%s", row, breaks, out)
			}
			if !strings.Contains(lines[row], tc.mark) {
				t.Errorf("row = %q, want mark %q", lines[row], tc.mark)
			}
		})
	}
}

// TestDisplaySettingsWithDefaultNotebook verifies the default notebook id shows
// when one is set.
func TestDisplaySettingsWithDefaultNotebook(t *testing.T) {
	data := []byte(`{"data":{"theme":"system","default_notebook_id":"nb-42","notification_prefs":{},"editor_prefs":{},"updated_at":null}}`)
	out := captureStdout(t, func() { displaySettings(data) })
	if !strings.Contains(out, "nb-42") {
		t.Errorf("default notebook id missing:\n%s", out)
	}
	// updated_at null should render as the em dash, not "0".
	if strings.Contains(out, "Updated") && !strings.Contains(out, "—") {
		t.Errorf("null updated_at should render as em dash:\n%s", out)
	}
}

// TestSettingsSetCheckedColorWireBody runs the real 'settings set' against a mock
// API and pins the exact PUT body: only checked_color goes under editor_prefs,
// in the lowercase spelling the server accepts.
func TestSettingsSetCheckedColorWireBody(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"grey", []string{"--checked-color", "grey"}, `{"editor_prefs":{"checked_color":"grey"}}`},
		{"default", []string{"--checked-color=default"}, `{"editor_prefs":{"checked_color":"default"}}`},
		{"case and spaces are forgiven", []string{"--checked-color", " Grey "}, `{"editor_prefs":{"checked_color":"grey"}}`},
		{"not passed sends nothing for it", []string{"--editor-hide-checked"}, `{"editor_prefs":{"hide_checked":true}}`},
		{"sent beside another editor pref", []string{"--checked-color", "grey", "--editor-hide-checked=false"}, `{"editor_prefs":{"checked_color":"grey","hide_checked":false}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newAPIMock(t, map[string]mockReply{
				"GET /api/v1/settings": settingsSavedReply,
				"PUT /api/v1/settings": {Status: 200, Body: `{"data":{"editor_prefs":{"checked_color":"grey"}}}`},
			})
			args := append([]string{"settings", "set"}, tc.args...)
			if _, err := runCLI(t, m, args...); err != nil {
				t.Fatalf("settings set: %v", err)
			}
			if got := m.rawBodyOf(t, "PUT /api/v1/settings"); got != tc.want {
				t.Errorf("body = %s, want %s", got, tc.want)
			}
		})
	}
}

// TestSettingsSetCheckedColorRefused verifies a value the server would refuse
// fails in the CLI with the allowed list, and that no request is made — not
// even when it sits beside a valid flag.
func TestSettingsSetCheckedColorRefused(t *testing.T) {
	for _, value := range []string{"gray", "blue", "", "1", "true", "null"} {
		t.Run(value, func(t *testing.T) {
			m := newAPIMock(t, map[string]mockReply{})
			_, err := runCLI(t, m, "settings", "set", "--theme", "dark", "--checked-color", value)
			if err == nil {
				t.Fatalf("--checked-color %q should be refused", value)
			}
			if !strings.Contains(err.Error(), "--checked-color must be one of default|grey") {
				t.Errorf("error = %q, want the allowed list", err)
			}
			if calls := m.calls(); len(calls) != 0 {
				t.Errorf("a refused value must not reach the server, got %v", calls)
			}
		})
	}
}

// TestSettingsSetCheckedColorServerRefusal verifies that when the server refuses
// the value anyway, its 422 message reaches the person naming the field.
func TestSettingsSetCheckedColorServerRefusal(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"GET /api/v1/settings": settingsSavedReply,
		"PUT /api/v1/settings": {Status: 422, Body: `{"error":{"code":"validation_failed","message":"validation failed","details":{"editor_prefs.checked_color":"must be one of default, grey"},"request_id":"req_test"}}`},
	})
	_, err := runCLI(t, m, "settings", "set", "--checked-color", "grey")
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want an *client.APIError", err)
	}
	errOut := captureStderr(t, func() { renderError(err) })
	if !strings.Contains(errOut, "editor_prefs.checked_color: must be one of default, grey") {
		t.Errorf("the server's message is missing:\n%s", errOut)
	}
}

// TestDisplaySettingsCheckedColor verifies the "Checked box color" row shows the
// stored value, reads a missing value as default, and sits right after "Hide
// checked items".
func TestDisplaySettingsCheckedColor(t *testing.T) {
	cases := []struct {
		name   string
		editor string
		want   string
	}{
		{"grey", `{"checked_color":"grey"}`, "grey"},
		{"default", `{"checked_color":"default"}`, "default"},
		{"missing reads as default", `{}`, "default"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(`{"data":{"theme":"system","editor_prefs":` + tc.editor + `}}`)
			out := captureStdout(t, func() { displaySettings(data) })
			lines := strings.Split(out, "\n")
			row, hide := -1, -1
			for i, l := range lines {
				if strings.Contains(l, "Checked box color") {
					row = i
				}
				if strings.Contains(l, "Hide checked items") {
					hide = i
				}
			}
			if row == -1 {
				t.Fatalf("no \"Checked box color\" row:\n%s", out)
			}
			if hide == -1 || row != hide+1 {
				t.Errorf("row %d should come right after \"Hide checked items\" (row %d):\n%s", row, hide, out)
			}
			if got := strings.Trim(strings.SplitN(lines[row], "Checked box color", 2)[1], " │"); got != tc.want {
				t.Errorf("value = %q, want %q (row %q)", got, tc.want, lines[row])
			}
		})
	}
}

// TestSettingsSetNoteDateWireBody runs the real 'settings set' against a mock
// API and pins the exact PUT body: only note_date goes under editor_prefs, in
// the lowercase spelling the server accepts, and the reply shows the new row.
func TestSettingsSetNoteDateWireBody(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"created", []string{"--note-date", "created"}, `{"editor_prefs":{"note_date":"created"}}`},
		{"updated", []string{"--note-date=updated"}, `{"editor_prefs":{"note_date":"updated"}}`},
		{"case and spaces are forgiven", []string{"--note-date", " Created "}, `{"editor_prefs":{"note_date":"created"}}`},
		{"not passed sends nothing for it", []string{"--checked-color", "grey"}, `{"editor_prefs":{"checked_color":"grey"}}`},
		{"sent beside another editor pref", []string{"--note-date", "created", "--editor-hide-checked=false"}, `{"editor_prefs":{"hide_checked":false,"note_date":"created"}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newAPIMock(t, map[string]mockReply{
				"GET /api/v1/settings": settingsSavedReply,
				"PUT /api/v1/settings": {Status: 200, Body: `{"data":{"editor_prefs":{"note_date":"created"}}}`},
			})
			args := append([]string{"settings", "set"}, tc.args...)
			out, err := runCLI(t, m, args...)
			if err != nil {
				t.Fatalf("settings set: %v", err)
			}
			if got := m.rawBodyOf(t, "PUT /api/v1/settings"); got != tc.want {
				t.Errorf("body = %s, want %s", got, tc.want)
			}
			if got := settingsRowValue(t, out, "Note date"); got != "created" {
				t.Errorf("Note date row = %q, want created:\n%s", got, out)
			}
		})
	}
}

// TestSettingsSetNoteDateRefused verifies a value the server would refuse fails
// in the CLI with the allowed list, and that no request is made — not even when
// it sits beside a valid flag.
func TestSettingsSetNoteDateRefused(t *testing.T) {
	for _, value := range []string{"foo", "modified", "updated_at", "", "1", "null"} {
		t.Run(value, func(t *testing.T) {
			m := newAPIMock(t, map[string]mockReply{})
			_, err := runCLI(t, m, "settings", "set", "--theme", "dark", "--note-date", value)
			if err == nil {
				t.Fatalf("--note-date %q should be refused", value)
			}
			if !strings.Contains(err.Error(), "--note-date must be one of updated|created") {
				t.Errorf("error = %q, want the allowed list", err)
			}
			if calls := m.calls(); len(calls) != 0 {
				t.Errorf("a refused value must not reach the server, got %v", calls)
			}
		})
	}
}

// TestSettingsSetNoteDateServerRefusal verifies that when the server refuses the
// value anyway, its 422 message reaches the person naming the field.
func TestSettingsSetNoteDateServerRefusal(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"GET /api/v1/settings": settingsSavedReply,
		"PUT /api/v1/settings": {Status: 422, Body: `{"error":{"code":"validation_failed","message":"validation failed","details":{"editor_prefs.note_date":"must be one of updated, created"},"request_id":"req_test"}}`},
	})
	_, err := runCLI(t, m, "settings", "set", "--note-date", "created")
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want an *client.APIError", err)
	}
	errOut := captureStderr(t, func() { renderError(err) })
	if !strings.Contains(errOut, "editor_prefs.note_date: must be one of updated, created") {
		t.Errorf("the server's message is missing:\n%s", errOut)
	}
}

// TestDisplaySettingsNoteDate verifies the "Note date" row shows the value the
// server sends, reads a missing value as updated, and sits right after "Slash
// menu anywhere" in the Editor block.
func TestDisplaySettingsNoteDate(t *testing.T) {
	cases := []struct {
		name   string
		editor string
		want   string
	}{
		{"created", `{"note_date":"created"}`, "created"},
		{"updated", `{"note_date":"updated"}`, "updated"},
		{"missing reads as updated", `{}`, "updated"},
		{"a value a newer server stored is shown as sent", `{"note_date":"opened"}`, "opened"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(`{"data":{"theme":"system","editor_prefs":` + tc.editor + `}}`)
			out := captureStdout(t, func() { displaySettings(data) })
			if got := settingsRowValue(t, out, "Note date"); got != tc.want {
				t.Errorf("value = %q, want %q:\n%s", got, tc.want, out)
			}
			lines := strings.Split(out, "\n")
			row, slash := -1, -1
			for i, l := range lines {
				if strings.Contains(l, "Note date") {
					row = i
				}
				if strings.Contains(l, "Slash menu anywhere") {
					slash = i
				}
			}
			if slash == -1 || row != slash+1 {
				t.Errorf("row %d should come right after \"Slash menu anywhere\" (row %d):\n%s", row, slash, out)
			}
		})
	}
}

// TestSettingsSetInlineTagsWireBody runs the real 'settings set' against a mock
// API and pins the exact PUT body. The server refuses anything but a JSON
// boolean for this key, so the body must carry true/false, never a string.
func TestSettingsSetInlineTagsWireBody(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"=false turns it off", []string{"--editor-inline-tags=false"}, `{"editor_prefs":{"inline_tags":false}}`},
		{"=true turns it back on", []string{"--editor-inline-tags=true"}, `{"editor_prefs":{"inline_tags":true}}`},
		{"bare flag turns it on", []string{"--editor-inline-tags"}, `{"editor_prefs":{"inline_tags":true}}`},
		{"not passed sends nothing for it", []string{"--theme", "dark"}, `{"theme":"dark"}`},
		{"other editor pref leaves it out", []string{"--editor-hide-checked"}, `{"editor_prefs":{"hide_checked":true}}`},
		{"sent beside another editor pref", []string{"--editor-inline-tags=false", "--editor-hide-checked=false"}, `{"editor_prefs":{"hide_checked":false,"inline_tags":false}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newAPIMock(t, map[string]mockReply{
				"GET /api/v1/settings": settingsSavedReply,
				"PUT /api/v1/settings": {Status: 200, Body: `{"data":{"editor_prefs":{}}}`},
			})
			args := append([]string{"settings", "set"}, tc.args...)
			if _, err := runCLI(t, m, args...); err != nil {
				t.Fatalf("settings set: %v", err)
			}
			if got := m.rawBodyOf(t, "PUT /api/v1/settings"); got != tc.want {
				t.Errorf("body = %s, want %s", got, tc.want)
			}
		})
	}
}

// TestSettingsSetInlineTagsServerRefusal verifies the server's 422 for a bad
// inline_tags value reaches the user with the key and its message.
func TestSettingsSetInlineTagsServerRefusal(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"GET /api/v1/settings": settingsSavedReply,
		"PUT /api/v1/settings": {Status: 422, Body: `{"error":{"code":"validation_failed","message":"validation failed","details":{"editor_prefs.inline_tags":"must be true or false"},"request_id":"req_test"}}`},
	})
	_, err := runCLI(t, m, "settings", "set", "--editor-inline-tags=false")
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want an *client.APIError", err)
	}
	errOut := captureStderr(t, func() { renderError(err) })
	if !strings.Contains(errOut, "editor_prefs.inline_tags: must be true or false") {
		t.Errorf("the server's message is missing:\n%s", errOut)
	}
}

// TestDisplaySettingsInlineTags verifies the "Tag with #" row follows the
// stored value, reads a missing (or non-boolean) value as on, and sits right
// after "Checked box color".
func TestDisplaySettingsInlineTags(t *testing.T) {
	cases := []struct {
		name   string
		editor string
		mark   string
	}{
		{"on", `{"inline_tags":true}`, "✓"},
		{"off", `{"inline_tags":false}`, "·"},
		{"missing reads as on", `{}`, "✓"},
		{"null reads as on", `{"inline_tags":null}`, "✓"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(`{"data":{"theme":"system","editor_prefs":` + tc.editor + `}}`)
			out := captureStdout(t, func() { displaySettings(data) })
			if got := settingsRowValue(t, out, "Tag with #"); !strings.Contains(got, tc.mark) {
				t.Errorf("value = %q, want mark %q:\n%s", got, tc.mark, out)
			}
			lines := strings.Split(out, "\n")
			row, color := -1, -1
			for i, l := range lines {
				if strings.Contains(l, "Tag with #") {
					row = i
				}
				if strings.Contains(l, "Checked box color") {
					color = i
				}
			}
			if color == -1 || row != color+1 {
				t.Errorf("row %d should come right after \"Checked box color\" (row %d):\n%s", row, color, out)
			}
		})
	}
}

// TestSettingsSetSlashAnywhereWireBody runs the real 'settings set' against a
// mock API and pins the exact PUT body. The server refuses anything but a JSON
// boolean for this key, so the body must carry true/false, never a string.
func TestSettingsSetSlashAnywhereWireBody(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"=true turns it on", []string{"--editor-slash-anywhere=true"}, `{"editor_prefs":{"slash_anywhere":true}}`},
		{"=false turns it off", []string{"--editor-slash-anywhere=false"}, `{"editor_prefs":{"slash_anywhere":false}}`},
		{"bare flag turns it on", []string{"--editor-slash-anywhere"}, `{"editor_prefs":{"slash_anywhere":true}}`},
		{"not passed sends nothing for it", []string{"--theme", "dark"}, `{"theme":"dark"}`},
		{"other editor pref leaves it out", []string{"--editor-inline-tags=false"}, `{"editor_prefs":{"inline_tags":false}}`},
		{"sent beside Tag with #", []string{"--editor-slash-anywhere=true", "--editor-inline-tags=false"}, `{"editor_prefs":{"inline_tags":false,"slash_anywhere":true}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newAPIMock(t, map[string]mockReply{
				"GET /api/v1/settings": settingsSavedReply,
				"PUT /api/v1/settings": {Status: 200, Body: `{"data":{"editor_prefs":{}}}`},
			})
			args := append([]string{"settings", "set"}, tc.args...)
			if _, err := runCLI(t, m, args...); err != nil {
				t.Fatalf("settings set: %v", err)
			}
			if got := m.rawBodyOf(t, "PUT /api/v1/settings"); got != tc.want {
				t.Errorf("body = %s, want %s", got, tc.want)
			}
		})
	}
}

// TestSettingsSetSlashAnywhereServerRefusal verifies the server's 422 for a bad
// slash_anywhere value reaches the user with the key and its message.
func TestSettingsSetSlashAnywhereServerRefusal(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"GET /api/v1/settings": settingsSavedReply,
		"PUT /api/v1/settings": {Status: 422, Body: `{"error":{"code":"validation_failed","message":"validation failed","details":{"editor_prefs.slash_anywhere":"must be true or false"},"request_id":"req_test"}}`},
	})
	_, err := runCLI(t, m, "settings", "set", "--editor-slash-anywhere=true")
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want an *client.APIError", err)
	}
	errOut := captureStderr(t, func() { renderError(err) })
	if !strings.Contains(errOut, "editor_prefs.slash_anywhere: must be true or false") {
		t.Errorf("the server's message is missing:\n%s", errOut)
	}
}

// TestDisplaySettingsSlashAnywhere verifies the "Slash menu anywhere" row
// follows the stored value, reads a missing (or non-boolean) value as off, and
// sits right after "Tag with #".
func TestDisplaySettingsSlashAnywhere(t *testing.T) {
	cases := []struct {
		name   string
		editor string
		mark   string
	}{
		{"on", `{"slash_anywhere":true}`, "✓"},
		{"off", `{"slash_anywhere":false}`, "·"},
		{"missing reads as off", `{}`, "·"},
		{"null reads as off", `{"slash_anywhere":null}`, "·"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(`{"data":{"theme":"system","editor_prefs":` + tc.editor + `}}`)
			out := captureStdout(t, func() { displaySettings(data) })
			if got := settingsRowValue(t, out, "Slash menu anywhere"); !strings.Contains(got, tc.mark) {
				t.Errorf("value = %q, want mark %q:\n%s", got, tc.mark, out)
			}
			lines := strings.Split(out, "\n")
			row, tags := -1, -1
			for i, l := range lines {
				if strings.Contains(l, "Slash menu anywhere") {
					row = i
				}
				if strings.Contains(l, "Tag with #") {
					tags = i
				}
			}
			if tags == -1 || row != tags+1 {
				t.Errorf("row %d should come right after \"Tag with #\" (row %d):\n%s", row, tags, out)
			}
		})
	}
}

// TestSettingsSetOfflineIconsWireBody runs the real 'settings set' against a
// mock API and pins the exact PUT body: the key is top level, a JSON boolean,
// and is sent only when the flag is passed.
func TestSettingsSetOfflineIconsWireBody(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"=true turns it on", []string{"--offline-icons-on-shortcuts-and-stacks=true"}, `{"offline_icons_on_shortcuts_and_stacks":true}`},
		{"=false turns it off", []string{"--offline-icons-on-shortcuts-and-stacks=false"}, `{"offline_icons_on_shortcuts_and_stacks":false}`},
		{"bare flag turns it on", []string{"--offline-icons-on-shortcuts-and-stacks"}, `{"offline_icons_on_shortcuts_and_stacks":true}`},
		{"not passed sends nothing for it", []string{"--theme", "dark"}, `{"theme":"dark"}`},
		{"an editor pref leaves it out", []string{"--editor-hide-checked"}, `{"editor_prefs":{"hide_checked":true}}`},
		{"sent beside another setting", []string{"--offline-icons-on-shortcuts-and-stacks", "--theme", "dark"}, `{"offline_icons_on_shortcuts_and_stacks":true,"theme":"dark"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newAPIMock(t, map[string]mockReply{
				"GET /api/v1/settings": settingsSavedReply,
				"PUT /api/v1/settings": {Status: 200, Body: `{"data":{"theme":"dark"}}`},
			})
			args := append([]string{"settings", "set"}, tc.args...)
			if _, err := runCLI(t, m, args...); err != nil {
				t.Fatalf("settings set: %v", err)
			}
			if got := m.rawBodyOf(t, "PUT /api/v1/settings"); got != tc.want {
				t.Errorf("body = %s, want %s", got, tc.want)
			}
		})
	}
}

// TestSettingsSetOfflineIconsServerRefusal verifies the server's 422 for a bad
// offline_icons_on_shortcuts_and_stacks value reaches the user with the key and
// its message.
func TestSettingsSetOfflineIconsServerRefusal(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"GET /api/v1/settings": settingsSavedReply,
		"PUT /api/v1/settings": {Status: 422, Body: `{"error":{"code":"validation_failed","message":"validation failed","details":{"offline_icons_on_shortcuts_and_stacks":"must be true or false"},"request_id":"req_test"}}`},
	})
	_, err := runCLI(t, m, "settings", "set", "--offline-icons-on-shortcuts-and-stacks")
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want an *client.APIError", err)
	}
	errOut := captureStderr(t, func() { renderError(err) })
	if !strings.Contains(errOut, "offline_icons_on_shortcuts_and_stacks: must be true or false") {
		t.Errorf("the server's message is missing:\n%s", errOut)
	}
}

// TestDisplaySettingsOfflineIcons verifies the offline-icons row follows the
// stored value, reads a missing (older server) or non-boolean value as off, and
// sits in the top-level group right after "Paper size".
func TestDisplaySettingsOfflineIcons(t *testing.T) {
	const label = "Show offline icons on shortcuts and stacks"
	cases := []struct {
		name  string
		field string
		mark  string
	}{
		{"on", `,"offline_icons_on_shortcuts_and_stacks":true`, "✓"},
		{"off", `,"offline_icons_on_shortcuts_and_stacks":false`, "·"},
		{"missing reads as off", ``, "·"},
		{"null reads as off", `,"offline_icons_on_shortcuts_and_stacks":null`, "·"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(`{"data":{"theme":"system","paper_size":"a4","editor_prefs":{}` + tc.field + `}}`)
			out := captureStdout(t, func() { displaySettings(data) })
			if got := settingsRowValue(t, out, label); !strings.Contains(got, tc.mark) {
				t.Errorf("value = %q, want mark %q:\n%s", got, tc.mark, out)
			}
			lines := strings.Split(out, "\n")
			row, paper := -1, -1
			for i, l := range lines {
				if strings.Contains(l, label) {
					row = i
				}
				if strings.Contains(l, "Paper size") {
					paper = i
				}
			}
			if paper == -1 || row != paper+1 {
				t.Errorf("row %d should come right after \"Paper size\" (row %d):\n%s", row, paper, out)
			}
		})
	}
}

// TestSettingsSetPaperSizeWireBody runs the real 'settings set' against a mock
// API and pins the exact PUT body: paper_size is top level, auto is sent as ""
// (Automatic), and the reply is shown with the new Paper size row.
func TestSettingsSetPaperSizeWireBody(t *testing.T) {
	cases := []struct {
		name  string
		args  []string
		reply string
		want  string
		shown string
	}{
		{"a4", []string{"--paper-size", "a4"}, `"paper_size":"a4","paper_size_auto":"letter"`, `{"paper_size":"a4"}`, "A4"},
		{"auto sends empty", []string{"--paper-size", "auto"}, `"paper_size":"","paper_size_auto":"a4"`, `{"paper_size":""}`, "Automatic (A4)"},
		{"automatic is auto", []string{"--paper-size", "Automatic"}, `"paper_size":"","paper_size_auto":"letter"`, `{"paper_size":""}`, "Automatic (Letter)"},
		{"case and spaces are forgiven", []string{"--paper-size", " B5 "}, `"paper_size":"b5"`, `{"paper_size":"b5"}`, "B5"},
		{"sent beside another setting", []string{"--paper-size=letter", "--theme", "dark"}, `"paper_size":"letter"`, `{"paper_size":"letter","theme":"dark"}`, "Letter"},
		{"not passed sends nothing for it", []string{"--theme", "dark"}, `"paper_size":"","paper_size_auto":"letter"`, `{"theme":"dark"}`, "Automatic (Letter)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newAPIMock(t, map[string]mockReply{
				"GET /api/v1/settings": settingsSavedReply,
				"PUT /api/v1/settings": {Status: 200, Body: `{"data":{"theme":"dark",` + tc.reply + `}}`},
			})
			args := append([]string{"settings", "set"}, tc.args...)
			out, err := runCLI(t, m, args...)
			if err != nil {
				t.Fatalf("settings set: %v", err)
			}
			if got := m.rawBodyOf(t, "PUT /api/v1/settings"); got != tc.want {
				t.Errorf("body = %s, want %s", got, tc.want)
			}
			if got := settingsRowValue(t, out, "Paper size"); got != tc.shown {
				t.Errorf("Paper size row = %q, want %q:\n%s", got, tc.shown, out)
			}
		})
	}
}

// TestSettingsSetPaperSizeRefused verifies a size the server would refuse fails
// in the CLI with the allowed list, and that no request is made — not even when
// it sits beside a valid flag.
func TestSettingsSetPaperSizeRefused(t *testing.T) {
	for _, value := range []string{"a6", "tabloid", "autom", "", "null"} {
		t.Run(value, func(t *testing.T) {
			m := newAPIMock(t, map[string]mockReply{})
			_, err := runCLI(t, m, "settings", "set", "--theme", "dark", "--paper-size", value)
			if err == nil {
				t.Fatalf("--paper-size %q should be refused", value)
			}
			if !strings.Contains(err.Error(), "--paper-size must be one of auto|letter|legal|a3|a4|a5|b5") {
				t.Errorf("error = %q, want the allowed list", err)
			}
			if calls := m.calls(); len(calls) != 0 {
				t.Errorf("a refused value must not reach the server, got %v", calls)
			}
		})
	}
}

// TestDisplaySettingsPaperSize verifies the "Paper size" row reads like the
// apps' picker and sits right after "Week starts on".
func TestDisplaySettingsPaperSize(t *testing.T) {
	cases := []struct {
		name   string
		fields string
		want   string
	}{
		{"a size", `"paper_size":"a4","paper_size_auto":"letter"`, "A4"},
		{"automatic names its size", `"paper_size":"","paper_size_auto":"a4"`, "Automatic (A4)"},
		{"automatic without paper_size_auto", `"paper_size":""`, "Automatic"},
		{"an older server sends neither", ``, "Automatic"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fields := `"timezone":"Europe/Zurich"`
			if tc.fields != "" {
				fields += "," + tc.fields
			}
			out := captureStdout(t, func() { displaySettings([]byte(`{"data":{` + fields + `}}`)) })
			if got := settingsRowValue(t, out, "Paper size"); got != tc.want {
				t.Errorf("value = %q, want %q:\n%s", got, tc.want, out)
			}
			lines := strings.Split(out, "\n")
			row, week := -1, -1
			for i, l := range lines {
				if strings.Contains(l, "Paper size") {
					row = i
				}
				if strings.Contains(l, "Week starts on") {
					week = i
				}
			}
			if week == -1 || row != week+1 {
				t.Errorf("row %d should come right after \"Week starts on\" (row %d):\n%s", row, week, out)
			}
		})
	}
}

// TestSettingsSetWeekStartWireBody runs the real 'settings set' against a mock
// API and pins the exact PUT body: week_start is top level, auto is sent as ""
// (the server refuses null), and the reply is shown with the new row.
func TestSettingsSetWeekStartWireBody(t *testing.T) {
	cases := []struct {
		name  string
		args  []string
		reply string
		want  string
		shown string
	}{
		{"monday", []string{"--week-start", "monday"}, `"week_start":"monday","week_start_auto":"sunday"`, `{"week_start":"monday"}`, "Monday"},
		{"sunday", []string{"--week-start", "sunday"}, `"week_start":"sunday","week_start_auto":"monday"`, `{"week_start":"sunday"}`, "Sunday"},
		{"auto sends empty", []string{"--week-start", "auto"}, `"week_start":"","week_start_auto":"monday"`, `{"week_start":""}`, "Automatic (Monday)"},
		{"automatic is auto", []string{"--week-start", "Automatic"}, `"week_start":"","week_start_auto":"sunday"`, `{"week_start":""}`, "Automatic (Sunday)"},
		{"case and spaces are forgiven", []string{"--week-start", " Monday "}, `"week_start":"monday"`, `{"week_start":"monday"}`, "Monday"},
		{"sent beside another setting", []string{"--week-start=monday", "--theme", "dark"}, `"week_start":"monday"`, `{"theme":"dark","week_start":"monday"}`, "Monday"},
		{"not passed sends nothing for it", []string{"--theme", "dark"}, `"week_start":"","week_start_auto":"sunday"`, `{"theme":"dark"}`, "Automatic (Sunday)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newAPIMock(t, map[string]mockReply{
				"GET /api/v1/settings": settingsSavedReply,
				"PUT /api/v1/settings": {Status: 200, Body: `{"data":{"theme":"dark",` + tc.reply + `}}`},
			})
			args := append([]string{"settings", "set"}, tc.args...)
			out, err := runCLI(t, m, args...)
			if err != nil {
				t.Fatalf("settings set: %v", err)
			}
			if got := m.rawBodyOf(t, "PUT /api/v1/settings"); got != tc.want {
				t.Errorf("body = %s, want %s", got, tc.want)
			}
			if got := settingsRowValue(t, out, "Week starts on"); got != tc.shown {
				t.Errorf("Week starts on row = %q, want %q:\n%s", got, tc.shown, out)
			}
		})
	}
}

// TestSettingsSetWeekStartRefused verifies a day the server would refuse fails in
// the CLI with the allowed list, and that no request is made — not even when it
// sits beside a valid flag.
func TestSettingsSetWeekStartRefused(t *testing.T) {
	for _, value := range []string{"saturday", "mon", "1", "", "null"} {
		t.Run(value, func(t *testing.T) {
			m := newAPIMock(t, map[string]mockReply{})
			_, err := runCLI(t, m, "settings", "set", "--theme", "dark", "--week-start", value)
			if err == nil {
				t.Fatalf("--week-start %q should be refused", value)
			}
			if !strings.Contains(err.Error(), "--week-start must be one of auto|sunday|monday") {
				t.Errorf("error = %q, want the allowed list", err)
			}
			if calls := m.calls(); len(calls) != 0 {
				t.Errorf("a refused value must not reach the server, got %v", calls)
			}
		})
	}
}

// TestDisplaySettingsWeekStart verifies the "Week starts on" row reads like the
// apps' picker and sits right after "Timezone", the setting Automatic follows.
func TestDisplaySettingsWeekStart(t *testing.T) {
	cases := []struct {
		name   string
		fields string
		want   string
	}{
		{"a day", `"week_start":"sunday","week_start_auto":"monday"`, "Sunday"},
		{"automatic names its day", `"week_start":"","week_start_auto":"monday"`, "Automatic (Monday)"},
		{"automatic without week_start_auto", `"week_start":""`, "Automatic"},
		{"an older server sends neither", ``, "Automatic"},
		{"an unknown day reads as automatic", `"week_start":"saturday","week_start_auto":"monday"`, "Automatic (Monday)"},
		{"an unknown day without week_start_auto", `"week_start":"saturday"`, "Automatic"},
		{"an unknown week_start_auto is not named", `"week_start":"","week_start_auto":"saturday"`, "Automatic"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fields := `"timezone":"Europe/Zurich"`
			if tc.fields != "" {
				fields += "," + tc.fields
			}
			out := captureStdout(t, func() { displaySettings([]byte(`{"data":{` + fields + `}}`)) })
			if got := settingsRowValue(t, out, "Week starts on"); got != tc.want {
				t.Errorf("value = %q, want %q:\n%s", got, tc.want, out)
			}
			lines := strings.Split(out, "\n")
			row, zone := -1, -1
			for i, l := range lines {
				if strings.Contains(l, "Week starts on") {
					row = i
				}
				if strings.Contains(l, "Timezone") {
					zone = i
				}
			}
			if zone == -1 || row != zone+1 {
				t.Errorf("row %d should come right after \"Timezone\" (row %d):\n%s", row, zone, out)
			}
		})
	}
}

// layoutPrefCases spells out the four layout settings as the server documents them.
// It repeats settingsLayoutPrefs on purpose: a wrong key, step or default in that
// table must fail here.
var layoutPrefCases = []struct {
	flag, key, label, def string
	steps                 []string
}{
	{"--editor-line-length", "line_length", "Line length", "full", []string{"narrow", "medium", "wide", "full"}},
	{"--editor-line-spacing", "line_spacing", "Line spacing", "normal", []string{"compact", "normal", "relaxed", "double"}},
	{"--editor-paragraph-spacing", "paragraph_spacing", "Paragraph spacing", "none", []string{"none", "small", "medium", "large"}},
	{"--editor-bottom-space", "bottom_space", "Space at the bottom", "small", []string{"none", "small", "medium", "large"}},
}

// TestSettingsSetLayoutWireBody runs the real 'settings set' against a mock API
// and pins the exact PUT body: each flag sends only its own key, in the lowercase
// spelling the server accepts.
func TestSettingsSetLayoutWireBody(t *testing.T) {
	type wireCase struct {
		name string
		args []string
		want string
	}
	cases := []wireCase{
		{"not passed sends nothing for them", []string{"--editor-font-size", "18"}, `{"editor_prefs":{"font_size":18}}`},
		{"all four together",
			[]string{"--editor-line-length", "narrow", "--editor-line-spacing", "double", "--editor-paragraph-spacing", "large", "--editor-bottom-space", "none"},
			`{"editor_prefs":{"bottom_space":"none","line_length":"narrow","line_spacing":"double","paragraph_spacing":"large"}}`},
	}
	for _, p := range layoutPrefCases {
		for _, step := range p.steps {
			want := `{"editor_prefs":{"` + p.key + `":"` + step + `"}}`
			cases = append(cases,
				wireCase{p.flag + " " + step, []string{p.flag, step}, want},
				wireCase{p.flag + " " + step + ", case and spaces", []string{p.flag, " " + strings.ToUpper(step) + " "}, want},
			)
		}
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newAPIMock(t, map[string]mockReply{
				"GET /api/v1/settings": settingsSavedReply,
				"PUT /api/v1/settings": {Status: 200, Body: `{"data":{"editor_prefs":{}}}`},
			})
			args := append([]string{"settings", "set"}, tc.args...)
			if _, err := runCLI(t, m, args...); err != nil {
				t.Fatalf("settings set: %v", err)
			}
			if got := m.rawBodyOf(t, "PUT /api/v1/settings"); got != tc.want {
				t.Errorf("body = %s, want %s", got, tc.want)
			}
		})
	}
}

// TestSettingsSetLayoutRefused verifies a value the server would refuse fails in
// the CLI with that flag's allowed list, and that no request is made, not even
// when it sits beside a valid flag.
func TestSettingsSetLayoutRefused(t *testing.T) {
	for _, p := range layoutPrefCases {
		// "default", "1.5" and "x-large" are near misses; "auto" is a step of other flags.
		for _, value := range []string{"", " ", "default", "auto", "1.5", "x-large", "null", p.steps[0] + "," + p.steps[1]} {
			t.Run(p.flag+" "+value, func(t *testing.T) {
				m := newAPIMock(t, map[string]mockReply{})
				_, err := runCLI(t, m, "settings", "set", "--theme", "dark", p.flag, value)
				if err == nil {
					t.Fatalf("%s %q should be refused", p.flag, value)
				}
				if want := p.flag + " must be one of " + strings.Join(p.steps, "|"); err.Error() != want {
					t.Errorf("error = %q, want %q", err, want)
				}
				if calls := m.calls(); len(calls) != 0 {
					t.Errorf("a refused value must not reach the server, got %v", calls)
				}
			})
		}
	}
}

// TestSettingsSetLayoutServerRefusal verifies that when the server refuses a value
// anyway, its 422 message reaches the person naming the field.
func TestSettingsSetLayoutServerRefusal(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"GET /api/v1/settings": settingsSavedReply,
		"PUT /api/v1/settings": {Status: 422, Body: `{"error":{"code":"validation_failed","message":"validation failed","details":{"editor_prefs.line_spacing":"must be one of compact, normal, relaxed, double"},"request_id":"req_test"}}`},
	})
	_, err := runCLI(t, m, "settings", "set", "--editor-line-spacing", "relaxed")
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want an *client.APIError", err)
	}
	errOut := captureStderr(t, func() { renderError(err) })
	if !strings.Contains(errOut, "editor_prefs.line_spacing: must be one of compact, normal, relaxed, double") {
		t.Errorf("the server's message is missing:\n%s", errOut)
	}
}

// TestSettingsSetLayoutHelp verifies each flag's help names every step and the
// default, and that the long help marks the same default, since the help is where a
// person learns the allowed values.
func TestSettingsSetLayoutHelp(t *testing.T) {
	long := strings.Join(strings.Fields(settingsSetCmd.Long), " ")
	for _, p := range layoutPrefCases {
		f := settingsSetCmd.Flags().Lookup(strings.TrimPrefix(p.flag, "--"))
		if f == nil {
			t.Errorf("%s is not registered", p.flag)
			continue
		}
		for _, want := range append([]string{"default " + p.def}, p.steps...) {
			if !strings.Contains(f.Usage, want) {
				t.Errorf("%s help %q does not name %q", p.flag, f.Usage, want)
			}
		}
		_, about, _ := strings.Cut(long, p.flag+" ")
		before, _, marked := strings.Cut(about, " (the default")
		if !marked || !strings.HasSuffix(before, " "+p.def) {
			t.Errorf("the long help should mark %q as the default of %s:\n%s", p.def, p.flag, settingsSetCmd.Long)
		}
	}
}

// TestDisplaySettingsLayout verifies the four layout rows show the stored step,
// read a missing or null value as the default, show a step only a newer server knows
// as sent, and sit together under Editor after the font rows, in the apps' order.
func TestDisplaySettingsLayout(t *testing.T) {
	for _, p := range layoutPrefCases {
		editors := map[string]string{
			`{}`:                         p.def,
			`{"` + p.key + `":null}`:     p.def,
			`{"` + p.key + `":"newest"}`: "newest",
		}
		for _, step := range p.steps {
			editors[`{"`+p.key+`":"`+step+`"}`] = step
		}
		for editor, want := range editors {
			t.Run(p.label+" "+editor, func(t *testing.T) {
				data := []byte(`{"data":{"theme":"system","editor_prefs":` + editor + `}}`)
				out := captureStdout(t, func() { displaySettings(data) })
				if got := settingsRowValue(t, out, p.label); got != want {
					t.Errorf("value = %q, want %q:\n%s", got, want, out)
				}
			})
		}
	}

	out := captureStdout(t, func() { displaySettings([]byte(`{"data":{"editor_prefs":{}}}`)) })
	lines := strings.Split(out, "\n")
	first := -1
	for i, l := range lines {
		if strings.Contains(l, "Font family") {
			first = i + 1
		}
	}
	for i, p := range layoutPrefCases {
		if first == -1 || first+i >= len(lines) || !strings.HasPrefix(lines[first+i], "│   "+p.label) {
			t.Errorf("%q should be row %d after \"Font family\":\n%s", p.label, i+1, out)
		}
	}
}

// settingsRowValue returns the value cell of the settings row with the given
// label, trimmed of the table's padding and borders.
func settingsRowValue(t *testing.T, out, label string) string {
	t.Helper()
	for _, l := range strings.Split(out, "\n") {
		if parts := strings.SplitN(l, label, 2); len(parts) == 2 {
			return strings.Trim(parts[1], " │")
		}
	}
	t.Fatalf("no %q row:\n%s", label, out)
	return ""
}

// TestSettingsBareShowsSettings verifies 'harbor settings' on its own fetches
// and shows the settings, the same as 'harbor settings get', and that a
// mistyped subcommand is an error rather than a silent fetch.
func TestSettingsBareShowsSettings(t *testing.T) {
	for _, args := range [][]string{{"settings"}, {"settings", "get"}, {"prefs"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			m := newAPIMock(t, map[string]mockReply{
				"GET /api/v1/settings": {Status: 200, Body: `{"data":{"theme":"dark","editor_prefs":{"checked_color":"grey"}}}`},
			})
			out, err := runCLI(t, m, args...)
			if err != nil {
				t.Fatalf("%v: %v", args, err)
			}
			if !strings.Contains(out, "Checked box color") || !strings.Contains(out, "grey") {
				t.Errorf("%v should show the checked box color:\n%s", args, out)
			}
		})
	}

	m := newAPIMock(t, map[string]mockReply{})
	_, err := runCLI(t, m, "settings", "sett")
	if err == nil {
		t.Fatal("'harbor settings sett' should be an unknown command")
	}
	// The suggestion is what turns a typo into a one-step fix.
	if !strings.Contains(err.Error(), "Did you mean this?") || !strings.Contains(err.Error(), "set") {
		t.Errorf("error should suggest the right subcommand, got %q", err)
	}
	if calls := m.calls(); len(calls) != 0 {
		t.Errorf("a mistyped subcommand must not fetch anything, got %v", calls)
	}
}

// TestSettingsSetFirstSaveZone runs the real 'settings set' and pins when its PUT
// also carries this computer's time zone: only on an account's first save, and only
// while the zone is still the server's UTC placeholder. The notice goes with it.
func TestSettingsSetFirstSaveZone(t *testing.T) {
	const get, put = "GET /api/v1/settings", "PUT /api/v1/settings"
	cases := []struct {
		name     string
		computer string
		settings string
		args     []string
		want     string
		calls    string
		notice   bool
	}{
		{"first save sends the zone", "America/Denver", `{"timezone":"UTC","updated_at":null}`,
			[]string{"--week-start", "monday"}, `{"timezone":"America/Denver","week_start":"monday"}`, get + "," + put, true},
		{"--timezone wins and needs no read", "America/Denver", `{"timezone":"UTC","updated_at":null}`,
			[]string{"--timezone", "Europe/Paris"}, `{"timezone":"Europe/Paris"}`, put, false},
		{"--timezone UTC is a choice", "America/Denver", `{"timezone":"UTC","updated_at":null}`,
			[]string{"--timezone", "UTC"}, `{"timezone":"UTC"}`, put, false},
		{"a zone from sign-up or the profile stays", "America/Denver", `{"timezone":"Europe/Paris","updated_at":null}`,
			[]string{"--theme", "dark"}, `{"theme":"dark"}`, get + "," + put, false},
		{"saved settings keep UTC", "America/Denver", `{"timezone":"UTC","updated_at":1750000000000}`,
			[]string{"--theme", "dark"}, `{"theme":"dark"}`, get + "," + put, false},
		{"a missing updated_at is not a first save", "America/Denver", `{"timezone":"UTC"}`,
			[]string{"--theme", "dark"}, `{"theme":"dark"}`, get + "," + put, false},
		{"an unknown computer zone sends nothing", "", `{"timezone":"UTC","updated_at":null}`,
			[]string{"--theme", "dark"}, `{"theme":"dark"}`, put, false},
	}
	for _, tc := range cases {
		for _, asJSON := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/json=%v", tc.name, asJSON), func(t *testing.T) {
				stubComputerTimeZone(t, tc.computer)
				m := newAPIMock(t, map[string]mockReply{
					get: {Status: 200, Body: `{"data":` + tc.settings + `}`},
					put: {Status: 200, Body: `{"data":{"theme":"dark"}}`},
				})
				args := append([]string{"settings", "set"}, tc.args...)
				if asJSON {
					args = append(args, "--json")
				}
				var out string
				var err error
				errOut := captureStderr(t, func() { out, err = runCLI(t, m, args...) })
				if err != nil {
					t.Fatalf("settings set: %v", err)
				}
				if got := m.rawBodyOf(t, put); got != tc.want {
					t.Errorf("body = %s, want %s", got, tc.want)
				}
				if got := strings.Join(m.calls(), ","); got != tc.calls {
					t.Errorf("calls = %s, want %s", got, tc.calls)
				}
				wantNotice := fmt.Sprintf(settingsZoneNotice, tc.computer)
				if tc.notice && strings.Count(errOut, wantNotice) != 1 {
					t.Errorf("stderr = %q, want one line %q", errOut, wantNotice)
				}
				if !tc.notice && errOut != "" {
					t.Errorf("stderr = %q, want nothing", errOut)
				}
				if asJSON && !json.Valid([]byte(out)) {
					t.Errorf("--json stdout is not clean JSON:\n%s", out)
				}
			})
		}
	}
}

// TestSettingsSetFirstSaveZoneErrors verifies that a failed read stops the save,
// because saving anyway could store UTC, and that a refused save prints no notice.
func TestSettingsSetFirstSaveZoneErrors(t *testing.T) {
	broken := mockReply{Status: 500, Body: apiErrorBody("internal", "boom")}
	cases := []struct {
		name  string
		get   mockReply
		calls int
	}{
		{"read fails", broken, 1},
		{"save fails", mockReply{Status: 200, Body: `{"data":{"timezone":"UTC","updated_at":null}}`}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stubComputerTimeZone(t, "America/Denver")
			m := newAPIMock(t, map[string]mockReply{
				"GET /api/v1/settings": tc.get,
				"PUT /api/v1/settings": broken,
			})
			var err error
			errOut := captureStderr(t, func() { _, err = runCLI(t, m, "settings", "set", "--theme", "dark") })
			var apiErr *client.APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("err = %v, want an *client.APIError", err)
			}
			if got := m.calls(); len(got) != tc.calls {
				t.Errorf("calls = %v, want %d", got, tc.calls)
			}
			if errOut != "" {
				t.Errorf("stderr = %q, want no notice", errOut)
			}
		})
	}
}
