<!-- Harbor agent skill — command reference • v1.1.0 -->
<!-- Copyright (c) 2026 Cloudmanic Labs, LLC. All rights reserved. Date: 2026-06-22 -->

# Harbor CLI — full command reference

A flag-by-flag map of every `harbor` command, for when `SKILL.md` doesn't cover
what you need. The CLI's own help is always authoritative: `harbor <cmd> --help`.

## Conventions

- **Output:** styled tables by default; add **`--json`** for machine-readable
  output (use it for anything you parse).
- **Envelopes:** collections → `{ "data": [...], "paging": { limit, offset, total,
  has_more } }`; note mutations (create/update/append) → `{ "note": {…}, "usn": N
  }`; a single GET → the object directly. Errors → `{ "error": { code, message,
  details, request_id } }`.
- **IDs** are UUIDs. **Timestamps** are UTC epoch-milliseconds.
- **Paging:** `--limit` (default 100, cap 500), `--offset`, `--order` (e.g.
  `-updated_at,title`; leading `-` = descending). Check `.paging.has_more`.
- **Exit codes:** `0` ok, `1` error, `3` API unreachable or Harbor down for
  maintenance (retryable; `--json` error `code: maintenance`, plus
  `retry_after_seconds` when the server sent one), `4` plan limit reached (never
  retryable — free up room or upgrade). Errors always go to stderr; with
  `--json` they are the error envelope, not prose. Nothing exits
  `0` without doing the work: an unknown subcommand fails (`1`) instead of
  printing help, `sync push` exits `4`/`1` when the server refused changes
  inside its `200` (a `conflict` is not a refusal), and `import enex` exits `1`
  on a `partial`/`failed` import — both still print their results.

## Global flags (every command)

| Flag | Purpose |
|---|---|
| `--json` | Raw JSON instead of tables |
| `--no-color` | Disable ANSI color |
| `-v, --verbose` | Include `request_id` + HTTP status on errors |
| `--utc` | Render timestamps in UTC, not local (date-only task dues keep their local day) |
| `--api-url <url>` | Override API base URL (dev/staging; rarely needed) |

Env: `HARBOR_API_URL` (same as `--api-url`), `NO_COLOR`.

---

## Authentication

| Command | What it does | Key flags |
|---|---|---|
| `harbor login` | OAuth2 password login (interactive prompt) | `--email`, `--scope`, `--client-id`, `--show-token` |
| `harbor logout` | Revoke session + clear local creds | `--all-devices` |
| `harbor whoami` | Show current session (alias of `auth status`) | `--show-token` |
| `harbor auth status` | Session status | `--show-token` |
| `harbor auth refresh` | Force a token refresh now | |
| `harbor auth forgot-password` | Request a reset email | `--email` |
| `harbor auth reset-password` | Complete a reset (revokes sessions) | `--token` |
| `harbor auth verify-email` | Verify email | `--token` |
| `harbor auth resend-verification` | Resend verification email | `--email` |

> Login is interactive (hidden password prompt). An agent normally can't perform
> it — ask the user to run `harbor login`.

---

## Notebooks  (aliases: `notebook`, `nb`)

Containers for notes; exactly one **default** notebook per account.

| Command | What it does | Key flags |
|---|---|---|
| `harbor notebooks list` | List notebooks | `--stack`, `--include-deleted`, `--meta-eq`, `--meta-has`, paging |
| `harbor notebooks get <id>` | One notebook (alias `show`) | `--include-deleted` |
| `harbor notebooks create` | Create | `--name` (req), `--stack`, `--color`, `--sort`, `--default-encrypt`, `--meta`, `--meta-json` |
| `harbor notebooks update <id>` | Partial update | `--name`, `--stack`, `--color`, `--sort`, `--public`, `--make-default`, `--default-encrypt`, `--meta`, `--meta-json`, `--unset-meta`, `--clear-meta` |
| `harbor notebooks meta <id>` | Read or change its metadata | `--set`, `--unset`, `--replace`, `--clear` |
| `harbor notebooks delete <id>` | Tombstone | `--notes move_to_default\|trash` |

`--make-default` promotes a notebook (the prior default is demoted; you can't
"un-default" directly — promote another). The default notebook can't be deleted.

**A notebook's own note sort** (`note_sort`) is the order its notes list in, on
every device. `--sort` takes `-updated_at`, `updated_at`, `-created_at`,
`created_at`, `title` or `-title` (a leading `-` = newest first, or Z to A), or
`default` to follow the account's default sort (stored as `""`). Leave it out and
the sort is kept. Any other value is refused before a request is sent.

```bash
harbor notebooks update <id> --sort -created_at   # an Inbox: newest note first
harbor notebooks update <id> --sort default       # back to the account default
```

**The default notebook can never be encrypt-by-default.** Forwarded email,
imports, and notes created with no notebook all land in the default, and none of
those writers can client-side encrypt — so the pair is banned outright. The CLI
refuses it locally, in both directions: `--default-encrypt` on the default
notebook, and `--make-default` on a notebook that already encrypts. To promote an
encrypting notebook, turn encryption off in the same command:

```bash
harbor notebooks update <id> --make-default --default-encrypt=false
```

---

## Notes  (aliases: `note`, `n`)

Bodies are Markdown (default) or HTML (`--format`), supplied via `--content`,
`--file`, or `--stdin`. See `formatting.md`.

