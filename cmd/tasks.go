// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-07-28

package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/HarborMyNotes/harbor-cli/client"
	"github.com/HarborMyNotes/harbor-cli/crypto"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/spf13/cobra"
)

// tasksCmd is the parent for task management. A task is a first-class syncable
// record (not a field on a note), so every mutation allocates a fresh USN and
// propagates to every device — the same contract notes and notebooks use.
var tasksCmd = &cobra.Command{
	Use:     "tasks",
	Aliases: []string{"task"},
	Short:   "Manage tasks (list, get, create, update, done, undone, delete)",
	GroupID: groupContent,
	Long: `Work with Harbor tasks. A task is a standalone to-do — a title plus
optional details, due date, reminder, recurrence rule, priority and flag — that
syncs to every device like a note does.

Times accept epoch milliseconds, an RFC3339 timestamp, a plain date
(YYYY-MM-DD), or a relative offset like "in 2h". A plain date means that day in
this computer's time zone. As a --due it is date-only: the task shows a day with
no time (see --due-has-time).

Priorities are none, low, medium, or high.

Recurrence rules are daily, weekly, monthly, yearly, every:N:days|weeks|months|
years, or an RFC 5545 RRULE (e.g. FREQ=WEEKLY;BYDAY=FR). Completing a recurring
task rolls it forward to its next occurrence instead of closing it.`,
}

// ===========================================================================
// Attaching a task to a note (deliberately absent)
// ===========================================================================
//
// There is NO --note flag on `create` or `update`, and nothing below ever sends
// note_id. That is not an oversight.
//
// A note's body is authoritative for its tasks: the server claims tasks
// referenced by the note's <harbor-task id="…"> blocks and tombstones any
// linked task whose block is missing. Setting note_id without also writing the
// block therefore leaves a task linked-but-unreferenced — and the note's very
// next save silently deletes it.
//
// Attaching is now done through POST /api/v1/notes/:id/tasks, which writes the
// block and the link in one transaction (HarborMyNotes/app.harbor.my#1094). A
// `harbor tasks attach` command belongs on that endpoint and is tracked
// separately; it is out of scope here.
//
// `list --note <note-id>` below is a different thing entirely: it READS
// GET /notes/:id/tasks and changes nothing.

// tasksListCmd lists tasks, either across the account or within one note.
var tasksListCmd = &cobra.Command{
	Use:   "list",
	Short: "List tasks",
	Long: `List tasks. By default only active (not-yet-completed) tasks are shown;
use --status to switch to today, done, or all. Use --due-before for an
overdue/upcoming view; a plain date there includes the whole of that day.

With --note, the tasks belonging to that note are returned instead, whole and in
their in-note order — the account-wide status and due filters do not apply
there. This is a read; it cannot move a task between notes.

Sort keys for --order are due, priority, created, updated, position, and usn
(prefix with - for descending). Within a note: position, created, updated, due,
and usn. Anything else is rejected by the server.`,
	Example: `  harbor tasks list
  harbor tasks list --status today
  harbor tasks list --status all --order -priority
  harbor tasks list --due-before "in 24h"
  harbor tasks list --note 9c2e...
  harbor tasks list --status done --json | jq '.data[] | {id, title}'`,
	RunE: func(cmd *cobra.Command, args []string) error {
		c, _, err := loadClientFromConfig()
		if err != nil {
			return err
		}
		params := pagingParams(cmd)

		// --note reads the note's own task list (GET /notes/:id/tasks). That
		// endpoint returns the note's tasks whole, so the account-wide filters
		// have nowhere to apply — say so rather than silently dropping them.
		if noteID := stringFlag(cmd, "note"); noteID != "" {
			if verr := validateTaskNoteFilters(cmd); verr != nil {
				return verr
			}
			noteID, verr := canonicalIDArg("note", noteID)
			if verr != nil {
				return verr
			}
			data, lerr := c.ListNoteTasks(noteID, params)
			if lerr != nil {
				return mapTaskError(lerr)
			}
			printResult(data, displayTasks)
			return nil
		}

		if s := stringFlag(cmd, "status"); s != "" {
			params["status"] = s
		}
		// --due-before accepts any human time form; the API wants epoch-ms.
		if cmd.Flags().Changed("due-before") {
			ms, perr := parseDueBeforeToEpochMS(stringFlag(cmd, "due-before"))
			if perr != nil {
				return fmt.Errorf("invalid --due-before: %w", perr)
			}
			params["due_before"] = fmt.Sprintf("%d", ms)
		}
		data, err := c.ListTasks(params)
		if err != nil {
			return mapTaskError(err)
		}
		printResult(data, displayTasks)
		return nil
	},
}

