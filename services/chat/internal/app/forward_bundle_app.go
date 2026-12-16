package app

import (
	"context"
	"slices"

	"teamie/services/chat/internal/domain"
)

func (s *Service) lookupDirectBundleParticipantNames(ctx context.Context, userID, sourceConvID string) []string {
	if s.Identity == nil {
		return nil
	}
	srcConv, err := s.Conversations.ConversationAccess(ctx, sourceConvID, userID)
	if err != nil || srcConv.Type != "direct" || len(srcConv.MemberIDs) == 0 {
		return nil
	}
	users, err := s.Identity.Users(ctx, srcConv.MemberIDs)
	if err != nil {
		return nil
	}
	byID := make(map[string]string, len(users))
	for _, u := range users {
		byID[u.ID] = u.DisplayName
	}
	names := make([]string, 0, len(srcConv.MemberIDs))
	for _, id := range srcConv.MemberIDs {
		if name := byID[id]; name != "" {
			names = append(names, name)
		}
	}
	return names
}

func (s *Service) authorizeForwardBatchSources(
	ctx context.Context,
	userID string,
	target domain.Conversation,
	batch domain.ForwardBatchSource,
	scope forwardSourceScope,
) (domain.Conversation, []domain.Message, error) {
	if !scope.exists {
		return domain.Conversation{}, nil, domain.ErrNotFound()
	}
	if !scope.sameWorkspace {
		if _, err := s.Conversations.ConversationAccess(ctx, batch.ConversationID, userID); err != nil {
			return domain.Conversation{}, nil, err
		}
		return domain.Conversation{}, nil, domain.ErrForwardCrossWorkspace()
	}
	sourceConv := target
	if batch.ConversationID != target.ID {
		var err error
		sourceConv, err = s.Conversations.ConversationAccess(ctx, batch.ConversationID, userID)
		if err != nil {
			return domain.Conversation{}, nil, err
		}
	}
	sources, err := s.Messages.GetMessagesByIDsOrdered(ctx, batch.ConversationID, batch.MessageIDs)
	if err != nil {
		return domain.Conversation{}, nil, err
	}
	if len(sources) != len(batch.MessageIDs) {
		return domain.Conversation{}, nil, domain.ErrNotFound()
	}
	for _, src := range sources {
		if src.RetractedAt != nil {
			return domain.Conversation{}, nil, domain.ErrRetractedMessageUnavailable()
		}
	}
	return sourceConv, sources, nil
}

func (s *Service) materializeMergedForwardBundle(
	ctx context.Context,
	sourceConv domain.Conversation,
	directNames []string,
	sources []domain.Message,
	targetConversationID, targetMessageID, forwarderID string,
) (domain.ForwardedBundleSummary, error) {
	copySources := make([]domain.ForwardAttachmentCopySource, 0)
	var totalBytes int64
	addCopy := func(msgID string, atts []domain.Attachment) error {
		for _, att := range atts {
			if len(copySources) >= domain.MaxMergedForwardAttachments {
				return domain.ErrForwardAttachmentLimit()
			}
			totalBytes += int64(att.SizeBytes)
			if totalBytes > domain.MaxMergedForwardAttachmentBytes {
				return domain.ErrForwardAttachmentLimit()
			}
			copySources = append(copySources, domain.ForwardAttachmentCopySource{
				SourceMessageID: msgID,
				Attachment:      att,
			})
		}
		return nil
	}
	for _, src := range sources {
		if err := addCopy(src.ID, src.Attachments); err != nil {
			return domain.ForwardedBundleSummary{}, err
		}
		if src.Forwarded != nil {
			if err := addCopy(src.ID, src.Forwarded.Attachments); err != nil {
				return domain.ForwardedBundleSummary{}, err
			}
		}
	}
	copiedBySrcID, err := s.Messages.CopyForwardAttachmentsBatch(
		ctx, sourceConv.ID, targetConversationID, targetMessageID, forwarderID, copySources,
	)
	if err != nil {
		return domain.ForwardedBundleSummary{}, err
	}
	remapAtts := func(atts []domain.Attachment) []domain.Attachment {
		if len(atts) == 0 {
			return nil
		}
		out := make([]domain.Attachment, 0, len(atts))
		for _, att := range atts {
			out = append(out, copiedBySrcID[att.ID])
		}
		return out
	}

	items := make([]domain.ForwardedBundleItem, 0, len(sources))
	for i, src := range sources {
		mentions := domain.CanonicalMentions(src.Mentions)
		if len(mentions) == 0 {
			mentions = nil
		}
		var nestedFwd *domain.ForwardedSnapshot
		if src.Forwarded != nil {
			snap := *src.Forwarded
			snap.Mentions = domain.CanonicalMentions(snap.Mentions)
			if len(snap.Mentions) == 0 {
				snap.Mentions = nil
			}
			snap.Attachments = remapAtts(snap.Attachments)
			nestedFwd = &snap
		}
		var nestedBundle *domain.ForwardedBundleSummary
		if src.ForwardedBundle != nil {
			b := *src.ForwardedBundle
			b.Preview = append([]domain.ForwardedBundlePreviewItem(nil), b.Preview...)
			nestedBundle = &b
		}
		items = append(items, domain.ForwardedBundleItem{
			ItemIndex:       int64(i),
			SourceMessageID: src.ID,
			SenderID:        src.SenderID,
			SenderName:      src.SenderName,
			SenderKind:      src.SenderKind,
			CreatedAt:       src.CreatedAt.UTC(),
			Body:            src.Body,
			Mentions:        mentions,
			Attachments:     remapAtts(src.Attachments),
			Forwarded:       nestedFwd,
			ForwardedBundle: nestedBundle,
		})
	}
	title := domain.BuildBundleTitle(sourceConv, directNames)
	summary := domain.BuildBundleSummary(title, sourceConv.ID, sourceConv.Type, items, int64(len(copySources)))
	if err = s.Messages.SetMessageForwardedBundle(ctx, targetMessageID, summary, items); err != nil {
		return domain.ForwardedBundleSummary{}, err
	}
	return summary, nil
}