| Command | What it does | Key flags |
|---|---|---|
| `harbor notes list` | List notes | `--notebook`, `--tag`, `--updated-since`, `--deleted`, `--meta`, `--meta-eq`, `--meta-has`, `--print-footer`, `--pinned-first`, `--pinned`, `--unpinned`, paging |
| `harbor notes get <id>` | One note | `--format markdown\|html`, `--deleted` |
| `harbor notes create` | Create (returns `{note,usn}`) | `--title`, `--notebook`, `--content/--file/--stdin`, `--format`, `--source-url`, `--author`, `--print-footer`, `--meta`, `--meta-json` |
| `harbor notes update <id>` | Partial update (**body is replaced** if sent) | same as create + `--notebook` (move), `--unset-meta`, `--clear-meta` |
| `harbor notes meta <id>` | Read or change its metadata | `--set`, `--unset`, `--replace`, `--clear` |
| `harbor notes append <id>` | Append to the END | `--content/--file/--stdin`, `--format` |
| `harbor notes delete <id>` | Trash (or expunge) | `--permanent` |
| `harbor notes pin <id>` | Pin to the top of its lists | — |
| `harbor notes unpin <id>` | Unpin | — |
| `harbor notes tag <id>` | Attach a tag (idempotent) | `--tag-name` (creates if missing) or `--tag-id` |
| `harbor notes untag <id>` | Detach a tag | `--tag-id` (req) |
| `harbor notes tags <id>` | List a note's tags | paging |
| `harbor notes set-tags <id>` | Replace the whole tag set | `--tags id1,id2` (`""` clears) |
| `harbor notes links <id>` | Outgoing `harbor:note` links | paging |
| `harbor notes backlinks <id>` | Live notes linking here | paging |
| `harbor notes audit <id>` | Change log | `--action create\|update\|append\|delete\|restore\|tag\|move\|share`, `--order created_at\|usn`, paging |
| `harbor notes export <id>` | Write ONE note to a file | `--format markdown\|pdf\|html\|enex` (default markdown), `--output` (default: the current directory under the server's filename; a path, a directory, or `-` = stdout), `--zip` (Markdown only), `--paper-size letter\|legal\|a3\|a4\|a5\|b5` (PDF only; default: the saved setting) |

On `notes list`, `--meta` is a switch that omits bodies for lighter list
payloads; it is not the metadata filter (that is `--meta-eq`). List sort fields:
`updated_at`, `created_at`, `title`, `usn`.

`--print-footer` turns on a note's Print footer (its title and `Page X of Y` at
the bottom of each page when the note is printed from a Harbor app, and in
`notes export --format pdf`; several-note PDFs never get it); `--print-footer=false`
turns it off. On its own it is a setting, not an edit: `updated_at` stays put
and no history version is made. On `notes list` it filters to notes with it on
(`=false`: off). `notes get` shows a `Print footer: on` row when it is on.

`notes pin <id>` pins a note to the top of its lists and prints `Pinned to the
top`; `notes unpin <id>` prints `Unpinned`. A pin belongs to the note, so every
device sees it. It is a setting, not an edit: `updated_at` stays put and no
history version is made. An encrypted note can be pinned without the passphrase.
A note in the Trash cannot be pinned or unpinned (restore it first); it keeps its
pin while there. Pinned notes come first only when a list asks for it:
`notes list --pinned-first` lists pinned notes first, then the rest, each in the
`--order` sort. `--pinned` lists only pinned notes, `--unpinned` only the others.
The table's `PINNED` column says `yes` for a pinned note, `notes get` shows
`Pinned:` with the time or `no`, and JSON carries `pinned_at` (epoch-ms, or
`null` when not pinned).

---

## Stacks  (alias: `stack`)

A stack is a named group of notebooks and other stacks. A notebook joins one
through its label: `harbor notebooks update <id> --stack NAME`.

| Command | What it does | Key flags |
|---|---|---|
| `harbor stacks list` | List stacks with their parent and notebook count | `--meta-eq`, `--meta-has`, `--order name\|notebook_count`, paging (default: every stack) |
| `harbor stacks update <name>` | Change a stack's color | `--color` (req) |
| `harbor stacks meta <name>` | Read or change a stack's metadata | `--set`, `--unset`, `--replace`, `--clear` |

The list is flat: with `--json`, each stack's `parent` is the name of the stack it
sits inside (`""` at the top level). `notebook_count` counts notebooks at any
depth, but `harbor notebooks list --stack NAME` lists only that stack's own.

A stack is named exactly, case included. Renaming a stack keeps its color and
metadata; deleting it discards them.

---

## Metadata  (notes, notebooks, stacks)

A small hidden JSON object on every note, notebook and stack, for scripts and
integrations to label things. Harbor never shows it or acts on it. It is stored
in **plain text**, even on an encrypted note — never put secrets in it.

**Writing.** On `create`/`update`, and on the `meta` subcommands:

| Flag on create/update | On `… meta` | Does |
|---|---|---|
| `--meta KEY=VALUE` (repeat) | `--set KEY=VALUE` | Set keys; others are left alone (JSON Merge Patch) |
| `--unset-meta KEY` (repeat) | `--unset KEY` | Remove keys (update only) |
| `--meta-json '{…}'` / `@file.json` / `@-` | `--replace …` | Replace the whole object |
| `--clear-meta` | `--clear` | Remove all of it (update only) |

VALUE is read as JSON when it is valid JSON, else as text: `a=true` is a
boolean, `a=5` a number, `a=[1,2]` an array, `a=hello` a string. Quote it as
JSON to keep it text: `'zip="02134"'`. `null` is refused — use `--unset-meta`.

```bash
harbor notebooks update <id> --meta gallery=true
harbor notes meta <id> --set crm_id=4411 --unset draft
harbor stacks meta "Client Work" --replace '{"client":"acme","rate":150}'
harbor notes meta <id> --json            # read it
```

A metadata-only change is **not an edit**: it goes to the record's own metadata
route, so the updated time does not move and no history version is made. An
update that also changes other fields saves those first, then the metadata.

**Limits** (the server enforces them and names the broken rule): a JSON object,
at most 16 KB, at most 64 top-level keys, keys `A–Z a–z 0–9 _ -` (1–64 chars,
case-sensitive), nesting at most 5 deep.