// tasksGetCmd fetches a single task by id.
var tasksGetCmd = &cobra.Command{
	Use:     "get <id>",
	Short:   "Get a task by id",
	Args:    cobra.ExactArgs(1),
	Example: "  harbor tasks get 3f1a2b7c-...",
	RunE: func(cmd *cobra.Command, args []string) error {
		c, _, err := loadClientFromConfig()
		if err != nil {
			return err
		}
		id, err := canonicalIDArg("task", args[0])
		if err != nil {
			return err
		}
		data, err := c.GetTask(id)
		if err != nil {
			return mapTaskError(err)
		}
		printResult(data, displayTask)
		return nil
	},
}

// tasksCreateCmd creates a standalone task. It never sends note_id — see the
// "Attaching a task to a note" block above for why.
var tasksCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a task",
	Long: `Create a standalone task. Only --title is required.

A --due given as a plain date (2026-08-01) is stored date-only, so clients show
the day without a time. The day is the one in this computer's time zone, the
same as on the web. A --due carrying a time (RFC3339, epoch-ms, or "in 2h") is
stored timed. Pass --due-has-time explicitly to override that; a plain date
made timed is due at 23:59 that day.

--details is plain text shown under the title, up to 10,000 characters, with its
line breaks kept. Pass --details - to read it from standard input.

Tasks cannot be attached to a note here; a note's body owns its tasks.`,
	Example: `  harbor tasks create --title "Pay the invoice" --due 2026-08-01
  harbor tasks create --title "Renew passport" --details "https://travel.state.gov"
  pbpaste | harbor tasks create --title "Read later" --details -
  harbor tasks create --title "Standup" --due "in 2h" --recurrence weekly
  harbor tasks create --title "File taxes" --due 2026-04-15 --priority high --flag`,
	RunE: func(cmd *cobra.Command, args []string) error {
		c, _, err := loadClientFromConfig()
		if err != nil {
			return err
		}
		title := stringFlag(cmd, "title")
		if title == "" {
			return errors.New("--title is required")
		}
		body := map[string]any{"title": title}
		if err := addTaskDetailsToBody(cmd, body); err != nil {
			return err
		}
		if err := addTaskDueToBody(cmd, body); err != nil {
			return err
		}
		if err := addTaskReminderToBody(cmd, body); err != nil {
			return err
		}
		addStringIfChanged(cmd, body, "recurrence", "recurrence")
		addStringIfChanged(cmd, body, "priority", "priority")
		addBoolIfChanged(cmd, body, "flag", "flag")
		addIntIfChanged(cmd, body, "position", "position")

		data, err := c.CreateTask(body)
		if err != nil {
			return mapTaskError(err)
		}
		printResult(data, displayTask)
		return nil
	},
}

