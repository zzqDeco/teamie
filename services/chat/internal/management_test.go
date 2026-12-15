package chat

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"teamie/contracts/gen/im/kitex_gen/im"
	"teamie/pkg/httpx"
)

func TestWorkspaceRenameAndOwnershipTransfer(t *testing.T) {
	s, ws, channel, owner, member := setup(t)
	ctx := context.Background()

	otherHuman := httpx.User{ID: httpx.ID(), DisplayName: "Carol", Kind: "human"}
	disabledHuman := httpx.User{ID: httpx.ID(), DisplayName: "Disabled", Kind: "human"}
	agentUser := httpx.User{ID: httpx.ID(), DisplayName: "HelperBot", Kind: "agent"}
	outsider := httpx.User{ID: httpx.ID(), DisplayName: "Outsider", Kind: "human"}

	if _, err := s.DB.Exec(ctx, `INSERT INTO workspace_members(workspace_id,user_id,role,granted_by) VALUES
		($1,$2,'member',NULL),
		($1,$3,'member',NULL),
		($1,$4,'member',$5)`, ws.ID, otherHuman.ID, disabledHuman.ID, agentUser.ID, owner.ID); err != nil {
		t.Fatal(err)
	}

	idDir := newActiveTestIdentity(map[string]httpx.User{
		"tok-owner":    owner,
		"tok-member":   member,
		"tok-other":    otherHuman,
		"tok-disabled": disabledHuman,
		"tok-agent":    agentUser,
		"tok-outsider": outsider,
	})
	idDir.setInactive(disabledHuman.ID, true)
	origin := "https://app.example.test"
	srv := httptest.NewServer((&Handler{Store: s, Identity: idDir, Origin: origin}).Routes())
	defer srv.Close()
	cli := &collabHTTPClient{t: t, srv: srv, origin: origin}

	// Non-owner, outsider, and agent cannot rename workspace.
	if status, _ := cli.json(http.MethodPatch, "/api/v1/workspaces/"+ws.ID, "tok-member", map[string]any{"name": "Nope"}); status != http.StatusForbidden {
		t.Fatalf("expected 403 for member rename, got %d", status)
	}
	if status, _ := cli.json(http.MethodPatch, "/api/v1/workspaces/"+ws.ID, "tok-outsider", map[string]any{"name": "Nope"}); status != http.StatusNotFound {
		t.Fatalf("expected 404 for outsider rename, got %d", status)
	}
	if status, _ := cli.json(http.MethodPatch, "/api/v1/workspaces/"+ws.ID, "tok-agent", map[string]any{"name": "Nope"}); status != http.StatusForbidden {
		t.Fatalf("expected 403 for agent rename, got %d", status)
	}
	if status, _ := cli.json(http.MethodPatch, "/api/v1/workspaces/"+ws.ID, "tok-owner", map[string]any{"name": "   "}); status != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty name, got %d", status)
	}

	// Owner renames workspace and fans out workspace.updated to members.
	status, renamed := cli.json(http.MethodPatch, "/api/v1/workspaces/"+ws.ID, "tok-owner", map[string]any{"name": "核心产品空间"})
	if status != http.StatusOK {
		t.Fatalf("rename workspace status=%d body=%v", status, renamed)
	}
	wsObj := renamed["workspace"].(map[string]any)
	if wsObj["name"] != "核心产品空间" || wsObj["ownerId"] != owner.ID || wsObj["createdBy"] != owner.ID {
		t.Fatalf("unexpected workspace dto: %#v", wsObj)
	}
	status, syncPage := cli.json(http.MethodGet, "/api/v1/sync?cursor=0&limit=100", "tok-member", nil)
	if status != http.StatusOK {
		t.Fatalf("sync member status=%d", status)
	}
	sawWorkspaceUpdated := false
	for _, raw := range syncPage["events"].([]any) {
		ev := raw.(map[string]any)
		if ev["type"] == "workspace.updated" && ev["workspaceId"] == ws.ID {
			if w, ok := ev["workspace"].(map[string]any); ok && w["name"] == "核心产品空间" {
				sawWorkspaceUpdated = true
			}
		}
	}
	if !sawWorkspaceUpdated {
		t.Fatalf("expected workspace.updated event in member sync stream")
	}

	// Invalid ownership transfers are rejected.
	for _, badTarget := range []string{"", owner.ID, outsider.ID, agentUser.ID, disabledHuman.ID} {
		status, out := cli.json(http.MethodPost, "/api/v1/workspaces/"+ws.ID+"/owner", "tok-owner", map[string]any{"targetUserId": badTarget})
		if status != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid transfer target %q, got %d (%v)", badTarget, status, out)
		}
	}
	if status, _ := cli.json(http.MethodPost, "/api/v1/workspaces/"+ws.ID+"/owner", "tok-member", map[string]any{"targetUserId": otherHuman.ID}); status != http.StatusForbidden {
		t.Fatalf("expected 403 for non-owner transfer, got %d", status)
	}

	// Valid ownership transfer to active human member updates role, owner_id, RPC scope, and bootstrap capabilities.
	status, transferred := cli.json(http.MethodPost, "/api/v1/workspaces/"+ws.ID+"/owner", "tok-owner", map[string]any{"targetUserId": member.ID})
	if status != http.StatusOK {
		t.Fatalf("transfer owner status=%d body=%v", status, transferred)
	}
	wsObj = transferred["workspace"].(map[string]any)
	if wsObj["ownerId"] != member.ID || wsObj["createdBy"] != owner.ID {
		t.Fatalf("expected ownerId=%s createdBy=%s, got %#v", member.ID, owner.ID, wsObj)
	}

	rpc := &RPC{Store: s}
	newOwnerRole, err := rpc.GetWorkspaceRole(ctx, &im.WorkspaceAccessRequest{WorkspaceId: ws.ID, UserId: member.ID})
	if err != nil || !newOwnerRole.Allowed || newOwnerRole.Role != "owner" || newOwnerRole.OwnerId != member.ID {
		t.Fatalf("unexpected RPC role for new owner: %+v err=%v", newOwnerRole, err)
	}
	oldOwnerRole, err := rpc.GetWorkspaceRole(ctx, &im.WorkspaceAccessRequest{WorkspaceId: ws.ID, UserId: owner.ID})
	if err != nil || !oldOwnerRole.Allowed || oldOwnerRole.Role != "member" || oldOwnerRole.OwnerId != member.ID {
		t.Fatalf("unexpected RPC role for old owner: %+v err=%v", oldOwnerRole, err)
	}
	scope, err := rpc.GetConversationScope(ctx, &im.AccessRequest{ConversationId: channel.ID, UserId: owner.ID})
	if err != nil || !scope.Allowed || scope.WorkspaceOwnerId != member.ID {
		t.Fatalf("expected GetConversationScope owner=%s, got %+v err=%v", member.ID, scope, err)
	}

	// Old owner loses owner-only actions; new owner gains them.
	if status, _ := cli.json(http.MethodPatch, "/api/v1/workspaces/"+ws.ID, "tok-owner", map[string]any{"name": "Old Owner"}); status != http.StatusForbidden {
		t.Fatalf("expected old owner rename 403, got %d", status)
	}
	if status, _ := cli.json(http.MethodPatch, "/api/v1/workspaces/"+ws.ID, "tok-member", map[string]any{"name": "New Owner Workspace"}); status != http.StatusOK {
		t.Fatalf("expected new owner rename 200, got %d", status)
	}
	status, bootOld := cli.json(http.MethodGet, "/api/v1/bootstrap", "tok-owner", nil)
	if status != http.StatusOK || bootOld["capabilities"].(map[string]any)["im.channel.create"] != false {
		t.Fatalf("expected old owner im.channel.create=false after transfer, got status=%d caps=%v", status, bootOld["capabilities"])
	}
	status, bootNew := cli.json(http.MethodGet, "/api/v1/bootstrap", "tok-member", nil)
	if status != http.StatusOK || bootNew["capabilities"].(map[string]any)["im.channel.create"] != true {
		t.Fatalf("expected new owner im.channel.create=true after transfer, got status=%d caps=%v", status, bootNew["capabilities"])
	}
}

