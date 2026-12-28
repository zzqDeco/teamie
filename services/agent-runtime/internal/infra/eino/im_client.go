package eino

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"teamie/contracts/gen/im/kitex_gen/im"
	"teamie/contracts/gen/im/kitex_gen/im/identityservice"
	"teamie/pkg/httpx"
	"teamie/pkg/observability"
	"time"
)

type APIError struct {
	Status int
	Code   string
}

var defaultIMHTTPClient = &http.Client{
	Timeout: 15 * time.Second,
	Transport: &http.Transport{
		Proxy:               nil,
		DialContext:         httpx.DualSlotDialContext(5*time.Second, 30*time.Second),
		IdleConnTimeout:     30 * time.Second,
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 4,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (e *APIError) Error() string { return "im: " + e.Code }

type IM struct {
	BaseURL, RealtimeURL, MarketplaceURL, ServiceKey, AgentID string
	Identity                                                  identityservice.Client
	HTTP                                                      *http.Client
	mu                                                        sync.Mutex
	token                                                     string
	expiry                                                    time.Time
	issuing                                                   chan struct{}
}

func (imc *IM) credential(ctx context.Context) (string, error) {
	for {
		imc.mu.Lock()
		if imc.token != "" && time.Until(imc.expiry) > time.Minute {
			token := imc.token
			imc.mu.Unlock()
			return token, nil
		}
		if pending := imc.issuing; pending != nil {
			imc.mu.Unlock()
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-pending:
				continue
			}
		}
		if err := ctx.Err(); err != nil {
			imc.mu.Unlock()
			return "", err
		}
		pending := make(chan struct{})
		imc.issuing = pending
		imc.mu.Unlock()
		// Identity rotates a principal's sole token. Keep one issuer while
		// allowing canceled short-lived typing calls to leave the wait queue.
		token, expiry, err := imc.issueCredential(ctx)
		imc.mu.Lock()
		if err == nil {
			imc.token, imc.expiry = token, expiry
		}
		imc.issuing = nil
		close(pending)
		imc.mu.Unlock()
		return token, err
	}
}

func (imc *IM) issueCredential(ctx context.Context) (string, time.Time, error) {
	r, e := imc.Identity.IssuePrincipalToken(ctx, &im.PrincipalTokenRequest{ServiceToken: imc.ServiceKey, PrincipalId: imc.AgentID})
	if e != nil || r == nil {
		return "", time.Time{}, errors.New("identity_unavailable")
	}
	if !r.Ok {
		return "", time.Time{}, &APIError{Status: 403, Code: r.GetErrorCode()}
	}
	expiry, e := time.Parse(time.RFC3339Nano, r.ExpiresAt)
	if e != nil {
		return "", time.Time{}, errors.New("invalid_principal_expiry")
	}
	return r.Token, expiry, nil
}

func (imc *IM) marketplaceBaseURL() string {
	if imc == nil {
		return ""
	}
	if strings.TrimSpace(imc.MarketplaceURL) != "" {
		return imc.MarketplaceURL
	}
	return imc.BaseURL
}

func (imc *IM) Call(ctx context.Context, method, path string, body any, out any) error {
	return imc.callAt(ctx, imc.BaseURL, method, path, body, out)
}

func (imc *IM) CallMarketplace(ctx context.Context, method, path string, body any, out any) error {
	return imc.callAt(ctx, imc.marketplaceBaseURL(), method, path, body, out)
}

// CallIdempotent binds retries to one Chat-owned mutation receipt.
func (imc *IM) CallIdempotent(ctx context.Context, method, path, key string, body, out any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return imc.request(ctx, imc.BaseURL, method, path, bytes.NewReader(data), "application/json", map[string]string{"Idempotency-Key": key}, out)
}

func (imc *IM) callAt(ctx context.Context, baseURL, method, path string, body any, out any) error {
	var data []byte
	var e error
	if body != nil {
		data, e = json.Marshal(body)
		if e != nil {
			return e
		}
	}
	contentType := ""
	if body != nil {
		contentType = "application/json"
	}
	return imc.request(ctx, baseURL, method, path, bytes.NewReader(data), contentType, nil, out)
}

func (imc *IM) request(ctx context.Context, baseURL, method, path string, body io.Reader, contentType string, headers map[string]string, out any) error {
	token, e := imc.credential(ctx)
	if e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, method, strings.TrimRight(baseURL, "/")+path, body)
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Teamie-Service-Key", imc.ServiceKey)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	client := imc.HTTP
	if client == nil {
		client = defaultIMHTTPClient
	}
	peer := "teamie.chat"
	if baseURL == imc.RealtimeURL {
		peer = "teamie.realtime"
	}
	response, e := observability.Client(client, peer).Do(req)
	if e != nil {
		return errors.New("im_unavailable")
	}
	defer response.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(response.Body, 2*1024*1024+1))
	if e != nil || len(raw) > 2*1024*1024 {
		return errors.New("im_response_limit")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var failure struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &failure)
		code := failure.Error.Code
		if code == "" {
			code = "im_request_failed"
		}
		if response.StatusCode == 401 {
			imc.mu.Lock()
			if imc.token == token {
				imc.token = ""
			}
			imc.mu.Unlock()
		}
		return &APIError{Status: response.StatusCode, Code: code}
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

