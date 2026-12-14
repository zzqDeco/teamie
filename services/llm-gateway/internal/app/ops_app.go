package app

import (
	"context"
	"sort"
	"strings"
	"time"

	"teamie/services/llm-gateway/internal/domain"
)

// WithUsageAnalyticsStore overrides the read-only usage analytics persistence port.
func WithUsageAnalyticsStore(store domain.UsageAnalyticsStore) Option {
	return func(s *Service) {
		s.UsageAnalytics = store
	}
}

func (s *Service) usageAnalyticsStore() domain.UsageAnalyticsStore {
	if s.UsageAnalytics != nil {
		return s.UsageAnalytics
	}
	if us, ok := s.Store.(domain.UsageAnalyticsStore); ok {
		return us
	}
	return nil
}

// OpsSnapshot returns a privacy-safe real-time operational snapshot of capacity,
// per-provider virtual worker queues/cooldowns, and per-model in-flight load on
// the active gateway instance.
func (s *Service) OpsSnapshot(ctx context.Context) (domain.GatewayOpsSnapshot, error) {
	s.ensureInit()
	settings, err := s.Store.Load(ctx)
	if err != nil {
		return domain.GatewayOpsSnapshot{}, err
	}
	tests, err := s.LoadModelTests(ctx)
	if err != nil {
		tests = nil
	}

	now := time.Now().UTC()
	s.mu.Lock()
	globalUsed := 0
	globalMax := DefaultMaxConcurrentCalls
	if s.slots != nil {
		globalUsed = len(s.slots)
		globalMax = cap(s.slots)
	}
	webUsed := 0
	webMax := 4
	if s.webSlots != nil {
		webUsed = len(s.webSlots)
		webMax = cap(s.webSlots)
	}
	maxWorkers, maxQueue := s.effectiveProviderWorkersLocked()
	activeByModel := make(map[string]int)
	activeModelCalls := 0
	for _, call := range s.active {
		if call.web {
			continue
		}
		activeModelCalls++
		if call.modelID != "" {
			activeByModel[call.modelID]++
		}
	}
	type gateSnap struct {
		active         int
		queued         int
		cooldownUntil  time.Time
		consecutive429 int
	}
	gateByProvider := make(map[string]gateSnap, len(s.providers))
	queuedTotal := 0
	for key, g := range s.providers {
		if g == nil {
			continue
		}
		qLen := len(g.waiters)
		queuedTotal += qLen
		if strings.HasPrefix(key, "provider:") {
			pid := strings.TrimPrefix(key, "provider:")
			gateByProvider[pid] = gateSnap{
				active:         g.active,
				queued:         qLen,
				cooldownUntil:  g.cooldownUntil,
				consecutive429: g.consecutive429,
			}
		}
	}
	s.mu.Unlock()

	providers := make([]domain.ProviderOpsSnapshot, 0, len(settings.Providers))
	for _, p := range settings.Providers {
		displayName := strings.TrimSpace(p.DisplayName)
		if displayName == "" {
			displayName = p.ID
		}
		snap := domain.ProviderOpsSnapshot{
			ProviderID:  p.ID,
			DisplayName: displayName,
			Enabled:     p.Enabled,
			Configured:  p.Configured(),
			MaxWorkers:  maxWorkers,
			MaxQueue:    maxQueue,
		}
		if g, ok := gateByProvider[p.ID]; ok {
			snap.ActiveWorkers = g.active
			snap.QueuedRequests = g.queued
			if g.cooldownUntil.After(now) {
				untilUTC := g.cooldownUntil.UTC()
				snap.CooldownActive = true
				snap.CooldownUntil = &untilUTC
				snap.CooldownRemainingMS = max(g.cooldownUntil.Sub(now).Milliseconds(), int64(1))
				snap.Consecutive429 = g.consecutive429
			}
		}
		providers = append(providers, snap)
	}

	effDefault := settings.EffectiveDefaultModelID()
	models := make([]domain.ModelOpsSnapshot, 0, len(settings.Models))
	for _, m := range settings.Models {
		rm := settings.ResolveModelProfile(m)
		ms := domain.ModelOpsSnapshot{
			ModelID:          m.ID,
			ProviderID:       m.ProviderID,
			DisplayName:      rm.DisplayName,
			EffectiveEnabled: rm.Enabled,
			IsDefault:        m.ID == effDefault && effDefault != "",
			ActiveCalls:      activeByModel[m.ID],
		}
		if rec, ok := settings.FreshModelTest(m, tests); ok {
			recCopy := rec
			ms.LastTest = &recCopy
		}
		models = append(models, ms)
	}

	return domain.GatewayOpsSnapshot{
		CapturedAt: now,
		Capacity: domain.GatewayCapacitySnapshot{
			GlobalSlotsUsed:  globalUsed,
			GlobalSlotsMax:   globalMax,
			WebSlotsUsed:     webUsed,
			WebSlotsMax:      webMax,
			ActiveCallsTotal: activeModelCalls,
			QueuedTotal:      queuedTotal,
		},
		Providers: providers,
		Models:    models,
	}, nil
}