// cloneBundleForSingleForward handles single-forwarding an existing merged-forward
// message, keeping nesting strictly bounded to one level while copying target-owned
// attachments cleanly.
func (s *Service) cloneBundleForSingleForward(
	ctx context.Context,
	sourceMessage domain.Message,
	targetConversationID, targetMessageID, forwarderID string,
) (domain.ForwardedBundleSummary, error) {
	origItems, err := s.Messages.ListAllForwardedBundleItems(ctx, sourceMessage.ID)
	if err != nil {
		return domain.ForwardedBundleSummary{}, err
	}
	copySources := make([]domain.ForwardAttachmentCopySource, 0)
	var totalBytes int64
	addCopy := func(atts []domain.Attachment) error {
		for _, att := range atts {
			if len(copySources) >= domain.MaxMergedForwardAttachments {
				return domain.ErrForwardAttachmentLimit()
			}
			totalBytes += int64(att.SizeBytes)
			if totalBytes > domain.MaxMergedForwardAttachmentBytes {
				return domain.ErrForwardAttachmentLimit()
			}
			copySources = append(copySources, domain.ForwardAttachmentCopySource{
				SourceMessageID: sourceMessage.ID,
				Attachment:      att,
			})
		}
		return nil
	}
	for _, it := range origItems {
		if err = addCopy(it.Attachments); err != nil {
			return domain.ForwardedBundleSummary{}, err
		}
		if it.Forwarded != nil {
			if err = addCopy(it.Forwarded.Attachments); err != nil {
				return domain.ForwardedBundleSummary{}, err
			}
		}
	}
	copiedBySrcID, err := s.Messages.CopyForwardAttachmentsBatch(
		ctx, sourceMessage.ConversationID, targetConversationID, targetMessageID, forwarderID, copySources,
	)
	if err != nil {
		return domain.ForwardedBundleSummary{}, err
	}
	remapAtts := func(atts []domain.Attachment) []domain.Attachment {
		if len(atts) == 0 {
			return nil
		}
		out := make([]domain.Attachment, 0, len(atts))
		for _, att := range atts {
			out = append(out, copiedBySrcID[att.ID])
		}
		return out
	}
	clonedItems := make([]domain.ForwardedBundleItem, len(origItems))
	for i, it := range origItems {
		cloned := it
		cloned.ItemIndex = int64(i)
		cloned.Attachments = remapAtts(it.Attachments)
		if it.Forwarded != nil {
			nf := *it.Forwarded
			nf.Attachments = remapAtts(nf.Attachments)
			cloned.Forwarded = &nf
		}
		clonedItems[i] = cloned
	}
	summary := *sourceMessage.ForwardedBundle
	summary.Preview = append([]domain.ForwardedBundlePreviewItem(nil), summary.Preview...)
	summary.AttachmentCount = int64(len(copySources))
	if err = s.Messages.SetMessageForwardedBundle(ctx, targetMessageID, summary, clonedItems); err != nil {
		return domain.ForwardedBundleSummary{}, err
	}
	return summary, nil
}

