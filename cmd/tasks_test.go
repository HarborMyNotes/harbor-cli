// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-07-28

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/HarborMyNotes/harbor-cli/client"
	"github.com/spf13/cobra"
)

// newTaskFieldCmd builds a throwaway command carrying the shared task field
// flags, optionally pre-setting some of them, so the flag→body helpers can be
// exercised without a server.
func newTaskFieldCmd(set map[string]string) *cobra.Command {
	cmd := &cobra.Command{Use: "x"}
	addTaskFieldFlags(cmd)
	cmd.Flags().Bool("clear-details", false, "")
	cmd.Flags().Bool("clear-due", false, "")
	cmd.Flags().Bool("clear-reminder", false, "")
	cmd.Flags().Bool("clear-recurrence", false, "")
	for k, v := range set {
		_ = cmd.Flags().Set(k, v)
	}
	return cmd
}

// dateOnlyZones are the zones the date-only tests run in: one behind UTC, one
// just ahead, and one far ahead, so a UTC slip shows up in either direction.
var dateOnlyZones = []string{"America/Los_Angeles", "Europe/Berlin", "Australia/Sydney"}

// endOfDayIn is the moment a date-only due on that day is stored at: its last
// millisecond in the named zone, the same moment the web app stores.
func endOfDayIn(t *testing.T, zone string, y int, m time.Month, d int) int64 {
	t.Helper()
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Skipf("zone %s unavailable: %v", zone, err)
	}
	return time.Date(y, m, d, 23, 59, 59, 999_000_000, loc).UnixMilli()
}

// TestParseTaskDueDateOnly verifies a bare YYYY-MM-DD is date-only and lands on
// the last millisecond of that day in the computer's zone, in zones on both
// sides of UTC.
func TestParseTaskDueDateOnly(t *testing.T) {
	for _, zone := range dateOnlyZones {
		withLocalZone(t, zone)
		ms, hasTime, err := parseTaskDue("2026-04-16")
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", zone, err)
		}
		if hasTime {
			t.Errorf("%s: a plain date must be date-only", zone)
		}
		if want := endOfDayIn(t, zone, 2026, time.April, 16); ms != want {
			t.Errorf("%s: ms = %d, want %d", zone, ms, want)
		}
	}
}

// TestParseTaskDueDateOnlyLosAngeles checks the end-of-day rule against a
// literal moment, not only against a helper that shares its arithmetic.
func TestParseTaskDueDateOnlyLosAngeles(t *testing.T) {
	withLocalZone(t, "America/Los_Angeles")
	want, err := time.Parse(time.RFC3339Nano, "2026-04-16T23:59:59.999-07:00")
	if err != nil {
		t.Fatal(err)
	}
	ms, _, err := parseTaskDue("2026-04-16")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ms != want.UnixMilli() {
		t.Errorf("ms = %d (%s), want %d", ms, time.UnixMilli(ms).UTC(), want.UnixMilli())
	}
}

// TestParseTaskDueDateOnlyDSTDays verifies a date-only due on a day the clocks
// change still lands on that day's last millisecond, not an hour either side.
// Santiago and Havana skip midnight itself on these days, where a day read
// from a resolved local midnight would be the day before.
func TestParseTaskDueDateOnlyDSTDays(t *testing.T) {
	for _, c := range []struct{ zone, day string }{
		{"America/Los_Angeles", "2026-03-08"},
		{"America/Los_Angeles", "2026-11-01"},
		{"America/Santiago", "2026-09-06"},
		{"America/Havana", "2026-03-08"},
	} {
		withLocalZone(t, c.zone)
		ms, _, err := parseTaskDue(c.day)
		if err != nil {
			t.Fatalf("%s %s: %v", c.zone, c.day, err)
		}
		got := time.UnixMilli(ms).In(time.Local)
		if got.Format("2006-01-02 15:04:05.000") != c.day+" 23:59:59.999" {
			t.Errorf("%s %s: stored as %s", c.zone, c.day, got.Format("2006-01-02 15:04:05.000 MST"))
		}
		if printed := taskDateOnly(float64(ms)); printed != c.day {
			t.Errorf("%s %s: prints as %s", c.zone, c.day, printed)
		}
	}
}

// TestParseTaskDueTimed verifies the forms that name a moment are reported as
// timed.
func TestParseTaskDueTimed(t *testing.T) {
	for _, in := range []string{"2026-08-01T09:30:00Z", "1785576600000", "in 2h"} {
		ms, hasTime, err := parseTaskDue(in)
		if err != nil {
			t.Fatalf("parseTaskDue(%q) error: %v", in, err)
		}
		if !hasTime {
			t.Errorf("parseTaskDue(%q) reported date-only, want timed", in)
		}
		if ms == 0 {
			t.Errorf("parseTaskDue(%q) = 0", in)
		}
	}
}

// TestParseTaskDueInvalid verifies an unparseable value errors.
func TestParseTaskDueInvalid(t *testing.T) {
	if _, _, err := parseTaskDue("next tuesday-ish"); err == nil {
		t.Fatal("expected an error for an unparseable --due")
	}
}

// TestAddTaskDueToBodyDateOnly verifies a date-only --due sends an explicit
// due_has_time=false. Without it the server defaults to true and every
// date-only due comes back looking timed.
func TestAddTaskDueToBodyDateOnly(t *testing.T) {
	withLocalZone(t, "America/Los_Angeles")
	body := map[string]any{}
	if err := addTaskDueToBody(newTaskFieldCmd(map[string]string{"due": "2026-08-01"}), body); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if body["due_has_time"] != false {
		t.Errorf("due_has_time = %v, want false", body["due_has_time"])
	}
	if body["due_at"] != endOfDayIn(t, "America/Los_Angeles", 2026, time.August, 1) {
		t.Errorf("due_at = %v", body["due_at"])
	}
}

// TestAddTaskDueToBodyTimed verifies a timed --due sends due_has_time=true.
func TestAddTaskDueToBodyTimed(t *testing.T) {
	body := map[string]any{}
	if err := addTaskDueToBody(newTaskFieldCmd(map[string]string{"due": "2026-08-01T09:30:00Z"}), body); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if body["due_has_time"] != true {
		t.Errorf("due_has_time = %v, want true", body["due_has_time"])
	}
}

// TestAddTaskDueToBodyExplicitOverride verifies an explicit --due-has-time wins
// over whatever the --due shape implied, in both directions.
func TestAddTaskDueToBodyExplicitOverride(t *testing.T) {
	withLocalZone(t, "America/Los_Angeles")
	body := map[string]any{}
	cmd := newTaskFieldCmd(map[string]string{"due": "2026-08-01T03:00:00Z", "due-has-time": "false"})
	if err := addTaskDueToBody(cmd, body); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if body["due_has_time"] != false {
		t.Errorf("explicit --due-has-time=false must win, got %v", body["due_has_time"])
	}
	// Made date-only, an RFC3339 due keeps the day written in it (Aug 1), even
	// though that moment is still Jul 31 in Los Angeles.
	if body["due_at"] != endOfDayIn(t, "America/Los_Angeles", 2026, time.August, 1) {
		t.Errorf("due_at = %v, want the end of Aug 1 local", body["due_at"])
	}

	// Epoch-ms names only a moment, so its day is the local one: Jul 31.
	body = map[string]any{}
	epoch := time.Date(2026, 8, 1, 3, 0, 0, 0, time.UTC).UnixMilli()
	cmd = newTaskFieldCmd(map[string]string{"due": fmt.Sprintf("%d", epoch), "due-has-time": "false"})
	if err := addTaskDueToBody(cmd, body); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if body["due_at"] != endOfDayIn(t, "America/Los_Angeles", 2026, time.July, 31) {
		t.Errorf("epoch due_at = %v, want the end of Jul 31 local", body["due_at"])
	}

	body = map[string]any{}
	cmd = newTaskFieldCmd(map[string]string{"due": "2026-08-01", "due-has-time": "true"})
	if err := addTaskDueToBody(cmd, body); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if body["due_has_time"] != true {
		t.Errorf("explicit --due-has-time=true must win, got %v", body["due_has_time"])
	}
	// The override changes only the flag; the day still means the local day.
	if body["due_at"] != endOfDayIn(t, "America/Los_Angeles", 2026, time.August, 1) {
		t.Errorf("due_at = %v, want the end of the local day", body["due_at"])
	}
}

