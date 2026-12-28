package eino

import (
	"context"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/middlewares/summarization"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"math"
	"time"
)

func (w *agentWorker) makeAgent(ctx context.Context) (adk.TypedAgent[*schema.AgenticMessage], error) {
	run, err := CurrentRun(ctx)
	if err != nil {
		return nil, err
	}
	imToolBuilder := &Tools{
		Store:            w.engine.Store,
		Lease:            w.lease,
		IM:               w.imc,
		Sandbox:          w.engine.Sandbox,
		SandboxToken:     w.engine.Config.SandboxToken,
		GatewayStreamURL: w.engine.Config.GatewayStreamURL,
		GatewayToken:     w.engine.Config.GatewayToken,
		OwnerID:          w.def.OwnerId,
		AgentID:          w.def.Id,
		FlagsFile:        w.engine.Config.FlagsFile,
		Authorize:        w.authorize,
		SupportsVision: func(checkCtx context.Context) bool {
			pc, cancel := context.WithTimeout(checkCtx, 2*time.Second)
			defer cancel()
			ping, pErr := safeGatewayPing(pc, w.engine.Gateway, w.engine.Config.GatewayToken, w.def.GetModelId())
			return pErr == nil && ping != nil && ping.Ready && ping.GetConfigured() && ping.GetEnabled() && ping.GetSupportsVision()
		},
	}
	if w.engine.presenceEnabled() || run.resume != nil && run.resume.Presence != nil && run.resume.Presence.Enabled {
		imToolBuilder.Presence = w.presence
	}
	presenceActive, err := imToolBuilder.initRunPresence(ctx, run)
	if err != nil {
		return nil, err
	}
	if presenceActive {
		imToolBuilder.Presence = w.presence
	} else {
		imToolBuilder.Presence = nil
	}

	availableTools := w.tools
	if presenceActive {
		if mentionsForRun(run) {
			availableTools, err = imToolBuilder.BuildIMWithMentions(fileDeliveryForRun(run))
		} else if fileDeliveryForRun(run) {
			availableTools, err = imToolBuilder.BuildIMWithFiles()
		} else {
			availableTools, err = imToolBuilder.BuildIM()
		}
		if err != nil {
			return nil, err
		}
	} else {
		if fileDeliveryForRun(run) {
			availableTools, err = imToolBuilder.BuildIMWithFiles()
			if err != nil {
				return nil, err
			}
		}
		if mentionsForRun(run) {
			availableTools, err = imToolBuilder.BuildIMWithMentions(fileDeliveryForRun(run))
			if err != nil {
				return nil, err
			}
		}
	}
	activeTools, err := toolsForRun(ctx, availableTools, run)
	if err != nil {
		return nil, err
	}
	var (
		mcpTools       []tool.BaseTool
		presenceTools  []tool.BaseTool
		unknownHandler func(context.Context, string, string) (string, error)
	)
	presenceMarketplaceActive := presenceActive && !run.isMarketplaceDisabled()
	if presenceActive {
		presenceTools, err = imToolBuilder.BuildPresenceTools()
		if err != nil {
			return nil, err
		}
		if presenceMarketplaceActive {
			unknownHandler = imToolBuilder.HandleUnknownMCPTool
		}
	} else {
		mcpTools, err = imToolBuilder.BuildMCPTools(ctx, run)
		if err != nil {
			return nil, err
		}
	}
	if contextProfile(run) == contextProfileV1 {
		budget, err := ParseContextBudgetSnapshot(run.ContextBudget)
		if err != nil {
			return nil, err
		}
		archive := &ContextArchive{Store: w.engine.Store, Lease: w.lease, IM: w.imc, Authorize: w.authorize}
		contextTools, err := archive.Tools(ctx)
		if err != nil {
			return nil, err
		}
		pageTool, err := w.tasks.backend.ReadPageTool()
		if err != nil {
			return nil, err
		}
		activeTools = append(activeTools, contextTools...)
		activeTools = append(activeTools, pageTool)
		if budget.WebSearch {
			webTools, err := imToolBuilder.BuildWebTools()
			if err != nil {
				return nil, err
			}
			activeTools = append(activeTools, webTools...)
		}
		if budget.ScheduledWakeups {
			scheduleTools, err := imToolBuilder.BuildScheduleTools(budget.DirectMessages)
			if err != nil {
				return nil, err
			}
			activeTools = append(activeTools, scheduleTools...)
		}
		if budget.DirectMessages {
			dmTools, err := imToolBuilder.BuildDirectMessageTools()
			if err != nil {
				return nil, err
			}
			activeTools = append(activeTools, dmTools...)
		}
		bundleTools, err := imToolBuilder.BuildForwardedBundleTools()
		if err != nil {
			return nil, err
		}
		activeTools = append(activeTools, bundleTools...)
		if budget.Vision {
			visionTools, err := imToolBuilder.BuildVisionTools()
			if err != nil {
				return nil, err
			}
			activeTools = append(activeTools, visionTools...)
		}
		if presenceActive {
			activeTools = append(activeTools, presenceTools...)
		} else {
			activeTools = append(activeTools, mcpTools...)
		}
		var agentName, agentDesc string
		if w.def != nil {
			agentName = w.def.Name
			agentDesc = w.def.Description
		}
		pipeline, err := NewContextPipeline(ctx, ContextPipelineConfig{
			Model:             w.gatewayModel,
			Budget:            budget,
			Backend:           archive,
			ArchivePath:       archive.Path,
			ArchiveToolPath:   archive.ArchiveToolPath,
			ArchiveTranscript: archive.ArchiveTranscript,
			AgentName:         agentName,
			AgentDescription:  agentDesc,
			LoadVisionImage: func(loadCtx context.Context, targetRun *Run, callID string) (*savedVisionImagePayload, error) {
				return loadVisionImageFromStore(loadCtx, w.engine.Store, targetRun, callID)
			},
		})
		if err != nil {
			return nil, err
		}
		handlers := []adk.TypedChatModelAgentMiddleware[*schema.AgenticMessage]{}
		if presenceMarketplaceActive {
			handlers = append(handlers, imToolBuilder.NewMCPDynamicToolMiddleware())
		}
		handlers = append(handlers, pipeline)
		handlers = append(handlers, w.tasks.handlers...)
		var instruction string
		if budget.HumanPresenceV3 {
			instruction = humanPresenceV3Instruction(w.def, budget, presenceActive, len(mcpTools) > 0, run.isMarketplaceDisabled())
		} else if budget.HumanPresenceV2 {
			instruction = humanPresenceV2Instruction(w.def, budget, presenceActive, len(mcpTools) > 0, run.isMarketplaceDisabled())
		} else {
			instruction = contextInstruction(w.def, budget)
			if budget.FileDelivery {
				instruction += fileDeliveryGuidance
			}
			if budget.StructuredMentions {
				instruction += mentionGuidance
			}
			if budget.WebSearch {
				instruction += webSearchGuidance
			}
			if budget.ScheduledWakeups {
				if budget.DirectMessages {
					instruction += autonomousScheduleGuidance
				} else {
					instruction += scheduleWakeupGuidance
				}
			}
			if budget.DirectMessages {
				instruction += directMessageGuidance
			}
			if presenceMarketplaceActive {
				instruction += presenceAndMarketplaceGuidance
			} else if presenceActive {
				instruction += nativePresenceOnlyGuidance
			} else if len(mcpTools) > 0 {
				instruction += marketplaceAppGuidance
			}
		}
		return adk.NewTypedChatModelAgent(ctx, &adk.TypedChatModelAgentConfig[*schema.AgenticMessage]{Name: "teamie_agent", Description: "A user-owned Teamie participant", Instruction: instruction, Model: w.gatewayModel, ToolsConfig: adk.ToolsConfig{ToolsNodeConfig: compose.ToolsNodeConfig{Tools: activeTools, ExecuteSequentially: true, UnknownToolsHandler: unknownHandler}}, MaxIterations: math.MaxInt, Handlers: handlers, ModelRetryConfig: pipeline.RetryConfig()})
	}
	if presenceActive {
		activeTools = append(activeTools, presenceTools...)
	} else {
		activeTools = append(activeTools, mcpTools...)
	}
	legacyInstruction := instruction(w.def)
	if presenceMarketplaceActive {
		legacyInstruction += presenceAndMarketplaceGuidance
	} else if presenceActive {
		legacyInstruction += nativePresenceOnlyGuidance
	} else if len(mcpTools) > 0 {
		legacyInstruction += marketplaceAppGuidance
	}
	trigger := summaryTrigger(int(w.contextWindow.Load()))
	finalize := finalizeSummary
	if run.toolProfile == v034ToolProfile {
		finalize = finalizeV034Summary
	}
	summaryFailovers := 1
	summary, err := summarization.NewTyped(ctx, &summarization.TypedConfig[*schema.AgenticMessage]{
		Model:           w.gatewayModel,
		ModelOptions:    []model.Option{model.WithAgenticToolChoice(&schema.AgenticToolChoice{Type: schema.ToolChoiceForbidden})},
		Trigger:         &summarization.TriggerCondition{ContextTokens: trigger, ContextMessages: 32},
		UserInstruction: summaryInstruction,
		Finalize:        finalize,
		Failover: &summarization.TypedFailoverConfig[*schema.AgenticMessage]{
			MaxRetries:     &summaryFailovers,
			ShouldFailover: retryEmptyLengthSummary,
		},
	})
	if err != nil {
		return nil, err
	}
	handlers := []adk.TypedChatModelAgentMiddleware[*schema.AgenticMessage]{}
	if presenceMarketplaceActive {
		handlers = append(handlers, imToolBuilder.NewMCPDynamicToolMiddleware())
	}
	handlers = append(handlers, summary)
	handlers = append(handlers, w.tasks.handlers...)
	return adk.NewTypedChatModelAgent(ctx, &adk.TypedChatModelAgentConfig[*schema.AgenticMessage]{Name: "teamie_agent", Description: "A user-owned Teamie participant", Instruction: legacyInstruction, Model: w.gatewayModel, ToolsConfig: adk.ToolsConfig{ToolsNodeConfig: compose.ToolsNodeConfig{Tools: activeTools, ExecuteSequentially: true, UnknownToolsHandler: unknownHandler}}, MaxIterations: math.MaxInt, Handlers: handlers})
}