// tasksUpdateCmd partially updates a task: only the flags passed are changed.
// Like create, it never sends note_id — the server rejects it outright.
var tasksUpdateCmd = &cobra.Command{
	Use:   "update <id>",
	Short: "Update a task (only the flags you pass are changed)",
	Args:  cobra.ExactArgs(1),
	Long: `Update a task. Only the fields you pass are modified.

Use --clear-details, --clear-due, --clear-reminder, or --clear-recurrence to
remove a value rather than change it. --due-has-time toggles a due date between
date-only and date+time without moving it.

--details replaces the whole text under the title (plain text, up to 10,000
characters, line breaks kept). Pass --details - to read it from standard input.

Completion is not set here — use 'harbor tasks done' / 'harbor tasks undone' so
recurring tasks advance correctly. A task cannot be moved between notes.`,
	Example: `  harbor tasks update 3f1a... --title "Pay the invoice (final notice)"
  harbor tasks update 3f1a... --due 2026-08-05 --priority high
  harbor tasks update 3f1a... --due-has-time=false
  pbpaste | harbor tasks update 3f1a... --details -
  harbor tasks update 3f1a... --clear-details
  harbor tasks update 3f1a... --clear-due --clear-recurrence`,
	RunE: func(cmd *cobra.Command, args []string) error {
		c, _, err := loadClientFromConfig()
		if err != nil {
			return err
		}
		if verr := validateTaskClearFlags(cmd); verr != nil {
			return verr
		}

		body := map[string]any{}
		addStringIfChanged(cmd, body, "title", "title")
		if err := addTaskDetailsToBody(cmd, body); err != nil {
			return err
		}
		if boolFlag(cmd, "clear-details") {
			body["details"] = ""
		}
		if err := addTaskDueToBody(cmd, body); err != nil {
			return err
		}
		if boolFlag(cmd, "clear-due") {
			body["clear_due_at"] = true
		}
		if err := addTaskReminderToBody(cmd, body); err != nil {
			return err
		}
		if boolFlag(cmd, "clear-reminder") {
			body["clear_reminder_at"] = true
		}
		addStringIfChanged(cmd, body, "recurrence", "recurrence")
		if boolFlag(cmd, "clear-recurrence") {
			body["clear_recurrence"] = true
		}
		addStringIfChanged(cmd, body, "priority", "priority")
		addBoolIfChanged(cmd, body, "flag", "flag")
		addIntIfChanged(cmd, body, "position", "position")

		if len(body) == 0 {
			return errors.New("nothing to update — pass at least one field flag")
		}
		id, err := canonicalIDArg("task", args[0])
		if err != nil {
			return err
		}
		data, err := c.UpdateTask(id, body)
		if err != nil {
			return mapTaskError(err)
		}
		printResult(data, displayTask)
		return nil
	},
}

// tasksDoneCmd completes a task — or, for a recurring one, advances it.
var tasksDoneCmd = &cobra.Command{
	Use:   "done <id>",
	Short: "Complete a task (a recurring task advances instead)",
	Args:  cobra.ExactArgs(1),
	Long: `Mark a task done. Pass --time to record a specific completion moment;
otherwise the server uses the current time.

A RECURRING task is not closed by this: it rolls forward to its next occurrence
(its due date and reminder move, and it stays open). The output says which
happened.`,
	Example: `  harbor tasks done 3f1a...
  harbor tasks done 3f1a... --time "2026-07-28T09:00:00Z"`,
	RunE: func(cmd *cobra.Command, args []string) error {
		c, _, err := loadClientFromConfig()
		if err != nil {
			return err
		}
		var body map[string]any
		// --time is optional; when given it becomes done_time (epoch-ms).
		if cmd.Flags().Changed("time") {
			ms, terr := parseTimeToEpochMS(stringFlag(cmd, "time"))
			if terr != nil {
				return fmt.Errorf("invalid --time: %w", terr)
			}
			body = map[string]any{"done_time": ms}
		}
		id, err := canonicalIDArg("task", args[0])
		if err != nil {
			return err
		}
		data, err := c.CompleteTask(id, body)
		if err != nil {
			return mapTaskError(err)
		}
		printResult(data, displayTaskCompletion)
		return nil
	},
}

// tasksUndoneCmd reopens a completed task.
var tasksUndoneCmd = &cobra.Command{
	Use:     "undone <id>",
	Aliases: []string{"reopen"},
	Short:   "Reopen a completed task",
	Args:    cobra.ExactArgs(1),
	Long:    "Clear a task's completion so it is active again. Idempotent, and it does not rewind a recurring task that has already advanced.",
	Example: "  harbor tasks undone 3f1a...",
	RunE: func(cmd *cobra.Command, args []string) error {
		c, _, err := loadClientFromConfig()
		if err != nil {
			return err
		}
		id, err := canonicalIDArg("task", args[0])
		if err != nil {
			return err
		}
		data, err := c.UncompleteTask(id)
		if err != nil {
			return mapTaskError(err)
		}
		printResult(data, displayTask)
		return nil
	},
}

// tasksDeleteCmd deletes (tombstones) a task.
var tasksDeleteCmd = &cobra.Command{
	Use:     "delete <id>",
	Aliases: []string{"rm"},
	Short:   "Delete a task",
	Args:    cobra.ExactArgs(1),
	Long:    "Tombstone a task so the deletion syncs to every device. If the task belongs to a note, its block is removed from that note's body too.",
	Example: "  harbor tasks delete 3f1a...",
	RunE: func(cmd *cobra.Command, args []string) error {
		c, _, err := loadClientFromConfig()
		if err != nil {
			return err
		}
		id, err := canonicalIDArg("task", args[0])
		if err != nil {
			return err
		}
		if _, err := c.DeleteTask(id); err != nil {
			return mapTaskError(err)
		}
		fmt.Println("Task deleted.")
		return nil
	},
}