// TestAddTaskDueToBodyAbsent verifies an unset --due touches nothing, so a
// PATCH that only renames a task does not move its due date.
func TestAddTaskDueToBodyAbsent(t *testing.T) {
	body := map[string]any{}
	if err := addTaskDueToBody(newTaskFieldCmd(nil), body); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(body) != 0 {
		t.Errorf("body = %v, want empty", body)
	}
}

// TestAddTaskReminderToBody verifies --reminder becomes reminder_at in epoch-ms
// and that an unset flag adds nothing.
func TestAddTaskReminderToBody(t *testing.T) {
	body := map[string]any{}
	if err := addTaskReminderToBody(newTaskFieldCmd(map[string]string{"reminder": "1750100000000"}), body); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if body["reminder_at"] != int64(1750100000000) {
		t.Errorf("reminder_at = %v", body["reminder_at"])
	}

	body = map[string]any{}
	if err := addTaskReminderToBody(newTaskFieldCmd(nil), body); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(body) != 0 {
		t.Errorf("body = %v, want empty", body)
	}
}

// TestAddTaskReminderToBodyInvalid verifies an unparseable --reminder errors.
func TestAddTaskReminderToBodyInvalid(t *testing.T) {
	err := addTaskReminderToBody(newTaskFieldCmd(map[string]string{"reminder": "whenever"}), map[string]any{})
	if err == nil {
		t.Fatal("expected an error for an unparseable --reminder")
	}
	if !strings.Contains(err.Error(), "--reminder") {
		t.Errorf("error should name the flag, got %q", err)
	}
}

// TestValidateTaskClearFlags verifies setting and clearing the same field in
// one update is rejected, while either alone is fine.
func TestValidateTaskClearFlags(t *testing.T) {
	conflicts := []map[string]string{
		{"details": "Bring photos", "clear-details": "true"},
		{"details": "", "clear-details": "true"},
		{"due": "2026-08-01", "clear-due": "true"},
		{"reminder": "in 2h", "clear-reminder": "true"},
		{"recurrence": "weekly", "clear-recurrence": "true"},
	}
	for _, set := range conflicts {
		if err := validateTaskClearFlags(newTaskFieldCmd(set)); err == nil {
			t.Errorf("expected a conflict error for %v", set)
		}
	}
	for _, set := range []map[string]string{
		{"due": "2026-08-01"},
		{"clear-due": "true"},
		nil,
	} {
		if err := validateTaskClearFlags(newTaskFieldCmd(set)); err != nil {
			t.Errorf("unexpected error for %v: %v", set, err)
		}
	}
}

// TestValidateTaskNoteFilters verifies the account-wide filters are rejected
// alongside --note rather than silently ignored.
func TestValidateTaskNoteFilters(t *testing.T) {
	newListCmd := func(set map[string]string) *cobra.Command {
		cmd := &cobra.Command{Use: "list"}
		cmd.Flags().String("status", "", "")
		cmd.Flags().String("due-before", "", "")
		for k, v := range set {
			_ = cmd.Flags().Set(k, v)
		}
		return cmd
	}
	for _, f := range []string{"status", "due-before"} {
		err := validateTaskNoteFilters(newListCmd(map[string]string{f: "x"}))
		if err == nil {
			t.Errorf("expected --%s to be rejected alongside --note", f)
		} else if !strings.Contains(err.Error(), "--note") {
			t.Errorf("error should mention --note, got %q", err)
		}
	}
	if err := validateTaskNoteFilters(newListCmd(nil)); err != nil {
		t.Errorf("unexpected error with no filters set: %v", err)
	}
}

// TestTaskCreateUpdateHaveNoNoteFlag guards the rule that a task is never
// linked to a note through create/update. A note_id without the note's
// <harbor-task> block is deleted by the note's next save; attaching belongs on
// POST /notes/:id/tasks (HarborMyNotes/app.harbor.my#1094).
func TestTaskCreateUpdateHaveNoNoteFlag(t *testing.T) {
	for _, cmd := range []*cobra.Command{tasksCreateCmd, tasksUpdateCmd} {
		if f := cmd.Flags().Lookup("note"); f != nil {
			t.Errorf("%q must not define a --note flag", cmd.Name())
		}
	}
	// The read filter on list, by contrast, is expected.
	if f := tasksListCmd.Flags().Lookup("note"); f == nil {
		t.Error("tasks list should offer --note as a read filter")
	}
}

// TestMapTaskError verifies the domain-specific codes map to friendly messages
// and that codes carrying server details pass through untouched.
func TestMapTaskError(t *testing.T) {
	cases := map[string]string{
		"not_found":              "no such task",
		"invalid_priority":       "none, low, medium",
		"invalid_recurrence":     "daily, weekly",
		"email_unverified_limit": "verify your email",
	}
	for code, sub := range cases {
		got := mapTaskError(apiErr(code))
		if !strings.Contains(got.Error(), sub) {
			t.Errorf("mapTaskError(%s) = %q, want substring %q", code, got.Error(), sub)
		}
	}
	// validation_failed keeps its APIError so the renderer can print the
	// server's per-field details; unrelated codes pass through too.
	//
	// plan_limit_reached is in this list deliberately: rewriting it here would
	// strip the type the central plan-limit handler matches on, costing a task
	// create its explanation and its exit code (see
	// TestNoDomainErrorMapperSwallowsThePlanLimit).
	for _, code := range []string{"validation_failed", "rate_limited", "plan_limit_reached"} {
		e := apiErr(code)
		if mapTaskError(e) != e {
			t.Errorf("%s should pass through unchanged", code)
		}
	}
}

