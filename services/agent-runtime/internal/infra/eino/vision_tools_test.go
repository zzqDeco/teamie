package eino

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"
	"teamie/contracts/gen/agent/hertz_gen/agent/modeltransport"
	wire "teamie/contracts/gen/agent/kitex_gen/agent"
	"teamie/services/agent-runtime/internal/infra/pg"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 180, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeTestJPEGWithComment(t *testing.T, w, h int, comment string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 120, G: 180, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	// Insert a JPEG COM marker (FF FE) immediately after SOI (FF D8).
	if len(raw) > 2 && comment != "" {
		c := []byte(comment)
		segLen := len(c) + 2
		var out bytes.Buffer
		out.Write(raw[:2])
		out.Write([]byte{0xFF, 0xFE, byte(segLen >> 8), byte(segLen)})
		out.Write(c)
		out.Write(raw[2:])
		return out.Bytes()
	}
	return raw
}

func TestNormalizeVisionImageScalesStripsMetadataAndRejectsInvalid(t *testing.T) {
	// 1. Small PNG stays crisp PNG without upscaling.
	smallPNG := makeTestPNG(t, 120, 80)
	out, mime, w, h, err := normalizeVisionImage(smallPNG, "image/png")
	if err != nil || mime != "image/png" || w != 120 || h != 80 || len(out) == 0 {
		t.Fatalf("unexpected small PNG normalize: mime=%s w=%d h=%d len=%d err=%v", mime, w, h, len(out), err)
	}

	// 2. Oversized JPEG downscales to max edge 1568 and strips COM metadata.
	bigJPG := makeTestJPEGWithComment(t, 2000, 1000, "SECRET_EXIF_COMMENT_XYZ")
	out, mime, w, h, err = normalizeVisionImage(bigJPG, "image/jpeg")
	if err != nil || mime != "image/jpeg" || w != 1568 || h != 784 {
		t.Fatalf("unexpected big JPEG normalize: mime=%s w=%d h=%d err=%v", mime, w, h, err)
	}
	if bytes.Contains(out, []byte("SECRET_EXIF_COMMENT_XYZ")) {
		t.Fatal("normalizeVisionImage preserved raw JPEG comment metadata")
	}

	// 3. GIF decodes and re-encodes to JPEG cleanly.
	var gifBuf bytes.Buffer
	pal := color.Palette{color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}}
	gImg := image.NewPaletted(image.Rect(0, 0, 64, 64), pal)
	if err := gif.Encode(&gifBuf, gImg, nil); err != nil {
		t.Fatal(err)
	}
	if out, mime, w, h, err = normalizeVisionImage(gifBuf.Bytes(), "image/gif"); err != nil || mime != "image/jpeg" || w != 64 || h != 64 || len(out) == 0 {
		t.Fatalf("unexpected GIF normalize: mime=%s w=%d h=%d err=%v", mime, w, h, err)
	}

	// 4. Unsupported MIME and corrupt bytes fail closed.
	if _, _, _, _, err = normalizeVisionImage([]byte("<svg></svg>"), "image/svg+xml"); err == nil {
		t.Fatal("expected SVG to be rejected")
	}
	if _, _, _, _, err = normalizeVisionImage([]byte("not-an-image"), "image/png"); err == nil {
		t.Fatal("expected corrupt PNG bytes to be rejected")
	}
}