// ===========================================================================
// Flag → body helpers
// ===========================================================================

// addTaskDetailsToBody copies --details into body, reading standard input when
// the value is "-". The server trims the end of the text and enforces the length
// limit. Windows programs end piped lines with \r\n, which is sent as \n so the
// extra character is not stored or counted against the limit.
//
// Blank standard input is refused, because the server would store it as "no
// details" and an empty clipboard or a failed command in the pipe would then
// wipe the text already on the task.
func addTaskDetailsToBody(cmd *cobra.Command, body map[string]any) error {
	if !cmd.Flags().Changed("details") {
		return nil
	}
	details := stringFlag(cmd, "details")
	if details == "-" {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return fmt.Errorf("failed to read --details from standard input: %w", err)
		}
		details = strings.ReplaceAll(string(b), "\r\n", "\n")
		if strings.TrimSpace(details) == "" {
			return errors.New("--details - got no text from standard input (to remove a task's details, use 'harbor tasks update <id> --clear-details')")
		}
	}
	body["details"] = details
	return nil
}

// parseTaskDue converts a --due value to epoch milliseconds and reports
// whether the input carried a TIME. A bare YYYY-MM-DD is date-only (false), so
// the CLI can send due_has_time=false and the task renders as a day rather than
// a spurious midnight. Every other accepted form (epoch-ms, RFC3339, "in 2h")
// names a moment and is timed.
func parseTaskDue(s string) (int64, bool, error) {
	if y, m, d, ok := parsePlainDate(s); ok {
		return endOfLocalDay(y, m, d).UnixMilli(), false, nil
	}
	ms, err := parseTimeToEpochMS(s)
	return ms, true, err
}

// addTaskDueToBody copies --due into body as due_at plus the due_has_time flag
// implied by its shape, then lets an explicit --due-has-time override that. The
// server defaults an absent due_has_time to true, so sending it is what keeps a
// date-only due from becoming a timed one.
//
// A date-only due always goes out as the last millisecond of its local day,
// even when a timed --due was made date-only with --due-has-time=false, so the
// server's "due today" and overdue checks treat it the way the web's do.
func addTaskDueToBody(cmd *cobra.Command, body map[string]any) error {
	addBoolIfChanged(cmd, body, "due-has-time", "due_has_time")
	if !cmd.Flags().Changed("due") {
		return nil
	}
	ms, hasTime, err := parseTaskDue(stringFlag(cmd, "due"))
	if err != nil {
		return fmt.Errorf("invalid --due: %w", err)
	}
	if cmd.Flags().Changed("due-has-time") {
		hasTime = boolFlag(cmd, "due-has-time")
	}
	if !hasTime {
		y, m, d := taskDueDay(stringFlag(cmd, "due"), ms)
		ms = endOfLocalDay(y, m, d).UnixMilli()
	}
	body["due_at"] = ms
	body["due_has_time"] = hasTime
	return nil
}

// taskDueDay picks the calendar day a --due names, for storing it date-only.
// An RFC3339 value names its day in its own text (2026-04-16T00:00:00Z is the
// 16th wherever the computer is); epoch-ms and "in 2h" name only a moment, so
// their day is the one on this computer's calendar.
func taskDueDay(s string, ms int64) (int, time.Month, int) {
	if t, err := time.Parse(time.RFC3339, strings.TrimSpace(s)); err == nil {
		return t.Date()
	}
	return time.UnixMilli(ms).In(time.Local).Date()
}

// addTaskReminderToBody copies --reminder into body as reminder_at (epoch-ms).
// A reminder is always a moment, so it has no date-only variant.
func addTaskReminderToBody(cmd *cobra.Command, body map[string]any) error {
	if !cmd.Flags().Changed("reminder") {
		return nil
	}
	ms, err := parseTimeToEpochMS(stringFlag(cmd, "reminder"))
	if err != nil {
		return fmt.Errorf("invalid --reminder: %w", err)
	}
	body["reminder_at"] = ms
	return nil
}