type Conversation struct {
	ID           string   `json:"id"`
	WorkspaceID  string   `json:"workspaceId"`
	Type         string   `json:"type"`
	Name         string   `json:"name"`
	MemberIDs    []string `json:"memberIds"`
	Active       bool     `json:"active,omitempty"`
	UnreadCount  int      `json:"unreadCount,omitempty"`
	MentionCount int      `json:"mentionCount,omitempty"`
	LastSeq      int64    `json:"lastSeq,omitempty"`
}

type Message struct {
	ID              string                  `json:"id"`
	ConversationID  string                  `json:"conversationId"`
	SenderID        string                  `json:"senderId"`
	SenderName      string                  `json:"senderName"`
	SenderKind      string                  `json:"senderKind"`
	Body            string                  `json:"body"`
	ReplyToID       string                  `json:"replyToId,omitempty"`
	Seq             int64                   `json:"seq"`
	CreatedAt       string                  `json:"createdAt"`
	RetractedAt     *string                 `json:"retractedAt,omitempty"`
	Attachments     []Attachment            `json:"attachments,omitempty"`
	Mentions        []MentionSpan           `json:"mentions,omitempty"`
	Forwarded       *ForwardedMessage       `json:"forwarded,omitempty"`
	ForwardedBundle *ForwardedBundleSummary `json:"forwardedBundle,omitempty"`
}

type Workspace struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Bootstrap struct {
	Workspaces    []Workspace    `json:"workspaces"`
	Conversations []Conversation `json:"conversations"`
	SyncCursor    string         `json:"syncCursor"`
}

func (imc *IM) Bootstrap(ctx context.Context) (*Bootstrap, error) {
	var b Bootstrap
	e := imc.Call(ctx, http.MethodGet, "/api/v1/bootstrap", nil, &b)
	return &b, e
}

func validUUID(id string) bool { _, e := uuid.Parse(id); return e == nil }

func messagePath(c, m string) (string, error) {
	if !validUUID(c) || !validUUID(m) {
		return "", &APIError{Status: 400, Code: "invalid_id"}
	}
	return "/api/v1/conversations/" + c + "/messages/" + m, nil
}

func (imc *IM) Message(ctx context.Context, c, m string) (*Message, error) {
	path, e := messagePath(c, m)
	if e != nil {
		return nil, e
	}
	var out struct {
		Message Message `json:"message"`
	}
	e = imc.Call(ctx, http.MethodGet, path, nil, &out)
	return &out.Message, e
}

// HereMentionAddressed checks whether a "here" broadcast on messageID addressed this Agent
// through Chat's per-principal attention projection. Network/5xx/429/401/principal-revocation
// failures are returned so ingestion retries before advancing the inbox cursor; 403/404 access
// loss on the message/endpoint resolves cleanly as unaddressed.
func (imc *IM) HereMentionAddressed(ctx context.Context, messageID string) (bool, error) {
	if imc == nil || strings.TrimSpace(messageID) == "" {
		return false, nil
	}
	var out struct {
		Items []struct {
			Message struct {
				ID string `json:"id"`
			} `json:"message"`
			Reasons []string `json:"reasons"`
		} `json:"items"`
	}
	path := "/api/v1/attention?messageId=" + url.QueryEscape(messageID)
	if err := imc.Call(ctx, http.MethodGet, path, nil, &out); err != nil {
		var api *APIError
		if errors.As(err, &api) && (api.Status == http.StatusForbidden || api.Status == http.StatusNotFound) &&
			api.Code != "principal_disabled" && api.Code != "principal_deleted" {
			return false, nil
		}
		return false, err
	}
	for _, item := range out.Items {
		if item.Message.ID == messageID && slices.Contains(item.Reasons, "mention") {
			return true, nil
		}
	}
	return false, nil
}
