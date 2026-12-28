package httpx

import (
	"testing"
	"time"
)

type stubWireStatus struct {
	emoji        string
	text         string
	expiresAt    string
	availability string
}

func (s *stubWireStatus) GetEmoji() string        { return s.emoji }
func (s *stubWireStatus) GetText() string         { return s.text }
func (s *stubWireStatus) GetExpiresAt() string    { return s.expiresAt }
func (s *stubWireStatus) GetAvailability() string { return s.availability }

type stubWireUser struct {
	id            string
	email         string
	displayName   string
	kind          string
	createdAt     string
	platformRole  string
	avatarVersion string
	status        *stubWireStatus
}

func (u *stubWireUser) GetId() string               { return u.id }
func (u *stubWireUser) GetEmail() string            { return u.email }
func (u *stubWireUser) GetDisplayName() string      { return u.displayName }
func (u *stubWireUser) GetKind() string             { return u.kind }
func (u *stubWireUser) GetCreatedAt() string        { return u.createdAt }
func (u *stubWireUser) GetPlatformRole() string     { return u.platformRole }
func (u *stubWireUser) GetAvatarVersion() string    { return u.avatarVersion }
func (u *stubWireUser) IsSetStatus() bool           { return u.status != nil }
func (u *stubWireUser) GetStatus() *stubWireStatus  { return u.status }

func TestUserFromWireMapsNilFullAndInvalidExpiry(t *testing.T) {
	var nilUser *stubWireUser
	if got := UserFromWire(nilUser); got != (User{}) {
		t.Fatalf("expected zero User for nil wire pointer, got %+v", got)
	}

	createdAt := time.Date(2026, 12, 28, 10, 0, 0, 123456789, time.UTC)
	expiresAt := time.Date(2026, 12, 28, 12, 30, 0, 0, time.UTC)
	got := UserFromWire(&stubWireUser{
		id:            "u-1",
		email:         "alice@example.test",
		displayName:   "Alice",
		kind:          "human",
		createdAt:     createdAt.Format(time.RFC3339Nano),
		platformRole:  "admin",
		avatarVersion: "0123456789abcdef",
		status: &stubWireStatus{
			emoji:        "💻",
			text:         "Coding",
			expiresAt:    expiresAt.Format(time.RFC3339Nano),
			availability: "dnd",
		},
	})
	if got.ID != "u-1" || got.Email != "alice@example.test" || got.DisplayName != "Alice" ||
		got.Kind != "human" || got.PlatformRole != "admin" || got.AvatarVersion != "0123456789abcdef" ||
		!got.CreatedAt.Equal(createdAt) {
		t.Fatalf("unexpected mapped user: %+v", got)
	}
	if got.Status == nil || got.Status.Emoji != "💻" || got.Status.Text != "Coding" ||
		got.Status.Availability != "dnd" || got.Status.ExpiresAt == nil || !got.Status.ExpiresAt.Equal(expiresAt) {
		t.Fatalf("unexpected mapped status: %+v", got.Status)
	}

	gotBadExp := UserFromWire(&stubWireUser{
		id: "u-2",
		status: &stubWireStatus{
			emoji:     "🟢",
			expiresAt: "not-a-timestamp",
		},
	})
	if gotBadExp.Status == nil || gotBadExp.Status.ExpiresAt != nil || gotBadExp.Status.Emoji != "🟢" {
		t.Fatalf("expected invalid expiresAt to be ignored safely, got %+v", gotBadExp.Status)
	}
}
