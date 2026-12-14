package domain

import (
	"strings"
	"testing"
	"time"
)

func TestValidateUserStatusAndEffectiveProjection(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	future := now.Add(2 * time.Hour).Format(time.RFC3339)

	// Valid emoji + text + dnd + future expiry.
	st, err := ValidateUserStatus("💻", "专注架构设计", "dnd", future, now)
	if err != nil {
		t.Fatalf("expected valid status, got %v", err)
	}
	if st.Emoji != "💻" || st.Text != "专注架构设计" || st.Availability != AvailabilityDND || st.ExpiresAt == nil {
		t.Fatalf("unexpected status: %+v", st)
	}

	// Effective before expiry -> non-nil; at/after expiry -> nil!
	if eff := EffectiveUserStatus(st.Emoji, st.Text, st.Availability, st.ExpiresAt, now.Add(time.Hour)); eff == nil || eff.Availability != AvailabilityDND {
		t.Fatalf("expected active status before expiry, got %+v", eff)
	}
	if eff := EffectiveUserStatus(st.Emoji, st.Text, st.Availability, st.ExpiresAt, now.Add(2*time.Hour)); eff != nil {
		t.Fatalf("expected expired status to project as nil, got %+v", eff)
	}

	// Clearing all fields drops expiry and projects nil.
	cleared, err := ValidateUserStatus("", "", "auto", future, now)
	if err != nil {
		t.Fatalf("expected clear status to succeed, got %v", err)
	}
	if cleared.ExpiresAt != nil {
		t.Fatalf("expected cleared status expiry to be nil, got %v", cleared.ExpiresAt)
	}
	if eff := EffectiveUserStatus(cleared.Emoji, cleared.Text, cleared.Availability, cleared.ExpiresAt, now); eff != nil {
		t.Fatalf("expected empty auto status to project as nil, got %+v", eff)
	}

	// Invalid cases.
	for _, tc := range []struct {
		name, emoji, text, avail, exp string
	}{
		{"ascii_emoji", ":smile:", "ok", "auto", ""},
		{"script_emoji", "<svg>", "ok", "auto", ""},
		{"text_too_long", "💻", strings.Repeat("字", 61), "auto", ""},
		{"control_char_in_text", "💻", "hi\nthere", "auto", ""},
		{"format_char_in_text", "💻", "hi\u200bthere", "auto", ""},
		{"bad_availability", "💻", "ok", "invisible", ""},
		{"past_expiry", "💻", "ok", "busy", now.Add(-time.Minute).Format(time.RFC3339)},
		{"too_far_expiry", "💻", "ok", "busy", now.Add(400 * 24 * time.Hour).Format(time.RFC3339)},
		{"bad_timestamp", "💻", "ok", "busy", "not-a-timestamp"},
	} {
		if _, err := ValidateUserStatus(tc.emoji, tc.text, tc.avail, tc.exp, now); err == nil {
			t.Errorf("%s: expected error, got nil", tc.name)
		}
	}
}
