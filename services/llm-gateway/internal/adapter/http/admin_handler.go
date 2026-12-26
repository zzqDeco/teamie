package httpAdapter

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"go.uber.org/zap"
	gatewaygen "teamie/contracts/gen/agent/hertz_gen/agent/gateway"
	"teamie/contracts/gen/agent/hertz_gen/agent/modeltransport"
	"teamie/pkg/observability"
	"teamie/services/llm-gateway/internal/app"
	"teamie/services/llm-gateway/internal/domain"
)

func (a *Adapter) GetModelCatalog(ctx context.Context, _ *gatewaygen.GetModelCatalogReq) (*gatewaygen.ModelCatalogResp, error) {
	c, err := a.App.LoadConfig(ctx)
	if err != nil {
		return nil, err
	}
	effDefault := c.EffectiveDefaultModelID()
	items := make([]*gatewaygen.PublicModelOptionDTO, 0)
	for _, m := range c.Models {
		rm := c.ResolveModelProfile(m)
		if !rm.Available() {
			continue
		}
		items = append(items, &gatewaygen.PublicModelOptionDTO{
			ID:                  m.ID,
			DisplayName:         rm.DisplayName,
			Description:         m.Description,
			ContextWindowTokens: m.ContextWindow(),
			IsDefault:           m.ID == effDefault,
			SupportsVision:      m.SupportsVision,
		})
	}
	resp := &gatewaygen.ModelCatalogResp{
		Models: items,
	}
	if len(items) > 0 && effDefault != "" {
		resp.DefaultModelId = &effDefault
	}
	return resp, nil
}

func (a *Adapter) GetAdminModelConfig(ctx context.Context, _ *gatewaygen.GetAdminModelConfigReq) (*gatewaygen.AdminModelConfigResp, error) {
	c, err := a.App.LoadConfig(ctx)
	if err != nil {
		return nil, err
	}
	return a.adminModelConfigResp(ctx, c)
}

func (a *Adapter) UpdateAdminModelConfig(context.Context, *gatewaygen.UpdateAdminModelConfigReq) (*gatewaygen.AdminModelConfigResp, error) {
	return nil, domain.Err(409, "config_api_changed", "Refresh this page to update provider, model, routing or web search settings separately")
}

func (a *Adapter) UpdateAdminWebSearchConfig(ctx context.Context, req *gatewaygen.UpdateAdminWebSearchConfigReq) (*gatewaygen.AdminModelConfigResp, error) {
	if req == nil {
		return nil, domain.Err(400, "invalid_request", "Invalid web search configuration")
	}
	c, err := a.App.UpdateWebSearch(ctx, app.UpdateWebSearchInput{Enabled: req.Enabled, APIKey: req.ApiKey, ClearAPIKey: req.GetClearApiKey()})
	if err != nil {
		return nil, err
	}
	return a.adminMutationResp(ctx, c), nil
}

func (a *Adapter) UpdateAdminModelRouting(ctx context.Context, req *gatewaygen.UpdateAdminModelRoutingReq) (*gatewaygen.AdminModelConfigResp, error) {
	if req == nil {
		return nil, domain.Err(400, "invalid_request", "Invalid routing configuration")
	}
	c, err := a.App.UpdateRouting(ctx, req.DefaultModelId)
	if err != nil {
		return nil, err
	}
	return a.adminMutationResp(ctx, c), nil
}

func (a *Adapter) CreateAdminModelProvider(ctx context.Context, req *gatewaygen.CreateAdminModelProviderReq) (*gatewaygen.AdminModelConfigResp, error) {
	if req == nil {
		return nil, domain.Err(400, "invalid_request", "Invalid provider configuration")
	}
	c, err := a.App.CreateModelProvider(ctx, app.CreateModelProviderInput{
		ID:          req.GetID(),
		DisplayName: req.GetDisplayName(),
		BaseURL:     req.BaseUrl,
		APIKey:      req.ApiKey,
		Enabled:     req.Enabled,
	})
	if err != nil {
		return nil, err
	}
	return a.adminMutationResp(ctx, c), nil
}

func (a *Adapter) UpdateAdminModelProvider(ctx context.Context, req *gatewaygen.UpdateAdminModelProviderReq) (*gatewaygen.AdminModelConfigResp, error) {
	if req == nil {
		return nil, domain.Err(400, "invalid_request", "Invalid provider configuration")
	}
	c, err := a.App.UpdateModelProvider(ctx, app.UpdateModelProviderInput{
		ID:          req.ID,
		DisplayName: req.DisplayName,
		BaseURL:     req.BaseUrl,
		APIKey:      req.ApiKey,
		ClearAPIKey: req.GetClearApiKey(),
		Enabled:     req.Enabled,
	})
	if err != nil {
		return nil, err
	}
	return a.adminMutationResp(ctx, c), nil
}