func TestConversationUpdateArchiveReadOnlyAndChannelDeletion(t *testing.T) {
	s, ws, general, owner, member := setup(t)
	ctx := context.Background()

	creator := httpx.User{ID: httpx.ID(), DisplayName: "GroupCreator", Kind: "human"}
	outsider := httpx.User{ID: httpx.ID(), DisplayName: "Outsider", Kind: "human"}
	if _, err := s.DB.Exec(ctx, `INSERT INTO workspace_members(workspace_id,user_id,role) VALUES ($1,$2,'member')`, ws.ID, creator.ID); err != nil {
		t.Fatal(err)
	}
	direct, err := s.CreateConversation(ctx, owner.ID, ws.ID, "direct", "", []string{member.ID})
	if err != nil {
		t.Fatal(err)
	}
	privateGroup, err := s.CreateConversation(ctx, creator.ID, ws.ID, "group", "Secret Room", []string{member.ID})
	if err != nil {
		t.Fatal(err)
	}

	idDir := newActiveTestIdentity(map[string]httpx.User{
		"tok-owner":    owner,
		"tok-member":   member,
		"tok-creator":  creator,
		"tok-outsider": outsider,
	})
	origin := "https://app.example.test"
	srv := httptest.NewServer((&Handler{Store: s, Identity: idDir, Origin: origin}).Routes())
	defer srv.Close()
	cli := &collabHTTPClient{t: t, srv: srv, origin: origin}

	// Channel update: owner can rename + set/clear topic; non-owner gets 403; invalid topic gets 400.
	if status, _ := cli.json(http.MethodPatch, "/api/v1/conversations/"+general.ID, "tok-member", map[string]any{"name": "nope"}); status != http.StatusForbidden {
		t.Fatalf("expected 403 for member channel edit, got %d", status)
	}
	if status, _ := cli.json(http.MethodPatch, "/api/v1/conversations/"+general.ID, "tok-owner", map[string]any{"topic": "line1\nline2"}); status != http.StatusBadRequest {
		t.Fatalf("expected 400 for multiline topic, got %d", status)
	}
	status, updatedCh := cli.json(http.MethodPatch, "/api/v1/conversations/"+general.ID, "tok-owner", map[string]any{"name": "announcements", "topic": "Release announcements only"})
	if status != http.StatusOK {
		t.Fatalf("update channel status=%d body=%v", status, updatedCh)
	}
	chObj := updatedCh["conversation"].(map[string]any)
	if chObj["name"] != "announcements" || chObj["topic"] != "Release announcements only" {
		t.Fatalf("unexpected channel after update: %#v", chObj)
	}

	// Group update: creator can update; non-member workspace owner gets 404 (no private group leak); ordinary member gets 403.
	if status, _ := cli.json(http.MethodPatch, "/api/v1/conversations/"+privateGroup.ID, "tok-owner", map[string]any{"name": "Probe"}); status != http.StatusNotFound {
		t.Fatalf("expected 404 for non-member workspace owner on private group update, got %d", status)
	}
	if status, _ := cli.json(http.MethodPatch, "/api/v1/conversations/"+privateGroup.ID, "tok-member", map[string]any{"name": "No"}); status != http.StatusForbidden {
		t.Fatalf("expected 403 for ordinary group member update, got %d", status)
	}
	status, updatedGrp := cli.json(http.MethodPatch, "/api/v1/conversations/"+privateGroup.ID, "tok-creator", map[string]any{"name": "Design Sync", "topic": "Weekly review"})
	if status != http.StatusOK {
		t.Fatalf("update group status=%d body=%v", status, updatedGrp)
	}
	grpObj := updatedGrp["conversation"].(map[string]any)
	if grpObj["name"] != "Design Sync" || grpObj["topic"] != "Weekly review" {
		t.Fatalf("unexpected group after update: %#v", grpObj)
	}

	// Direct conversation cannot be updated or archived.
	if status, _ := cli.json(http.MethodPatch, "/api/v1/conversations/"+direct.ID, "tok-owner", map[string]any{"topic": "nope"}); status != http.StatusBadRequest {
		t.Fatalf("expected 400 for direct update, got %d", status)
	}
	if status, _ := cli.json(http.MethodPost, "/api/v1/conversations/"+direct.ID+"/archive", "tok-owner", nil); status != http.StatusBadRequest {
		t.Fatalf("expected 400 for direct archive, got %d", status)
	}

	// Sole active channel cannot be archived or deleted.
	if status, _ := cli.json(http.MethodPost, "/api/v1/conversations/"+general.ID+"/archive", "tok-owner", nil); status != http.StatusConflict {
		t.Fatalf("expected 409 last_active_channel on sole channel archive, got %d", status)
	}
	if status, _ := cli.json(http.MethodDelete, "/api/v1/conversations/"+general.ID, "tok-owner", nil); status != http.StatusConflict {
		t.Fatalf("expected 409 last_active_channel on sole channel delete, got %d", status)
	}

	// Create a second channel and post a message in general before archiving it.
	second, err := s.CreateConversation(ctx, owner.ID, ws.ID, "channel", "engineering", nil)
	if err != nil {
		t.Fatal(err)
	}
	status, sent := cli.json(http.MethodPost, "/api/v1/conversations/"+general.ID+"/messages", "tok-owner", map[string]any{
		"clientMessageId": "pre-archive-msg",
		"body":            "Historic announcement",
	})
	if status != http.StatusCreated {
		t.Fatalf("send pre-archive message status=%d body=%v", status, sent)
	}
	preMsgID := sent["message"].(map[string]any)["id"].(string)

	// Non-owner cannot archive channel.
	if status, _ := cli.json(http.MethodPost, "/api/v1/conversations/"+general.ID+"/archive", "tok-member", nil); status != http.StatusForbidden {
		t.Fatalf("expected 403 for non-owner archive, got %d", status)
	}

	// Concurrent archive against the last 2 active channels must allow exactly ONE to succeed.
	var wg sync.WaitGroup
	results := make(chan int, 2)
	for _, cid := range []string{general.ID, second.ID} {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			st, _ := cli.json(http.MethodPost, "/api/v1/conversations/"+id+"/archive", "tok-owner", nil)
			results <- st
		}(cid)
	}
	wg.Wait()
	close(results)
	okCount, conflictCount := 0, 0
	for st := range results {
		switch st {
		case http.StatusOK:
			okCount++
		case http.StatusConflict:
			conflictCount++
		default:
			t.Fatalf("unexpected concurrent archive status=%d", st)
		}
	}
	if okCount != 1 || conflictCount != 1 {
		t.Fatalf("expected 1 OK and 1 Conflict under concurrent archive, got ok=%d conflict=%d", okCount, conflictCount)
	}

	// Identify which channel was archived and ensure general is archived for read-only verification.
	activeCh, archivedCh := second.ID, general.ID
	if c, err := s.App(nil, "").ConversationAccess(ctx, general.ID, owner.ID); err != nil {
		t.Fatal(err)
	} else if c.ArchivedAt == nil {
		activeCh, archivedCh = general.ID, second.ID
		// Unarchive second and archive general so we have preMsgID inside the archived channel.
		if st, _ := cli.json(http.MethodDelete, "/api/v1/conversations/"+second.ID+"/archive", "tok-owner", nil); st != http.StatusOK {
			t.Fatalf("unarchive second failed: %d", st)
		}
		if st, _ := cli.json(http.MethodPost, "/api/v1/conversations/"+general.ID+"/archive", "tok-owner", nil); st != http.StatusOK {
			t.Fatalf("archive general failed: %d", st)
		}
		activeCh, archivedCh = second.ID, general.ID
	}

	// Archived channel blocks all writes with 409 conversation_archived.
	if st, _ := cli.json(http.MethodPost, "/api/v1/conversations/"+archivedCh+"/messages", "tok-owner", map[string]any{"clientMessageId": "after-archive", "body": "blocked"}); st != http.StatusConflict {
		t.Fatalf("expected 409 sending to archived channel, got %d", st)
	}
	// Committed idempotent retry from before archive still returns 200.
	if st, _ := cli.json(http.MethodPost, "/api/v1/conversations/"+archivedCh+"/messages", "tok-owner", map[string]any{"clientMessageId": "pre-archive-msg", "body": "Historic announcement"}); st != http.StatusOK {
		t.Fatalf("expected 200 for committed retry after archive, got %d", st)
	}
	if st, _ := cli.json(http.MethodPatch, "/api/v1/conversations/"+archivedCh+"/messages/"+preMsgID, "tok-owner", map[string]any{"body": "edited"}); st != http.StatusConflict {
		t.Fatalf("expected 409 editing in archived channel, got %d", st)
	}
	if st, _ := cli.json(http.MethodDelete, "/api/v1/conversations/"+archivedCh+"/messages/"+preMsgID, "tok-owner", nil); st != http.StatusConflict {
		t.Fatalf("expected 409 retracting in archived channel, got %d", st)
	}
	if st, _ := cli.json(http.MethodPut, "/api/v1/conversations/"+archivedCh+"/messages/"+preMsgID+"/reactions/%F0%9F%91%8D", "tok-owner", nil); st != http.StatusConflict {
		t.Fatalf("expected 409 reacting in archived channel, got %d", st)
	}
	if st, _ := cli.json(http.MethodPut, "/api/v1/conversations/"+archivedCh+"/pins/"+preMsgID, "tok-owner", nil); st != http.StatusConflict {
		t.Fatalf("expected 409 pinning in archived channel, got %d", st)
	}
	if st, _ := cli.json(http.MethodPatch, "/api/v1/conversations/"+archivedCh, "tok-owner", map[string]any{"topic": "blocked"}); st != http.StatusConflict {
		t.Fatalf("expected 409 updating archived channel metadata, got %d", st)
	}

	// Archived channel preserves read, read-cursor, mark-unread, save, notification level, and forwarding OUT.
	if st, _ := cli.json(http.MethodGet, "/api/v1/conversations/"+archivedCh+"/messages", "tok-member", nil); st != http.StatusOK {
		t.Fatalf("expected 200 reading archived channel, got %d", st)
	}
	if st, _ := cli.json(http.MethodPost, "/api/v1/conversations/"+archivedCh+"/read", "tok-member", map[string]any{"seq": 1}); st != http.StatusOK {
		t.Fatalf("expected 200 marking archived channel read, got %d", st)
	}
	if st, _ := cli.json(http.MethodPost, "/api/v1/conversations/"+archivedCh+"/unread", "tok-member", map[string]any{"seq": 1}); st != http.StatusOK {
		t.Fatalf("expected 200 marking archived channel unread, got %d", st)
	}
	if st, _ := cli.json(http.MethodDelete, "/api/v1/conversations/"+archivedCh+"/unread", "tok-member", nil); st != http.StatusNoContent {
		t.Fatalf("expected 204 clearing archived channel unread, got %d", st)
	}
	if st, _ := cli.json(http.MethodPut, "/api/v1/conversations/"+archivedCh+"/messages/"+preMsgID+"/saved", "tok-member", nil); st != http.StatusOK {
		t.Fatalf("expected 200 saving message in archived channel, got %d", st)
	}
	if st, _ := cli.json(http.MethodPut, "/api/v1/conversations/"+archivedCh+"/notification-level", "tok-member", map[string]any{"level": "none"}); st != http.StatusOK {
		t.Fatalf("expected 200 changing notification level in archived channel, got %d", st)
	}
	// Forward FROM archived channel into active channel succeeds.
	if st, fwd := cli.json(http.MethodPost, "/api/v1/conversations/"+activeCh+"/messages", "tok-member", map[string]any{
		"clientMessageId": "fwd-from-archived",
		"body":            "referencing history",
		"forwardOf":       map[string]any{"conversationId": archivedCh, "messageId": preMsgID},
	}); st != http.StatusCreated {
		t.Fatalf("expected 201 forwarding out of archived channel, got %d (%v)", st, fwd)
	}

	// Unarchiving restores posting.
	if st, _ := cli.json(http.MethodDelete, "/api/v1/conversations/"+archivedCh+"/archive", "tok-owner", nil); st != http.StatusOK {
		t.Fatalf("expected 200 unarchiving channel, got %d", st)
	}
	if st, _ := cli.json(http.MethodPost, "/api/v1/conversations/"+archivedCh+"/messages", "tok-member", map[string]any{"clientMessageId": "after-unarchive", "body": "back online"}); st != http.StatusCreated {
		t.Fatalf("expected 201 posting after unarchive, got %d", st)
	}

	// Non-owner cannot delete channel; owner can delete when another active channel remains.
	if st, _ := cli.json(http.MethodDelete, "/api/v1/conversations/"+archivedCh, "tok-member", nil); st != http.StatusForbidden {
		t.Fatalf("expected 403 for non-owner channel delete, got %d", st)
	}
	if st, _ := cli.json(http.MethodDelete, "/api/v1/conversations/"+archivedCh, "tok-owner", nil); st != http.StatusNoContent {
		t.Fatalf("expected 204 deleting channel with remaining active sibling, got %d", st)
	}
	// Remaining channel is now the sole active channel and cannot be deleted.
	if st, _ := cli.json(http.MethodDelete, "/api/v1/conversations/"+activeCh, "tok-owner", nil); st != http.StatusConflict {
		t.Fatalf("expected 409 deleting last remaining active channel, got %d", st)
	}
}