**Filtering lists** (`notes list`, `notebooks list`, `stacks list`):
`--meta-eq KEY=VALUE` (repeat; all must match) and `--meta-has KEY` (repeat).
Only top-level keys match. Strings ignore case; `true`/`false` match booleans;
an array matches if any element matches.

**Search:** `harbor search 'meta:gallery=true'`, `meta:KEY` (has the key), and
`-meta:…` to exclude.

`--json` output carries `"metadata": {…}` on every note, notebook and stack.
Tables show a `META` column only when some row has metadata.

---

## Tags  (alias: `tag`)

Hierarchical (nested). A tag's parent is set with `--parent` (or `--top-level`).

| Command | What it does | Key flags |
|---|---|---|
| `harbor tags list` | List tags | `--top-level`, `--parent <id>`, `--include-deleted`, paging |
| `harbor tags get <id>` | One tag | `--include-deleted` |
| `harbor tags create` | Create | `--name` (req; no commas), `--parent`, `--color` |
| `harbor tags update <id>` | Rename / re-parent / recolor | `--name`, `--parent`, `--top-level`, `--color` |
| `harbor tags delete <id>` | Tombstone (untags notes) | `--children reparent_to_grandparent\|orphan` |
| `harbor tags notes <id>` | Notes carrying a tag | `--notebook`, paging |

**Colors** (tags, notebooks, stacks): `--color` takes one of ten names, in any case: `red`, `orange`, `amber`, `green`,
`teal`, `harbor-blue`, `indigo`, `purple`, `pink`, `slate`. The hex (`#ef4444`)
works too (`ef4444` needs no quotes), and `none` clears the color. Leave `--color` out and the color is kept.
List and get output show the color's name; `--json` shows the stored hex in
`color` (`""` for none).

---

## Search  (Evernote-style grammar)

`harbor search '<query>' [--json]`

Searches notes, the words inside attachments, and attachment file names. The
words inside an attachment are the text read from images and PDFs, the contents
of Word, Excel and PowerPoint files (.docx, .xlsx, .pptx) and text files (.txt,
.md, .csv), and recording transcripts and summaries. An old .doc, .xls or .ppt
file is not read, so only its name is searchable.

| Operator | Meaning |
|---|---|
| `tag:VALUE` | carries this tag (`tag:"two words"` for spaces) |
| `notebook:VALUE` | in this notebook (id or name) |
| `intitle:VALUE` | term in the title |
| `resource:RTYPE` | has an attachment: `image\|pdf\|audio\|application\|any` |
| `created:RANGE` | created date: `YYYYMMDD`, `YYYYMMDD..YYYYMMDD`, `day-N` |
| `updated:RANGE` | last-updated date (same forms) |
| `meta:KEY=VALUE` | note metadata KEY equals VALUE (`meta:KEY="two words"`) |
| `meta:KEY` | note metadata has KEY, whatever its value |
| `"exact phrase"` | consecutive, in-order words |
| `term*` | prefix match |
| `-token` | negate any token |