func (a *Adapter) DeleteAdminModelProvider(ctx context.Context, req *gatewaygen.DeleteAdminModelProviderReq) (*gatewaygen.AdminModelConfigResp, error) {
	if req == nil {
		return nil, domain.Err(400, "invalid_request", "Invalid provider configuration")
	}
	c, err := a.App.DeleteModelProvider(ctx, req.ID)
	if err != nil {
		return nil, err
	}
	return a.adminMutationResp(ctx, c), nil
}

func (a *Adapter) CreateAdminModelProfile(ctx context.Context, req *gatewaygen.CreateAdminModelProfileReq) (*gatewaygen.AdminModelConfigResp, error) {
	if req == nil {
		return nil, domain.Err(400, "invalid_request", "Invalid model configuration")
	}
	c, err := a.App.CreateModelProfile(ctx, app.CreateModelProfileInput{
		ID:                  req.GetID(),
		ProviderID:          req.ProviderId,
		DisplayName:         req.GetDisplayName(),
		Description:         req.GetDescription(),
		Model:               req.Model,
		Enabled:             req.Enabled,
		SupportsVision:      req.GetSupportsVision(),
		ContextWindowTokens: req.ContextWindowTokens,
	})
	if err != nil {
		return nil, err
	}
	return a.adminMutationResp(ctx, c), nil
}

func (a *Adapter) UpdateAdminModelProfile(ctx context.Context, req *gatewaygen.UpdateAdminModelProfileReq) (*gatewaygen.AdminModelConfigResp, error) {
	if req == nil {
		return nil, domain.Err(400, "invalid_request", "Invalid model configuration")
	}
	c, err := a.App.UpdateModelProfile(ctx, app.UpdateModelProfileInput{
		ID:                  req.ID,
		ProviderID:          req.ProviderId,
		DisplayName:         req.DisplayName,
		Description:         req.Description,
		Model:               req.Model,
		Enabled:             req.Enabled,
		SupportsVision:      req.SupportsVision,
		ContextWindowTokens: req.ContextWindowTokens,
	})
	if err != nil {
		return nil, err
	}
	return a.adminMutationResp(ctx, c), nil
}

func (a *Adapter) DeleteAdminModelProfile(ctx context.Context, req *gatewaygen.DeleteAdminModelProfileReq) (*gatewaygen.AdminModelConfigResp, error) {
	if req == nil {
		return nil, domain.Err(400, "invalid_request", "Invalid model configuration")
	}
	c, err := a.App.DeleteModelProfile(ctx, req.ID)
	if err != nil {
		return nil, err
	}
	return a.adminMutationResp(ctx, c), nil
}

func (a *Adapter) TestAdminModelConfig(ctx context.Context, _ *gatewaygen.TestAdminModelConfigReq) (*gatewaygen.TestAdminModelConfigResp, error) {
	return a.testAdminModelConfigWithOwner(ctx, adminOwnerFromContext(ctx), "")
}

func (a *Adapter) TestAdminModelProfile(ctx context.Context, req *gatewaygen.TestAdminModelProfileReq) (*gatewaygen.TestAdminModelConfigResp, error) {
	if req == nil {
		return nil, domain.Err(400, "invalid_request", "Invalid model ID")
	}
	id := strings.TrimSpace(req.ID)
	if !domain.ValidModelID(id) {
		return nil, domain.Err(400, "invalid_request", "Invalid model ID")
	}
	return a.testAdminModelConfigWithOwner(ctx, adminOwnerFromContext(ctx), id)
}

func (a *Adapter) testAdminModelConfigWithOwner(ctx context.Context, owner, modelID string) (*gatewaygen.TestAdminModelConfigResp, error) {
	ctx = app.WithSingleAttemptTest(ctx)
	if modelID != "" {
		ctx = app.WithStrictRequestedModelID(ctx, modelID)
	}
	start := time.Now()
	raw, _ := json.Marshal(modeltransport.Request{
		Protocol: modeltransport.Version,
		Messages: json.RawMessage(`[{"role":"user","content_blocks":[{"type":"user_input_text","user_input_text":{"text":"Reply with OK."}}]}]`),
		Options:  json.RawMessage(`{"MaxTokens":8,"AgenticToolChoice":{"Type":"forbidden"}}`),
	})
	outcome := a.callOutcomeWithObservability(ctx, owner, "admin-test", "admin-test", start.UTC().Format("20060102T150405.000000000"), string(raw))
	recordErr := a.App.RecordModelTestOutcome(outcome)
	res := outcome.Result
	if !res.OK {
		if recordErr != nil {
			observability.L(ctx).Warn("Model test diagnostic write failed",
				zap.String("event.action", "model-test-record-failed"),
				zap.String("event.outcome", "failure"),
			)
		}
		return nil, domain.Err(res.StatusCode, res.ErrorCode, res.ErrorMessage)
	}
	if recordErr != nil {
		return nil, domain.ErrWithCause(503, "gateway_unavailable", "Model test diagnostic could not be recorded", recordErr)
	}
	latencyMS := time.Since(start).Milliseconds()
	if outcome.LatencyMS != nil {
		latencyMS = *outcome.LatencyMS
	}
	return &gatewaygen.TestAdminModelConfigResp{
		Ok:        true,
		Model:     outcome.ExercisedModel,
		LatencyMs: latencyMS,
	}, nil
}

