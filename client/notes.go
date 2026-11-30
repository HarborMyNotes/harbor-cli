// Copyright 2026 Cloudmanic Labs, LLC. All rights reserved.
// Date: 2026-06-22

package client

import (
	"net/http"
	"net/url"
)

// ListNotes returns the user's notes (collection envelope). Accepts limit,
// offset, order, notebook_id, tag, updated_since, deleted, and fields params.
func (c *Client) ListNotes(params map[string]string) ([]byte, error) {
	return c.doGet("/notes", params)
}

// ListNotesQuery is ListNotes with a caller-built query, for the metadata
// filters: meta_has repeats and meta.KEY may carry an empty value, and the map
// form can express neither.
func (c *Client) ListNotesQuery(q url.Values) ([]byte, error) {
	return c.doGetQuery("/notes", q)
}

// GetNote fetches one note. params may include deleted=true and
// format=markdown.
func (c *Client) GetNote(id string, params map[string]string) ([]byte, error) {
	return c.doGet("/notes/"+id, params)
}

// CreateNote creates a note and returns the {note, usn} mutation envelope.
func (c *Client) CreateNote(body map[string]any) ([]byte, error) {
	return c.doPost("/notes", body)
}

// UpdateNote applies a partial update and returns {note, usn}.
func (c *Client) UpdateNote(id string, body map[string]any) ([]byte, error) {
	return c.doPatch("/notes/"+id, body)
}

// SetNotePinned pins a note to the top of its lists (pinned true) or unpins it,
// and returns {note, usn}. The PATCH carries only "pinned", so the server treats
// it as a setting: updated_at stays put and no history version is made.
func (c *Client) SetNotePinned(id string, pinned bool) ([]byte, error) {
	return c.doPatch("/notes/"+id, map[string]any{"pinned": pinned})
}

// ConvertNoteToEncrypted turns an existing plaintext note into an encrypted one:
// the same PATCH as UpdateNote, carrying `is_encrypted: true` plus the HRBC2
// envelopes for title and content. It is a method of its own rather than a call
// to UpdateNote because the two say different things about the note — an update
// changes what a note holds, this changes how it is STORED — and a reader
// auditing where the CLI flips a note's encryption should find one name, not a
// map[string]any three call frames away.
//
// IT DESTROYS DATA. The server hard-deletes every note_history snapshot that
// disagrees with the note's new is_encrypted state, so this call discards the
// note's entire version history — not a tombstone, and note_history does not
// sync, so nothing is recoverable from another device. Callers must confirm
// first, and both of them do: notesEncryptConfirmation in cmd/notes_convert.go
// for `notes encrypt`, and sealedMoveConfirmation in cmd/notes_move.go for a
// move into a notebook that encrypts by default.
func (c *Client) ConvertNoteToEncrypted(id string, body map[string]any) ([]byte, error) {
	return c.doPatch("/notes/"+id, body)
}

// ConvertNoteToPlaintext writes a decrypted note back to the server in the clear:
// `is_encrypted: false` with the opened title and content.
//
// It is separate from UpdateNote for a stronger reason than its sibling above.
// This is the one note write that CANNOT be taken back — not because the note is
// destroyed (re-encrypting it is one command away), but because the plaintext
// reaches the server, where it is indexed for search and snapshotted into the
// note's version history. Re-encrypting the note afterwards does not unsend it.
// So it is named on its own, and cmd/confirm_test.go's irreversibleClientCalls
// registry lists it: any command whose RunE issues this call must consult a
// confirmation first, and the test fails if one ever does not.
func (c *Client) ConvertNoteToPlaintext(id string, body map[string]any) ([]byte, error) {
	return c.doPatch("/notes/"+id, body)
}

// AppendNote appends a fragment to the end of a note's body and returns
// {note, usn}. Encrypted notes are rejected by the server.
func (c *Client) AppendNote(id string, body map[string]any) ([]byte, error) {
	return c.doPost("/notes/"+id+"/append", body)
}

// DeleteNote trashes a note (recoverable) by default, or expunges it directly
// when permanent is true.
func (c *Client) DeleteNote(id string, permanent bool) ([]byte, error) {
	params := map[string]string{}
	if permanent {
		params["permanent"] = "true"
	}
	return c.doDelete("/notes/"+id, params)
}

// ExportNoteMarkdown streams one note as a Markdown export.
//
// TWO CONTENT TYPES COME BACK FROM THE ONE ENDPOINT, by design: text/markdown
// for a note with no attachments, application/zip for one that has them (the
// .md plus a files/ directory). zip forces the archive form for a caller that
// would rather handle one shape than two. So it returns the live *http.Response
// — the caller MUST close the body, and must take the filename from
// Content-Disposition rather than inferring an extension from the request.
//
// The Markdown itself is rendered on the SERVER. There is deliberately no
// client-side HTML-to-Markdown converter anywhere in Harbor: a second renderer
// is a second set of answers about the same note, and the clients would drift
// apart within a year. The cost is that this needs a network connection even
// where a note is already held locally.
//
// An encrypted note is refused with encrypted_not_exportable. The server holds
// only ciphertext for it and cannot render what it cannot read.
func (c *Client) ExportNoteMarkdown(id string, zip bool) (*http.Response, error) {
	params := map[string]string{}
	if zip {
		params["zip"] = "1"
	}
	return c.doGetRaw("/notes/"+id+"/export.md", params)
}

// ExportNotePDF streams one note rendered to a PDF on the server, with any
// embedded PDF attachments combined into it. It returns the live *http.Response
// — the caller MUST close the body — because two things ride in headers the
// caller needs: the file name (Content-Disposition) and how many attachments
// could not be combined (X-Skipped-Attachments). An encrypted note is refused
// with encrypted_not_exportable.
//
// paperSize ("letter", "a4", …) picks the page size for this PDF only. An empty
// one is left off, so the server uses the account's paper size setting.
func (c *Client) ExportNotePDF(id, paperSize string) (*http.Response, error) {
	var params map[string]string
	if paperSize != "" {
		params = map[string]string{"paper_size": paperSize}
	}
	return c.doGetRaw("/notes/"+id+"/export.pdf", params)
}

// ExportNoteHTML streams one note as a single self-contained HTML page: the
// stylesheet and every attachment are inlined, so it opens with no network. It
// returns the live *http.Response (the caller MUST close the body and take the
// file name from Content-Disposition). An encrypted note is refused with
// encrypted_not_exportable, and a page over the size cap with export_too_large.
func (c *Client) ExportNoteHTML(id string) (*http.Response, error) {
	return c.doGetRaw("/notes/"+id+"/export.html", nil)
}