// canonicalUUID normalizes the four spellings of a UUID that Harbor's server
// accepts — hyphenated, bare 32-hex, {braced}, and urn:uuid: — into the single
// canonical lower-case hyphenated form, reporting false for anything else.
//
// It exists because the server canonicalizes ids only on CREATE
// (HarborMyNotes/app.harbor.my#1094); every lookup then matches the stored
// canonical string literally. So an id typed in upper case, or pasted with
// braces, is a live id that 404s — which the CLI would otherwise report as "it
// may have been deleted". Normalizing here makes those spellings simply work,
// and leaves the not-found message for things that genuinely are not there.
func canonicalUUID(raw string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "urn:uuid:")
	if len(s) > 1 && s[0] == '{' && s[len(s)-1] == '}' {
		s = s[1 : len(s)-1]
	}
	// Accept the hyphenated form only with the hyphens in their canonical
	// positions; anything else with a hyphen is a typo, not a spelling.
	if len(s) == 36 {
		for _, i := range []int{8, 13, 18, 23} {
			if s[i] != '-' {
				return "", false
			}
		}
		s = s[:8] + s[9:13] + s[14:18] + s[19:23] + s[24:]
	}
	if len(s) != 32 {
		return "", false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return "", false
		}
	}
	return s[0:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:32], true
}

// canonicalIDArg canonicalizes an id typed on the command line, and reports a
// value that is not an id at all as exactly that. Saying "no such task" for a
// mistyped id sends the user looking for a deletion that never happened.
func canonicalIDArg(kind, raw string) (string, error) {
	id, ok := canonicalUUID(raw)
	if !ok {
		return "", fmt.Errorf("%q is not a %s id — expected a UUID like 3f1a2b7c-9d4e-4a1b-8c2d-5e6f7a8b9c0d (list output abbreviates ids; --json prints them in full)", raw, kind)
	}
	return id, nil
}

// validateTaskNoteFilters rejects the account-wide list filters when --note is
// in play. The per-note endpoint returns a note's tasks whole and in note
// order, so status/due filtering has nowhere to happen — silently dropping the
// flags would hand back a list that quietly ignores what was asked for.
func validateTaskNoteFilters(cmd *cobra.Command) error {
	for _, f := range []string{"status", "due-before"} {
		if cmd.Flags().Changed(f) {
			return fmt.Errorf("--%s cannot be combined with --note: a note's task list is returned whole, in note order", f)
		}
	}
	return nil
}

// validateTaskClearFlags rejects setting and clearing the same field in one
// update. Only one of the two can take effect, and the other would look like it
// worked.
func validateTaskClearFlags(cmd *cobra.Command) error {
	for _, pair := range [][2]string{
		{"details", "clear-details"},
		{"due", "clear-due"},
		{"reminder", "clear-reminder"},
		{"recurrence", "clear-recurrence"},
	} {
		if cmd.Flags().Changed(pair[0]) && boolFlag(cmd, pair[1]) {
			return fmt.Errorf("--%s and --%s cannot be used together", pair[0], pair[1])
		}
	}
	return nil
}

// addTaskFieldFlags registers the task field flags shared by create and update,
// so the two commands can never drift apart.
func addTaskFieldFlags(cmd *cobra.Command) {
	cmd.Flags().String("details", "", "Plain text under the title, up to 10,000 characters (- reads standard input)")
	cmd.Flags().String("due", "", "When the task is due (epoch-ms, RFC3339, YYYY-MM-DD, or \"in 2h\")")
	cmd.Flags().Bool("due-has-time", true, "Whether the due date carries a time; inferred from --due, pass =false for date-only")
	cmd.Flags().String("reminder", "", "When to be reminded (epoch-ms, RFC3339, YYYY-MM-DD, or \"in 2h\")")
	cmd.Flags().String("recurrence", "", "Recurrence rule: daily, weekly, monthly, yearly, every:N:days|weeks|months|years, or an RRULE")
	cmd.Flags().String("priority", "", "Priority: none, low, medium, or high")
	cmd.Flags().Bool("flag", false, "Flag (star) the task")
	cmd.Flags().Int("position", 0, "Ordering index within its list (lower sorts first)")
}

