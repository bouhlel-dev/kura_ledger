package service

import "testing"

// TestParseSettlement covers the external settlement file format, which is
// validated when a reconciliation starts so a malformed file fails the request
// rather than the worker.
func TestParseSettlement(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		rows, err := parseSettlement("transfer_id,amount_minor,currency\ntr-1,1500,usd\ntr-2,20,JPY\n")
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		if len(rows) != 2 {
			t.Fatalf("got %d rows, want 2", len(rows))
		}
		if rows[0].TransferID != "tr-1" || rows[0].AmountMinor != 1500 || rows[0].Currency != "USD" {
			t.Fatalf("row 0 = %+v", rows[0])
		}
	})

	t.Run("missing header", func(t *testing.T) {
		if _, err := parseSettlement("tr-1,1500,USD\n"); err == nil {
			t.Fatal("expected an error for a missing header row")
		}
	})

	t.Run("non-integer amount", func(t *testing.T) {
		if _, err := parseSettlement("transfer_id,amount_minor,currency\ntr-1,abc,USD\n"); err == nil {
			t.Fatal("expected an error for a non-integer amount")
		}
	})

	t.Run("empty", func(t *testing.T) {
		if _, err := parseSettlement(""); err == nil {
			t.Fatal("expected an error for an empty file")
		}
	})
}
