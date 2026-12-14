package app_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"teamie/services/chat/internal/app"
	"teamie/services/chat/internal/domain"
)

type pushTestFlags map[string]bool

func (f pushTestFlags) Enabled(key string) bool               { return f[key] }
func (f pushTestFlags) Snapshot() (string, map[string]bool)   { return "test", f }

type pushTestMessages struct {
	domain.MessageRepository
	wsID          string
	eligible      []string
	lastConvID    string
	lastMsgID     string
	lastCands     []string
}

func (m *pushTestMessages) EvaluatePushRecipients(_ context.Context, convID, msgID string, candidates []string) (string, []string, error) {
	m.lastConvID = convID
	m.lastMsgID = msgID
	m.lastCands = slices.Clone(candidates)
	return m.wsID, slices.Clone(m.eligible), nil
}

type pushTestPresence struct {
	states map[string]string
	err    error
}

func (p pushTestPresence) Presence(context.Context, []string) (map[string]string, error) {
	return p.states, p.err
}

func TestEvaluatePushRecipients_FlagPresenceAndDeduplication(t *testing.T) {
	msgRepo := &pushTestMessages{
		wsID:     "w1",
		eligible: []string{"uAway", "uOffline", "uOnline"},
	}
	flags := pushTestFlags{"im.push.web": false}
	svc := &app.Service{
		Messages: msgRepo,
		Flags:    flags,
		Presence: pushTestPresence{
			states: map[string]string{
				"uOnline": "online",
				"uAway":   "away",
			},
		},
	}

	// 1. Flag disabled returns empty without hitting DB.
	res, err := svc.EvaluatePushRecipients(context.Background(), "c1", "m1", []string{"uOnline", "uAway"})
	if err != nil || len(res.RecipientUserIDs) != 0 || msgRepo.lastMsgID != "" {
		t.Fatalf("expected empty evaluation when flag off, got %+v err=%v", res, err)
	}

	// 2. Flag enabled deduplicates candidates and suppresses "online" users while keeping "away" and "offline".
	flags["im.push.web"] = true
	res, err = svc.EvaluatePushRecipients(context.Background(), "c1", "m1", []string{"uOnline", "uAway", "uOnline", "", "uOffline"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.WorkspaceID != "w1" || !slices.Equal(res.RecipientUserIDs, []string{"uAway", "uOffline"}) {
		t.Fatalf("expected [uAway uOffline], got %+v", res)
	}
	if !slices.Equal(msgRepo.lastCands, []string{"uAway", "uOffline", "uOnline"}) {
		t.Fatalf("expected sorted deduplicated candidates, got %v", msgRepo.lastCands)
	}

	// 3. Transient Realtime presence error fails open to eligible recipients rather than failing the push.
	svc.Presence = pushTestPresence{err: errors.New("realtime restarting")}
	res, err = svc.EvaluatePushRecipients(context.Background(), "c1", "m1", []string{"uAway", "uOnline"})
	if err != nil || len(res.RecipientUserIDs) != 3 {
		t.Fatalf("expected fallback to DB-eligible users on transient presence error, got %+v err=%v", res, err)
	}
}

type pushTestIdentity struct {
	users []domain.User
	err   error
}

func (p pushTestIdentity) Users(context.Context, []string) ([]domain.User, error) {
	return p.users, p.err
}
func (p pushTestIdentity) UsersWithActive(context.Context, []string) ([]domain.User, map[string]bool, error) {
	return p.users, nil, p.err
}
func (p pushTestIdentity) Ping(context.Context) error { return nil }

func TestEvaluatePushRecipients_SuppressesActiveDNDOnly(t *testing.T) {
	future := time.Now().UTC().Add(time.Hour)
	past := time.Now().UTC().Add(-time.Minute)
	msgRepo := &pushTestMessages{
		wsID:     "w1",
		eligible: []string{"uAuto", "uBusy", "uDndActive", "uDndExpired"},
	}
	svc := &app.Service{
		Messages: msgRepo,
		Flags:    pushTestFlags{"im.push.web": true},
		Identity: pushTestIdentity{
			users: []domain.User{
				{ID: "uAuto", Status: &domain.UserStatus{Availability: "auto"}},
				{ID: "uBusy", Status: &domain.UserStatus{Emoji: "🗓", Text: "Meeting", Availability: "busy", ExpiresAt: &future}},
				{ID: "uDndActive", Status: &domain.UserStatus{Emoji: "🔕", Text: "Focus", Availability: "dnd", ExpiresAt: &future}},
				{ID: "uDndExpired", Status: &domain.UserStatus{Emoji: "🔕", Availability: "dnd", ExpiresAt: &past}},
			},
		},
	}

	res, err := svc.EvaluatePushRecipients(context.Background(), "c1", "m1", msgRepo.eligible)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !slices.Equal(res.RecipientUserIDs, []string{"uAuto", "uBusy", "uDndExpired"}) {
		t.Fatalf("expected only active DND suppressed, got %v", res.RecipientUserIDs)
	}

	// Transient Identity RPC failure fails open to remaining eligible recipients.
	svc.Identity = pushTestIdentity{err: errors.New("identity restarting")}
	res, err = svc.EvaluatePushRecipients(context.Background(), "c1", "m1", msgRepo.eligible)
	if err != nil || len(res.RecipientUserIDs) != 4 {
		t.Fatalf("expected fail-open on transient identity error, got %+v err=%v", res, err)
	}
}