func (a *Adapter) GetAdminModelGatewayOps(ctx context.Context, _ *gatewaygen.GetAdminModelGatewayOpsReq) (*gatewaygen.AdminModelGatewayOpsResp, error) {
	snap, err := a.App.OpsSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	providers := make([]*gatewaygen.AdminProviderOpsDTO, 0, len(snap.Providers))
	for _, p := range snap.Providers {
		dto := &gatewaygen.AdminProviderOpsDTO{
			ProviderId:          p.ProviderID,
			DisplayName:         p.DisplayName,
			Enabled:             p.Enabled,
			Configured:          p.Configured,
			ActiveWorkers:       int32(p.ActiveWorkers),
			MaxWorkers:          int32(p.MaxWorkers),
			QueuedRequests:      int32(p.QueuedRequests),
			MaxQueue:            int32(p.MaxQueue),
			CooldownActive:      p.CooldownActive,
			CooldownRemainingMs: p.CooldownRemainingMS,
			Consecutive429:      int32(p.Consecutive429),
		}
		if p.CooldownUntil != nil {
			s := p.CooldownUntil.UTC().Format(time.RFC3339Nano)
			dto.CooldownUntil = &s
		}
		providers = append(providers, dto)
	}
	models := make([]*gatewaygen.AdminModelOpsDTO, 0, len(snap.Models))
	for _, m := range snap.Models {
		dto := &gatewaygen.AdminModelOpsDTO{
			ModelId:          m.ModelID,
			ProviderId:       m.ProviderID,
			DisplayName:      m.DisplayName,
			EffectiveEnabled: m.EffectiveEnabled,
			IsDefault:        m.IsDefault,
			ActiveCalls:      int32(m.ActiveCalls),
		}
		if m.LastTest != nil {
			dto.LastTest = toModelLastTestDTO(*m.LastTest)
		}
		models = append(models, dto)
	}
	return &gatewaygen.AdminModelGatewayOpsResp{
		CapturedAt: snap.CapturedAt.UTC().Format(time.RFC3339Nano),
		Capacity: &gatewaygen.GatewayCapacityDTO{
			GlobalSlotsUsed:  int32(snap.Capacity.GlobalSlotsUsed),
			GlobalSlotsMax:   int32(snap.Capacity.GlobalSlotsMax),
			WebSlotsUsed:     int32(snap.Capacity.WebSlotsUsed),
			WebSlotsMax:      int32(snap.Capacity.WebSlotsMax),
			ActiveCallsTotal: int32(snap.Capacity.ActiveCallsTotal),
			QueuedTotal:      int32(snap.Capacity.QueuedTotal),
		},
		Providers: providers,
		Models:    models,
	}, nil
}