// mapTaskError gives friendly messages for task-specific error codes. Codes
// that carry useful server-side details (validation_failed) fall through
// untouched so the default renderer can print those details verbatim.
//
// plan_limit_reached must NOT be listed here. Rewriting it into a plain error
// strips the *client.APIError the central handler matches on, which silently
// costs a task both the readable explanation and exit code 4 — a script cannot
// then tell "out of room" from any other failure. See planLimitCode and
// TestNoDomainErrorMapperSwallowsThePlanLimit.
func mapTaskError(err error) error {
	var apiErr *client.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case "not_found":
			return errors.New("no such task or note (it may have been deleted)")
		case "invalid_priority":
			return errors.New("invalid --priority — use one of none, low, medium, or high")
		case "invalid_recurrence":
			return errors.New("invalid --recurrence — use daily, weekly, monthly, yearly, every:N:days|weeks|months|years, or an RRULE such as FREQ=WEEKLY;BYDAY=FR")
		case "email_unverified_limit":
			return errors.New("verify your email address to create more tasks — check your inbox, or run 'harbor auth resend-verification'")
		}
	}
	return err
}

// ===========================================================================
// Display
// ===========================================================================

// displayTasks renders a task collection as a table: completion marker, title,
// due date, priority, flag, and the title of the note the task lives in.
func displayTasks(data []byte) {
	items := client.CollectionItems(data)
	headers := []string{"ID", "✓", "TITLE", "DUE", "PRIORITY", "⚑", "NOTE", "USN"}
	rows := make([][]string, 0, len(items))
	for _, raw := range items {
		t := parseJSON(raw)
		rows = append(rows, []string{
			shortID(str(t, "id"), 8),
			boolMark(taskIsDone(t)),
			truncate(str(t, "title"), 40),
			taskDue(t),
			taskPriority(str(t, "priority")),
			taskFlagMark(boolean(t, "flag")),
			taskNoteMark(t),
			dim(str(t, "usn")),
		})
	}
	printTable(headers, rows)
	printPagingFooter(data)
}

// displayTask renders the {task, usn} envelope returned by get / create /
// update / undone as a key/value detail view.
//
// The envelope's usn is deliberately not shown as a separate row: every task
// endpoint stamps the task with the USN it allocated, so the two are always the
// same number and a second "New USN" line would read as a change on a plain
// get. The USN row below already carries the freshly-allocated value, and
// --json surfaces both.
func displayTask(data []byte) {
	t := taskFromEnvelope(data)
	if t == nil {
		fmt.Println(string(data))
		return
	}
	printKV([][2]string{
		{"ID", bold(str(t, "id"))},
		{"Title", str(t, "title")},
		{"Details", taskDetails(str(t, "details"))},
		{"Status", taskStatus(t)},
		{"Due", taskDueDetail(t)},
		{"Reminder", taskMoment(num(t, "reminder_at"))},
		{"Recurrence", taskRecurrence(t)},
		{"Priority", taskPriority(str(t, "priority"))},
		{"Flagged", boolMark(boolean(t, "flag"))},
		{"Position", str(t, "position")},
		{"Note", taskNoteDetail(t)},
		{"USN", bold(str(t, "usn"))},
		{"Updated", epochMS(num(t, "updated_at"))},
		{"Created", epochMS(num(t, "created_at"))},
	})
}

// displayTaskCompletion renders the result of `harbor tasks done`. A recurring
// task is NOT completed by that call — the server rolls it forward to its next
// occurrence and leaves it open — so the headline says which of the two
// happened before the usual detail view. Without it, an advanced task looks
// like a completion that failed to stick.
func displayTaskCompletion(data []byte) {
	t := taskFromEnvelope(data)
	switch {
	case t == nil:
		// Unexpected shape: fall through to the raw body via displayTask.
	case str(t, "recurrence") != "" && !taskIsDone(t):
		fmt.Println(colorize("Recurring task advanced", text.FgGreen, text.Bold) +
			" — next occurrence " + taskDueDetail(t) + ". It is still open.")
	default:
		fmt.Println(colorize("Task completed", text.FgGreen, text.Bold) + ".")
	}
	displayTask(data)
}

// taskFromEnvelope pulls the task object out of a {task, usn} response.
// Mutating and single-get endpoints both use that shape; an unexpected body
// falls back to treating the payload as the task itself, so a server tweak
// degrades to a rough render rather than to nothing at all.
func taskFromEnvelope(data []byte) map[string]any {
	root := parseJSON(client.UnwrapData(data))
	if root == nil {
		return nil
	}
	if t := nested(root, "task"); t != nil {
		return t
	}
	return root
}

