package eino

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"strings"
	"teamie/services/agent-runtime/internal/domain"
)

var ErrLeaseLost = domain.ErrLeaseLost

var ErrReplayConflict = domain.ErrReplayConflict

var ErrMixedInputRunOwnership = domain.ErrMixedInputRunOwnership

type Store struct {
	DB          domain.RuntimeRepository
	Coordinator func(im domain.IMGateway) domain.ScheduleCoordinator
}

type Lease = domain.Lease

type MentionSpan = domain.MentionSpan

type ForwardedMessage = domain.ForwardedMessage

type ForwardedBundlePreviewItem = domain.ForwardedBundlePreviewItem

type ForwardedBundleSummary = domain.ForwardedBundleSummary

type AttachmentImage = domain.AttachmentImage

type Input struct {
	EventID            string                  `json:"eventId"`
	WorkspaceID        string                  `json:"workspaceId"`
	ConversationID     string                  `json:"conversationId"`
	MessageID          string                  `json:"messageId"`
	SenderID           string                  `json:"senderId"`
	SenderName         string                  `json:"senderName"`
	SenderKind         string                  `json:"senderKind"`
	Body               string                  `json:"body"`
	Attachments        []Attachment            `json:"attachments,omitempty"`
	Mentions           []MentionSpan           `json:"mentions,omitempty"`
	ReplyToID          string                  `json:"replyToId,omitempty"`
	Forwarded          *ForwardedMessage       `json:"forwarded,omitempty"`
	ForwardedBundle    *ForwardedBundleSummary `json:"forwardedBundle,omitempty"`
	BroadcastAddressed bool                    `json:"broadcastAddressed,omitempty"`
	Seq                int64                   `json:"seq"`
	CreatedAt          string                  `json:"createdAt"`
	Kind               string                  `json:"kind,omitempty"`
	TaskID             string                  `json:"taskId,omitempty"`
	ScheduleID         string                  `json:"scheduleId,omitempty"`
	NotificationID     string                  `json:"notificationId,omitempty"`
	Status             string                  `json:"status,omitempty"`
	ParentRunID        string                  `json:"parentRunId,omitempty"`
	SourceRefs         []InputSource           `json:"sourceRefs,omitempty"`
	SourceOverflow     bool                    `json:"sourceOverflow,omitempty"`
}

func (in Input) AddressedTo(agentID string) bool {
	return toDomainInput(in).AddressedTo(agentID)
}

func digest(b []byte) string { return domain.Digest(b) }

func toDomainInput(in Input) domain.Input {
	return domain.Input{
		EventID:            in.EventID,
		WorkspaceID:        in.WorkspaceID,
		ConversationID:     in.ConversationID,
		MessageID:          in.MessageID,
		SenderID:           in.SenderID,
		SenderName:         in.SenderName,
		SenderKind:         in.SenderKind,
		Body:               in.Body,
		Attachments:        in.Attachments,
		Mentions:           in.Mentions,
		ReplyToID:          in.ReplyToID,
		Forwarded:          in.Forwarded,
		ForwardedBundle:    in.ForwardedBundle,
		BroadcastAddressed: in.BroadcastAddressed,
		Seq:                in.Seq,
		CreatedAt:          in.CreatedAt,
		Kind:               in.Kind,
		TaskID:             in.TaskID,
		ScheduleID:         in.ScheduleID,
		NotificationID:     in.NotificationID,
		Status:             in.Status,
		ParentRunID:        in.ParentRunID,
		SourceRefs:         in.SourceRefs,
		SourceOverflow:     in.SourceOverflow,
	}
}

func toDomainInputs(inputs []Input) []domain.Input {
	out := make([]domain.Input, len(inputs))
	for i, in := range inputs {
		out[i] = toDomainInput(in)
	}
	return out
}

func (s *Store) Repo() domain.RuntimeRepository {
	if s == nil {
		return nil
	}
	return s.DB
}

func (s *Store) ScheduleCoordinator(im domain.IMGateway) domain.ScheduleCoordinator {
	if s != nil && s.Coordinator != nil {
		return s.Coordinator(im)
	}
	return nil
}

func (s *Store) Acquire(ctx context.Context, agentID, owner string) (*Lease, error) {
	return s.Repo().AcquireLease(ctx, agentID, owner)
}

func (s *Store) Renew(ctx context.Context, l *Lease) error {
	return s.Repo().RenewLease(ctx, l)
}

func (s *Store) Release(ctx context.Context, l *Lease) {
	s.Repo().ReleaseLease(ctx, l)
}

