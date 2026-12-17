package ledger

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxNoteLength is the longest note, in characters, that a transaction can hold.
const MaxNoteLength = 500

type NoteEdit struct {
	Account string `json:"account"`
	ID      string `json:"id"`
	Note    string `json:"note"`
}

// SetNote saves a note on a posted transaction. An empty note removes it.
// Pending rows are replaced on every sync, so a note on one would be lost.
func SetNote(ctx context.Context, q DBTX, e NoteEdit) error {
	note := strings.TrimSpace(strings.ReplaceAll(e.Note, "\r\n", "\n"))
	if e.Account == "" || e.ID == "" {
		return &ValidationError{Message: "Choose a transaction."}
	}
	if utf8.RuneCountInString(note) > MaxNoteLength || strings.IndexFunc(note, func(r rune) bool { return r != '\n' && unicode.IsControl(r) }) >= 0 {
		return &ValidationError{Message: "Use a note of 500 characters or fewer."}
	}
	if note == "" {
		_, err := q.ExecContext(ctx, "DELETE FROM transaction_notes WHERE account_key=? AND id=?", e.Account, e.ID)
		return err
	}
	res, err := q.ExecContext(ctx, "INSERT OR REPLACE INTO transaction_notes SELECT account_key,id,? FROM transactions WHERE account_key=? AND id=? AND pending=0", note, e.Account, e.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &ValidationError{Message: "You can add a note once the transaction posts."}
	}
	return nil
}
