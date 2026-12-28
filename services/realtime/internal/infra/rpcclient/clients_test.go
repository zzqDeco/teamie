package rpcclient

import (
	"testing"
	"time"

	"teamie/contracts/gen/im/kitex_gen/im"
)

func TestFromUserPreservesAvatarVersionAndStatus(t *testing.T) {
	avatar := "0123456789abcdef"
	emoji := "🚀"
	text := "值班中"
	exp := "2026-12-31T08:00:00Z"
	avail := "dnd"
	u := FromUser(&im.User{
		Id:            "u-1",
		Email:         "a@example.test",
		DisplayName:   "林远",
		Kind:          "human",
		PlatformRole:  "admin",
		CreatedAt:     "2026-12-01T00:00:00Z",
		AvatarVersion: &avatar,
		Status: &im.UserStatus{
			Emoji:        &emoji,
			Text:         &text,
			ExpiresAt:    &exp,
			Availability: &avail,
		},
	})
	if u.AvatarVersion != avatar {
		t.Fatalf("AvatarVersion = %q, want %q", u.AvatarVersion, avatar)
	}
	if u.Status == nil || u.Status.Emoji != emoji || u.Status.Text != text || u.Status.Availability != avail {
		t.Fatalf("unexpected Status: %+v", u.Status)
	}
	if u.Status.ExpiresAt == nil || !u.Status.ExpiresAt.Equal(time.Date(2026, 12, 31, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected ExpiresAt: %v", u.Status.ExpiresAt)
	}
}