func TestVisionSchema17BudgetAndEndToEndEphemeralReplay(t *testing.T) {
	if runtimeSchemaVersion != 17 || !strings.Contains(pg.SchemaV17SQL, "< 17") || !strings.Contains(pg.SchemaV17SQL, "VALUES(17)") {
		t.Fatalf("expected RuntimeSchemaVersion=17 and 017_vision_inputs.sql writer fence, got %d", runtimeSchemaVersion)
	}
	defaultSnap := DefaultContextBudgetSnapshot()
	if defaultSnap.Vision {
		t.Fatal("expected DefaultContextBudgetSnapshot().Vision to default to false")
	}

	imgBytes := makeTestPNG(t, 64, 64)
	imgSHA := digest(imgBytes)

	for _, streaming := range []bool{false, true} {
		modeName := "unary"
		if streaming {
			modeName = "stream"
		}
		t.Run(modeName, func(t *testing.T) {
			ctx := context.Background()
			s := testStore(t)
			if _, err := s.DB.Exec(ctx, contextRecoverySchemaSQL); err != nil {
				t.Fatal(err)
			}
			agentID := uuid.NewString()
			lease, err := s.Acquire(ctx, agentID, "vision-e2e-test")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { s.Release(context.Background(), lease) })
			wsID := uuid.NewString()
			convID := uuid.NewString()
			msgID := uuid.NewString()
			senderID := uuid.NewString()
			attID := uuid.NewString()
			inputs := []Input{{EventID: "1", WorkspaceID: wsID, ConversationID: convID, MessageID: msgID, SenderID: senderID, Body: "看下这张报错截图"}}
			if err = s.Ingest(ctx, lease, "1", inputs); err != nil {
				t.Fatal(err)
			}
			run, err := s.StartRun(ctx, lease, inputs)
			if err != nil {
				t.Fatal(err)
			}
			visionRaw, err := newRunContextBudget(65536, runContextBudgetOptions{FileDelivery: true, StructuredMentions: true, WebSearch: true, ScheduledWakeups: true, DirectMessages: true, ConversationalStyle: true, HumanPresenceV2: true, HumanPresenceV3: true, Vision: true})
			if err != nil {
				t.Fatal(err)
			}
			budget, err := ParseContextBudgetSnapshot(visionRaw)
			if err != nil || !budget.Vision || !budget.HumanPresenceV3 {
				t.Fatalf("expected Vision=true and HumanPresenceV3=true, got %+v (%v)", budget, err)
			}
			run.ContextProfile = contextProfileV1
			run.ContextBudget = visionRaw
			if _, err = s.DB.Exec(ctx, `UPDATE runtime_runs SET context_profile=$2, context_budget=$3 WHERE id=$1`, run.ID, run.ContextProfile, visionRaw); err != nil {
				t.Fatal(err)
			}

			var retracted atomic.Bool
			var liveSupportsVision atomic.Bool
			liveSupportsVision.Store(true)

			imSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/api/v1/bootstrap":
					_ = json.NewEncoder(w).Encode(map[string]any{
						"workspaces":    []map[string]string{{"id": wsID}},
						"conversations": []map[string]string{{"id": convID, "workspaceId": wsID}},
					})
				case r.Method == http.MethodGet && r.URL.Path == "/api/v1/conversations/"+convID+"/messages/"+msgID:
					var recTime *string
					if retracted.Load() {
						now := time.Now().UTC().Format(time.RFC3339)
						recTime = &now
					}
					msg := Message{
						ID:             msgID,
						ConversationID: convID,
						SenderID:       run.Inputs[0].SenderID,
						SenderKind:     "human",
						Body:           "看下这张报错截图",
						RetractedAt:    recTime,
						Attachments: []Attachment{{
							ID:        attID,
							Filename:  "error.png",
							MediaType: "image/png",
							SizeBytes: len(imgBytes),
							SHA256:    imgSHA,
						}},
					}
					if retracted.Load() {
						msg.Body = ""
						msg.Attachments = nil
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"message": msg})
				case r.Method == http.MethodGet && r.URL.Path == "/api/v1/conversations/"+convID+"/attachments/"+attID+"/content":
					w.Header().Set("Content-Type", "image/png")
					_, _ = w.Write(imgBytes)
				default:
					w.WriteHeader(404)
				}
			}))
			defer imSrv.Close()

			imc := &IM{BaseURL: imSrv.URL, token: "fixture-token", expiry: time.Now().Add(time.Hour)}
			imTools := &Tools{
				Store:     s,
				Lease:     lease,
				IM:        imc,
				AgentID:   lease.AgentID,
				OwnerID:   "owner-1",
				FlagsFile: "",
				SupportsVision: func(context.Context) bool {
					return liveSupportsVision.Load()
				},
			}
			visionTools, err := imTools.BuildVisionTools()
			if err != nil {
				t.Fatal(err)
			}

			var mu sync.Mutex
			var seenImages []int
			var callCount atomic.Int32
			configID := modeltransport.CountingConfigID("https://provider.example/v1", "vision-test")
			var normalizedB64 string

			gwSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var call modeltransport.CallRequest
				var env modeltransport.Request
				var msgs []*schema.AgenticMessage
				if err := json.NewDecoder(r.Body).Decode(&call); err != nil ||
					json.Unmarshal([]byte(call.RequestJSON), &env) != nil ||
					(&schema.HumanReadableSerializer{}).Unmarshal(env.Messages, &msgs) != nil {
					t.Error("failed to decode gateway call")
					w.WriteHeader(400)
					return
				}
				imgCount := 0
				for _, m := range msgs {
					for _, b := range m.ContentBlocks {
						if b != nil && b.UserInputImage != nil {
							imgCount++
							if b.UserInputImage.Base64Data != "" {
								normalizedB64 = b.UserInputImage.Base64Data
							}
						}
					}
				}
				mu.Lock()
				seenImages = append(seenImages, imgCount)
				mu.Unlock()

				var resp *schema.AgenticMessage
				if callCount.Add(1) == 1 {
					args, _ := json.Marshal(viewImageArgs{ConversationID: convID, MessageID: msgID, AttachmentID: attID})
					resp = &schema.AgenticMessage{
						Role: schema.AgenticRoleTypeAssistant,
						ContentBlocks: []*schema.ContentBlock{
							schema.NewContentBlock(&schema.FunctionToolCall{CallID: "view-img-1", Name: "im_view_image", Arguments: string(args)}),
						},
					}
				} else {
					resp = assistantText("VISION_OK")
				}
				raw, _ := (&schema.HumanReadableSerializer{}).Marshal(resp)
				w.Header().Set(modeltransport.ModelConfigIDHeader, configID)
				if r.URL.Path == modeltransport.StreamPath {
					_ = json.NewEncoder(w).Encode(map[string]string{"type": "chunk", "responseJson": string(raw), "modelConfigId": configID})
					_ = json.NewEncoder(w).Encode(map[string]string{"type": "done", "modelConfigId": configID})
					return
				}
				text := string(raw)
				_ = json.NewEncoder(w).Encode(&wire.GatewayChatResponse{Ok: true, ResponseJson: &text, ModelConfigId: &configID})
			}))
			defer gwSrv.Close()

			gwClient, err := newGatewayHTTPClient(nil, gwSrv.URL+modeltransport.StreamPath)
			if err != nil {
				t.Fatal(err)
			}
			gateway := &GatewayModel{
				Store:         s,
				Lease:         lease,
				AgentID:       lease.AgentID,
				Client:        gwClient,
				StreamURL:     gwSrv.URL + modeltransport.StreamPath,
				ModelConfigID: func() string { return configID },
			}
			fixedNow := time.Date(2026, 12, 27, 2, 0, 0, 0, time.UTC)
			newPipeline := func() *ContextPipeline {
				archive := &pipelineArchiveFixture{}
				p, pErr := NewContextPipeline(context.Background(), ContextPipelineConfig{
					Model:             gateway,
					Budget:            budget,
					Backend:           archive,
					ArchivePath:       archive.path,
					ArchiveTranscript: archive.transcript,
					AgentName:         "林工",
					AgentDescription:  "多模态伙伴",
					Clock:             func() time.Time { return fixedNow },
					LoadVisionImage: func(loadCtx context.Context, targetRun *Run, callID string) (*savedVisionImagePayload, error) {
						return loadVisionImageFromStore(loadCtx, s, targetRun, callID)
					},
				})
				if pErr != nil {
					t.Fatal(pErr)
				}
				return p
			}

			runAttempt := func(targetRun *Run) (string, error) {
				attemptCtx := WithRun(context.Background(), targetRun)
				p := newPipeline()
				agent, aErr := adk.NewTypedChatModelAgent(attemptCtx, &adk.TypedChatModelAgentConfig[*schema.AgenticMessage]{
					Name:          "vision_agent",
					Instruction:   "Trusted policy.",
					Model:         gateway,
					ToolsConfig:   adk.ToolsConfig{ToolsNodeConfig: compose.ToolsNodeConfig{Tools: append([]tool.BaseTool{}, visionTools...), ExecuteSequentially: true}},
					MaxIterations: 3,
					Handlers: []adk.TypedChatModelAgentMiddleware[*schema.AgenticMessage]{
						p,
						&nativeToolReceipts{Store: s, Lease: lease},
					},
					ModelRetryConfig: p.RetryConfig(),
				})
				if aErr != nil {
					return "", aErr
				}
				iter := agent.Run(attemptCtx, &adk.TypedAgentInput[*schema.AgenticMessage]{
					Messages:        inputMessagesForRun(targetRun),
					EnableStreaming: streaming,
				})
				var last string
				for {
					ev, ok := iter.Next()
					if !ok {
						break
					}
					if ev == nil {
						continue
					}
					if ev.Err != nil {
						return last, ev.Err
					}
					if ev.Output != nil && ev.Output.MessageOutput != nil {
						msg, mErr := ev.Output.MessageOutput.GetMessage()
						if mErr != nil {
							return last, mErr
						}
						if msg != nil && msg.Role == schema.AgenticRoleTypeAssistant {
							last = agenticText(msg)
						}
					}
				}
				return last, nil
			}

			// 1. Live run: step 1 sees 0 images and calls im_view_image; step 2 sees 1 ephemeral image and completes.
			finalText, err := runAttempt(run)
			if err != nil || !strings.Contains(finalText, "VISION_OK") {
				t.Fatalf("live vision turn failed: text=%q err=%v", finalText, err)
			}
			mu.Lock()
			gotSeen := append([]int(nil), seenImages...)
			mu.Unlock()
			if len(gotSeen) != 2 || gotSeen[0] != 0 || gotSeen[1] != 1 {
				t.Fatalf("expected step1=0 images and step2=1 image, got %v", gotSeen)
			}
			if normalizedB64 == "" {
				t.Fatal("expected normalized base64 image in step 2 request")
			}
			if _, err := base64.StdEncoding.DecodeString(normalizedB64); err != nil {
				t.Fatalf("invalid base64 image payload: %v", err)
			}

			// 2. Durable session events must NEVER store _teamie_ephemeral_vision or raw image base64.
			if count(t, s, `SELECT count(*) FROM runtime_session_events WHERE payload::text LIKE '%_teamie_ephemeral_vision%'`) != 0 {
				t.Fatal("ephemeral vision marker leaked into runtime_session_events")
			}
			if count(t, s, `SELECT count(*) FROM runtime_session_events WHERE position($1 in convert_from(payload,'UTF8')) > 0`, normalizedB64[:min(32, len(normalizedB64))]) != 0 {
				t.Fatal("image base64 bytes leaked into runtime_session_events")
			}

			// 3. Crash replay reuses persisted model & tool receipts with ZERO live calls.
			callsBefore := callCount.Load()
			replayed := &Run{ID: run.ID, Attempt: run.Attempt, AgentID: run.AgentID, Inputs: run.Inputs, ContextProfile: run.ContextProfile, ContextBudget: run.ContextBudget, Front: run.Front}
			replayedText, err := runAttempt(replayed)
			if err != nil || !strings.Contains(replayedText, "VISION_OK") {
				t.Fatalf("vision replay failed: text=%q err=%v", replayedText, err)
			}
			if callCount.Load() != callsBefore {
				t.Fatalf("replay made live gateway calls: before=%d after=%d", callsBefore, callCount.Load())
			}

			// 4. Cached replay fails closed when source message is retracted.
			retracted.Store(true)
			retractedReplay := &Run{ID: run.ID, Attempt: run.Attempt, AgentID: run.AgentID, Inputs: run.Inputs, ContextProfile: run.ContextProfile, ContextBudget: run.ContextBudget, Front: run.Front}
			if _, err = runAttempt(retractedReplay); err == nil {
				t.Fatal("expected retracted source message to deny cached im_view_image replay")
			}

			// 5. Turn 2 boundary does NOT re-hydrate Turn 1's image.
			p := newPipeline()
			turn2Msgs := []*schema.AgenticMessage{
				schema.UserAgenticMessage("turn 1 input"),
				&schema.AgenticMessage{
					Role:          schema.AgenticRoleTypeAssistant,
					ContentBlocks: []*schema.ContentBlock{schema.NewContentBlock(&schema.FunctionToolCall{CallID: "view-img-1", Name: "im_view_image", Arguments: "{}"})},
				},
				&schema.AgenticMessage{
					Role: schema.AgenticRoleTypeUser,
					ContentBlocks: []*schema.ContentBlock{
						schema.NewContentBlock(&schema.FunctionToolResult{
							CallID:  "view-img-1",
							Name:    "im_view_image",
							Content: []*schema.FunctionToolResultContentBlock{{Type: schema.FunctionToolResultContentBlockTypeText, Text: &schema.UserInputText{Text: `{"ok":true,"data":{"attached":true,"attachmentId":"` + attID + `"}}`}}},
						}),
					},
				},
				schema.UserAgenticMessage("turn 2 unrelated message"),
			}
			turn2Msg, err := hydrateCurrentTurnVisionMessage(WithRun(context.Background(), run), turn2Msgs, p.cfg.LoadVisionImage, 4)
			if err != nil || turn2Msg != nil {
				t.Fatalf("turn 2 unexpectedly re-hydrated turn 1 image: msg=%v err=%v", turn2Msg, err)
			}
		})
	}
}