// QueryUsage validates administrator analytics filters, executes the bounded SQL
// aggregation, and enriches provider/model display names and archive flags from
// the current catalog snapshot.
func (s *Service) QueryUsage(ctx context.Context, rawWindow, rawProviderID, rawModelID, rawIncludeAdminTests string) (domain.UsageReport, error) {
	s.ensureInit()
	q, err := domain.ParseUsageQuery(time.Now().UTC(), rawWindow, rawProviderID, rawModelID, rawIncludeAdminTests)
	if err != nil {
		return domain.UsageReport{}, err
	}
	analytics := s.usageAnalyticsStore()
	if analytics == nil {
		return domain.UsageReport{}, domain.Err(503, "usage_unavailable", "Usage analytics store is unavailable")
	}
	settings, err := s.Store.Load(ctx)
	if err != nil {
		return domain.UsageReport{}, err
	}
	if q.ProviderID != "" {
		for _, m := range settings.Models {
			if m.ProviderID == q.ProviderID {
				q.ProviderModelIDs = append(q.ProviderModelIDs, m.ID)
			}
		}
	}
	report, err := analytics.QueryUsage(ctx, q)
	if err != nil {
		return domain.UsageReport{}, domain.ErrWithCause(503, "usage_unavailable", "Usage analytics could not be loaded", err)
	}

	provNameByID := make(map[string]string, len(settings.Providers))
	for _, p := range settings.Providers {
		name := strings.TrimSpace(p.DisplayName)
		if name == "" {
			name = p.ID
		}
		provNameByID[p.ID] = name
	}
	modelByID := make(map[string]domain.ModelProfile, len(settings.Models))
	for _, m := range settings.Models {
		modelByID[m.ID] = m
	}

	for i := range report.ByProvider {
		pid := strings.TrimSpace(report.ByProvider[i].ProviderID)
		if name, ok := provNameByID[pid]; ok {
			report.ByProvider[i].ProviderName = name
			report.ByProvider[i].Deleted = false
		} else {
			report.ByProvider[i].Deleted = true
			if pid == "" {
				report.ByProvider[i].ProviderName = "未归属供应商（历史）"
			} else {
				report.ByProvider[i].ProviderName = pid
			}
		}
	}
	for i := range report.ByModel {
		mid := strings.TrimSpace(report.ByModel[i].ModelID)
		if m, ok := modelByID[mid]; ok {
			rm := settings.ResolveModelProfile(m)
			report.ByModel[i].ModelName = rm.DisplayName
			report.ByModel[i].Deleted = false
			if report.ByModel[i].ProviderID == "" {
				report.ByModel[i].ProviderID = m.ProviderID
			}
			if pname, pOK := provNameByID[report.ByModel[i].ProviderID]; pOK {
				report.ByModel[i].ProviderName = pname
			} else {
				report.ByModel[i].ProviderName = rm.ProviderDisplayName
			}
		} else {
			report.ByModel[i].Deleted = true
			if mid == "" {
				report.ByModel[i].ModelName = "未知模型"
			} else {
				report.ByModel[i].ModelName = mid
			}
			pid := strings.TrimSpace(report.ByModel[i].ProviderID)
			if pname, pOK := provNameByID[pid]; pOK {
				report.ByModel[i].ProviderName = pname
			} else if pid != "" {
				report.ByModel[i].ProviderName = pid
			} else {
				report.ByModel[i].ProviderName = "—"
			}
		}
	}

	// Ensure deterministic secondary ordering when call counts tie.
	sort.Slice(report.ByProvider, func(i, j int) bool {
		if report.ByProvider[i].TotalCalls != report.ByProvider[j].TotalCalls {
			return report.ByProvider[i].TotalCalls > report.ByProvider[j].TotalCalls
		}
		return report.ByProvider[i].ProviderID < report.ByProvider[j].ProviderID
	})
	sort.Slice(report.ByModel, func(i, j int) bool {
		if report.ByModel[i].TotalCalls != report.ByModel[j].TotalCalls {
			return report.ByModel[i].TotalCalls > report.ByModel[j].TotalCalls
		}
		return report.ByModel[i].ModelID < report.ByModel[j].ModelID
	})

	return report, nil
}