// TestDisplayTasksTable verifies the list table surfaces the completion marker,
// title, due date, priority, flag, and note ownership.
func TestDisplayTasksTable(t *testing.T) {
	// Pinned behind UTC, where printing the stored date-only moment in UTC
	// would show the next day. 1785653999999 is 2026-08-01 23:59:59.999 PDT.
	withLocalZone(t, "America/Los_Angeles")
	data := []byte(`{"data":[
		{"id":"3f1a2b7c-1111","title":"Pay the invoice","due_at":1785653999999,"due_has_time":false,"priority":"high","flag":true,"note_id":"","usn":95},
		{"id":"4a2b3c8d-2222","title":"Ship the release","due_at":1785922200000,"due_has_time":true,"priority":"none","flag":false,"note_id":"9c2e1111-3333","done_at":1753000000000,"usn":96}
	],"paging":{"offset":0,"total":2}}`)
	out := captureStdout(t, func() { displayTasks(data) })
	// 2026-08-01 can only come from the date-only row: the timed row is four
	// days later on purpose, so it cannot satisfy that assertion on its behalf.
	for _, want := range []string{"Pay the invoice", "Ship the release", "2026-08-01", "2026-08-05", "high", "9c2e1111"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	// A date-only due must render as a bare day, never as a midnight timestamp.
	if strings.Contains(out, "2026-08-01 00:00") {
		t.Errorf("date-only due should not show a time:\n%s", out)
	}
	// The completed row carries the done marker.
	if !strings.Contains(out, "✓") {
		t.Errorf("done marker missing:\n%s", out)
	}
}

// TestDisplayTaskDetail verifies the {task, usn} envelope renders the task's
// fields and the freshly-allocated USN.
func TestDisplayTaskDetail(t *testing.T) {
	data := []byte(`{"task":{"id":"3f1a2b7c-1111","title":"Pay the invoice","due_at":1785542400000,"due_has_time":false,"reminder_at":1785500000000,"recurrence":"weekly","priority":"high","flag":true,"position":3,"note_id":"","usn":96,"updated_at":1753000000000,"created_at":1752000000000},"usn":96}`)
	out := captureStdout(t, func() { displayTask(data) })
	for _, want := range []string{"3f1a2b7c-1111", "Pay the invoice", "active", "date only", "weekly", "high", "(standalone)", "96"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}

// TestDisplayTaskDetailDone verifies a completed task reports the completion
// moment rather than "active".
func TestDisplayTaskDetailDone(t *testing.T) {
	data := []byte(`{"task":{"id":"t1","title":"Done thing","done_at":1753000000000,"usn":99},"usn":99}`)
	out := captureStdout(t, func() { displayTask(data) })
	if !strings.Contains(out, "done") {
		t.Errorf("completion state missing:\n%s", out)
	}
	if strings.Contains(out, "active") {
		t.Errorf("a completed task must not read as active:\n%s", out)
	}
}

// TestDisplayTaskCompletionRecurring verifies completing a RECURRING task is
// reported as an advance to the next occurrence, not as a completion — the
// server rolls the task forward and leaves it open.
func TestDisplayTaskCompletionRecurring(t *testing.T) {
	data := []byte(`{"task":{"id":"t1","title":"Standup","due_at":1785576600000,"due_has_time":true,"recurrence":"weekly","usn":97},"usn":97}`)
	out := captureStdout(t, func() { displayTaskCompletion(data) })
	if !strings.Contains(out, "advanced") {
		t.Errorf("recurring completion should report the advance:\n%s", out)
	}
	if !strings.Contains(out, "still open") {
		t.Errorf("recurring completion should say the task stays open:\n%s", out)
	}
	if strings.Contains(out, "Task completed") {
		t.Errorf("a recurring task must not report a plain completion:\n%s", out)
	}
}

// TestDisplayTaskCompletionPlain verifies a non-recurring task reports a plain
// completion.
func TestDisplayTaskCompletionPlain(t *testing.T) {
	data := []byte(`{"task":{"id":"t1","title":"Pay the invoice","done_at":1753000000000,"usn":97},"usn":97}`)
	out := captureStdout(t, func() { displayTaskCompletion(data) })
	if !strings.Contains(out, "Task completed") {
		t.Errorf("plain completion missing:\n%s", out)
	}
	if strings.Contains(out, "advanced") {
		t.Errorf("a one-off task must not report an advance:\n%s", out)
	}
}

// TestDisplayTaskCompletionEndedRecurrence verifies a recurring task whose rule
// has ENDED (the server completes it instead of advancing) reports the
// completion — the headline follows done_at, not the presence of a rule.
func TestDisplayTaskCompletionEndedRecurrence(t *testing.T) {
	data := []byte(`{"task":{"id":"t1","title":"Last one","recurrence":"FREQ=WEEKLY;COUNT=3","done_at":1753000000000,"usn":98},"usn":98}`)
	out := captureStdout(t, func() { displayTaskCompletion(data) })
	if !strings.Contains(out, "Task completed") {
		t.Errorf("an ended recurrence should report completion:\n%s", out)
	}
}

// TestDisplayTaskUnexpectedShape verifies a body that is not the {task, usn}
// envelope still prints something rather than nothing.
func TestDisplayTaskUnexpectedShape(t *testing.T) {
	out := captureStdout(t, func() { displayTask([]byte(`[1,2,3]`)) })
	if !strings.Contains(out, "[1,2,3]") {
		t.Errorf("unexpected shape should fall back to the raw body:\n%s", out)
	}
}

// withLocalZone pins time.Local for the duration of a test. Setting the TZ env
// var is not enough — Go resolves time.Local once, so a later TZ change is
// invisible — and the zone is the whole point here: a date-only due only
// misrenders in a zone behind UTC, and CI runs in UTC.
func withLocalZone(t *testing.T, name string) {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Skipf("zone %s unavailable: %v", name, err)
	}
	prev := time.Local
	time.Local = loc
	t.Cleanup(func() { time.Local = prev })
}

// TestTaskDateOnlyRendersLocalDay verifies a date-only due prints as its day
// in the computer's zone, whether the web stored it (the day's last
// millisecond) or an app did (its first), in zones on both sides of UTC.
func TestTaskDateOnlyRendersLocalDay(t *testing.T) {
	for _, zone := range dateOnlyZones {
		withLocalZone(t, zone)
		endOfDay := endOfDayIn(t, zone, 2026, time.April, 16)
		startOfDay := time.Date(2026, time.April, 16, 0, 0, 0, 0, time.Local).UnixMilli()
		for name, ms := range map[string]int64{"web (end of day)": endOfDay, "app (start of day)": startOfDay} {
			if got := taskDateOnly(float64(ms)); got != "2026-04-16" {
				t.Errorf("%s, %s: taskDateOnly = %q, want 2026-04-16", zone, name, got)
			}
		}
	}
}

// TestTaskDateOnlyIgnoresUTCFlag verifies --utc does not move a date-only due.
// In UTC, a Los Angeles end-of-day due is already the next morning.
func TestTaskDateOnlyIgnoresUTCFlag(t *testing.T) {
	withLocalZone(t, "America/Los_Angeles")
	utcFlag = true
	t.Cleanup(func() { utcFlag = false })
	ms := endOfDayIn(t, "America/Los_Angeles", 2026, time.April, 16)
	if got := taskDateOnly(float64(ms)); got != "2026-04-16" {
		t.Errorf("taskDateOnly with --utc = %q, want 2026-04-16", got)
	}
}

// TestTaskDateOnlyUTCMidnightPrintsLocalDay verifies a date-only due stored at
// UTC midnight prints as the local day that moment falls on. West of UTC that
// is the day before, the same day the web and the apps show for it.
func TestTaskDateOnlyUTCMidnightPrintsLocalDay(t *testing.T) {
	withLocalZone(t, "America/Los_Angeles")
	ms := float64(time.Date(2026, 4, 16, 0, 0, 0, 0, time.UTC).UnixMilli())
	if got := taskDateOnly(ms); got != "2026-04-15" {
		t.Errorf("taskDateOnly = %q, want 2026-04-15", got)
	}
}

// ===========================================================================
// RunE wiring
// ===========================================================================
//
// The tests above exercise the extracted helpers. These run the REAL command
// tree against a mock API, because that is the only thing that pins the call
// sites: a guard that is never consulted, or a field that reaches the wire from
// somewhere other than a flag, is invisible to a helper test.
//
// The note_id pair is the load-bearing one. A task linked to a note without the
// note's matching <harbor-task> block is tombstoned by that note's next save
// (HarborMyNotes/app.harbor.my#1094), so "the CLI never sends note_id" is a
// data-loss guarantee, and it has to be asserted against the bytes that leave
// the process — not against the flag set, and not against a map a test built
// itself.

// taskReply is the {task, usn} body the mock API returns for a task mutation.
const taskReply = `{"task":{"id":"3f1a2b7c-9d4e-4a1b-8c2d-5e6f7a8b9c0d","title":"X","priority":"none","usn":7},"usn":7}`

// canonicalTaskID is a well-formed id used across the RunE tests; the mock's
// route table is keyed on the path it produces.
const canonicalTaskID = "3f1a2b7c-9d4e-4a1b-8c2d-5e6f7a8b9c0d"

// TestTasksCreateNeverSendsNoteIDOnTheWire pins the #1094 guarantee for create
// against the actual request body. Injecting note_id into the create RunE turns
// this red.
func TestTasksCreateNeverSendsNoteIDOnTheWire(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"POST /api/v1/tasks": {Status: 201, Body: taskReply},
	})
	if _, err := runCLI(t, m, "tasks", "create", "--title", "X"); err != nil {
		t.Fatalf("create: %v", err)
	}
	body := m.bodyOf(t, "POST /api/v1/tasks")
	if v, ok := body["note_id"]; ok {
		t.Errorf("note_id reached the wire (%v) — a link without the note's block is a delayed delete", v)
	}
}