func (s *Store) CheckLease(ctx context.Context, l *Lease) error {
	if coord := s.ScheduleCoordinator(nil); coord != nil {
		return coord.ValidateLease(ctx, l)
	}
	return s.Repo().CheckLease(ctx, l)
}

func (s *Store) Cursor(ctx context.Context, l *Lease) (string, error) {
	if coord := s.ScheduleCoordinator(nil); coord != nil {
		return coord.GetInboxCursor(ctx, l)
	}
	return s.Repo().GetCursor(ctx, l)
}

func (s *Store) Ingest(ctx context.Context, l *Lease, cursor string, inputs []Input) error {
	if coord := s.ScheduleCoordinator(nil); coord != nil {
		return coord.IngestInboxInputs(ctx, l, cursor, toDomainInputs(inputs))
	}
	return s.Repo().IngestInputs(ctx, l, cursor, toDomainInputs(inputs))
}

func (s *Store) ReadReceiptInputs(ctx context.Context, l *Lease, after, through string, limit int) (domain.ReadReceiptInputPage, error) {
	return s.Repo().ListReadReceiptInputs(ctx, l, after, through, limit)
}

func (s *Store) Pending(ctx context.Context, l *Lease) ([]Input, error) {
	raws, err := s.DB.ListPendingInputs(ctx, l.AgentID)
	if err != nil {
		return nil, err
	}
	out := make([]Input, 0, len(raws))
	for _, b := range raws {
		var in Input
		if err = json.Unmarshal(b, &in); err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, nil
}

func (s *Store) Skip(ctx context.Context, l *Lease, id string) error {
	if coord := s.ScheduleCoordinator(nil); coord != nil {
		return coord.SkipInboxInput(ctx, l, id)
	}
	return s.Repo().SkipInput(ctx, l, id)
}

func (s *Store) StartRun(ctx context.Context, l *Lease, inputs []Input) (*Run, error) {
	return s.StartRunWithContextPolicy(ctx, l, inputs, contextProfileLegacy, json.RawMessage(`{}`))
}

// Admission chooses a context policy only for a new logical Run. Recovery
// always restores the persisted policy and budget, regardless of live flags.
func (s *Store) StartRunWithContextPolicy(ctx context.Context, l *Lease, inputs []Input, profile string, budget json.RawMessage) (*Run, error) {
	if len(inputs) == 0 {
		return nil, errors.New("empty run")
	}
	candidateIDs := make([]string, len(inputs))
	for i, in := range inputs {
		candidateIDs[i] = in.EventID
	}
	r := &Run{ID: uuid.NewString(), Attempt: uuid.NewString(), AgentID: l.AgentID, Inputs: inputs}
	runID, inputsJSON, contextHead, acceptanceHead, contextProfile, contextBudget, resumed, err := s.DB.StartOrResumeRun(
		ctx,
		l,
		candidateIDs,
		r.ID,
		r.Attempt,
		func() (string, []byte, string, json.RawMessage, []string, error) {
			var (
				canonProfile string
				canonBudget  json.RawMessage
				err          error
			)
			if coord := s.ScheduleCoordinator(nil); coord != nil {
				canonProfile, canonBudget, err = coord.ResolveRunContextPolicy(profile, budget)
			} else {
				canonProfile, canonBudget, err = canonicalContextPolicy(profile, budget)
			}
			if err != nil {
				return "", nil, "", nil, nil, err
			}
			b, err := json.Marshal(inputs)
			if err != nil {
				return "", nil, "", nil, nil, err
			}
			ids := make([]string, len(inputs))
			for i, in := range inputs {
				ids[i] = in.EventID
			}
			return strings.Join(ids, ","), b, canonProfile, canonBudget, ids, nil
		},
	)
	if err != nil {
		return nil, err
	}
	r.ID = runID
	r.resumed = resumed
	r.ContextHead = contextHead
	r.AcceptanceHead = acceptanceHead
	r.ContextProfile = contextProfile
	r.ContextBudget = contextBudget
	if resumed {
		if err = json.Unmarshal(inputsJSON, &r.Inputs); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (s *Store) FinishRun(ctx context.Context, l *Lease, r *Run, state, safeError string, retry bool) error {
	return s.DB.FinishRun(ctx, l, r.ID, state, safeError, retry)
}

func (s *Store) CachedModel(ctx context.Context, r *Run, step int, hash string) ([]byte, error) {
	return s.DB.GetCachedModelCall(ctx, r.ID, step, hash)
}

func (s *Store) RecordedModelStepAdmission(ctx context.Context, r *Run, step int) (string, string, bool, error) {
	if s == nil || s.DB == nil || r == nil || r.ID == "" || step < 1 {
		return "", "", false, nil
	}
	raw, decisionRaw, err := s.DB.GetModelStepAndRecovery(ctx, r.ID, step)
	if err != nil {
		return "", "", false, err
	}
	if len(raw) == 0 && len(decisionRaw) == 0 {
		return "", "", false, nil
	}
	if len(raw) > 0 {
		msg, decodeErr := decodeAgenticMessage(raw)
		if decodeErr != nil {
			return "", "", false, decodeErr
		}
		if adm, ok := extractRecordedAdmissionMetadata(msg); ok {
			return adm.ConfigID, adm.CounterMode, true, nil
		}
	}
	if len(decisionRaw) > 0 {
		var decision contextRecoveryDecision
		if unmarshalErr := json.Unmarshal(decisionRaw, &decision); unmarshalErr != nil {
			return "", "", false, unmarshalErr
		}
		if decision.CounterMode != "" || decision.AdmissionConfigID != "" {
			return strings.TrimSpace(decision.AdmissionConfigID), strings.TrimSpace(decision.CounterMode), true, nil
		}
		if id := strings.TrimSpace(decision.ConfigID); id != "" {
			return id, "", true, nil
		}
	}
	return "", "", true, nil
}

func (s *Store) RecordedModelStepDispatchedAt(ctx context.Context, r *Run, step int) (string, bool, error) {
	if s == nil || s.DB == nil || r == nil || r.ID == "" || step < 1 {
		return "", false, nil
	}
	raw, decisionRaw, err := s.DB.GetModelStepAndRecovery(ctx, r.ID, step)
	if err != nil {
		return "", false, err
	}
	if len(raw) == 0 && len(decisionRaw) == 0 {
		return "", false, nil
	}
	if len(raw) > 0 {
		msg, decodeErr := decodeAgenticMessage(raw)
		if decodeErr != nil {
			return "", false, decodeErr
		}
		if ts, ok := extractRecordedDispatchedAt(msg); ok {
			return ts, true, nil
		}
	}
	if len(decisionRaw) > 0 {
		var decision contextRecoveryDecision
		if unmarshalErr := json.Unmarshal(decisionRaw, &decision); unmarshalErr != nil {
			return "", false, unmarshalErr
		}
		if ts := strings.TrimSpace(decision.DispatchedAt); ts != "" {
			return ts, true, nil
		}
	}
	return "", true, nil
}

func (s *Store) RecordedModelStepConfigID(ctx context.Context, r *Run, step int) (string, bool) {
	if s == nil || s.DB == nil || r == nil || r.ID == "" || step < 1 {
		return "", false
	}
	raw, decisionRaw, err := s.DB.GetModelStepAndRecovery(ctx, r.ID, step)
	if err != nil || (len(raw) == 0 && len(decisionRaw) == 0) {
		return "", false
	}
	if len(raw) > 0 {
		if msg, decodeErr := decodeAgenticMessage(raw); decodeErr == nil {
			if id, ok := extractRecordedModelConfigID(msg); ok {
				return id, true
			}
			if adm, ok := extractRecordedAdmissionMetadata(msg); ok && adm.ConfigID != "" {
				return adm.ConfigID, true
			}
		}
	}
	if len(decisionRaw) > 0 {
		var decision contextRecoveryDecision
		if json.Unmarshal(decisionRaw, &decision) == nil {
			if id := strings.TrimSpace(decision.ConfigID); id != "" {
				return id, true
			}
			if id := strings.TrimSpace(decision.AdmissionConfigID); id != "" {
				return id, true
			}
		}
	}
	return "", true
}

func (s *Store) SaveModel(ctx context.Context, l *Lease, r *Run, step int, hash string, b []byte) error {
	return s.DB.SaveModelCall(ctx, l, r.ID, step, hash, b)
}

func (s *Store) ToolIntent(ctx context.Context, l *Lease, r *Run, id, name string, payload []byte) ([]byte, error) {
	if id == "" {
		return nil, errors.New("tool call has no identity")
	}
	return s.DB.RecordToolIntent(ctx, l, r.ID, id, name, digest(payload))
}

func (s *Store) ToolResult(ctx context.Context, l *Lease, r *Run, id string, b []byte) error {
	return s.DB.RecordToolResult(ctx, l, r.ID, id, b)
}

// InvalidateRun abandons a replay whose source was revoked or changed. Unrelated
// inputs get a fresh run; they must not inherit the abandoned model/tool tape.
func (s *Store) InvalidateRun(ctx context.Context, l *Lease, r *Run, invalid []string) error {
	return s.DB.InvalidateRun(ctx, l, r.ID, invalid)
}
