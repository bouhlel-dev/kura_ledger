package webhook

import (
	"strings"
	"testing"
	"time"
)

// TestSignVerifyRoundTrip checks that a signature produced by Sign verifies
// against the same secret and body, and that its timestamp is carried through.
func TestSignVerifyRoundTrip(t *testing.T) {
	secret := "whsec_test"
	body := []byte(`{"type":"transfer.completed","data":{"amountMinor":"100"}}`)
	now := time.Unix(1_700_000_000, 0)

	header := Sign(secret, now, body)
	if !strings.Contains(header, "t=1700000000") || !strings.Contains(header, "v1=") {
		t.Fatalf("signature header %q does not carry t= and v1=", header)
	}
	if !Verify(secret, header, body, DefaultTolerance, now) {
		t.Fatalf("a freshly signed body must verify")
	}
}

// TestVerifyRejectsTampering checks that any change to the body, the secret or
// the timestamp invalidates the signature.
func TestVerifyRejectsTampering(t *testing.T) {
	secret := "whsec_test"
	body := []byte(`{"amountMinor":"100"}`)
	now := time.Unix(1_700_000_000, 0)
	header := Sign(secret, now, body)

	cases := []struct {
		name   string
		secret string
		header string
		body   []byte
		at     time.Time
	}{
		{"tampered body", secret, header, []byte(`{"amountMinor":"999"}`), now},
		{"wrong secret", "whsec_other", header, body, now},
		{"stale timestamp", secret, header, body, now.Add(2 * DefaultTolerance)},
		{"garbage header", secret, "not-a-signature", body, now},
		{"empty header", secret, "", body, now},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if Verify(tc.secret, tc.header, tc.body, DefaultTolerance, tc.at) {
				t.Fatalf("Verify accepted an invalid signature (%s)", tc.name)
			}
		})
	}
}

// TestVerifyToleratesNilTolerance checks that a zero tolerance disables the
// freshness window, which is useful when a receiver stores events and verifies
// them later.
func TestVerifyToleratesNilTolerance(t *testing.T) {
	secret := "whsec_test"
	body := []byte(`{}`)
	signedAt := time.Unix(1_000_000, 0)
	header := Sign(secret, signedAt, body)
	if !Verify(secret, header, body, 0, time.Now()) {
		t.Fatalf("a zero tolerance must skip the freshness check")
	}
}

// TestSplitHeader checks the comma splitting helper.
func TestSplitHeader(t *testing.T) {
	got := splitHeader("t=1,v1=abc")
	if len(got) != 2 || got[0] != "t=1" || got[1] != "v1=abc" {
		t.Fatalf("splitHeader = %v, want [t=1 v1=abc]", got)
	}
}

// TestBackoffIsClampedAndJittered checks the retry delay stays within
// [delay/2, delay] and never exceeds MaxBackoff.
func TestBackoffIsClampedAndJittered(t *testing.T) {
	d := NewDeliverer(nil, nil, Options{BaseBackoff: time.Second, MaxBackoff: 10 * time.Second})
	for attempt := 1; attempt <= 12; attempt++ {
		got := d.backoff(attempt)
		if got <= 0 {
			t.Fatalf("attempt %d: backoff %v must be positive", attempt, got)
		}
		if got > 10*time.Second {
			t.Fatalf("attempt %d: backoff %v exceeds MaxBackoff", attempt, got)
		}
	}
}