// ListForwardedBundleItems returns one paginated slice of immutable historical
// items inside a merged-forward message under the target conversation ACL.
func (s *Service) ListForwardedBundleItems(ctx context.Context, userID, conversationID, messageID string, afterIndex int64, limit int) (domain.ForwardedBundlePage, error) {
	if afterIndex < -1 || limit < 1 || limit > 100 {
		return domain.ForwardedBundlePage{}, domain.Err(400, "invalid_query", "Invalid forwarded items pagination parameters")
	}
	var page domain.ForwardedBundlePage
	err := s.Tx.WithinTx(ctx, func(txCtx context.Context) error {
		if err := s.lockConversationRead(txCtx, userID, conversationID); err != nil {
			return err
		}
		m, err := s.Messages.GetMessage(txCtx, conversationID, messageID)
		if err != nil {
			return err
		}
		if m.RetractedAt != nil {
			return domain.ErrRetractedMessageUnavailable()
		}
		if m.ForwardedBundle == nil {
			return domain.ErrNotFound()
		}
		items, hasMore, err := s.Messages.ListForwardedBundleItems(txCtx, messageID, afterIndex, limit)
		if err != nil {
			return err
		}
		page.Summary = *m.ForwardedBundle
		page.Items = items
		page.HasMore = hasMore
		if hasMore && len(items) > 0 {
			next := items[len(items)-1].ItemIndex
			page.NextAfterIndex = &next
		}
		return nil
	})
	return page, err
}

// BatchSaveMessages privately saves 1..500 unique unretracted messages in one
// conversation atomically, skipping already-saved entries idempotently.
func (s *Service) BatchSaveMessages(ctx context.Context, userID, conversationID string, messageIDs []string) (domain.BatchSaveResult, error) {
	if err := s.requireFlag("im.messages.save"); err != nil {
		return domain.BatchSaveResult{}, err
	}
	if err := domain.ValidateBatchSaveMessageIDs(messageIDs); err != nil {
		return domain.BatchSaveResult{}, err
	}
	var out domain.BatchSaveResult
	err := s.Tx.WithinTx(ctx, func(txCtx context.Context) error {
		if err := s.lockConversationRead(txCtx, userID, conversationID); err != nil {
			return err
		}
		if err := s.Tx.LockSavedItems(txCtx, userID); err != nil {
			return err
		}
		msgs, err := s.Messages.GetMessagesByIDsOrdered(txCtx, conversationID, messageIDs)
		if err != nil {
			return err
		}
		if len(msgs) != len(messageIDs) {
			return domain.ErrNotFound()
		}
		for _, m := range msgs {
			if m.RetractedAt != nil {
				return domain.ErrRetractedMessageUnavailable()
			}
		}
		existing, err := s.Messages.FindSavedIDs(txCtx, userID, messageIDs)
		if err != nil {
			return err
		}
		toInsert := make([]string, 0, len(messageIDs))
		for _, id := range messageIDs {
			if !slices.Contains(existing, id) {
				toInsert = append(toInsert, id)
			}
		}
		out.SkippedCount = int64(len(messageIDs) - len(toInsert))
		if len(toInsert) == 0 {
			out.Saved = []domain.SavedMarker{}
			return nil
		}
		currentCount, err := s.Messages.CountSaved(txCtx, userID)
		if err != nil {
			return err
		}
		if currentCount+len(toInsert) > domain.SavedItemsPerUser {
			return domain.ErrSavedLimit()
		}
		inserted, err := s.Messages.InsertSavedBatch(txCtx, userID, conversationID, toInsert)
		if err != nil {
			return err
		}
		out.Saved = inserted
		out.SavedCount = int64(len(inserted))
		for i := range inserted {
			marker := inserted[i]
			if fanErr := s.fanoutSaved(txCtx, userID, conversationID, marker.MessageID, &marker); fanErr != nil {
				return fanErr
			}
		}
		return nil
	})
	return out, err
}