A plain word or phrase also matches attachment file names, extension included,
as a "contains" match: `harbor search xlsx` finds spreadsheets. In `--json`, an
attachment hit carries `"match": "name"` when only its file name matched, or
`"match": "text"` when it was found through the words inside it (text read from
an image or PDF, the contents of a Word, Excel, PowerPoint or text file, or a
recording's transcript or summary) or, for a query of only operators, by the
filters alone. A name hit has an empty `snippet`, no `highlights`, and `score`
0. An attachment hit with no `match` field comes from an older server and is a
text hit.

Flags: `--notebook`, `--types note,attachment`, `--no-snippet`, paging.

`harbor search coordinates --resource-id <id> [--query … | --terms a,b] [--page N]`
returns OCR highlight boxes (pair with `--json`).

---

## Reminders  (aliases: `reminder`, `rem`)

Times: epoch-ms, RFC3339, `YYYY-MM-DD` (start of that day, local time; for
`--due-before`, the whole day), or relative (`in 2h`, `in 3d`).

| Command | What it does | Key flags |
|---|---|---|
| `harbor reminders set <id>` | Set/update due time | `--time` |
| `harbor reminders list` | Notes with reminders | `--status active\|done\|all`, `--due-before`, paging |
| `harbor reminders complete <id>` | Mark done | `--time` (completion moment) |
| `harbor reminders clear <id>` | Remove reminder | |

---

## Tasks  (alias: `task`)

A task is a standalone to-do that syncs like a note — a title plus optional
details, due date, reminder, recurrence rule, priority (`none|low|medium|high`)
and flag.

Details: plain text shown under the title (no Markdown or HTML), line breaks
kept, up to 10,000 characters. `--details` replaces the whole text, so to add to
it, read `.task.details` from `tasks get --json` first. `--details -` reads
standard input, and refuses blank input; use `--clear-details` to remove the
text. `--json` carries it as `details`; the list table does not show it.

Times: epoch-ms, RFC3339, `YYYY-MM-DD`, or relative (`in 2h`). A bare
`YYYY-MM-DD` due is stored **date-only** (no time shown) and means that day in
the computer's time zone, the same as the web; anything else is timed. Override
with `--due-has-time=false|true`. A bare date in `--due-before` includes that
whole day. If the computer's zone is not the user's (a server or container on
UTC), set `TZ` on macOS or Linux, e.g.
`TZ=America/Los_Angeles harbor tasks create …`.

Recurrence: `daily`, `weekly`, `monthly`, `yearly`, `every:N:days|weeks|months|
years`, or an RRULE (`FREQ=WEEKLY;BYDAY=FR`).

| Command | What it does | Key flags |
|---|---|---|
| `harbor tasks list` | List tasks | `--status active\|today\|done\|all`, `--due-before`, `--note <note-id>`, paging |
| `harbor tasks get <id>` | One task | |
| `harbor tasks create` | New task | `--title` (required), `--details`, `--due`, `--due-has-time`, `--reminder`, `--recurrence`, `--priority`, `--flag`, `--position` |
| `harbor tasks update <id>` | Change a task | same fields, plus `--clear-details`, `--clear-due`, `--clear-reminder`, `--clear-recurrence` |
| `harbor tasks done <id>` | Complete it | `--time` (completion moment) |
| `harbor tasks undone <id>` | Reopen it | |
| `harbor tasks delete <id>` | Delete it | |

`--order` sort keys: `due`, `priority`, `created`, `updated`, `position`, `usn`
(prefix `-` for descending). Within `--note`: `position`, `created`, `updated`,
`due`, `usn`. Anything else is rejected.

**The note a task lives in.** In `--json`, each task carries a read-only `note`
object: `{title, is_encrypted, notebook_id, trashed}`. It is `null` for a
standalone task or a note that is gone, and missing on an older server. For an
encrypted note, `title` is ciphertext: never show it to the user. Treat the note
as encrypted when `is_encrypted` is true **or** `title` starts with `HRBC2.`. The
table's NOTE column shows the title, "Untitled", "Encrypted note", and
" (in Trash)".

**`done` on a recurring task does not close it** — the task rolls forward to its
next occurrence and stays open. The CLI says which happened.

**A task cannot be attached to a note from here.** `--note` on `list` is a
read-only filter; there is no `--note` on `create`/`update`, because a note's
body owns its tasks and a link without the matching in-note block is removed on
the note's next save.

---

## Templates  (aliases: `template`, `tpl`)

Reusable note starting points. Built-in (system) templates are read-only.

| Command | What it does | Key flags |
|---|---|---|
| `harbor templates list` | List | `--include-system` (default true), `--include-deleted`, paging |
| `harbor templates get <id>` | One template | `--include-deleted` |
| `harbor templates create` | Create | `--name` (req), `--content/--file/--stdin`, `--format`, `--notebook`, `--tags id1,id2` |
| `harbor templates update <id>` | Update (user templates only) | `--name`, content flags, `--notebook`, `--tags` |
| `harbor templates delete <id>` | Delete (user templates only) | |
| `harbor templates apply <id>` | New note from template | `--title`, `--notebook`, `--tags id1,id2` |

A template can carry a **default notebook** (`--notebook`) and a **set of tags**
(`--tags`), which a note made from it inherits. On `update`, both follow the
partial-update rule: omit the flag to preserve the stored value, pass an empty
string to clear it. The notebook must be a live, non-encrypt-by-default notebook
— a plaintext template can never be materialized into an encrypted notebook.

`--tags` on **apply REPLACES** the template's tags rather than adding to them:
omit it and the note inherits the template's (stale ids are skipped for you),
pass a list and the note gets exactly that list, pass an empty string for none.
A sent list is validated strictly, so never echo a template's stored `tag_ids`
back without first filtering them against `harbor tags list` — one deleted tag
fails the whole apply.

`{{date}}`-style variables in a template are expanded **server-side at apply
time**, so `harbor templates apply` returns a note that is already filled in.
The CLI does no expansion of its own. Full token list: `docs/template-variables.md`
in `app.harbor.my`.

`harbor templates get` prints the default notebook and tags as **ids**; `--json`
carries `notebook_id` and `tag_ids` verbatim. Apply's response also carries a
`notice` — server-owned wording, printed verbatim — which says the template's
notebook was gone or encrypted so the note was filed in your default instead.

A notebook you name with `--notebook` on apply is **rejected** when it is
encrypt-by-default. A notebook the **template** remembers is **tolerated**: if it
has been deleted or turned encrypt-by-default since, the note is filed in your
default notebook and the `notice` says so. Reject what the caller just chose,
tolerate what a stored record remembers.

---

## Shortcuts  (aliases: `shortcut`, `sc`)

Ordered sidebar pointers to a record or a saved search.

| Command | What it does | Key flags |
|---|---|---|
| `harbor shortcuts list` | List (by position) | `--include-deleted`, paging |
| `harbor shortcuts get <id>` | One shortcut | `--include-deleted` |
| `harbor shortcuts create` | Create | `--type note\|notebook\|tag\|search` (req), `--target-id` *or* `--query`, `--label`, `--position` |
| `harbor shortcuts update <id>` | Update | `--label`, `--position`, `--target-id` *or* `--query` |
| `harbor shortcuts delete <id>` | Tombstone | |
| `harbor shortcuts reorder` | Renumber the whole list | `--order id1,id2,…` (every live id once) |

`--type note|notebook|tag` requires `--target-id`; `--type search` requires
`--query`.

---

## Sharing

Public, read-only links. **Confirm before publishing.** Encrypted notes can't be
shared.

| Command | What it does | Key flags |
|---|---|---|
| `harbor share publish <id>` | Publish (idempotent) → public URL | `--slug` |
| `harbor share unpublish <id>` | Revoke (idempotent) | |
| `harbor share open <token>` | Render a shared note (no login) | |

JSON: `harbor share publish <id> --json \| jq -r '.data.public_url'`.

---

## History  (alias: `hist`)

Forward-only version snapshots; revert restores a past version as a new one.

| Command | What it does | Key flags |
|---|---|---|
| `harbor history list <note-id>` | Snapshots (newest first) | paging |
| `harbor history show <note-id> <ver-id>` | Full snapshot incl. content | `--format markdown\|html` |
| `harbor history revert <note-id> <ver-id>` | Restore as new current version | |

---

## Trash  (aliases: `recycle`, `bin`)

Recoverable recycle bin.

| Command | What it does | Key flags |
|---|---|---|
| `harbor trash list` | Notes in the bin | paging |
| `harbor trash restore <id>` | Restore to live | |
| `harbor trash expunge <id>` | Permanently delete one | |
| `harbor trash empty` | Permanently delete ALL. Over 200 notes, it waits for the server job to finish; `--json` then adds the finished `job` beside `expunged` | `--yes` (required non-interactively) |

---

## Files / attachments  (alias: `file`)

Content-addressed (sha256) blobs.

| Command | What it does | Key flags |
|---|---|---|
| `harbor files upload <path>` | Upload straight to storage (MIME detected from the file) | `--mime`, `--filename`, `--encrypted` |
| `harbor files list` | List with linked notes | `--mime`, `--note-id`, `--ocr-status`, `--encrypted`, `--updated-since`, paging |
| `harbor files get <hash>` | Presigned URL + metadata (no bytes) | |
| `harbor files check` | Does a blob exist? | `--hash` (+`--size`) or `--file` (hash computed locally) |
| `harbor files download <hash>` | Download bytes | `--output` (`-` = stdout), `--raw`, `--ciphertext` |
| `harbor files download --note <id>` | Save every file linked to a note | `--output-dir` (default `.`, created if missing), `--raw` |
| `harbor files rename <hash> <new-name>` | Rename a file (one name for the whole account, shown in every note that holds it) | |

**Size limits.** The server sets the largest file it takes, and encrypted files
have their own, smaller limit. A file over its limit is refused before anything
is sent (`file_too_large`). A big upload has no time limit; one that moves no
data for 60 seconds fails with the network exit code (3), so it can be run again.

**Encrypted attachments.** `files upload --encrypted` seals the bytes on this
machine (HRBC2 binary envelope, master key) before uploading — it needs
`HARBOR_PASSPHRASE` and refuses rather than uploading in the clear. `files
download` detects an encrypted blob and decrypts it automatically when the
passphrase is set; without it the download is refused, and `--ciphertext` writes
the raw envelope instead (under the file's hash unless `--output` names it). Filename and MIME stay plaintext on the record; the
stored size is 33 bytes larger than the original, and `files check --file` can
never match an encrypted upload because the content hash covers the ciphertext.

**Saved names.** Without `--output`, a download is saved under the file's stored
name, with only what a filesystem cannot hold changed (`/ \ : < > " | ? * # %` →
`_`) and the type's extension added when it has none. Nothing is overwritten: a
taken name becomes `name (2).ext`. `--note` saves each linked file once, prints
`saved  <path>` / `skipped  <name>: <reason>` lines and `<k> of <n> attachments
saved`, and exits 1 if any file was skipped (an encrypted file with no
`HARBOR_PASSPHRASE` is skipped, never written as ciphertext). `--json` prints
`{note_id, output_dir, total, saved[], skipped[]}`.

**Renaming.** `files rename` cannot change the extension. Give the new name with
or without it: `harbor files rename "$HASH" "Scan 2015-01-06"` on a PDF stores
`Scan 2015-01-06.pdf`, and so does `... "Scan 2015-01-06.pdf"`. A name that does
not end with the file's extension gets it added, so `report.docx` on a PDF
becomes `report.docx.pdf`. `<hash>` is the full 64-character hash from
`files list --json`. The name (without the extension) can be 1–200 characters
and cannot hold `/`, `\` or control characters. Encrypted files rename the same
way.

---

## Sync  (raw USN engine — JSON-first; advanced)

| Command | What it does | Key flags |
|---|---|---|
| `harbor sync pull` | Pull changes since a cursor | `--after-usn`, `--all`, `--limit`, `--device-id`, `--scope-id` |
| `harbor sync push` | Push change envelopes | `--file <json\|->`, `--device-id`, `--scope-id` |
| `harbor sync devices` | List devices + GC floor | |
| `harbor sync register-device` | Register/refresh a device | `--device-id`, `--name`, `--platform` |
| `harbor sync remove-device <id>` | Deregister | |
| `harbor sync ack` | Advance a device cursor | `--device-id`, `--acked-usn` |

Most note tasks never need `sync` — use the high-level commands.

---

## Encryption  (end-to-end)

Client-side, zero-knowledge note encryption. Set `HARBOR_PASSPHRASE` and the CLI
**decrypts notes on read automatically** and **encrypts on write** in a
`default_encrypt` notebook (or with `--encrypt`). The server only ever stores
ciphertext.

```bash
export HARBOR_PASSPHRASE=$(op read "op://Vault/Harbor/passphrase")   # 1Password
```

| Command | What it does |
|---|---|
| `harbor crypto setup` | One-time: generate the keystore (master key wrapped by your passphrase). **Lost passphrase = unrecoverable.** Uses `HARBOR_PASSPHRASE` or prompts. |
| `harbor crypto status` | Show whether a keystore exists, the passphrase is set, and it unlocks (no secrets printed). |
| `harbor crypto sync` | Re-fetch + cache the keystore (e.g. after a rotation on another device). |
| `harbor crypto rotate` | Change the passphrase (re-wraps the master key; no note re-encrypted). New passphrase via `HARBOR_NEW_PASSPHRASE` or prompt. |

Write flags on `harbor notes create`: `--encrypt` (force, needs the passphrase),
`--plaintext` (force off). Notes:

- **Creating in a `default_encrypt` notebook requires `HARBOR_PASSPHRASE`.** Without
  it the create **fails and writes nothing**, rather than quietly landing a plaintext
  note there. `--plaintext` is the sanctioned way to create an unencrypted note
  there anyway. The account **default** notebook can never carry the flag, so a
  note created with no `--notebook` is never affected by this.
- Decryption is automatic on `notes get/list`, `trash list`, `reminders list`.
  A wrong/absent passphrase shows ciphertext (`[encrypted]`), never an error.
- `notes update` re-seals an already-encrypted note; it refuses to write plaintext
  into one without `HARBOR_PASSPHRASE`. `notes append` is unsupported on encrypted
  notes; encrypted notes can't be searched, shared, or exported.
- **`notes update --notebook <default_encrypt notebook>` seals the note as part of
  the move**, in one write, so it is never sitting there readable. It needs
  `HARBOR_PASSPHRASE` or the move is refused with nothing written. Sealing
  **hard-deletes every earlier version** of the note server-side, so the move asks
  for confirmation when the note has any — which means `--json` and other
  non-interactive runs are refused unless you pass `--yes`. A note whose only
  stored version is its current contents loses nothing and moves silently.
  Moving a note back OUT does not decrypt it; encryption is per-note.
- Interop format (HRBK1 keystore + HRBC2 envelope) is documented in `crypto/README.md`.

---

## Settings  (aliases: `prefs`, `preferences`)

Account preferences (NOT synced; last-write-wins). `set` is a partial update. The
first `set` on an account whose timezone is still UTC also sends this computer's
timezone (a line on stderr says so); pass `--timezone` to choose another, or
`--timezone UTC` to keep UTC.

| Command | What it does |
|---|---|
| `harbor settings get` | Effective settings (plain `harbor settings` does the same) |
| `harbor settings set` | Update (only flags you pass) |

`set` flags: `--theme system\|light\|dark`, `--default-notebook <id>` /
`--clear-default-notebook`, `--default-sort`, `--locale`, `--timezone`,
`--email-product-news`, `--email-reminders`, `--push-reminders`,
`--editor-font-size`, `--editor-font-family sans\|serif\|mono`,
`--editor-line-length narrow\|medium\|wide\|full` (how wide the text in a note can
get; default `full`, no limit; phones ignore it), `--editor-line-spacing
compact\|normal\|relaxed\|double` (default `normal`), `--editor-paragraph-spacing
none\|small\|medium\|large` (extra space after each paragraph; default `none`),
`--editor-bottom-space none\|small\|medium\|large` (room under a note's last line;
default `small`) — these four change only how notes look in the account's own
apps, never the notes, shared pages or exports (printing from an app follows the
line and paragraph spacing, not the other two),
`--editor-autosave`, `--editor-spellcheck`, `--editor-show-word-count`,
`--editor-show-list-guides`, `--editor-show-line-breaks` (the "Show line breaks"
setting, off by default: the note editor in the apps marks where a line ends
without starting a new paragraph; only on screen, never in print, PDFs or the
note itself), `--editor-hide-checked` (hide ticked checklist
items in the note editor; they stay in the note, and `notes get` and exports
still return them), `--editor-inline-tags` (the "Tag with #" setting, on by
default: typing `#` in a note in the apps opens the tag list and a closing `#`
makes a tag; `=false` turns both off, and existing tags stay),
`--editor-slash-anywhere` (the "Slash menu anywhere" setting, off by default:
`=true` lets a `/` typed after a space open the insert menu anywhere in a line
in the apps, not only on an empty line; `=false` turns it back off),
`--checked-color default\|grey` (the color of a ticked checklist box in your own
notes: `default` is Harbor's accent color; print, exports and shared pages always
use the default), `--note-date
updated\|created` (which date notes show in the apps: `updated`, the default, or
`created`; the CLI's own date columns do not change), `--week-start
auto\|sunday\|monday` (the first day of the week in the apps' calendars; `auto`,
the default, picks the day from the account's timezone — `settings get` shows it
as `Automatic (Monday)`; due dates, reminders and search do not change),
`--paper-size
auto\|letter\|legal\|a3\|a4\|a5\|b5` (the page size of every PDF Harbor makes;
`auto`, the default, is Letter or A4 from the account's timezone — `settings get`
shows it as `Automatic (A4)`; printing is not affected),
`--offline-icons-on-shortcuts-and-stacks` (adds the offline icon to Shortcuts
and folded stacks in the apps' sidebars; off by default). Turn a switch off with
`=false` (e.g. `--editor-show-list-guides=false`).

---

## Profile

| Command | What it does | Key flags |
|---|---|---|
| `harbor profile get` | Show profile | |
| `harbor profile update` | Update | `--name`, `--locale`, `--timezone`, `--email` (staged; needs password) |
| `harbor profile change-password` | Change password (interactive) | |
| `harbor profile confirm-email` | Confirm a staged email change | `--token` |
| `harbor profile set-avatar` | Avatar from an uploaded image | `--hash` |
| `harbor profile remove-avatar` | Remove avatar | |
| `harbor profile inbound-email show` | Show the email-to-note address, the task address (`Tasks`, while on) + on/off | |
| `harbor profile inbound-email reset` | Rotate both (old addresses die at once); prints the new ones | `--yes` (required in `--json`/non-interactive) |
| `harbor profile inbound-email enable` | Start accepting mail | |
| `harbor profile inbound-email disable` | Stop accepting mail (address kept) | |

**Email to notes.** Every account has a private address (`harbor profile get` shows
it as `Inbound email`). Mail forwarded there becomes a note: subject → title,
body → note, attachments → attachments. `@Notebook` files it in that notebook
(unknown name → default notebook); `#tag` applies existing tags (unknown tags are
ignored, never created). Both tokens work anywhere in the subject or body. The
address is a bearer secret — anyone holding it can create notes in the account,
and revoking a token does not revoke it — so never echo it into logs or shared
output; `reset` is the revocation path.

**Email to tasks.** Mail to the task address (`inbound_task_email_address` in
`--json`: the same address with `+task` before the `@`) becomes a task instead:
subject → title, body → details, attachments not kept. The first `!today`,
`!tomorrow`, weekday (`!friday` / `!fri`) or `!YYYY-MM-DD` in the subject, then the
body, sets the due date. It shares the address's switch, reset and secrecy. Use it
as printed; an older server sends none, and then no `Tasks` row shows.

---

## Sessions

| Command | What it does |
|---|---|
| `harbor sessions list` | Active sessions (marks current) |
| `harbor sessions revoke <family-id>` | Revoke one |
| `harbor sessions revoke-others` | Revoke all but current |
| `harbor sessions revoke-all` | Revoke all (incl. current) |

---

## Account  (destructive — confirm)

| Command | What it does | Key flags |
|---|---|---|
| `harbor account export` | Start an export job | `--format enex\|html\|markdown\|pdf`, `--notebook <id>` (`pdf` needs it), `--page-break new_page\|continuous` (`pdf` only), `--paper-size letter\|legal\|a3\|a4\|a5\|b5` (`pdf` only), `--wait`, `--download <path>` |
| `harbor account exports` | Show the current export per format | |
| `harbor account export-status <id>` | Poll / download the finished file | `--download <path>`, `--wait` |
| `harbor account export-delete <id>` | Delete an export, freeing its slot | `--yes` |
| `harbor account clear` | **Empty** the account, keeping it | `--confirm "CLEAR MY ACCOUNT"`, `--yes`, `--no-wait` |
| `harbor account clear-status` | The account's current or last clear | |
| `harbor account delete` | Schedule deletion (grace period) | `--confirm "DELETE MY ACCOUNT"`, `--yes` |
| `harbor account cancel-delete` | Cancel within grace window | |

**Clear is not delete.** `clear` destroys every note, notebook, tag, task and
file **immediately** and keeps the account, the login, the sessions and the plan
— you end up signed in to an empty account with a fresh default notebook, and
there is nothing to cancel. `delete` is the opposite: a grace window, other
sessions revoked, nothing destroyed until it elapses, and `cancel-delete` until
then. Each takes a confirmation phrase the other does not satisfy, matched byte
for byte, plus the current password. Non-interactive and `--json` runs need both
`--confirm "<phrase>"` and `--yes`; the password reads from piped stdin. An
export still on the server is a copy of the notes, so a clear destroys it too.

The server answers as soon as the job is **queued**, not when it is done, so
`clear` waits for it and reports only when it has finished (`--no-wait` to be
handed the job instead). A clear also destroys the server-side encryption
keystore, and the CLI drops its cached copy to match.

**Exports.** You hold one export per format — one ENEX, one HTML, one Markdown,
one PDF — and scoping to a notebook does not create a slot of its own. Starting a second of the same format while
one is ready is refused; delete it or wait for it to expire (72 hours). So a
ready PDF of one notebook blocks a PDF of another until then. Exports
run one at a time server-wide, so a new job may sit `queued` (waiting its turn)
before it starts; progress is counted in **notes**. Lost the job id? `harbor
account exports` reads it back off the server — export state lives there, not in
your shell. One-shot: `harbor account export --wait --download ~/Downloads`.

`--format markdown` gives one `.md` per note in folders matching the notebooks,
attachments alongside — the shape Obsidian, Bear and iA Writer read, and the one
Harbor can import back. Every format skips encrypted notes (the server holds
only ciphertext) and reports the count.

`--format pdf` is **one PDF of one notebook**, and needs `--notebook` — the CLI
refuses it without one before sending anything. Notes go oldest first, the PDF
has an outline (bookmarks) of note titles, and attached PDFs come at the end.
`--page-break new_page` (the default) starts every note on a new page;
`continuous` runs each note on after the one before it. `--download` saves the
`.pdf` as it is (named after the notebook), not a ZIP.

**Paper size.** Every PDF command (`account export --format pdf`, `export pdf`,
`notes export --format pdf`) takes `--paper-size letter|legal|a3|a4|a5|b5` for
that one PDF. Leave it off and the server uses the saved setting (`harbor
settings set --paper-size`), which starts as Automatic: Letter or A4 from the
account's timezone. `auto` is a `settings set` value only; a PDF command refuses
it. A notebook PDF without `--paper-size` reads the setting when the job runs.

```bash
harbor account export --format pdf --notebook "$NB_ID" --download .
harbor account export --format pdf --notebook "$NB_ID" --page-break continuous --wait
harbor account export --format pdf --notebook "$NB_ID" --paper-size a4 --download .
```

**One note to a file** is `harbor notes export <id>`, a different command from
the account job: it returns the file directly rather than queueing anything. It
offers the same four formats as the apps' note menu.

```bash
harbor notes export "$NOTE_ID"                    # Markdown, server's filename, here
harbor notes export "$NOTE_ID" --format pdf       # e.g. Welcome-to-Harbor.pdf
harbor notes export "$NOTE_ID" --format pdf --paper-size a4
harbor notes export "$NOTE_ID" --format html      # one self-contained page
harbor notes export "$NOTE_ID" --format enex      # Evernote, with attachments
harbor notes export "$NOTE_ID" --output note.md   # a name of your own
harbor notes export "$NOTE_ID" --zip              # Markdown, always the archive
harbor notes export "$NOTE_ID" --output -         # stream to stdout
```

- **Names come from the server.** With no `--output` (or a directory) the file
  takes the server's name: the title with spaces, accents and emoji kept for
  Markdown, HTML and ENEX (`Welcome to Harbor 👋.html`), and an ASCII-only,
  dash-separated title for PDF. If the server sends no name, the file is
  `note.md` (or `note.zip` when the Markdown download is a ZIP) / `note.pdf` /
  `note.html` / `note.enex`.
- **Markdown** returns `text/markdown` for a note with no attachments and
  `application/zip` (the `.md` plus `files/`) for one with them, so let the
  server name it rather than choosing an extension yourself. `--zip` forces the
  archive and works only with Markdown.
- **PDF** combines embedded PDF attachments into it. Any it could not combine
  are reported on stderr as a warning; the file is still written.
- **HTML** inlines the stylesheet and every attachment, so it opens offline.
  Over 100 MiB the server refuses with "The exported file is too large."
- **Encrypted notes can't be exported**, in any format — the server holds only
  ciphertext. The command fails with a non-zero exit and writes no file; with
  `--json` the error's code is `encrypted_not_exportable`.
- Rendering happens server-side, so this needs a network connection.

**This is an export, not a read:** the file carries YAML front matter and the
title as a heading, so writing it back with `notes update` would put all of that
into the note — use `notes get --format markdown` for that.

---

## Import / Export (Evernote ENEX, PDF)

| Command | What it does | Key flags |
|---|---|---|
| `harbor import enex <file.enex>` | Import an Evernote export (uploads straight to storage in chunks, then waits for the import) | `--notebook`, `--filename`, `--no-wait`, `--poll-interval`, `--timeout`, `--notify-email` |
| `harbor import status <job-id>` | Poll an import job | |
| `harbor import abort <job-id>` | Cancel an import still awaiting its bytes | |
| `harbor export enex` | Export notes to `.enex` | `--notebook` *or* `--notes id1,id2`, `--include-resources`, `--output` (`-`=stdout) |
| `harbor export pdf` | Several notes as **one PDF** (up to 50) | `--notes id1,id2` (required, printed in this order), `--page-break new_page\|continuous` (default `new_page`), `--paper-size letter\|legal\|a3\|a4\|a5\|b5` (default: the saved setting), `--output`/`-o` (a file, a directory, or `-`=stdout; default: the server's name, here) |

A completion email is sent only when you are not waiting for the result:
`--no-wait` asks for one, the default waiting mode does not, and
`--notify-email=true|false` overrides either way.

A failed chunk or a Ctrl-C aborts the upload automatically. If that automatic
abort itself fails, the CLI says so — as a stderr warning naming the exact
`harbor import abort` invocation, or under `--json` as `details.recover` on the
error, alongside `details.job_id`. The error still carries why the UPLOAD failed
and still exits `3` for a dropped connection. Until the abort runs the job holds
its staged bytes, though the server reclaims orphans on its own eventually.

`--notebook` here is **deprecated** — use `harbor account export --format enex
--notebook <id>`, which runs a real export job (progress, email, retention,
delete) and streams instead of building the document in memory. Not a drop-in:
the job path writes a ZIP and, being the GDPR archive, includes notes in the
trash that this command leaves out. `--notes` is **not** deprecated and stays
here — a note selection has no successor.

**`harbor export pdf`** answers at once with one PDF of up to 50 notes, in the
order of `--notes`, with an outline of note titles. The file is named by the
server (`Notes (3).pdf`). Encrypted notes are left out and the count goes to
stderr, as does a count of attached PDFs that could not be combined; if every
note is encrypted it fails and writes no file. More than 50 notes is refused —
for a whole notebook use `harbor account export --format pdf --notebook <id>`.
A `429 export_busy` ("Busy, try again in a moment.") means the server is
already building as many of these as it allows at once; run it again shortly.

```bash
harbor export pdf --notes "$A,$B,$C"                          # Notes (3).pdf, here
harbor export pdf --notes "$A,$B" --page-break continuous -o trip.pdf
harbor export pdf --notes "$A,$B" --paper-size a4
```

---

## Plans & limits (read-only — the CLI never takes payment)

| Command | What it does | Key flags |
|---|---|---|
| `harbor usage` | Used vs limit for every capped resource (notes, notebooks, tags, files, tasks); `∞` = unlimited. Also reports the read-only state | |
| `harbor plan` | The current plan: source (`free`/`stripe`/`apple`/`google`/`comp`), status, renewal, who owns billing | |
| `harbor plan list` | Plans offerable to this account, with prices and caps | `--limit`, `--offset`, `--order` |

**Hitting a cap.** A create past a plan limit fails with `403
plan_limit_reached` and **exit code 4**, and the CLI prints which resource, the
used/limit numbers, and an upgrade URL. Two gates share that code: a per-resource
cap (`details.gate = plan_limit`, blocks only that resource) and the
whole-account read-only freeze (`details.gate = account_read_only`, blocks every
create and edit; deletes and exports still work). Retrying never helps — free up
room or upgrade in the web app. Check `harbor usage --json` before a bulk import
to avoid failing halfway.

**How a slot is actually freed** differs per resource — do not assume "delete it":

| Resource | What frees a slot |
|---|---|
| notebooks, tags, tasks | `harbor <domain> delete <id>` — immediate |
| notes | Trashing does **not** free it. `harbor notes delete <id> --permanent`, or trash then `harbor trash empty` |
| files | **There is no `harbor files delete`.** A blob is released only when the notes holding it are **expunged** (and no other live-or-trashed note references it). An upload never attached to a note has no user-reachable delete at all |

---

## System / operational (public probes, no login)

| Command | What it does | Key flags |
|---|---|---|
| `harbor status` | Health: liveness + readiness + version | (exits non-zero if not ready) |
| `harbor api-version` | Server build version/commit | |
| `harbor openapi` | Fetch the OpenAPI 3.0 spec | `-o, --output` |

---

## Skill (this skill's installer)

| Command | What it does | Key flags |
|---|---|---|
| `harbor skill install` | Install/update this skill into your agent | `--agent claude\|codex\|cursor`, `--dir`, `--project`, `--force` |
| `harbor skill show [file]` | Print a bundled skill file (default `SKILL.md`) | |
| `harbor skill path` | Print the install path | `--agent`, `--dir`, `--project` |

`--agent` installs in each tool's native form: Claude Code → a
`~/.claude/skills/harbor/` skill directory; Codex → a managed block in
`~/.codex/AGENTS.md`; Cursor → a `.cursor/rules/harbor.mdc` rule file. `install`
backs up any existing copy first, so a CLI upgrade can refresh the skill without
clobbering user edits.