// TestTasksUpdateNeverSendsNoteIDOnTheWire is the same guarantee for update,
// where the server now rejects note_id outright — so sending it would break the
// command as well as risk the task.
func TestTasksUpdateNeverSendsNoteIDOnTheWire(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"PATCH /api/v1/tasks/" + canonicalTaskID: {Status: 200, Body: taskReply},
	})
	if _, err := runCLI(t, m, "tasks", "update", canonicalTaskID, "--title", "Renamed"); err != nil {
		t.Fatalf("update: %v", err)
	}
	body := m.bodyOf(t, "PATCH /api/v1/tasks/"+canonicalTaskID)
	if v, ok := body["note_id"]; ok {
		t.Errorf("note_id reached the wire (%v) — moving a task between notes is not supported", v)
	}
}

// TestTasksCreateAndUpdateRejectNoteFlag pins the other half of the same rule at
// the CLI surface: --note is not a thing you can pass to a write command, so it
// fails before any request is made.
func TestTasksCreateAndUpdateRejectNoteFlag(t *testing.T) {
	for _, args := range [][]string{
		{"tasks", "create", "--title", "X", "--note", canonicalTaskID},
		{"tasks", "update", canonicalTaskID, "--note", canonicalTaskID},
	} {
		m := newAPIMock(t, map[string]mockReply{})
		_, err := runCLI(t, m, args...)
		if err == nil {
			t.Errorf("%v: --note must not be accepted on a write command", args)
		}
		if len(m.calls()) != 0 {
			t.Errorf("%v: no request should be made, got %v", args, m.calls())
		}
	}
}

// TestTasksListNoteRejectsFiltersBeforeCallingAPI pins the validateTaskNoteFilters
// CALL SITE. Deleting the call leaves the helper's own test green while the
// command silently returns a list that ignored the filter.
func TestTasksListNoteRejectsFiltersBeforeCallingAPI(t *testing.T) {
	for _, flag := range []string{"--status", "--due-before"} {
		m := newAPIMock(t, map[string]mockReply{})
		out, err := runCLI(t, m, "tasks", "list", "--note", canonicalTaskID, flag, "done")
		if err == nil {
			t.Errorf("%s alongside --note must fail", flag)
		}
		if len(m.calls()) != 0 {
			t.Errorf("%s: nothing should be requested, got %v", flag, m.calls())
		}
		if strings.TrimSpace(out) != "" {
			t.Errorf("%s: nothing should reach stdout:\n%s", flag, out)
		}
	}
}

// TestTasksUpdateRejectsSetAndClearBeforeCallingAPI pins the
// validateTaskClearFlags call site: without it the request goes out and the
// server lets the set win, so a --clear-due that did nothing looks like it
// worked.
func TestTasksUpdateRejectsSetAndClearBeforeCallingAPI(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{})
	_, err := runCLI(t, m, "tasks", "update", canonicalTaskID, "--due", "2026-08-01", "--clear-due")
	if err == nil {
		t.Fatal("--due with --clear-due must fail")
	}
	if len(m.calls()) != 0 {
		t.Errorf("nothing should be requested, got %v", m.calls())
	}
}

// TestTasksCreateRequiresTitle pins the required-title guard: without it an
// empty title is sent and a blank task is created.
func TestTasksCreateRequiresTitle(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{})
	_, err := runCLI(t, m, "tasks", "create")
	if err == nil {
		t.Fatal("create without --title must fail")
	}
	if len(m.calls()) != 0 {
		t.Errorf("no task should be created, got %v", m.calls())
	}
}

// TestTasksUpdateRequiresAField pins the empty-update guard: an empty PATCH
// still allocates a USN and syncs a no-op change to every device.
func TestTasksUpdateRequiresAField(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{})
	_, err := runCLI(t, m, "tasks", "update", canonicalTaskID)
	if err == nil {
		t.Fatal("update with no field flags must fail")
	}
	if len(m.calls()) != 0 {
		t.Errorf("no request should be made, got %v", m.calls())
	}
}

// TestTasksListForwardsFilters pins that --status and --due-before actually
// reach the query string, and that an unset --status sends nothing so the
// server's own default applies.
func TestTasksListForwardsFilters(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"GET /api/v1/tasks": {Status: 200, Body: `{"data":[],"paging":{}}`},
	})
	if _, err := runCLI(t, m, "tasks", "list", "--status", "today", "--due-before", "1785542400000"); err != nil {
		t.Fatalf("list: %v", err)
	}
	q := m.queryOf(t, "GET /api/v1/tasks")
	if q.Get("status") != "today" {
		t.Errorf("status = %q, want today", q.Get("status"))
	}
	if q.Get("due_before") != "1785542400000" {
		t.Errorf("due_before = %q", q.Get("due_before"))
	}

	m2 := newAPIMock(t, map[string]mockReply{
		"GET /api/v1/tasks": {Status: 200, Body: `{"data":[],"paging":{}}`},
	})
	if _, err := runCLI(t, m2, "tasks", "list"); err != nil {
		t.Fatalf("list: %v", err)
	}
	if _, ok := m2.queryOf(t, "GET /api/v1/tasks")["status"]; ok {
		t.Error("an unset --status must send nothing, so the server default applies")
	}
}

// TestTasksListNoteUsesTheNoteEndpoint pins the routing: a --note listing is a
// read of the note's own task list, not a filtered account-wide list.
func TestTasksListNoteUsesTheNoteEndpoint(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"GET /api/v1/notes/" + canonicalTaskID + "/tasks": {Status: 200, Body: `{"data":[],"paging":{}}`},
	})
	if _, err := runCLI(t, m, "tasks", "list", "--note", canonicalTaskID); err != nil {
		t.Fatalf("list --note: %v", err)
	}
	want := "GET /api/v1/notes/" + canonicalTaskID + "/tasks"
	if calls := m.calls(); len(calls) != 1 || calls[0] != want {
		t.Errorf("calls = %v, want [%s]", calls, want)
	}
}