// taskIsDone reports whether a task is complete. done_at is omitted from the
// JSON while the task is open, so a zero/absent value means "not done".
func taskIsDone(t map[string]any) bool { return num(t, "done_at") != 0 }

// taskStatus renders a task's completion state for the detail view: the
// completion moment when done, otherwise a green "active".
func taskStatus(t map[string]any) string {
	if d := num(t, "done_at"); d != 0 {
		return colorizeStatus("done") + " " + epochMS(d) + dim(" ("+relTime(d)+")")
	}
	return colorizeStatus("active")
}

// taskDetailsWidth is the column taskDetails wraps at: with the label column and
// borders, the detail view then fits an 80-column terminal, unless one word (a
// long web address) is wider than that on its own.
const taskDetailsWidth = 60

// taskDetails renders the text under a task's title for the detail view, with
// its own line breaks kept and long lines wrapped. Carriage returns become line
// breaks and other control characters are dropped, because either one would
// break the table around the text.
func taskDetails(details string) string {
	details = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\t", "    ").Replace(details)
	details = strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, details)
	if strings.TrimSpace(details) == "" {
		return dim("(none)")
	}
	return wrapWords(details, taskDetailsWidth)
}

// taskDue renders a due date for the list table, honoring due_has_time: a
// date-only due shows just the day, a timed due shows the timestamp.
func taskDue(t map[string]any) string {
	ms := num(t, "due_at")
	if ms == 0 {
		return dim("—")
	}
	if !boolean(t, "due_has_time") {
		return taskDateOnly(ms)
	}
	return epochMS(ms)
}

// taskDueDetail renders a due date for the detail view — the same value as
// taskDue plus a relative hint ("in 3d") and a marker when the date carries no
// meaningful time.
func taskDueDetail(t map[string]any) string {
	ms := num(t, "due_at")
	if ms == 0 {
		return dim("(none)")
	}
	if !boolean(t, "due_has_time") {
		return taskDateOnly(ms) + dim(" (date only, "+relTime(ms)+")")
	}
	return epochMS(ms) + dim(" ("+relTime(ms)+")")
}

// taskDateOnly renders a date-only due as its calendar day in this computer's
// time zone. The web stores that day's last millisecond and the apps its first,
// so the local day is right for both. It ignores --utc on purpose: in UTC, a
// date-only due set in the Americas would print as the next day.
func taskDateOnly(ms float64) string {
	return time.UnixMilli(int64(ms)).In(time.Local).Format("2006-01-02")
}

// taskMoment renders an optional epoch-ms moment (a reminder) with a relative
// hint, or a dim placeholder when unset.
func taskMoment(ms float64) string {
	if ms == 0 {
		return dim("(none)")
	}
	return epochMS(ms) + dim(" ("+relTime(ms)+")")
}

// taskRecurrence renders a task's recurrence rule, or a dim placeholder for a
// one-off task.
func taskRecurrence(t map[string]any) string {
	if r := str(t, "recurrence"); r != "" {
		return r
	}
	return dim("(none)")
}

// taskPriority renders a priority with a severity color, so a high-priority row
// is findable at a glance.
func taskPriority(p string) string {
	switch p {
	case "high":
		return colorize("high", text.FgRed, text.Bold)
	case "medium":
		return colorize("medium", text.FgYellow)
	case "low":
		return colorize("low", text.FgCyan)
	case "", "none":
		return dim("none")
	}
	return p
}

// taskFlagMark renders the flagged/starred marker for a table cell.
func taskFlagMark(flagged bool) string {
	if flagged {
		return colorize("⚑", text.FgYellow)
	}
	return dim("·")
}

// taskNoteTitleWidth is the most characters of a note's title the list table
// shows, so one long title cannot widen every row.
const taskNoteTitleWidth = 30

// taskNoteMark renders the NOTE cell of the list table: the title of the note
// the task lives in. With no note object to name it (an older server, or a note
// the server could not find), the cell keeps the short note id, so the row
// never reads as standalone when it is not; a standalone task gets a dim dot.
func taskNoteMark(t map[string]any) string {
	noteID := str(t, "note_id")
	ref := nested(t, "note")
	switch {
	case ref == nil && noteID != "":
		return dim(shortID(noteID, 8))
	case ref == nil:
		return dim("·")
	}
	return taskNoteText(ref, taskNoteTitleWidth)
}

