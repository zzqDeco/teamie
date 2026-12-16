package chat

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"teamie/pkg/httpx"
)

func TestPersonalPinnedConversationsSyncIsolationLimitsAndCleanup(t *testing.T) {
	s, ws, general, owner, member := setup(t)
	ctx := context.Background()

	outsider := httpx.User{ID: httpx.ID(), DisplayName: "Outsider", Kind: "human"}
	group, err := s.CreateConversation(ctx, owner.ID, ws.ID, "group", "Design", []string{member.ID})
	if err != nil {
		t.Fatal(err)
	}
	archivedCh, err := s.CreateConversation(ctx, owner.ID, ws.ID, "channel", "legacy", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.App(nil, "").SetChannelArchived(ctx, owner.ID, archivedCh.ID, true); err != nil {
		t.Fatal(err)
	}

	idDir := newActiveTestIdentity(map[string]httpx.User{
		"tok-owner":    owner,
		"tok-member":   member,
		"tok-outsider": outsider,
	})
	origin := "https://app.example.test"
	srv := httptest.NewServer((&Handler{Store: s, Identity: idDir, Origin: origin}).Routes())
	defer srv.Close()
	cli := &collabHTTPClient{t: t, srv: srv, origin: origin}

	// Non-member receives 404.
	if st, _ := cli.json(http.MethodPut, "/api/v1/conversations/"+general.ID+"/pinned", "tok-outsider", nil); st != http.StatusNotFound {
		t.Fatalf("expected 404 for outsider pin, got %d", st)
	}

	// Owner pins general, archived channel, and group; re-pinning is idempotent.
	st, pin1 := cli.json(http.MethodPut, "/api/v1/conversations/"+general.ID+"/pinned", "tok-owner", nil)
	if st != http.StatusOK || pin1["conversationId"] != general.ID || pin1["pinnedAt"] == "" {
		t.Fatalf("pin general failed: status=%d body=%v", st, pin1)
	}
	st, pin1Again := cli.json(http.MethodPut, "/api/v1/conversations/"+general.ID+"/pinned", "tok-owner", nil)
	if st != http.StatusOK || pin1Again["pinnedAt"] != pin1["pinnedAt"] {
		t.Fatalf("expected idempotent pinnedAt=%v, got status=%d body=%v", pin1["pinnedAt"], st, pin1Again)
	}
	if st, _ := cli.json(http.MethodPut, "/api/v1/conversations/"+archivedCh.ID+"/pinned", "tok-owner", nil); st != http.StatusOK {
		t.Fatalf("expected 200 pinning archived channel, got %d", st)
	}
	if st, _ := cli.json(http.MethodPut, "/api/v1/conversations/"+group.ID+"/pinned", "tok-member", nil); st != http.StatusOK {
		t.Fatalf("expected 200 member pinning group, got %d", st)
	}

	// Bootstrap reflects caller-scoped pinnedAt only; owner's pin never appears for member.
	st, ownerBoot := cli.json(http.MethodGet, "/api/v1/bootstrap", "tok-owner", nil)
	if st != http.StatusOK {
		t.Fatalf("owner bootstrap failed: %d", st)
	}
	ownerPinned := map[string]bool{}
	for _, raw := range ownerBoot["conversations"].([]any) {
		c := raw.(map[string]any)
		if c["pinnedAt"] != nil && c["pinnedAt"] != "" {
			ownerPinned[c["id"].(string)] = true
		}
	}
	if !ownerPinned[general.ID] || !ownerPinned[archivedCh.ID] || ownerPinned[group.ID] {
		t.Fatalf("unexpected owner pinned set: %#v", ownerPinned)
	}

	// Sync stream isolation: conversation.pinned goes only to the pinning user.
	st, memberSync := cli.json(http.MethodGet, "/api/v1/sync?cursor=0&limit=100", "tok-member", nil)
	if st != http.StatusOK {
		t.Fatalf("member sync failed: %d", st)
	}
	memberPinEvents := 0
	for _, raw := range memberSync["events"].([]any) {
		ev := raw.(map[string]any)
		if ev["type"] == "conversation.pinned" {
			if ev["conversationId"] != group.ID {
				t.Fatalf("member received someone else's conversation.pinned event: %#v", ev)
			}
			memberPinEvents++
		}
	}
	if memberPinEvents != 1 {
		t.Fatalf("expected 1 conversation.pinned event for member, got %d", memberPinEvents)
	}

	// Unpinning is idempotent and emits conversation.pinned with pinned=false.
	if st, _ := cli.json(http.MethodDelete, "/api/v1/conversations/"+general.ID+"/pinned", "tok-owner", nil); st != http.StatusNoContent {
		t.Fatalf("expected 204 unpinning general, got %d", st)
	}
	if st, _ := cli.json(http.MethodDelete, "/api/v1/conversations/"+general.ID+"/pinned", "tok-owner", nil); st != http.StatusNoContent {
		t.Fatalf("expected 204 on idempotent second unpin, got %d", st)
	}

	// Removing member from group deletes their pin and emits an ordered unpin event so re-adding starts unpinned.
	if _, err = s.GroupMember(ctx, owner.ID, group.ID, member.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err = s.GroupMember(ctx, owner.ID, group.ID, member.ID, true); err != nil {
		t.Fatal(err)
	}
	rejoined, err := s.App(nil, "").ConversationAccess(ctx, group.ID, member.ID)
	if err != nil || rejoined.PinnedAt != nil {
		t.Fatalf("expected rejoined group to be unpinned, got pinnedAt=%v err=%v", rejoined.PinnedAt, err)
	}
	st, rejoinSync := cli.json(http.MethodGet, "/api/v1/sync?cursor=0&limit=100", "tok-member", nil)
	if st != http.StatusOK {
		t.Fatalf("member rejoin sync failed: %d", st)
	}
	var lastGroupPin *bool
	for _, raw := range rejoinSync["events"].([]any) {
		ev := raw.(map[string]any)
		if ev["type"] == "conversation.pinned" && ev["conversationId"] == group.ID {
			v := ev["pinned"].(bool)
			lastGroupPin = &v
		}
	}
	if lastGroupPin == nil || *lastGroupPin {
		t.Fatalf("expected final ordered conversation.pinned event for rejoined group to be pinned=false, got %v", lastGroupPin)
	}

	// Adding/removing another member in a pinned group preserves actor's pinnedAt in the HTTP response.
	peer := httpx.User{ID: httpx.ID(), DisplayName: "Peer", Kind: "human"}
	if _, err = s.DB.Exec(ctx, "INSERT INTO workspace_members(workspace_id,user_id,role) VALUES($1,$2,'member')", ws.ID, peer.ID); err != nil {
		t.Fatal(err)
	}
	if st, body := cli.json(http.MethodPut, "/api/v1/conversations/"+group.ID+"/pinned", "tok-owner", nil); st != http.StatusOK || body["pinnedAt"] == nil {
		t.Fatalf("owner pin group failed: %d %v", st, body)
	}
	if st, addResp := cli.json(http.MethodPost, "/api/v1/conversations/"+group.ID+"/members", "tok-owner", map[string]any{"userId": peer.ID}); st != http.StatusOK || addResp["conversation"].(map[string]any)["pinnedAt"] == nil {
		t.Fatalf("expected actor pinnedAt in group add-member response: status=%d body=%v", st, addResp)
	}
	if st, remResp := cli.json(http.MethodDelete, "/api/v1/conversations/"+group.ID+"/members/"+peer.ID, "tok-owner", nil); st != http.StatusOK || remResp["conversation"].(map[string]any)["pinnedAt"] == nil {
		t.Fatalf("expected actor pinnedAt in group remove-member response: status=%d body=%v", st, remResp)
	}
	if st, _ := cli.json(http.MethodDelete, "/api/v1/conversations/"+group.ID+"/pinned", "tok-owner", nil); st != http.StatusNoContent {
		t.Fatalf("owner unpin group failed: %d", st)
	}

	// Deleting pinned archived channel cascades cleanly.
	if st, _ := cli.json(http.MethodDelete, "/api/v1/conversations/"+archivedCh.ID, "tok-owner", nil); st != http.StatusNoContent {
		t.Fatalf("expected 204 deleting archived channel, got %d", st)
	}
	var remainingPins int
	if err = s.DB.QueryRow(ctx, "SELECT count(*) FROM user_pinned_conversations WHERE user_id=$1", owner.ID).Scan(&remainingPins); err != nil || remainingPins != 0 {
		t.Fatalf("expected 0 remaining owner pins after unpin+delete, got %d err=%v", remainingPins, err)
	}

	// 50 pinned conversations limit returns 409 pinned_conversation_limit on the 51st.
	channels := make([]string, 0, 51)
	channels = append(channels, general.ID)
	for i := 0; i < 50; i++ {
		ch, createErr := s.CreateConversation(ctx, owner.ID, ws.ID, "channel", fmt.Sprintf("pin-ch-%02d", i), nil)
		if createErr != nil {
			t.Fatal(createErr)
		}
		channels = append(channels, ch.ID)
	}
	for i := 0; i < 50; i++ {
		if st, body := cli.json(http.MethodPut, "/api/v1/conversations/"+channels[i]+"/pinned", "tok-owner", nil); st != http.StatusOK {
			t.Fatalf("pin #%d failed: status=%d body=%v", i, st, body)
		}
	}
	if st, body := cli.json(http.MethodPut, "/api/v1/conversations/"+channels[50]+"/pinned", "tok-owner", nil); st != http.StatusConflict {
		t.Fatalf("expected 409 pinned_conversation_limit on 51st pin, got status=%d body=%v", st, body)
	}
}