// TestTasksDoneForwardsTime pins that --time becomes done_time, and that an
// omitted --time posts an empty object rather than null so the server stamps
// the completion itself.
func TestTasksDoneForwardsTime(t *testing.T) {
	route := "POST /api/v1/tasks/" + canonicalTaskID + "/done"
	m := newAPIMock(t, map[string]mockReply{route: {Status: 200, Body: taskReply}})
	if _, err := runCLI(t, m, "tasks", "done", canonicalTaskID, "--time", "1785542400000"); err != nil {
		t.Fatalf("done: %v", err)
	}
	if got := m.bodyOf(t, route)["done_time"]; got != float64(1785542400000) {
		t.Errorf("done_time = %v, want 1785542400000", got)
	}

	m2 := newAPIMock(t, map[string]mockReply{route: {Status: 200, Body: taskReply}})
	if _, err := runCLI(t, m2, "tasks", "done", canonicalTaskID); err != nil {
		t.Fatalf("done: %v", err)
	}
	if got := m2.rawBodyOf(t, route); got != "{}" {
		t.Errorf("body = %q, want {} so the server defaults done_time to now", got)
	}
}

// TestTasksUpdateClearSentinels pins the clear_* booleans in both directions:
// passing --clear-due sends the sentinel, and NOT passing it must not. An
// inverted condition breaks exactly one of those, so both are asserted.
func TestTasksUpdateClearSentinels(t *testing.T) {
	route := "PATCH /api/v1/tasks/" + canonicalTaskID
	for flag, key := range map[string]string{
		"--clear-due":        "clear_due_at",
		"--clear-reminder":   "clear_reminder_at",
		"--clear-recurrence": "clear_recurrence",
	} {
		m := newAPIMock(t, map[string]mockReply{route: {Status: 200, Body: taskReply}})
		if _, err := runCLI(t, m, "tasks", "update", canonicalTaskID, flag); err != nil {
			t.Fatalf("%s: %v", flag, err)
		}
		if got := m.bodyOf(t, route)[key]; got != true {
			t.Errorf("%s: %s = %v, want true", flag, key, got)
		}

		m2 := newAPIMock(t, map[string]mockReply{route: {Status: 200, Body: taskReply}})
		if _, err := runCLI(t, m2, "tasks", "update", canonicalTaskID, "--title", "Renamed"); err != nil {
			t.Fatalf("%s (unset): %v", flag, err)
		}
		if _, ok := m2.bodyOf(t, route)[key]; ok {
			t.Errorf("%s: %s must be absent when the flag is not passed", flag, key)
		}
	}
}

// TestTasksCreateSendsDueHasTimeForDateOnly is the end-to-end version of the
// headline behaviour: a plain-date --due must put due_has_time=false on the
// wire, because the server defaults an ABSENT flag to true and the task would
// come back looking timed.
func TestTasksCreateSendsDueHasTimeForDateOnly(t *testing.T) {
	withLocalZone(t, "America/Los_Angeles")
	m := newAPIMock(t, map[string]mockReply{
		"POST /api/v1/tasks": {Status: 201, Body: taskReply},
	})
	if _, err := runCLI(t, m, "tasks", "create", "--title", "X", "--due", "2026-08-01"); err != nil {
		t.Fatalf("create: %v", err)
	}
	body := m.bodyOf(t, "POST /api/v1/tasks")
	if body["due_has_time"] != false {
		t.Errorf("due_has_time = %v, want false", body["due_has_time"])
	}
	if body["due_at"] != float64(endOfDayIn(t, "America/Los_Angeles", 2026, time.August, 1)) {
		t.Errorf("due_at = %v", body["due_at"])
	}
}

// TestTasksDateOnlyDueRoundTrip runs create and update with a plain-date --due
// in each zone, then feeds the moment that went on the wire back through the
// list and detail views. The day typed must be the day stored and the day
// printed, or the CLI disagrees with the web about when the task is due.
//
// Each case is its own subtest so its mock server is shut down before the next
// case changes time.Local; the race detector flags the overlap otherwise.
func TestTasksDateOnlyDueRoundTrip(t *testing.T) {
	for _, zone := range dateOnlyZones {
		for _, verb := range []string{"create", "update"} {
			t.Run(zone+"/"+verb, func(t *testing.T) {
				testDateOnlyDueRoundTrip(t, zone, verb)
			})
		}
	}
}

// testDateOnlyDueRoundTrip is one case of TestTasksDateOnlyDueRoundTrip: one
// zone, one verb.
func testDateOnlyDueRoundTrip(t *testing.T, zone, verb string) {
	withLocalZone(t, zone)
	want := float64(endOfDayIn(t, zone, 2026, time.April, 16))

	route := "POST /api/v1/tasks"
	args := []string{"tasks", "create", "--title", "X", "--due", "2026-04-16"}
	if verb == "update" {
		route = "PATCH /api/v1/tasks/" + canonicalTaskID
		args = []string{"tasks", "update", canonicalTaskID, "--due", "2026-04-16"}
	}
	m := newAPIMock(t, map[string]mockReply{route: {Status: 200, Body: taskReply}})
	if _, err := runCLI(t, m, args...); err != nil {
		t.Fatalf("%s: %v", verb, err)
	}
	body := m.bodyOf(t, route)
	if body["due_at"] != want {
		t.Errorf("due_at = %v, want %v", body["due_at"], want)
	}
	if body["due_has_time"] != false {
		t.Errorf("due_has_time = %v, want false", body["due_has_time"])
	}

	task := fmt.Sprintf(`{"id":"t1","title":"X","due_at":%d,"due_has_time":false,"usn":1}`, int64(want))
	list := captureStdout(t, func() { displayTasks([]byte(`{"data":[` + task + `],"paging":{}}`)) })
	detail := captureStdout(t, func() { displayTask([]byte(`{"task":` + task + `,"usn":1}`)) })
	for name, out := range map[string]string{"list": list, "detail": detail} {
		if !strings.Contains(out, "2026-04-16") {
			t.Errorf("%s view does not print 2026-04-16:\n%s", name, out)
		}
	}
}

// TestTasksListDueBeforePlainDateIsEndOfDay verifies a plain-date --due-before
// covers that whole local day, so it still matches a task created with the
// same plain-date --due.
func TestTasksListDueBeforePlainDateIsEndOfDay(t *testing.T) {
	withLocalZone(t, "America/Los_Angeles")
	m := newAPIMock(t, map[string]mockReply{
		"GET /api/v1/tasks": {Status: 200, Body: `{"data":[],"paging":{}}`},
	})
	if _, err := runCLI(t, m, "tasks", "list", "--due-before", "2026-04-16"); err != nil {
		t.Fatalf("list: %v", err)
	}
	want := fmt.Sprintf("%d", endOfDayIn(t, "America/Los_Angeles", 2026, time.April, 16))
	if got := m.queryOf(t, "GET /api/v1/tasks").Get("due_before"); got != want {
		t.Errorf("due_before = %q, want %q", got, want)
	}
}

// TestTasksUndoneAndDeleteRoutes pins the two DELETE verbs, which differ only by
// a path suffix — reopening a task and destroying it must not be confusable.
func TestTasksUndoneAndDeleteRoutes(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{
		"DELETE /api/v1/tasks/" + canonicalTaskID + "/done": {Status: 200, Body: taskReply},
	})
	if _, err := runCLI(t, m, "tasks", "undone", canonicalTaskID); err != nil {
		t.Fatalf("undone: %v", err)
	}
	if want := "DELETE /api/v1/tasks/" + canonicalTaskID + "/done"; m.calls()[0] != want {
		t.Errorf("undone called %v, want %s", m.calls(), want)
	}

	m2 := newAPIMock(t, map[string]mockReply{
		"DELETE /api/v1/tasks/" + canonicalTaskID: {Status: 204, Body: ``},
	})
	out, err := runCLI(t, m2, "tasks", "delete", canonicalTaskID)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if want := "DELETE /api/v1/tasks/" + canonicalTaskID; m2.calls()[0] != want {
		t.Errorf("delete called %v, want %s", m2.calls(), want)
	}
	if !strings.Contains(out, "deleted") {
		t.Errorf("delete should confirm:\n%s", out)
	}
}

