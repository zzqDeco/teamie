package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/eino-ext/libs/acl/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"teamie/contracts/gen/agent/hertz_gen/agent/modeltransport"
	"teamie/pkg/observability"
	"teamie/services/llm-gateway/internal/domain"
)

var (
	_ domain.UpstreamModel     = Provider{}
	_ domain.WebSearchProvider = Provider{}
)

// Provider implements domain.UpstreamModel and domain.WebSearchProvider.
type Provider struct {
	HTTP *http.Client
}

// The gateway is the only provider codec. Runtime sends native blocks and
// request-scoped tool definitions; credentials and model policy stay here.
func (p Provider) nativeModel(ctx context.Context, c domain.ResolvedModel, key, raw string, streaming bool, messageLimits ...int) (model.AgenticModel, []*schema.AgenticMessage, []model.Option, error) {
	if len(raw) > domain.MaxRequestBytes {
		return nil, nil, nil, domain.Err(413, "request_too_large", "Model request is too large")
	}
	var envelope modeltransport.Request
	decoder := json.NewDecoder(bytes.NewBufferString(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&envelope) != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, nil, nil, domain.Err(400, "invalid_request", "Invalid model request envelope")
	}
	if envelope.Protocol != modeltransport.Version {
		return nil, nil, nil, domain.Err(400, "protocol_unsupported", "Unsupported model transport version")
	}
	if envelope.Stream != streaming {
		return nil, nil, nil, domain.Err(400, "invalid_request", "Model transport mode does not match")
	}
	var input []*schema.AgenticMessage
	var options model.Options
	messageLimit := domain.InputMessageLimit(messageLimits...)
	if (&schema.HumanReadableSerializer{}).Unmarshal(envelope.Messages, &input) != nil || len(input) < 1 || len(input) > messageLimit || json.Unmarshal(envelope.Options, &options) != nil {
		return nil, nil, nil, domain.Err(400, "invalid_request", "Invalid model input")
	}
	for _, message := range input {
		if message == nil || (message.Role != schema.AgenticRoleTypeSystem && message.Role != schema.AgenticRoleTypeUser && message.Role != schema.AgenticRoleTypeAssistant) {
			return nil, nil, nil, domain.Err(400, "invalid_request", "Invalid message role")
		}
	}
	if err := validateVisionBlocks(input, c.SupportsVision); err != nil {
		return nil, nil, nil, err
	}
	if len(options.Tools) > domain.MaxTools || len(options.DeferredTools) > 0 || options.ToolSearchTool != nil {
		return nil, nil, nil, domain.Err(400, "invalid_request", "Unsupported tool manifest")
	}
	seen := map[string]bool{}
	for _, tool := range options.Tools {
		if tool == nil || tool.Name == "" || seen[tool.Name] {
			return nil, nil, nil, domain.Err(400, "invalid_request", "Invalid tool manifest")
		}
		seen[tool.Name] = true
	}
	if options.AgenticToolChoice == nil {
		choice := schema.ToolChoiceAllowed
		if options.ToolChoice != nil {
			choice = *options.ToolChoice
		}
		options.AgenticToolChoice = &schema.AgenticToolChoice{Type: choice}
	}
	choice := options.AgenticToolChoice
	if choice.Type != schema.ToolChoiceAllowed && choice.Type != schema.ToolChoiceForbidden && choice.Type != schema.ToolChoiceForced {
		return nil, nil, nil, domain.Err(400, "invalid_request", "Invalid tool choice")
	}
	var named []*schema.AllowedTool
	if choice.Allowed != nil {
		named = append(named, choice.Allowed.Tools...)
	}
	if choice.Forced != nil {
		named = append(named, choice.Forced.Tools...)
	}
	for _, tool := range named {
		if tool == nil || !seen[tool.FunctionName] || tool.MCPTool != nil || tool.ServerTool != nil {
			return nil, nil, nil, domain.Err(400, "invalid_request", "Unknown function tool choice")
		}
	}
	limit := 2048
	if options.MaxTokens != nil {
		if *options.MaxTokens < 1 {
			return nil, nil, nil, domain.Err(400, "invalid_request", "Invalid output token limit")
		}
		limit = *options.MaxTokens
	}
	// Runtime freezes output admission with each logical Run. Applying today's
	// window here would silently rewrite an older Run after reconfiguration.
	limit = min(limit, modeltransport.MaxOutputTokens)
	if options.Temperature != nil && (*options.Temperature < 0 || *options.Temperature > 2) || options.TopP != nil && (*options.TopP <= 0 || *options.TopP > 1) || len(options.Stop) > 16 {
		return nil, nil, nil, domain.Err(400, "invalid_request", "Invalid generation options")
	}
	if _, err := domain.ParseEndpoint(c.BaseURL); err != nil {
		return nil, nil, nil, err
	}
	client := p.HTTP
	if client == nil {
		client = NewHTTPClient()
	}
	httpClient := *client
	// Both generation modes follow the owning turn's cancellation, including
	// while waiting for the provider's first response headers.
	httpClient.Timeout = 0
	transport := httpClient.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	httpClient.Transport = &providerBoundary{next: observability.Transport{Base: transport, Peer: "llm-provider"}, key: key, config: c, streaming: streaming, messageLimit: messageLimit}
	extra := map[string]any{"parallel_tool_calls": false, "n": 1}
	// Qwen3.8 Max enables thinking by default. Summary requests need visible
	// text within the existing output limit; ordinary tool-enabled turns retain
	// the provider's normal reasoning policy. Keep this provider option here so
	// old runtime request hashes and committed receipts remain unchanged.
	if (c.Model == "qwen3.8-max" || strings.HasPrefix(c.Model, "qwen3.8-max-")) && choice.Type == schema.ToolChoiceForbidden && len(options.Tools) == 0 {
		extra["enable_thinking"] = false
	}
	chat, err := openai.NewAgenticClient(ctx, &openai.Config{APIKey: key, BaseURL: c.BaseURL, Model: c.Model, HTTPClient: &httpClient, MaxCompletionTokens: &limit, ExtraFields: extra})
	if err != nil {
		return nil, nil, nil, domain.Err(503, "gateway_unavailable", "Model adapter could not be initialized")
	}
	opts := []model.Option{model.WithTools(options.Tools), model.WithAgenticToolChoice(choice)}
	opts = append(opts, agenticResponseOptions(streaming)...)
	if options.Temperature != nil {
		opts = append(opts, model.WithTemperature(*options.Temperature))
	}
	if options.TopP != nil {
		opts = append(opts, model.WithTopP(*options.TopP))
	}
	if options.Stop != nil {
		opts = append(opts, model.WithStop(options.Stop))
	}
	return chat, input, opts, nil
}

