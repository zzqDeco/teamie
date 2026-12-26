package gateway_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/cloudwego/eino/schema"
	gatewaygen "teamie/contracts/gen/agent/hertz_gen/agent/gateway"
	"teamie/contracts/gen/agent/hertz_gen/agent/modeltransport"
	"teamie/contracts/gen/agent/kitex_gen/agent"
	"teamie/services/llm-gateway/internal/app"
	"teamie/services/llm-gateway/internal/domain"
	rpcx "teamie/services/llm-gateway/internal/infra/rpcclient"
)

func TestGatewayVisionCapabilityGuardsAndMultimodalForwarding(t *testing.T) {
	const testKey = "sk-vision-fixture-secret-key"
	const sampleB64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

	var mu sync.Mutex
	var capturedBodies []string
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		capturedBodies = append(capturedBodies, string(raw))
		mu.Unlock()

		var req struct {
			Stream bool `json:"stream"`
		}
		_ = json.Unmarshal(raw, &req)
		if req.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"id\":\"cmpl-v\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"saw pixel\"}}]}\n\n")
			_, _ = io.WriteString(w, "data: {\"id\":\"cmpl-v\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":5,\"total_tokens\":105}}\n\n")
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"cmpl-v","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"saw pixel"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":5,"total_tokens":105}}`)
	}))
	defer fixture.Close()

	cipher := testCipher(t)
	store := &memoryStore{}
	s := New(store, cipher, testToken)
	s.Provider = Provider{HTTP: fixture.Client()}
	auth := rpcx.AdminAuth{Identity: roleAwareSessionValidator{}, Origin: "https://teamie.example"}
	handler := s.Routes(auth)

	doReq := func(method, path, body, sessionCookie string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "https://teamie.example"+path, strings.NewReader(body))
		if sessionCookie != "" {
			req.AddCookie(&http.Cookie{Name: "teamie_session", Value: sessionCookie})
		}
		if method != http.MethodGet {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-CSRF-Token", testToken)
			req.Header.Set("Origin", "https://teamie.example")
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	adminCookie := strings.Repeat("a", 64)
	userCookie := strings.Repeat("u", 64)

	if rec := doReq(http.MethodPost, "/api/v1/admin/model-gateway/providers", `{"id":"vis-prov","displayName":"Vision Provider","baseUrl":"https://1.1.1.1/v1","apiKey":"`+testKey+`","enabled":true}`, adminCookie); rec.Code != 201 {
		t.Fatalf("create provider failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, "/api/v1/admin/model-gateway/models", `{"id":"text-only","providerId":"vis-prov","displayName":"Text Only","model":"gpt-text","enabled":true}`, adminCookie); rec.Code != 201 {
		t.Fatalf("create text-only model failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, "/api/v1/admin/model-gateway/models", `{"id":"vision-ok","providerId":"vis-prov","displayName":"Vision Model","model":"gpt-vision","enabled":true,"supportsVision":true}`, adminCookie); rec.Code != 201 {
		t.Fatalf("create vision model failed: %d %s", rec.Code, rec.Body.String())
	}

	// Verify public catalog exposes supportsVision accurately.
	catRec := doReq(http.MethodGet, "/api/v1/model-gateway/catalog", "", userCookie)
	if catRec.Code != 200 {
		t.Fatalf("catalog failed: %d %s", catRec.Code, catRec.Body.String())
	}
	var catalog gatewaygen.ModelCatalogResp
	if err := json.Unmarshal(catRec.Body.Bytes(), &catalog); err != nil {
		t.Fatal(err)
	}
	flags := map[string]bool{}
	for _, m := range catalog.Models {
		flags[m.ID] = m.SupportsVision
	}
	if flags["text-only"] || !flags["vision-ok"] {
		t.Fatalf("unexpected catalog supportsVision flags: %+v", flags)
	}

	// Point provider at local TLS fixture for live transport tests.
	_, err := store.UpdateCatalog(context.Background(), func(providers []ProviderProfile, models []ModelProfile) ([]ProviderProfile, []ModelProfile, error) {
		providers[0].BaseURL = fixture.URL + "/v1"
		return providers, models, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify Kitex Ping exposes SupportsVision per requested model.
	textID, visID := "text-only", "vision-ok"
	textPing, err := s.Ping(context.Background(), &agent.PingRequest{ServiceToken: &s.Token, ModelId: &textID})
	if err != nil || textPing.SupportsVision == nil || *textPing.SupportsVision {
		t.Fatalf("expected text-only ping supportsVision=false, got %+v err=%v", textPing, err)
	}
	visPing, err := s.Ping(context.Background(), &agent.PingRequest{ServiceToken: &s.Token, ModelId: &visID})
	if err != nil || visPing.SupportsVision == nil || !*visPing.SupportsVision {
		t.Fatalf("expected vision-ok ping supportsVision=true, got %+v err=%v", visPing, err)
	}

	buildReq := func(img *schema.UserInputImage, streaming bool) string {
		msgs := []*schema.AgenticMessage{
			{
				Role: schema.AgenticRoleTypeUser,
				ContentBlocks: []*schema.ContentBlock{
					schema.NewContentBlock(&schema.UserInputText{Text: "What is in this screenshot?"}),
					schema.NewContentBlock(img),
				},
			},
		}
		msgsRaw, mErr := (&schema.HumanReadableSerializer{}).Marshal(msgs)
		if mErr != nil {
			t.Fatal(mErr)
		}
		env, mErr := json.Marshal(modeltransport.Request{
			Protocol: modeltransport.Version,
			Messages: msgsRaw,
			Options:  json.RawMessage(`{"MaxTokens":128,"AgenticToolChoice":{"Type":"forbidden"}}`),
			Stream:   streaming,
		})
		if mErr != nil {
			t.Fatal(mErr)
		}
		return string(env)
	}

	validImg := &schema.UserInputImage{Base64Data: sampleB64, MIMEType: "image/png", Detail: schema.ImageURLDetailAuto}
	externalURLImg := &schema.UserInputImage{URL: "https://evil.example/ssrf.png", MIMEType: "image/png"}

	svc := s.App
	// 1. Text-only model rejects image inputs with vision_not_supported.
	res := svc.CallChat(app.WithRequestedModelID(context.Background(), "text-only"), "o1", "a1", "agent:a1", "run-1", buildReq(validImg, false))
	if res.Result.OK || res.Result.ErrorCode != "vision_not_supported" || res.Result.StatusCode != 400 {
		t.Fatalf("expected 400 vision_not_supported on text-only model, got %+v", res.Result)
	}

	// 2. External image URLs are rejected even on vision-enabled models (no SSRF passthrough).
	res = svc.CallChat(app.WithRequestedModelID(context.Background(), "vision-ok"), "o1", "a1", "agent:a1", "run-2", buildReq(externalURLImg, false))
	if res.Result.OK || res.Result.ErrorCode != "invalid_request" || res.Result.StatusCode != 400 {
		t.Fatalf("expected 400 invalid_request for external image URL, got %+v", res.Result)
	}

	// 3. Valid base64 image succeeds in both unary and streaming modes and forwards data:image/png;base64,...
	res = svc.CallChat(app.WithRequestedModelID(context.Background(), "vision-ok"), "o1", "a1", "agent:a1", "run-3", buildReq(validImg, false))
	if !res.Result.OK {
		t.Fatalf("expected unary vision call OK, got %+v", res.Result)
	}
	var chunks []string
	streamOutcome := svc.StreamChat(app.WithRequestedModelID(context.Background(), "vision-ok"), "o1", "a1", "agent:a1", "run-4", "", buildReq(validImg, true), nil, func(ev domain.StreamEvent) error {
		if ev.ResponseJSON != "" || ev.Type == "delta" || ev.Type == "chunk" {
			chunks = append(chunks, ev.Type)
		}
		return nil
	})
	if streamOutcome.Failure != nil || len(chunks) == 0 {
		t.Fatalf("expected stream vision call OK, got failure=%v chunks=%d", streamOutcome.Failure, len(chunks))
	}

	mu.Lock()
	defer mu.Unlock()
	if len(capturedBodies) != 2 {
		t.Fatalf("expected 2 upstream vision calls, got %d", len(capturedBodies))
	}
	wantDataURL := "data:image/png;base64," + sampleB64
	for i, body := range capturedBodies {
		if !bytes.Contains([]byte(body), []byte(wantDataURL)) {
			t.Fatalf("upstream call %d missing expected data URL %q: %s", i, wantDataURL, body)
		}
	}

	// 4. Outbound wire guard rejects non-data image_url URLs.
	badWire := `{"model":"gpt-vision","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"https://evil.example/img.png"}}]}]}`
	if _, err := domain.NormalizeModeWithOutputLimit(badWire, "gpt-vision", false, 4096); err == nil {
		t.Fatal("expected NormalizeModeWithOutputLimit to reject external image_url")
	}
}