// TestTasksIDArgIsCanonicalized verifies the accepted UUID spellings all reach
// the same canonical path. The server canonicalizes ids only on create, so an
// id typed in upper case or pasted with braces would otherwise 404 on a live
// task and be reported as a deletion.
func TestTasksIDArgIsCanonicalized(t *testing.T) {
	for _, spelling := range []string{
		strings.ToUpper(canonicalTaskID),
		strings.ReplaceAll(canonicalTaskID, "-", ""),
		"{" + canonicalTaskID + "}",
		"urn:uuid:" + canonicalTaskID,
		"  " + canonicalTaskID + "  ",
	} {
		m := newAPIMock(t, map[string]mockReply{
			"GET /api/v1/tasks/" + canonicalTaskID: {Status: 200, Body: taskReply},
		})
		if _, err := runCLI(t, m, "tasks", "get", spelling); err != nil {
			t.Errorf("get %q: %v", spelling, err)
			continue
		}
		if want := "GET /api/v1/tasks/" + canonicalTaskID; m.calls()[0] != want {
			t.Errorf("get %q called %v, want %s", spelling, m.calls(), want)
		}
	}
}

// TestTasksMalformedIDIsReportedAsSuch verifies a value that is not an id is
// reported as a spelling problem before any request — telling someone their
// note was deleted when they mistyped the id sends them looking for a data loss
// that never happened.
func TestTasksMalformedIDIsReportedAsSuch(t *testing.T) {
	for _, bad := range []string{"3f1a2b7c", "not-a-uuid", canonicalTaskID + "extra", "3f1a2b7c-9d4e-4a1b-8c2d-5e6f7a8b9c0z"} {
		m := newAPIMock(t, map[string]mockReply{})
		_, err := runCLI(t, m, "tasks", "get", bad)
		if err == nil {
			t.Errorf("get %q should fail", bad)
			continue
		}
		if !strings.Contains(err.Error(), "is not a task id") {
			t.Errorf("get %q: err = %q, want it to name the id as malformed", bad, err)
		}
		if len(m.calls()) != 0 {
			t.Errorf("get %q: nothing should be requested, got %v", bad, m.calls())
		}
	}
	// The same rule for --note, which names a note rather than a task.
	m := newAPIMock(t, map[string]mockReply{})
	_, err := runCLI(t, m, "tasks", "list", "--note", "nope")
	if err == nil || !strings.Contains(err.Error(), "is not a note id") {
		t.Errorf("list --note nope: err = %v, want it to name the note id as malformed", err)
	}
}

// TestCanonicalUUID covers the normalizer directly, including the near-misses
// that must NOT be accepted — a hyphen in the wrong place is a typo, and
// silently "fixing" it would target a different record.
func TestCanonicalUUID(t *testing.T) {
	for _, in := range []string{
		canonicalTaskID,
		strings.ToUpper(canonicalTaskID),
		strings.ReplaceAll(canonicalTaskID, "-", ""),
		"{" + canonicalTaskID + "}",
		"urn:uuid:" + strings.ToUpper(canonicalTaskID),
	} {
		got, ok := canonicalUUID(in)
		if !ok || got != canonicalTaskID {
			t.Errorf("canonicalUUID(%q) = %q, %v; want %q, true", in, got, ok, canonicalTaskID)
		}
	}
	for _, in := range []string{
		"", "3f1a2b7c", "not-a-uuid",
		"3f1a2b7c9d4e4a1b8c2d5e6f7a8b9c0d0",     // one hex digit too many
		"3f1a2b7c-9d4e-4a1b-8c2d-5e6f7a8b9c0z",  // non-hex
		"3f1a2b7c9-d4e-4a1b-8c2d-5e6f7a8b9c0d",  // hyphens misplaced
		"{3f1a2b7c-9d4e-4a1b-8c2d-5e6f7a8b9c0d", // unbalanced brace
	} {
		if got, ok := canonicalUUID(in); ok {
			t.Errorf("canonicalUUID(%q) = %q, true; want rejected", in, got)
		}
	}
}

// taskWithNote decodes a task fixture for the NOTE cell tests. noteJSON is
// spliced in raw, so "" leaves the key out (an older server) and "null" sends
// it empty.
func taskWithNote(t *testing.T, noteID, noteJSON string) map[string]any {
	t.Helper()
	raw := fmt.Sprintf(`{"id":"t1","title":"X","note_id":%q`, noteID)
	if noteJSON != "" {
		raw += `,"note":` + noteJSON
	}
	m := parseJSON([]byte(raw + "}"))
	if m == nil {
		t.Fatalf("bad fixture: %s", raw)
	}
	return m
}

// fakeEnvelope is shaped like an HRBC2 ciphertext title; none of the tests
// below may ever see it printed.
const fakeEnvelope = "HRBC2.AAAAAAAAAAAAAAAA.c2VjcmV0LWNpcGhlcnRleHQtYnl0ZXM"