func providerError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return domain.StreamError(ctx, "")
	}
	var safe *domain.Error
	if errors.As(err, &safe) {
		return safe
	}
	return domain.ErrWithCause(502, "invalid_upstream_response", "Provider returned an invalid model response", err)
}

func (p Provider) Chat(ctx context.Context, c domain.ResolvedModel, key, raw string, messageLimits ...int) (string, int64, int64, error) {
	if ctx.Err() != nil {
		return "", 0, 0, domain.StreamError(ctx, "")
	}
	chat, input, opts, err := p.nativeModel(ctx, c, key, raw, false, messageLimits...)
	if err != nil {
		return "", 0, 0, err
	}
	message, err := chat.Generate(ctx, input, opts...)
	if err != nil {
		return "", 0, 0, providerError(ctx, err)
	}
	body, err := (&schema.HumanReadableSerializer{}).Marshal(message)
	if err != nil || len(body) > domain.MaxResponseBytes {
		return "", 0, 0, domain.Err(502, "invalid_upstream_response", "Provider response exceeded limits")
	}
	var prompt, completion int64
	if message.ResponseMeta != nil && message.ResponseMeta.TokenUsage != nil {
		prompt = int64(message.ResponseMeta.TokenUsage.PromptTokens)
		completion = int64(message.ResponseMeta.TokenUsage.CompletionTokens)
	}
	return string(body), prompt, completion, nil
}