// taskNoteDetail renders the Note row of the detail view: the note's title and
// its full id. With no note object to name it, the row is the bare note id, or
// "(standalone)" for a task with no note.
func taskNoteDetail(t map[string]any) string {
	noteID := str(t, "note_id")
	ref := nested(t, "note")
	switch {
	case ref == nil && noteID == "":
		return dim("(standalone)")
	case ref == nil:
		return noteID
	}
	label := taskNoteText(ref, 0)
	if noteID == "" {
		return label
	}
	return label + " " + dim("("+noteID+")")
}

// taskNoteText names a task's note and adds " (in Trash)" when the note is in
// Trash. The suffix goes on after the title is cut, so a long title never hides
// it. maxRunes of 0 keeps the whole title.
func taskNoteText(ref map[string]any, maxRunes int) string {
	name := taskNoteName(ref, maxRunes)
	if boolean(ref, "trashed") {
		name += dim(" (in Trash)")
	}
	return name
}

// taskNoteName returns the words for a task's note: "Encrypted note" for an
// encrypted one, because its title is ciphertext; "Untitled" for a blank title;
// otherwise the title on one line, cut to maxRunes when maxRunes > 0. The two
// placeholders are dim, so they do not read as a note really called that.
func taskNoteName(ref map[string]any, maxRunes int) string {
	if taskNoteIsEncrypted(ref) {
		return dim("Encrypted note")
	}
	title := taskNoteTitle(ref)
	if title == "" {
		return dim("Untitled")
	}
	if maxRunes > 0 {
		return truncate(title, maxRunes)
	}
	return title
}

// taskNoteTitle returns the note's title on one line, with spaces and a byte
// order mark trimmed from both ends, so a blank-looking title counts as blank.
func taskNoteTitle(ref map[string]any) string {
	title := strings.ReplaceAll(strings.ReplaceAll(str(ref, "title"), "\r", ""), "\n", " ")
	return strings.TrimFunc(title, func(r rune) bool {
		return unicode.IsSpace(r) || r == '\uFEFF'
	})
}

// taskNoteIsEncrypted reports whether a note's title must not be printed: the
// server flags it encrypted, or the title starts like an HRBC2 envelope. The
// title check means ciphertext stays hidden even if the flag is missing.
func taskNoteIsEncrypted(ref map[string]any) bool {
	if boolean(ref, "is_encrypted") {
		return true
	}
	return strings.HasPrefix(taskNoteTitle(ref), crypto.EnvelopeVersion+".")
}

func init() {
	addPagingFlags(tasksListCmd)
	tasksListCmd.Flags().String("status", "", "Which tasks to list: active (default), today, done, or all")
	tasksListCmd.Flags().String("due-before", "", "Only tasks due at or before this time (epoch-ms, RFC3339, YYYY-MM-DD for the end of that day, or \"in 2h\")")
	tasksListCmd.Flags().String("note", "", "List the tasks belonging to this note instead (read-only)")

	tasksCreateCmd.Flags().String("title", "", "Task title (required)")
	addTaskFieldFlags(tasksCreateCmd)

	tasksUpdateCmd.Flags().String("title", "", "New title")
	addTaskFieldFlags(tasksUpdateCmd)
	tasksUpdateCmd.Flags().Bool("clear-details", false, "Remove the details")
	tasksUpdateCmd.Flags().Bool("clear-due", false, "Remove the due date")
	tasksUpdateCmd.Flags().Bool("clear-reminder", false, "Remove the reminder")
	tasksUpdateCmd.Flags().Bool("clear-recurrence", false, "Remove the recurrence rule")

	tasksDoneCmd.Flags().String("time", "", "Completion time (defaults to now; epoch-ms, RFC3339, YYYY-MM-DD, or \"in 2h\")")

	tasksCmd.AddCommand(tasksListCmd, tasksGetCmd, tasksCreateCmd, tasksUpdateCmd, tasksDoneCmd, tasksUndoneCmd, tasksDeleteCmd)
	rootCmd.AddCommand(tasksCmd)
}
