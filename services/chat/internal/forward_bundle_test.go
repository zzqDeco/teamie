package chat

import (
	"context"
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"testing"

	"teamie/pkg/httpx"
)

func TestMergedForwardPaginationAttachmentsNestingSearchRetractionAndBatchSave(t *testing.T) {
	s, ws, general, owner, member := setup(t)
	ctx := context.Background()

	peer := httpx.User{ID: httpx.ID(), DisplayName: "Dave", Kind: "human"}
	outsider := httpx.User{ID: httpx.ID(), DisplayName: "Outsider", Kind: "human"}
	if _, err := s.DB.Exec(ctx, `INSERT INTO workspace_members(workspace_id,user_id,role) VALUES ($1,$2,'member')`, ws.ID, peer.ID); err != nil {
		t.Fatal(err)
	}
	otherWS, otherCh, err := s.CreateWorkspace(ctx, owner.ID, "Other Workspace")
	if err != nil {
		t.Fatal(err)
	}
	_ = otherWS

	// Private group accessible to owner + member, NOT peer.
	sourceGroup, err := s.CreateConversation(ctx, owner.ID, ws.ID, "group", "研发内核组", []string{member.ID})
	if err != nil {
		t.Fatal(err)
	}

	idDir := newActiveTestIdentity(map[string]httpx.User{
		"tok-owner":    owner,
		"tok-member":   member,
		"tok-peer":     peer,
		"tok-outsider": outsider,
	})
	origin := "https://app.example.test"
	srv := httptest.NewServer((&Handler{Store: s, Identity: idDir, Origin: origin}).Routes())
	defer srv.Close()
	cli := &collabHTTPClient{t: t, srv: srv, origin: origin}

	// Upload a PNG attachment into sourceGroup and create 6 messages in sourceGroup.
	pngBytes := encodePNG(t, 20, 12, color.NRGBA{R: 40, G: 120, B: 220, A: 255})
	attStatus, attResp := cli.upload(sourceGroup.ID, "tok-owner", "design.png", pngBytes, "bundle-src-att")
	if attStatus != http.StatusCreated {
		t.Fatalf("upload failed: %d %v", attStatus, attResp)
	}
	srcAttID := attResp["attachment"].(map[string]any)["id"].(string)

	msgIDs := make([]string, 0, 6)
	for i := 0; i < 6; i++ {
		body := map[string]any{
			"clientMessageId": fmt.Sprintf("src-msg-%d", i),
			"body":            fmt.Sprintf("Milestone note #%d unique-token-xyz%d", i+1, i+1),
		}
		if i == 1 {
			body["attachmentIds"] = []string{srcAttID}
		}
		tok := "tok-owner"
		if i%2 == 1 {
			tok = "tok-member"
			if i == 1 {
				tok = "tok-owner"
			}
		}
		st, resp := cli.json(http.MethodPost, "/api/v1/conversations/"+sourceGroup.ID+"/messages", tok, body)
		if st != http.StatusCreated {
			t.Fatalf("send src msg %d failed: %d %v", i, st, resp)
		}
		msgIDs = append(msgIDs, resp["message"].(map[string]any)["id"].(string))
	}

	// Validation: > 500 IDs, duplicates, and cross-workspace are rejected.
	tooMany := make([]string, 501)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("id-%d", i)
	}
	if st, _ := cli.json(http.MethodPost, "/api/v1/conversations/"+general.ID+"/messages", "tok-owner", map[string]any{
		"clientMessageId": "bad-501",
		"body":            "",
		"forwardBatchOf":  map[string]any{"conversationId": sourceGroup.ID, "messageIds": tooMany},
	}); st != http.StatusBadRequest {
		t.Fatalf("expected 400 for >500 messageIds, got %d", st)
	}
	if st, _ := cli.json(http.MethodPost, "/api/v1/conversations/"+general.ID+"/messages", "tok-owner", map[string]any{
		"clientMessageId": "bad-dup",
		"body":            "",
		"forwardBatchOf":  map[string]any{"conversationId": sourceGroup.ID, "messageIds": []string{msgIDs[0], msgIDs[0]}},
	}); st != http.StatusBadRequest {
		t.Fatalf("expected 400 for duplicate messageIds, got %d", st)
	}
	if st, _ := cli.json(http.MethodPost, "/api/v1/conversations/"+otherCh.ID+"/messages", "tok-owner", map[string]any{
		"clientMessageId": "bad-cross-ws",
		"body":            "",
		"forwardBatchOf":  map[string]any{"conversationId": sourceGroup.ID, "messageIds": msgIDs[:2]},
	}); st != http.StatusBadRequest {
		t.Fatalf("expected 400 for cross-workspace merged forward, got %d", st)
	}

	// Send merged forward into general with reversed IDs; server must sort canonically by seq ASC.
	reversed := []string{msgIDs[5], msgIDs[4], msgIDs[3], msgIDs[2], msgIDs[1], msgIDs[0]}
	st, bundleResp := cli.json(http.MethodPost, "/api/v1/conversations/"+general.ID+"/messages", "tok-owner", map[string]any{
		"clientMessageId": "merge-fwd-1",
		"body":            "请查阅核心讨论记录",
		"forwardBatchOf":  map[string]any{"conversationId": sourceGroup.ID, "messageIds": reversed},
	})
	if st != http.StatusCreated {
		t.Fatalf("merged forward failed: status=%d body=%v", st, bundleResp)
	}
	bundleMsg := bundleResp["message"].(map[string]any)
	bundleMsgID := bundleMsg["id"].(string)
	summary := bundleMsg["forwardedBundle"].(map[string]any)
	if summary["title"] != "研发内核组 的聊天记录" || int(summary["itemCount"].(float64)) != 6 || int(summary["attachmentCount"].(float64)) != 1 {
		t.Fatalf("unexpected bundle summary: %#v", summary)
	}
	preview := summary["preview"].([]any)
	if len(preview) != 4 {
		t.Fatalf("expected 4 preview items, got %d", len(preview))
	}
	if preview[0].(map[string]any)["preview"] != "Milestone note #1 unique-token-xyz1" {
		t.Fatalf("expected chronological first preview item, got %#v", preview[0])
	}

	// Idempotent retry returns 200; conflicting batch returns 409.
	if st, _ := cli.json(http.MethodPost, "/api/v1/conversations/"+general.ID+"/messages", "tok-owner", map[string]any{
		"clientMessageId": "merge-fwd-1",
		"body":            "请查阅核心讨论记录",
		"forwardBatchOf":  map[string]any{"conversationId": sourceGroup.ID, "messageIds": reversed},
	}); st != http.StatusOK {
		t.Fatalf("expected 200 on idempotent retry, got %d", st)
	}
	if st, _ := cli.json(http.MethodPost, "/api/v1/conversations/"+general.ID+"/messages", "tok-owner", map[string]any{
		"clientMessageId": "merge-fwd-1",
		"body":            "请查阅核心讨论记录",
		"forwardBatchOf":  map[string]any{"conversationId": sourceGroup.ID, "messageIds": msgIDs[:2]},
	}); st != http.StatusConflict {
		t.Fatalf("expected 409 on conflicting retry, got %d", st)
	}

	// Peer (who CANNOT read sourceGroup) CAN paginate bundle items in general and download copied attachment via general!
	if st, _ := cli.json(http.MethodGet, "/api/v1/conversations/"+general.ID+"/messages/"+bundleMsgID+"/forwarded-items", "tok-outsider", nil); st != http.StatusNotFound {
		t.Fatalf("expected 404 for outsider reading bundle items, got %d", st)
	}
	st, page1 := cli.json(http.MethodGet, "/api/v1/conversations/"+general.ID+"/messages/"+bundleMsgID+"/forwarded-items?afterIndex=-1&limit=4", "tok-peer", nil)
	if st != http.StatusOK || page1["hasMore"] != true {
		t.Fatalf("page1 failed: status=%d body=%v", st, page1)
	}
	items1 := page1["items"].([]any)
	if len(items1) != 4 {
		t.Fatalf("expected 4 items on page1, got %d", len(items1))
	}
	// Item #1 (index 1) has the copied attachment under general.ID with a NEW attachment ID.
	copiedAtts := items1[1].(map[string]any)["attachments"].([]any)
	copiedAttID := copiedAtts[0].(map[string]any)["id"].(string)
	if copiedAttID == srcAttID {
		t.Fatalf("copied attachment must have a new ID distinct from source")
	}
	// Peer can download the copied attachment & thumbnail via general, but NOT the source via sourceGroup.
	if dlStatus, _, _ := cli.rawGet("/api/v1/conversations/"+general.ID+"/attachments/"+copiedAttID+"/content", "tok-peer"); dlStatus != http.StatusOK {
		t.Fatalf("peer download of copied bundle attachment failed: %d", dlStatus)
	}
	if dlStatus, _, _ := cli.rawGet("/api/v1/conversations/"+general.ID+"/attachments/"+copiedAttID+"/thumbnail", "tok-peer"); dlStatus != http.StatusOK {
		t.Fatalf("peer download of copied bundle thumbnail failed: %d", dlStatus)
	}
	if dlStatus, _, _ := cli.rawGet("/api/v1/conversations/"+sourceGroup.ID+"/attachments/"+srcAttID+"/content", "tok-peer"); dlStatus != http.StatusNotFound {
		t.Fatalf("peer must not access source group attachment: %d", dlStatus)
	}

	// Second page returns remaining 2 items and hasMore=false.
	nextAfter := int(page1["nextAfterIndex"].(float64))
	st, page2 := cli.json(http.MethodGet, fmt.Sprintf("/api/v1/conversations/%s/messages/%s/forwarded-items?afterIndex=%d&limit=4", general.ID, bundleMsgID, nextAfter), "tok-peer", nil)
	if st != http.StatusOK || page2["hasMore"] != false || len(page2["items"].([]any)) != 2 {
		t.Fatalf("page2 unexpected: status=%d body=%v", st, page2)
	}

	// Search finds text inside bundle items for peer (who only has access to general).
	st, searchResp := cli.json(http.MethodGet, "/api/v1/messages/search?q=unique-token-xyz6", "tok-peer", nil)
	if st != http.StatusOK || len(searchResp["items"].([]any)) != 1 {
		t.Fatalf("expected global search to hit bundle item #6, got status=%d body=%v", st, searchResp)
	}

	// Merging a comment-less single-forward preserves nested_forwarded->>'body' across conversation, workspace, and global search.
	st, origNestedResp := cli.json(http.MethodPost, "/api/v1/conversations/"+sourceGroup.ID+"/messages", "tok-owner", map[string]any{
		"clientMessageId": "orig-for-nested-fwd",
		"body":            "nested-fwd-only-token-998",
	})
	if st != http.StatusCreated {
		t.Fatalf("send orig nested msg failed: %d", st)
	}
	origNestedID := origNestedResp["message"].(map[string]any)["id"].(string)
	st, singleFwdResp := cli.json(http.MethodPost, "/api/v1/conversations/"+sourceGroup.ID+"/messages", "tok-owner", map[string]any{
		"clientMessageId": "commentless-single-fwd",
		"body":            "",
		"forwardOf":       map[string]any{"conversationId": sourceGroup.ID, "messageId": origNestedID},
	})
	if st != http.StatusCreated {
		t.Fatalf("send commentless single forward failed: %d", st)
	}
	singleFwdID := singleFwdResp["message"].(map[string]any)["id"].(string)
	st, mergedNestedResp := cli.json(http.MethodPost, "/api/v1/conversations/"+general.ID+"/messages", "tok-owner", map[string]any{
		"clientMessageId": "merge-nested-single-fwd",
		"body":            "",
		"forwardBatchOf":  map[string]any{"conversationId": sourceGroup.ID, "messageIds": []string{singleFwdID}},
	})
	if st != http.StatusCreated {
		t.Fatalf("merged forward of commentless single-forward failed: %d %v", st, mergedNestedResp)
	}
	if st, convHits := cli.json(http.MethodGet, "/api/v1/conversations/"+general.ID+"/messages?q=nested-fwd-only-token-998", "tok-peer", nil); st != http.StatusOK || len(convHits["messages"].([]any)) != 1 {
		t.Fatalf("expected conversation search to hit nested_forwarded body inside bundle, got %d %v", st, convHits)
	}
	if st, wsHits := cli.json(http.MethodGet, "/api/v1/workspaces/"+ws.ID+"/messages/search?q=nested-fwd-only-token-998", "tok-peer", nil); st != http.StatusOK || len(wsHits["items"].([]any)) != 1 {
		t.Fatalf("expected workspace search to hit nested_forwarded body inside bundle, got %d %v", st, wsHits)
	}
	if st, globalHits := cli.json(http.MethodGet, "/api/v1/messages/search?q=nested-fwd-only-token-998", "tok-peer", nil); st != http.StatusOK || len(globalHits["items"].([]any)) != 1 {
		t.Fatalf("expected global search to hit nested_forwarded body inside bundle, got %d %v", st, globalHits)
	}

	// 1-level nesting: single-forwarding a merged-forward message clones its bundle cleanly.
	st, clonedResp := cli.json(http.MethodPost, "/api/v1/conversations/"+general.ID+"/messages", "tok-peer", map[string]any{
		"clientMessageId": "clone-bundle-single",
		"body":            "",
		"forwardOf":       map[string]any{"conversationId": general.ID, "messageId": bundleMsgID},
	})
	if st != http.StatusCreated {
		t.Fatalf("single-forwarding bundle failed: status=%d body=%v", st, clonedResp)
	}
	clonedMsg := clonedResp["message"].(map[string]any)
	if clonedMsg["forwarded"] != nil || clonedMsg["forwardedBundle"] == nil {
		t.Fatalf("expected cloned bundle summary without outer forwarded wrapper: %#v", clonedMsg)
	}
	clonedMsgID := clonedMsg["id"].(string)
	st, clonedPage := cli.json(http.MethodGet, "/api/v1/conversations/"+general.ID+"/messages/"+clonedMsgID+"/forwarded-items?limit=10", "tok-peer", nil)
	if st != http.StatusOK || len(clonedPage["items"].([]any)) != 6 {
		t.Fatalf("expected 6 cloned items, got status=%d body=%v", st, clonedPage)
	}

	// 1-level nesting: including a merged-forward message inside a new merged forward records summary only (no recursive flattening).
	st, nestedResp := cli.json(http.MethodPost, "/api/v1/conversations/"+general.ID+"/messages", "tok-peer", map[string]any{
		"clientMessageId": "nest-bundle-in-batch",
		"body":            "",
		"forwardBatchOf":  map[string]any{"conversationId": general.ID, "messageIds": []string{bundleMsgID}},
	})
	if st != http.StatusCreated {
		t.Fatalf("nesting bundle in batch failed: status=%d body=%v", st, nestedResp)
	}
	nestedID := nestedResp["message"].(map[string]any)["id"].(string)
	st, nestedPage := cli.json(http.MethodGet, "/api/v1/conversations/"+general.ID+"/messages/"+nestedID+"/forwarded-items?limit=10", "tok-peer", nil)
	if st != http.StatusOK || len(nestedPage["items"].([]any)) != 1 || nestedPage["items"].([]any)[0].(map[string]any)["forwardedBundle"] == nil {
		t.Fatalf("expected 1 nested summary item without flattening, got status=%d body=%v", st, nestedPage)
	}

	// Atomic batch save: saves new messages, skips already saved idempotently.
	st, batchSave1 := cli.json(http.MethodPost, "/api/v1/conversations/"+sourceGroup.ID+"/saved/batch", "tok-owner", map[string]any{
		"messageIds": msgIDs[:3],
	})
	if st != http.StatusOK || int(batchSave1["savedCount"].(float64)) != 3 || int(batchSave1["skippedCount"].(float64)) != 0 {
		t.Fatalf("batchSave1 unexpected: status=%d body=%v", st, batchSave1)
	}
	st, batchSave2 := cli.json(http.MethodPost, "/api/v1/conversations/"+sourceGroup.ID+"/saved/batch", "tok-owner", map[string]any{
		"messageIds": msgIDs[1:5],
	})
	if st != http.StatusOK || int(batchSave2["savedCount"].(float64)) != 2 || int(batchSave2["skippedCount"].(float64)) != 2 {
		t.Fatalf("batchSave2 unexpected: status=%d body=%v", st, batchSave2)
	}

	// Retracting original bundle message clears forwardedBundle, deletes items & copied attachments, returns 409 on read, and hides from search.
	if st, _ := cli.json(http.MethodDelete, "/api/v1/conversations/"+general.ID+"/messages/"+bundleMsgID, "tok-owner", nil); st != http.StatusOK {
		t.Fatalf("retract bundle failed: %d", st)
	}
	if st, _ := cli.json(http.MethodGet, "/api/v1/conversations/"+general.ID+"/messages/"+bundleMsgID+"/forwarded-items", "tok-peer", nil); st != http.StatusConflict {
		t.Fatalf("expected 409 reading retracted bundle items, got %d", st)
	}
	if dlStatus, _, _ := cli.rawGet("/api/v1/conversations/"+general.ID+"/attachments/"+copiedAttID+"/content", "tok-peer"); dlStatus != http.StatusNotFound {
		t.Fatalf("expected 404 downloading retracted bundle attachment, got %d", dlStatus)
	}
	// Retracted messages cannot be merged-forwarded or batch-saved (409).
	if st, _ := cli.json(http.MethodPost, "/api/v1/conversations/"+general.ID+"/messages", "tok-owner", map[string]any{
		"clientMessageId": "retracted-src-bundle",
		"body":            "",
		"forwardBatchOf":  map[string]any{"conversationId": general.ID, "messageIds": []string{bundleMsgID}},
	}); st != http.StatusConflict {
		t.Fatalf("expected 409 merged-forwarding retracted message, got %d", st)
	}
	if st, _ := cli.json(http.MethodPost, "/api/v1/conversations/"+general.ID+"/saved/batch", "tok-owner", map[string]any{
		"messageIds": []string{bundleMsgID},
	}); st != http.StatusConflict {
		t.Fatalf("expected 409 batch-saving retracted message, got %d", st)
	}
	// Cloned copy remains completely intact after original bundle is retracted!
	st, clonedStillOK := cli.json(http.MethodGet, "/api/v1/conversations/"+general.ID+"/messages/"+clonedMsgID+"/forwarded-items?limit=10", "tok-peer", nil)
	if st != http.StatusOK || len(clonedStillOK["items"].([]any)) != 6 {
		t.Fatalf("expected cloned bundle to survive original retraction, got status=%d body=%v", st, clonedStillOK)
	}
}