// The official extension emits actual incremental reasoning, text and function
// blocks. Closing this function always cancels its upstream context before
// closing the official reader, including when the downstream write fails.
func (p Provider) Stream(ctx context.Context, c domain.ResolvedModel, key, raw string, emit func(string) error, messageLimits ...int) (prompt, completion int64, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	chat, input, opts, err := p.nativeModel(ctx, c, key, raw, true, messageLimits...)
	if err != nil {
		return 0, 0, err
	}
	reader, err := chat.Stream(ctx, input, opts...)
	if err != nil {
		return 0, 0, providerError(ctx, err)
	}
	defer reader.Close()
	for {
		message, e := reader.Recv()
		if errors.Is(e, io.EOF) {
			return prompt, completion, nil
		}
		if e != nil {
			return prompt, completion, providerError(ctx, e)
		}
		if message == nil {
			continue
		}
		if message.ResponseMeta != nil && message.ResponseMeta.TokenUsage != nil {
			prompt = int64(message.ResponseMeta.TokenUsage.PromptTokens)
			completion = int64(message.ResponseMeta.TokenUsage.CompletionTokens)
		}
		b, e := (&schema.HumanReadableSerializer{}).Marshal(message)
		if e != nil || len(b) > domain.MaxResponseBytes {
			return prompt, completion, domain.Err(502, "invalid_upstream_response", "Provider response exceeded limits")
		}
		if e = emit(string(b)); e != nil {
			return prompt, completion, domain.Err(499, "client_interrupted", "Stream consumer disconnected")
		}
	}
}

type providerBoundary struct {
	next         http.RoundTripper
	key          string
	config       domain.ResolvedModel
	streaming    bool
	messageLimit int
}

func (g *providerBoundary) RoundTrip(request *http.Request) (*http.Response, error) {
	if request == nil || request.Body == nil || request.Method != http.MethodPost || request.URL.String() != strings.TrimRight(g.config.BaseURL, "/")+"/chat/completions" || request.Header.Get("Authorization") != "Bearer "+g.key {
		return nil, domain.Err(400, "invalid_request", "Invalid provider request boundary")
	}
	raw, err := io.ReadAll(io.LimitReader(request.Body, domain.MaxRequestBytes+1))
	request.Body.Close()
	if err != nil || len(raw) > domain.MaxRequestBytes {
		return nil, domain.Err(413, "request_too_large", "Model request is too large")
	}
	payload, err := domain.NormalizeModeWithOutputLimit(string(raw), g.config.Model, g.streaming, modeltransport.MaxOutputTokens, g.messageLimit)
	if err != nil {
		return nil, err
	}
	request = request.Clone(request.Context())
	request.Body = io.NopCloser(bytes.NewReader(payload))
	request.ContentLength = int64(len(payload))
	request.GetBody = nil
	response, err := g.next.RoundTrip(request)
	if err != nil {
		if request.Context().Err() != nil {
			return nil, domain.StreamError(request.Context(), "")
		}
		return nil, domain.Err(502, "upstream_unavailable", "Provider could not be reached")
	}
	if response.StatusCode != 200 {
		// Read only a small error envelope; raw provider text may contain the
		// credential and must never reach the SDK's generic error formatting.
		body, readErr := io.ReadAll(io.LimitReader(response.Body, 16385))
		response.Body.Close()
		if readErr == nil && (response.StatusCode == 400 || response.StatusCode == 413) {
			if contextErr := domain.ProviderContextError(body); contextErr != nil {
				return nil, contextErr
			}
			if response.StatusCode == 413 {
				return nil, domain.Err(413, "request_too_large", "Provider rejected the model request size")
			}
		}
		if response.StatusCode == 429 {
			return nil, domain.ErrRateLimited(ParseRetryAfterHeader(response.Header, time.Now()))
		}
		if g.streaming {
			return nil, domain.Err(502, "upstream_http_error", "Provider rejected the request")
		}
		if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
			return nil, domain.Err(502, "provider_auth_failed", "Provider rejected the saved credential")
		}
		return nil, domain.Err(502, "upstream_error", "Provider rejected the request")
	}
	if g.streaming {
		return GuardStreamingResponse(response, g.key, request.Context())
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, domain.MaxResponseBytes+1))
	response.Body.Close()
	if err != nil || len(body) > domain.MaxResponseBytes {
		return nil, domain.Err(502, "invalid_upstream_response", "Provider response exceeded limits")
	}
	if err = guardUnary(body, g.key); err != nil {
		return nil, err
	}
	response.Body = io.NopCloser(bytes.NewReader(body))
	response.ContentLength = int64(len(body))
	return response, nil
}

func validateImagePayload(img *schema.UserInputImage) error {
	if img == nil {
		return domain.Err(400, "invalid_request", "Invalid image content block")
	}
	if strings.TrimSpace(img.URL) != "" {
		return domain.Err(400, "invalid_request", "External image URLs are not supported")
	}
	if !domain.ValidVisionMIMEType(img.MIMEType) {
		return domain.Err(400, "invalid_request", "Unsupported image MIME type")
	}
	if len(img.Base64Data) == 0 || len(img.Base64Data) > domain.MaxVisionBase64Bytes {
		return domain.Err(400, "invalid_request", "Image payload size exceeds limit")
	}
	return nil
}