// TestTaskNoteMarkRules pins every NOTE-cell rule: title, trim, Untitled, the
// 30-character cut, Trash, encrypted (flag or envelope-shaped title), and the
// short note id whenever there is no note object to name.
func TestTaskNoteMarkRules(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	long := strings.Repeat("abcdefghij", 4)
	thirty := strings.Repeat("x", 30)
	cases := []struct {
		name, noteID, note, want string
	}{
		{"older server keeps the short id", "9c2e1111-3333", ``, "9c2e1111…"},
		{"older server standalone", "", ``, "·"},
		{"standalone", "", `null`, "·"},
		{"note not found keeps the short id", "9c2e1111-3333", `null`, "9c2e1111…"},
		{"malformed note keeps the short id", "9c2e1111-3333", `"oops"`, "9c2e1111…"},
		{"title", "n1", `{"title":"Kitchen remodel","is_encrypted":false,"notebook_id":"nb1","trashed":false}`, "Kitchen remodel"},
		{"title is trimmed", "n1", `{"title":"  Kitchen remodel  "}`, "Kitchen remodel"},
		{"blank title", "n1", `{"title":""}`, "Untitled"},
		{"spaces-only title", "n1", `{"title":"   "}`, "Untitled"},
		{"byte order mark only", "n1", `{"title":"\ufeff "}`, "Untitled"},
		{"missing title", "n1", `{}`, "Untitled"},
		{"newlines flatten", "n1", `{"title":"Line one\r\nLine two"}`, "Line one Line two"},
		{"30 characters fit", "n1", `{"title":"` + thirty + `"}`, thirty},
		{"long title is cut to 30", "n1", `{"title":"` + long + `"}`, long[:29] + "…"},
		{"in Trash", "n1", `{"title":"Kitchen remodel","trashed":true}`, "Kitchen remodel (in Trash)"},
		{"Trash survives the cut", "n1", `{"title":"` + long + `","trashed":true}`, long[:29] + "… (in Trash)"},
		{"untitled in Trash", "n1", `{"title":" ","trashed":true}`, "Untitled (in Trash)"},
		{"encrypted flag", "n1", `{"title":"` + fakeEnvelope + `","is_encrypted":true}`, "Encrypted note"},
		{"encrypted flag, odd title", "n1", `{"title":"not-an-envelope","is_encrypted":true}`, "Encrypted note"},
		{"envelope title without the flag", "n1", `{"title":"` + fakeEnvelope + `","is_encrypted":false}`, "Encrypted note"},
		{"padded envelope title", "n1", `{"title":"  ` + fakeEnvelope + `"}`, "Encrypted note"},
		{"encrypted in Trash", "n1", `{"title":"` + fakeEnvelope + `","is_encrypted":true,"trashed":true}`, "Encrypted note (in Trash)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := taskNoteMark(taskWithNote(t, tc.noteID, tc.note)); got != tc.want {
				t.Errorf("taskNoteMark = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestTaskNoteDetailRules pins the detail view's Note row: the same words as
// the list plus the full note id, the whole title uncut, and the bare note id
// whenever there is no note object to name.
func TestTaskNoteDetailRules(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	long := strings.Repeat("abcdefghij", 4)
	cases := []struct {
		name, noteID, note, want string
	}{
		{"older server keeps the id", "9c2e1111-3333", ``, "9c2e1111-3333"},
		{"older server standalone", "", ``, "(standalone)"},
		{"standalone", "", `null`, "(standalone)"},
		{"note not found keeps the id", "9c2e1111-3333", `null`, "9c2e1111-3333"},
		{"title", "9c2e1111-3333", `{"title":" Kitchen remodel "}`, "Kitchen remodel (9c2e1111-3333)"},
		{"long title is not cut", "n1", `{"title":"` + long + `"}`, long + " (n1)"},
		{"newlines stay on one row", "n1", `{"title":"Line one\nLine two","trashed":true}`, "Line one Line two (in Trash) (n1)"},
		{"blank title", "n1", `{"title":""}`, "Untitled (n1)"},
		{"in Trash", "n1", `{"title":"Kitchen remodel","trashed":true}`, "Kitchen remodel (in Trash) (n1)"},
		{"encrypted", "n1", `{"title":"` + fakeEnvelope + `","is_encrypted":true}`, "Encrypted note (n1)"},
		{"envelope title without the flag", "n1", `{"title":"` + fakeEnvelope + `"}`, "Encrypted note (n1)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := taskNoteDetail(taskWithNote(t, tc.noteID, tc.note)); got != tc.want {
				t.Errorf("taskNoteDetail = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestDisplayTasksNeverPrintsCiphertext renders an encrypted note's task
// through the real list and detail views and checks the ciphertext title is
// nowhere in the output, with color on or off.
func TestDisplayTasksNeverPrintsCiphertext(t *testing.T) {
	task := `{"id":"t1","title":"Change the keypad code","note_id":"n1","usn":1,` +
		`"note":{"title":"` + fakeEnvelope + `","is_encrypted":true,"notebook_id":"nb1","trashed":false}}`
	t.Cleanup(func() { colorReady = false })
	for _, color := range []bool{false, true} {
		// captureStdout turns color off, so the colored pass turns it back on
		// inside the captured function.
		render := func(fn func()) string {
			return captureStdout(t, func() {
				if color {
					t.Setenv("CLICOLOR_FORCE", "1")
					noColorFlag, colorReady = false, false
				}
				fn()
			})
		}
		list := render(func() { displayTasks([]byte(`{"data":[` + task + `],"paging":{}}`)) })
		detail := render(func() { displayTask([]byte(`{"task":` + task + `,"usn":1}`)) })
		if color && !strings.Contains(list, "\x1b[") {
			t.Fatalf("the colored pass printed no color:\n%s", list)
		}
		for name, out := range map[string]string{"list": list, "detail": detail} {
			if strings.Contains(out, "HRBC2") || strings.Contains(out, "c2VjcmV0") {
				t.Errorf("%s view printed ciphertext:\n%s", name, out)
			}
			if !strings.Contains(out, "Encrypted note") {
				t.Errorf("%s view should say Encrypted note:\n%s", name, out)
			}
		}
	}
}

// TestTasksListShowsNoteTitle runs `harbor tasks list` against a server that
// sends `note`, so the title reaches the NOTE column end to end.
func TestTasksListShowsNoteTitle(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := newAPIMock(t, map[string]mockReply{
		"GET /api/v1/tasks": {Status: 200, Body: `{"data":[` +
			`{"id":"t1","title":"Buy tiles","note_id":"n1","usn":1,"note":{"title":"Kitchen remodel","is_encrypted":false,"notebook_id":"nb1","trashed":true}},` +
			`{"id":"t2","title":"Pay the invoice","note_id":"","usn":2,"note":null}` +
			`],"paging":{}}`},
	})
	out, err := runCLI(t, m, "tasks", "list")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, "Kitchen remodel (in Trash)") {
		t.Errorf("NOTE column should show the note title:\n%s", out)
	}
	if strings.Contains(out, "n1") {
		t.Errorf("NOTE column should show the title, not the note id:\n%s", out)
	}
}

// TestTasksJSONPassesNoteThrough checks --json prints the server's `note`
// object exactly as sent, ciphertext title included, on both list and get.
func TestTasksJSONPassesNoteThrough(t *testing.T) {
	note := `{"title":"` + fakeEnvelope + `","is_encrypted":true,"notebook_id":"nb1","trashed":false}`
	task := `{"id":"` + canonicalTaskID + `","title":"X","note_id":"n1","usn":7,"note":` + note + `}`
	var want any
	if err := json.Unmarshal([]byte(note), &want); err != nil {
		t.Fatal(err)
	}
	m := newAPIMock(t, map[string]mockReply{
		"GET /api/v1/tasks":                    {Status: 200, Body: `{"data":[` + task + `],"paging":{}}`},
		"GET /api/v1/tasks/" + canonicalTaskID: {Status: 200, Body: `{"task":` + task + `,"usn":7}`},
	})

	out, err := runCLI(t, m, "tasks", "list", "--json")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var list struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil || len(list.Data) != 1 {
		t.Fatalf("list --json is not the collection (%v):\n%s", err, out)
	}
	if got := list.Data[0]["note"]; !reflect.DeepEqual(got, want) {
		t.Errorf("list note = %v, want %v", got, want)
	}

	out, err = runCLI(t, m, "tasks", "get", canonicalTaskID, "--json")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	var got struct {
		Task map[string]any `json:"task"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("get --json did not parse (%v):\n%s", err, out)
	}
	if !reflect.DeepEqual(got.Task["note"], want) {
		t.Errorf("get note = %v, want %v", got.Task["note"], want)
	}
}

// withStdin makes content the process's standard input for one test.
func withStdin(t *testing.T, content string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = f
	t.Cleanup(func() {
		os.Stdin = old
		_ = f.Close()
	})
}

// taskWrites is create and update as the details tests run them: the arguments
// before the details flag, and the route the request goes to.
var taskWrites = map[string]struct {
	args  []string
	route string
}{
	"create": {[]string{"tasks", "create", "--title", "X"}, "POST /api/v1/tasks"},
	"update": {[]string{"tasks", "update", canonicalTaskID}, "PATCH /api/v1/tasks/" + canonicalTaskID},
}

// TestTasksDetailsReachesTheWire checks --details and --details - on both
// commands: the text must arrive exactly as given, line breaks included.
func TestTasksDetailsReachesTheWire(t *testing.T) {
	const text = "  https://travel.state.gov\n\nBring two photos.\n"
	for name, w := range taskWrites {
		for _, stdin := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stdin=%v", name, stdin), func(t *testing.T) {
				value := text
				if stdin {
					value = "-"
					withStdin(t, text)
				}
				m := newAPIMock(t, map[string]mockReply{w.route: {Status: 200, Body: taskReply}})
				if _, err := runCLI(t, m, append(append([]string{}, w.args...), "--details", value)...); err != nil {
					t.Fatal(err)
				}
				if got := m.bodyOf(t, w.route)["details"]; got != text {
					t.Errorf("details = %q, want %q", got, text)
				}
			})
		}
	}
}

// TestTasksDetailsStdinWindowsLineEndings checks piped \r\n goes out as \n.
func TestTasksDetailsStdinWindowsLineEndings(t *testing.T) {
	w := taskWrites["update"]
	withStdin(t, "one\r\ntwo")
	m := newAPIMock(t, map[string]mockReply{w.route: {Status: 200, Body: taskReply}})
	if _, err := runCLI(t, m, append(append([]string{}, w.args...), "--details", "-")...); err != nil {
		t.Fatal(err)
	}
	if got := m.bodyOf(t, w.route)["details"]; got != "one\ntwo" {
		t.Errorf("details = %q, want %q", got, "one\ntwo")
	}
}

// TestTasksDetailsAbsentWhenNotPassed checks that a write without --details
// leaves the key out, because sending "" would clear the text on the task.
func TestTasksDetailsAbsentWhenNotPassed(t *testing.T) {
	for name, w := range taskWrites {
		m := newAPIMock(t, map[string]mockReply{w.route: {Status: 200, Body: taskReply}})
		if _, err := runCLI(t, m, append(append([]string{}, w.args...), "--priority", "high")...); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if v, ok := m.bodyOf(t, w.route)["details"]; ok {
			t.Errorf("%s: details must be absent, got %q", name, v)
		}
	}
}

// TestTasksClearDetails checks --clear-details sends an empty string and
// nothing else, and that --clear-details=false alone is not an update.
func TestTasksClearDetails(t *testing.T) {
	route := taskWrites["update"].route
	m := newAPIMock(t, map[string]mockReply{route: {Status: 200, Body: taskReply}})
	if _, err := runCLI(t, m, "tasks", "update", canonicalTaskID, "--clear-details"); err != nil {
		t.Fatal(err)
	}
	if body := m.bodyOf(t, route); !reflect.DeepEqual(body, map[string]any{"details": ""}) {
		t.Errorf("body = %v, want only an empty details", body)
	}

	m = newAPIMock(t, map[string]mockReply{})
	if _, err := runCLI(t, m, "tasks", "update", canonicalTaskID, "--clear-details=false"); err == nil {
		t.Error("--clear-details=false alone must be refused as an empty update")
	}
}

// TestTasksUpdateRejectsDetailsWithClearDetails checks the pair is refused
// before any request is made.
func TestTasksUpdateRejectsDetailsWithClearDetails(t *testing.T) {
	m := newAPIMock(t, map[string]mockReply{})
	_, err := runCLI(t, m, "tasks", "update", canonicalTaskID, "--details", "x", "--clear-details")
	if err == nil || !strings.Contains(err.Error(), "--clear-details") {
		t.Errorf("err = %v, want one naming --clear-details", err)
	}
	if len(m.calls()) != 0 {
		t.Errorf("nothing should be requested, got %v", m.calls())
	}
}

// TestTasksDetailsBlankStdinIsRefused checks that blank standard input never
// reaches the server, where it would wipe the text already on the task.
func TestTasksDetailsBlankStdinIsRefused(t *testing.T) {
	for name, w := range taskWrites {
		for _, in := range []string{"", " \n\n"} {
			t.Run(fmt.Sprintf("%s/%q", name, in), func(t *testing.T) {
				withStdin(t, in)
				m := newAPIMock(t, map[string]mockReply{})
				_, err := runCLI(t, m, append(append([]string{}, w.args...), "--details", "-")...)
				if err == nil || !strings.Contains(err.Error(), "standard input") {
					t.Errorf("err = %v, want one about standard input", err)
				}
				if len(m.calls()) != 0 {
					t.Errorf("nothing should be requested, got %v", m.calls())
				}
			})
		}
	}
}

// TestTasksDetailsTooLongShowsTheServerError checks the server's 422 comes
// through whole, so the user reads which field is wrong and what the limit is.
func TestTasksDetailsTooLongShowsTheServerError(t *testing.T) {
	const reply = `{"error":{"code":"validation_failed","message":"The request was invalid.","details":{"details":"must be 10,000 characters or fewer"}}}`
	for name, w := range taskWrites {
		m := newAPIMock(t, map[string]mockReply{w.route: {Status: 422, Body: reply}})
		_, err := runCLI(t, m, append(append([]string{}, w.args...), "--details", strings.Repeat("é", 10001))...)
		var apiErr *client.APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("%s: err = %v, want the server's error", name, err)
		}
		out := captureStderr(t, func() { renderError(err) })
		if !strings.Contains(out, "details: must be 10,000 characters or fewer") {
			t.Errorf("%s: the error should name the field and the limit:\n%s", name, out)
		}
	}
}

// TestTasksGetShowsDetails checks the detail view prints each line of the
// details in the value column, and that --json carries the text untouched.
func TestTasksGetShowsDetails(t *testing.T) {
	text := "https://travel.state.gov\n\n  Bring two photos.\r\n" + strings.Repeat("ab ", 20) + "end"
	reply, err := json.Marshal(map[string]any{"task": map[string]any{"id": canonicalTaskID, "title": "X", "details": text}, "usn": 7})
	if err != nil {
		t.Fatal(err)
	}
	m := newAPIMock(t, map[string]mockReply{"GET /api/v1/tasks/" + canonicalTaskID: {Status: 200, Body: string(reply)}})

	out, err := runCLI(t, m, "tasks", "get", canonicalTaskID)
	if err != nil {
		t.Fatal(err)
	}
	var rows []string
	for _, line := range strings.Split(out, "\n") {
		if cells := strings.Split(line, "│"); len(cells) == 4 {
			rows = append(rows, strings.TrimSpace(cells[1])+"|"+strings.TrimRight(cells[2], " "))
		}
	}
	want := "Title| X\nDetails| https://travel.state.gov\n|\n|   Bring two photos.\n| " + strings.TrimSpace(strings.Repeat("ab ", 20)) + "\n| end\nStatus| active"
	if got := strings.Join(rows, "\n"); !strings.Contains(got, want) {
		t.Errorf("rows =\n%s\nwant them to contain\n%s", got, want)
	}

	out, err = runCLI(t, m, "tasks", "get", canonicalTaskID, "--json")
	if err != nil {
		t.Fatal(err)
	}
	if got := str(nested(parseJSON([]byte(out)), "task"), "details"); got != text {
		t.Errorf("--json details = %q, want %q", got, text)
	}
}

// TestTaskDetails checks the text cleanup before it goes in the table: blank
// text reads as none, and nothing is left that could break the table.
func TestTaskDetails(t *testing.T) {
	for in, want := range map[string]string{
		"":                        "(none)",
		" \n":                     "(none)",
		"a\r\nb\rc":               "a\nb\nc",
		"a\tb":                    "a    b",
		"a\x1b[2Jb\u009bc":        "a[2Jbc",
		strings.Repeat("ab ", 30): strings.TrimSpace(strings.Repeat("ab ", 20)) + "\n" + strings.TrimSpace(strings.Repeat("ab ", 10)),
	} {
		if got := taskDetails(in); got != want {
			t.Errorf("taskDetails(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestTasksListHasNoDetails checks the list table never shows the details.
func TestTasksListHasNoDetails(t *testing.T) {
	out := captureStdout(t, func() {
		displayTasks([]byte(`{"data":[{"id":"t1","title":"X","details":"Bring photos"}],"paging":{}}`))
	})
	if strings.Contains(out, "Bring photos") || strings.Contains(strings.ToLower(out), "details") {
		t.Errorf("the list table must not show details:\n%s", out)
	}
}
