package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"teamie/services/sandbox/internal/domain"
)

// ReceiptRetention is the minimum retention age before completed durable receipts
// may be pruned when StateRoot reaches the directory entry ceiling.
const ReceiptRetention = domain.ReceiptRetention

var errStateCapacity = errors.New("sandbox state capacity reached")

func (s *Service) maxStateEntries() int {
	if s != nil && s.MaxStateEntries > 0 {
		return s.MaxStateEntries
	}
	return domain.DefaultMaxStateEntries
}

func (s *Service) receiptRetention() time.Duration {
	if s != nil && s.ReceiptRetention > 0 {
		return s.ReceiptRetention
	}
	return ReceiptRetention
}

func (s *Service) syncStateRoot() {
	dir, err := os.Open(s.StateRoot)
	if err != nil {
		return
	}
	_ = dir.Sync()
	_ = dir.Close()
}

// pruneExpiredNonTaskReceipts removes completed unary (*.json) and file (*.file.json)
// receipts older than receiptRetention. Completed receipts are immutable once written,
// so pruning them never requires cross-acquiring FileMu or TaskMu.
func (s *Service) pruneExpiredNonTaskReceipts(entries []os.DirEntry, now time.Time) int {
	retention := s.receiptRetention()
	removed := 0
	for _, entry := range entries {
		name := entry.Name()
		if name == "supervisor.lock" || strings.HasSuffix(name, ".task.json") || strings.HasSuffix(name, ".output") || !strings.HasSuffix(name, ".json") {
			continue
		}
		fullPath := filepath.Join(s.StateRoot, name)
		if strings.HasSuffix(name, ".file.json") {
			b, err := os.ReadFile(fullPath)
			if err != nil || len(b) > 65536 {
				continue
			}
			var fr fileReceipt
			if json.Unmarshal(b, &fr) != nil || fr.Version != 1 || fr.State != "complete" {
				continue
			}
			updatedAt := fr.UpdatedAt
			if updatedAt.IsZero() {
				info, statErr := entry.Info()
				if statErr != nil {
					continue
				}
				updatedAt = info.ModTime().UTC()
			}
			if now.Before(updatedAt.Add(retention)) {
				continue
			}
			if err := os.Remove(fullPath); err == nil || os.IsNotExist(err) {
				removed++
			}
			continue
		}
		b, err := os.ReadFile(fullPath)
		if err != nil || len(b) > 2*1024*1024 {
			continue
		}
		var r Receipt
		if json.Unmarshal(b, &r) != nil || r.State != "complete" || r.UpdatedAt.IsZero() {
			continue
		}
		if now.Before(r.UpdatedAt.Add(retention)) {
			continue
		}
		if err := os.Remove(fullPath); err == nil || os.IsNotExist(err) {
			removed++
		}
	}
	return removed
}

// pruneExpiredTaskReceiptsLocked removes terminal, container-cleaned, unobserved task
// receipts older than receiptRetention (and whose v2 output spool is already expired).
// Caller must hold s.TaskMu.
func (s *Service) pruneExpiredTaskReceiptsLocked(entries []os.DirEntry, now time.Time) int {
	retention := s.receiptRetention()
	removed := 0
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".task.json") {
			continue
		}
		key := strings.TrimSuffix(name, ".task.json")
		if s.observers[key] != nil {
			continue
		}
		t := s.Tasks[key]
		if t == nil {
			b, err := os.ReadFile(filepath.Join(s.StateRoot, name))
			if err != nil || len(b) > 2*1024*1024 {
				continue
			}
			var parsed taskReceipt
			if json.Unmarshal(b, &parsed) != nil || (parsed.Version != 1 && parsed.Version != 2) || !validID(parsed.AgentID) || !validID(parsed.TaskID) || taskKey(parsed.AgentID, parsed.TaskID) != key {
				continue
			}
			t = &parsed
		}
		if !terminalTask(t.State) || t.State == "unknown" || !t.CleanupDone {
			continue
		}
		ageRef := t.UpdatedAt
		if ageRef.IsZero() {
			info, statErr := entry.Info()
			if statErr != nil {
				continue
			}
			ageRef = info.ModTime().UTC()
		}
		if now.Before(ageRef.Add(retention)) {
			continue
		}
		if t.Version == 2 {
			if t.OutputExpiredAt == nil {
				if t.OutputExpiresAt != nil && now.Before(*t.OutputExpiresAt) {
					continue
				}
				if err := s.RetainOutputLocked(key, t, false); err != nil || t.OutputExpiredAt == nil {
					continue
				}
			}
			if _, statErr := os.Lstat(s.OutputPath(key)); statErr == nil || !os.IsNotExist(statErr) {
				continue
			}
		}
		if err := os.Remove(s.TaskPath(key)); err == nil || os.IsNotExist(err) {
			delete(s.Tasks, key)
			removed++
		}
	}
	return removed
}

// ensureStateCapacity checks StateRoot entry capacity, lazily pruning expired completed
// receipts when the ceiling is reached. Caller must NOT hold s.TaskMu.
func (s *Service) ensureStateCapacity() error {
	limit := s.maxStateEntries()
	entries, err := os.ReadDir(s.StateRoot)
	if err != nil {
		return err
	}
	if len(entries) < limit {
		return nil
	}
	now := s.OutputTime()
	if s.pruneExpiredNonTaskReceipts(entries, now) > 0 {
		s.syncStateRoot()
		entries, err = os.ReadDir(s.StateRoot)
		if err != nil {
			return err
		}
		if len(entries) < limit {
			return nil
		}
	}
	s.TaskMu.Lock()
	removedTasks := s.pruneExpiredTaskReceiptsLocked(entries, now)
	s.TaskMu.Unlock()
	if removedTasks > 0 {
		s.syncStateRoot()
		entries, err = os.ReadDir(s.StateRoot)
		if err != nil {
			return err
		}
		if len(entries) < limit {
			return nil
		}
	}
	return errStateCapacity
}

// ensureStateCapacityTaskLocked checks StateRoot entry capacity while s.TaskMu is already held.
func (s *Service) ensureStateCapacityTaskLocked() error {
	limit := s.maxStateEntries()
	entries, err := os.ReadDir(s.StateRoot)
	if err != nil {
		return err
	}
	if len(entries) < limit {
		return nil
	}
	now := s.OutputTime()
	removed := s.pruneExpiredNonTaskReceipts(entries, now)
	removed += s.pruneExpiredTaskReceiptsLocked(entries, now)
	if removed > 0 {
		s.syncStateRoot()
		entries, err = os.ReadDir(s.StateRoot)
		if err != nil {
			return err
		}
		if len(entries) < limit {
			return nil
		}
	}
	return errStateCapacity
}