func validateVisionBlocks(input []*schema.AgenticMessage, supportsVision bool) error {
	imageCount := 0
	for _, msg := range input {
		if msg == nil {
			continue
		}
		for _, block := range msg.ContentBlocks {
			if block == nil {
				continue
			}
			if block.Type == schema.ContentBlockTypeUserInputImage || block.UserInputImage != nil {
				imageCount++
				if imageCount > domain.MaxVisionImagesPerRequest {
					return domain.Err(400, "invalid_request", "At most 4 images per request are supported")
				}
				if err := validateImagePayload(block.UserInputImage); err != nil {
					return err
				}
			}
			if block.FunctionToolResult != nil {
				for _, part := range block.FunctionToolResult.Content {
					if part == nil {
						continue
					}
					if part.Type == schema.FunctionToolResultContentBlockTypeImage || part.Image != nil {
						imageCount++
						if imageCount > domain.MaxVisionImagesPerRequest {
							return domain.Err(400, "invalid_request", "At most 4 images per request are supported")
						}
						if err := validateImagePayload(part.Image); err != nil {
							return err
						}
					}
				}
			}
		}
	}
	if imageCount > 0 && !supportsVision {
		return domain.Err(400, "vision_not_supported", "Selected model does not support image inputs")
	}
	return nil
}

func guardUnary(body []byte, key string) error {
	var result struct {
		Object  string          `json:"object"`
		Error   json.RawMessage `json:"error"`
		Choices []struct {
			Message struct {
				Role string `json:"role"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			Prompt     int64 `json:"prompt_tokens"`
			Completion int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(body, &result) != nil {
		return domain.Err(502, "invalid_upstream_response", "Invalid chat completion response")
	}
	if len(result.Error) > 0 && string(result.Error) != "null" {
		if contextErr := domain.ProviderContextError(body); contextErr != nil {
			return contextErr
		}
		return domain.Err(502, "upstream_in_stream_error", "Provider reported a model error in its response")
	}
	if result.Object != "chat.completion" || len(result.Choices) != 1 || result.Choices[0].Message.Role != "assistant" || result.Usage.Prompt < 0 || result.Usage.Completion < 0 {
		return domain.Err(502, "invalid_upstream_response", "Invalid chat completion response")
	}
	return domain.GuardSingleResponse(string(body), key)
}

// MaxRetryAfterCooldown caps upstream Retry-After cooldown windows so a malformed
// or extreme upstream header cannot wedge a provider indefinitely.
const MaxRetryAfterCooldown = 5 * time.Minute

// ParseRetryAfterHeader extracts a bounded positive retry delay from Retry-After
// (non-negative seconds or RFC 7231 HTTP-date) and optional Retry-After-Ms.
// Malformed, non-positive, past, or oversized header values return 0.
func ParseRetryAfterHeader(header http.Header, now time.Time) time.Duration {
	if header == nil {
		return 0
	}
	d := parseRetryAfterValue(header.Get("Retry-After"), now)
	if ms := parseRetryAfterMillis(header.Get("Retry-After-Ms")); ms > d {
		d = ms
	}
	return d
}

func parseRetryAfterValue(raw string, now time.Time) time.Duration {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 128 {
		return 0
	}
	if secs, err := strconv.ParseInt(s, 10, 64); err == nil {
		if secs <= 0 {
			return 0
		}
		maxSecs := int64(MaxRetryAfterCooldown / time.Second)
		if secs >= maxSecs {
			return MaxRetryAfterCooldown
		}
		return time.Duration(secs) * time.Second
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		if math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
			return 0
		}
		if f >= MaxRetryAfterCooldown.Seconds() {
			return MaxRetryAfterCooldown
		}
		return time.Duration(math.Ceil(f*1000)) * time.Millisecond
	}
	if parsed, err := http.ParseTime(s); err == nil {
		d := parsed.Sub(now)
		if d <= 0 {
			return 0
		}
		if d > MaxRetryAfterCooldown {
			return MaxRetryAfterCooldown
		}
		return d
	}
	return 0
}

func parseRetryAfterMillis(raw string) time.Duration {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 128 {
		return 0
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
		return 0
	}
	if f >= float64(MaxRetryAfterCooldown/time.Millisecond) {
		return MaxRetryAfterCooldown
	}
	return time.Duration(math.Ceil(f)) * time.Millisecond
}