func (a *Adapter) GetAdminModelGatewayUsage(ctx context.Context, req *gatewaygen.GetAdminModelGatewayUsageReq) (*gatewaygen.AdminModelGatewayUsageResp, error) {
	var rawWindow, rawProviderID, rawModelID, rawIncludeAdminTests string
	if req != nil {
		rawWindow = req.GetWindow()
		rawProviderID = req.GetProviderId()
		rawModelID = req.GetModelId()
		rawIncludeAdminTests = req.GetIncludeAdminTests()
	}
	report, err := a.App.QueryUsage(ctx, rawWindow, rawProviderID, rawModelID, rawIncludeAdminTests)
	if err != nil {
		return nil, err
	}
	summary := &gatewaygen.GatewayUsageSummaryDTO{
		TotalCalls:          report.Summary.TotalCalls,
		SuccessCalls:        report.Summary.SuccessCalls,
		ErrorCalls:          report.Summary.ErrorCalls,
		CanceledCalls:       report.Summary.CanceledCalls,
		RateLimitedCalls:    report.Summary.RateLimitedCalls,
		BusyRejectedCalls:   report.Summary.BusyRejectedCalls,
		FallbackCalls:       report.Summary.FallbackCalls,
		RetriedCalls:        report.Summary.RetriedCalls,
		RetryRecoveredCalls: report.Summary.RetryRecoveredCalls,
		SuccessRate:         report.Summary.SuccessRate,
		PromptTokens:        report.Summary.PromptTokens,
		CompletionTokens:    report.Summary.CompletionTokens,
		TotalTokens:         report.Summary.TotalTokens,
		AvgLatencyMs:        report.Summary.AvgLatencyMS,
		P50LatencyMs:        report.Summary.P50LatencyMS,
		P95LatencyMs:        report.Summary.P95LatencyMS,
		AvgQueueWaitMs:      report.Summary.AvgQueueWaitMS,
	}
	if report.Summary.P95FirstTokenMS != nil {
		v := *report.Summary.P95FirstTokenMS
		summary.P95FirstTokenMs = &v
	}
	series := make([]*gatewaygen.GatewayUsageBucketDTO, 0, len(report.Timeseries))
	for _, b := range report.Timeseries {
		series = append(series, &gatewaygen.GatewayUsageBucketDTO{
			BucketStart:      b.BucketStart.UTC().Format(time.RFC3339),
			TotalCalls:       b.TotalCalls,
			SuccessCalls:     b.SuccessCalls,
			ErrorCalls:       b.ErrorCalls,
			CanceledCalls:    b.CanceledCalls,
			RateLimitedCalls: b.RateLimitedCalls,
			PromptTokens:     b.PromptTokens,
			CompletionTokens: b.CompletionTokens,
			AvgLatencyMs:     b.AvgLatencyMS,
		})
	}
	byProvider := make([]*gatewaygen.GatewayProviderUsageDTO, 0, len(report.ByProvider))
	for _, p := range report.ByProvider {
		byProvider = append(byProvider, &gatewaygen.GatewayProviderUsageDTO{
			ProviderId:       p.ProviderID,
			ProviderName:     p.ProviderName,
			Deleted:          p.Deleted,
			TotalCalls:       p.TotalCalls,
			SuccessCalls:     p.SuccessCalls,
			ErrorCalls:       p.ErrorCalls,
			CanceledCalls:    p.CanceledCalls,
			RateLimitedCalls: p.RateLimitedCalls,
			RetriedCalls:     p.RetriedCalls,
			SuccessRate:      p.SuccessRate,
			PromptTokens:     p.PromptTokens,
			CompletionTokens: p.CompletionTokens,
			AvgLatencyMs:     p.AvgLatencyMS,
			P95LatencyMs:     p.P95LatencyMS,
		})
	}
	byModel := make([]*gatewaygen.GatewayModelUsageDTO, 0, len(report.ByModel))
	for _, m := range report.ByModel {
		dto := &gatewaygen.GatewayModelUsageDTO{
			ModelId:          m.ModelID,
			ModelName:        m.ModelName,
			ProviderId:       m.ProviderID,
			ProviderName:     m.ProviderName,
			Deleted:          m.Deleted,
			TotalCalls:       m.TotalCalls,
			SuccessCalls:     m.SuccessCalls,
			ErrorCalls:       m.ErrorCalls,
			CanceledCalls:    m.CanceledCalls,
			RateLimitedCalls: m.RateLimitedCalls,
			FallbackCalls:    m.FallbackCalls,
			RetriedCalls:     m.RetriedCalls,
			SuccessRate:      m.SuccessRate,
			PromptTokens:     m.PromptTokens,
			CompletionTokens: m.CompletionTokens,
			AvgLatencyMs:     m.AvgLatencyMS,
			P50LatencyMs:     m.P50LatencyMS,
			P95LatencyMs:     m.P95LatencyMS,
		}
		if m.P95FirstTokenMS != nil {
			v := *m.P95FirstTokenMS
			dto.P95FirstTokenMs = &v
		}
		if m.LastErrorCode != "" {
			code := m.LastErrorCode
			dto.LastErrorCode = &code
		}
		if m.LastErrorAt != nil {
			at := m.LastErrorAt.UTC().Format(time.RFC3339Nano)
			dto.LastErrorAt = &at
		}
		byModel = append(byModel, dto)
	}
	errs := make([]*gatewaygen.GatewayUsageErrorDTO, 0, len(report.Errors))
	for _, e := range report.Errors {
		errs = append(errs, &gatewaygen.GatewayUsageErrorDTO{
			ErrorCode:  e.ErrorCode,
			Count:      e.Count,
			Share:      e.Share,
			LastSeenAt: e.LastSeenAt.UTC().Format(time.RFC3339Nano),
		})
	}
	return &gatewaygen.AdminModelGatewayUsageResp{
		Window:           report.Window,
		From:             report.From.UTC().Format(time.RFC3339Nano),
		To:               report.To.UTC().Format(time.RFC3339Nano),
		BucketSeconds:    report.BucketSeconds,
		RetentionDays:    report.RetentionDays,
		RetentionMaxRows: report.RetentionMaxRows,
		Summary:          summary,
		Timeseries:       series,
		ByProvider:       byProvider,
		ByModel:          byModel,
		Errors:           errs,
	}, nil
}
