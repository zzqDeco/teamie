package eino

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
	"strings"
	"sync"
	"teamie/services/agent-runtime/internal/domain"
	"time"
)

type SessionStore[M adk.MessageType] struct {
	Store    *Store
	Lease    *Lease
	mu       sync.Mutex
	run      *Run
	targets  []string
	Revision int64
}

func (s *SessionStore[M]) AppendEvents(ctx context.Context, sessionID string, events []*adk.SessionEvent[M]) error {
	// Native Eino flushes terminal events/checkpoints after cancellation. Keep
	// values and lease fencing while bounding the independent persistence work.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	r, e := CurrentRun(ctx)
	if e != nil {
		return e
	}
	if sessionID != "agent:"+s.Lease.AgentID {
		return errors.New("session scope mismatch")
	}
	ser := &schema.HumanReadableSerializer{}
	items := make([]domain.SessionEventWrite, 0, len(events))
	for _, event := range events {
		if event == nil || event.EventID == "" {
			return adk.ErrInvalidEventID
		}
		if e = adk.NormalizeSessionEventKind(event); e != nil {
			return e
		}
		b, err := ser.Marshal(event)
		if err != nil {
			return err
		}
		items = append(items, domain.SessionEventWrite{
			EventID: event.EventID,
			Kind:    string(event.Kind),
			Payload: b,
			Hash:    digest(b),
		})
	}
	duplicate, err := s.Store.DB.AppendSessionEvents(ctx, s.Lease, sessionID, r.ID, r.Attempt, items)
	if duplicate {
		return adk.ErrDuplicateEventID
	}
	return err
}

func (s *SessionStore[M]) LoadEvents(ctx context.Context, sessionID string, req *adk.LoadSessionEventsRequest) (*adk.LoadSessionEventsResult[M], error) {
	r, e := CurrentRun(ctx)
	if e != nil {
		return nil, e
	}
	if sessionID != "agent:"+s.Lease.AgentID {
		return nil, errors.New("session scope mismatch")
	}
	if req == nil {
		req = &adk.LoadSessionEventsRequest{}
	}
	kinds := make([]string, 0, len(req.Kinds))
	for _, k := range req.Kinds {
		kinds = append(kinds, string(k))
	}
	payloads, outOfRange, err := s.Store.DB.LoadSessionEventPayloads(ctx, sessionID, r.ID, r.Attempt, r.ContextHead, r.AcceptanceHead, req.After, kinds, req.Limit, req.Reverse)
	if outOfRange {
		return nil, adk.ErrEventIDOutOfRange
	}
	if err != nil {
		return nil, err
	}
	out := &adk.LoadSessionEventsResult[M]{Events: make([]*adk.SessionEvent[M], 0, len(payloads))}
	for _, b := range payloads {
		event := new(adk.SessionEvent[M])
		if e = decodeSessionPayload(b, event); e != nil {
			return nil, e
		}
		out.Events = append(out.Events, event)
		out.Next = event.EventID
	}
	return out, nil
}

func (s *SessionStore[M]) Get(ctx context.Context, id string) ([]byte, bool, error) {
	if !strings.Contains(id, s.Lease.AgentID) {
		return nil, false, errors.New("checkpoint scope mismatch")
	}
	b, metadata, ok, e := s.Store.DB.GetCheckpoint(ctx, id)
	if !ok || e != nil {
		return nil, false, e
	}
	if strings.HasPrefix(id, "turnloop:") {
		var m checkpointMetadata
		if json.Unmarshal(metadata, &m) != nil || m.Version != nativeRuntimeVersion {
			return nil, false, nil
		}
	}
	return b, true, nil
}

func (s *SessionStore[M]) Set(ctx context.Context, id string, b []byte) error {
	// Native Eino flushes terminal events/checkpoints after cancellation. Keep
	// values and lease fencing while bounding the independent persistence work.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	if !strings.Contains(id, s.Lease.AgentID) {
		return errors.New("checkpoint scope mismatch")
	}
	return s.Store.DB.SetCheckpoint(ctx, s.Lease, id, b, s.metadata())
}

func (s *SessionStore[M]) Delete(ctx context.Context, id string) error {
	// Native Eino flushes terminal events/checkpoints after cancellation. Keep
	// values and lease fencing while bounding the independent persistence work.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	if !strings.Contains(id, s.Lease.AgentID) {
		return errors.New("checkpoint scope mismatch")
	}
	return s.Store.DB.DeleteCheckpoint(ctx, s.Lease, id)
}
