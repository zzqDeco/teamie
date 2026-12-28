package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"teamie/contracts/gen/im/kitex_gen/im"
	"teamie/pkg/httpx"
	"teamie/pkg/postgres/testdb"
	"teamie/services/identity/internal/domain"
)

type spyProfileHints struct {
	mu     sync.Mutex
	events []domain.User
}

func (s *spyProfileHints) PublishProfileUpdated(_ context.Context, user domain.User) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, user)
}

func (s *spyProfileHints) snapshot() []domain.User {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.User, len(s.events))
	copy(out, s.events)
	return out
}

func sampleAvatarPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 72, G: 132, B: 235, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestProfileAvatarAndStatusLifecycleHTTPAndRPC(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, testdb.URL(t), httpx.Flags{}, DefaultBootstrapInviteCode)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.DB.Close)
	hints := &spyProfileHints{}
	s.Hints = hints

	// Register admin & a second ordinary human user.
	adminSess, adminTok, err := s.Register(ctx, "avatar-admin@example.test", "StrongPass!1234", "林舟", DefaultBootstrapInviteCode)
	if err != nil {
		t.Fatal(err)
	}
	_, inviteCode, err := s.CreateRegistrationInvite(ctx, adminSess.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	peerSess, peerTok, err := s.Register(ctx, "avatar-peer@example.test", "StrongPass!5678", "陈工", inviteCode)
	if err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer((&Handler{Store: s, Origin: "http://example.test"}).Routes())
	defer ts.Close()

	// 1. Upload avatar via multipart PUT /api/v1/auth/profile/avatar.
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("avatar", "me.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(sampleAvatarPNG(t, 400, 300))
	_ = mw.Close()

	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/auth/profile/avatar", &body)
	req.Header.Set("Origin", "http://example.test")
	req.Header.Set("X-CSRF-Token", adminSess.CSRFToken)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: httpx.CookieName, Value: adminTok})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200 uploading avatar, got %d", resp.StatusCode)
	}
	var upPayload struct {
		User struct {
			ID            string `json:"id"`
			AvatarVersion string `json:"avatarVersion"`
		} `json:"user"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&upPayload); err != nil {
		t.Fatal(err)
	}
	if len(upPayload.User.AvatarVersion) != 16 {
		t.Fatalf("expected 16-hex avatarVersion, got %q", upPayload.User.AvatarVersion)
	}
	ver := upPayload.User.AvatarVersion

	// 2. Any authenticated user (peer) can fetch avatar by opaque userId with immutable cache when ?v= matches.
	getReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/auth/users/"+adminSess.User.ID+"/avatar?v="+ver, nil)
	getReq.AddCookie(&http.Cookie{Name: httpx.CookieName, Value: peerTok})
	getResp, err := http.DefaultClient.Do(getReq)
	if err != nil {
		t.Fatal(err)
	}
	defer getResp.Body.Close()
	if getResp.StatusCode != 200 {
		t.Fatalf("expected peer to read avatar, got %d", getResp.StatusCode)
	}
	if cc := getResp.Header.Get("Cache-Control"); cc != "private, max-age=31536000, immutable" {
		t.Fatalf("unexpected Cache-Control: %q", cc)
	}
	if nosniff := getResp.Header.Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Fatalf("missing nosniff header: %q", nosniff)
	}

	// If-None-Match returns 304.
	condReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/auth/users/"+adminSess.User.ID+"/avatar?v="+ver, nil)
	condReq.AddCookie(&http.Cookie{Name: httpx.CookieName, Value: peerTok})
	condReq.Header.Set("If-None-Match", `"`+ver+`"`)
	condResp, err := http.DefaultClient.Do(condReq)
	if err != nil {
		t.Fatal(err)
	}
	condBody, _ := io.ReadAll(condResp.Body)
	condResp.Body.Close()
	if condResp.StatusCode != 304 || len(condBody) != 0 {
		t.Fatalf("expected 304 Not Modified with empty body, got status=%d len=%d", condResp.StatusCode, len(condBody))
	}
	if condResp.Header.Get("ETag") != `"`+ver+`"` || condResp.Header.Get("Cache-Control") != "private, max-age=31536000, immutable" {
		t.Fatalf("unexpected 304 headers: etag=%q cache=%q", condResp.Header.Get("ETag"), condResp.Header.Get("Cache-Control"))
	}

	// Weak ETag match without ?v returns 304 with private, no-cache.
	weakReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/auth/users/"+adminSess.User.ID+"/avatar", nil)
	weakReq.AddCookie(&http.Cookie{Name: httpx.CookieName, Value: peerTok})
	weakReq.Header.Set("If-None-Match", `W/"`+ver+`"`)
	weakResp, err := http.DefaultClient.Do(weakReq)
	if err != nil {
		t.Fatal(err)
	}
	weakResp.Body.Close()
	if weakResp.StatusCode != 304 || weakResp.Header.Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("expected 304 no-cache for weak ETag without ?v, got status=%d cache=%q", weakResp.StatusCode, weakResp.Header.Get("Cache-Control"))
	}

	// Unauthenticated request returns 401; cross-site request returns 403.
	unauthResp, _ := http.Get(ts.URL + "/api/v1/auth/users/" + adminSess.User.ID + "/avatar")
	unauthResp.Body.Close()
	if unauthResp.StatusCode != 401 {
		t.Fatalf("expected 401 for unauthenticated avatar GET, got %d", unauthResp.StatusCode)
	}
	crossReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/auth/users/"+adminSess.User.ID+"/avatar", nil)
	crossReq.AddCookie(&http.Cookie{Name: httpx.CookieName, Value: peerTok})
	crossReq.Header.Set("Sec-Fetch-Site", "cross-site")
	crossResp, _ := http.DefaultClient.Do(crossReq)
	crossResp.Body.Close()
	if crossResp.StatusCode != 403 {
		t.Fatalf("expected 403 for cross-site avatar GET, got %d", crossResp.StatusCode)
	}

	// 3. Update status with emoji, text, availability=dnd, and future expiry.
	exp := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	statusBody := `{"emoji":"🔕","text":"深度编码勿扰","availability":"dnd","expiresAt":"` + exp + `"}`
	stReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/auth/profile/status", bytes.NewBufferString(statusBody))
	stReq.Header.Set("Origin", "http://example.test")
	stReq.Header.Set("X-CSRF-Token", adminSess.CSRFToken)
	stReq.Header.Set("Content-Type", "application/json")
	stReq.AddCookie(&http.Cookie{Name: httpx.CookieName, Value: adminTok})
	stResp, err := http.DefaultClient.Do(stReq)
	if err != nil {
		t.Fatal(err)
	}
	defer stResp.Body.Close()
	if stResp.StatusCode != 200 {
		t.Fatalf("expected 200 updating status, got %d", stResp.StatusCode)
	}

	// 4. Verify RPC GetUsers returns both avatarVersion and status (including availability=dnd).
	rpcSrv := &RPC{Store: s}
	rpcResp, err := rpcSrv.GetUsers(ctx, &im.UsersRequest{Ids: []string{adminSess.User.ID, peerSess.User.ID}})
	if err != nil {
		t.Fatal(err)
	}
	var foundAdmin *im.User
	for _, u := range rpcResp.Users {
		if u.Id == adminSess.User.ID {
			foundAdmin = u
		}
	}
	if foundAdmin == nil || foundAdmin.GetAvatarVersion() != ver || foundAdmin.Status == nil || foundAdmin.Status.GetAvailability() != "dnd" || foundAdmin.Status.GetEmoji() != "🔕" {
		t.Fatalf("unexpected RPC user payload: %+v", foundAdmin)
	}

	// 5. Delete avatar clears avatarVersion and subsequent GET returns 404.
	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/auth/profile/avatar", nil)
	delReq.Header.Set("Origin", "http://example.test")
	delReq.Header.Set("X-CSRF-Token", adminSess.CSRFToken)
	delReq.AddCookie(&http.Cookie{Name: httpx.CookieName, Value: adminTok})
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatal(err)
	}
	delResp.Body.Close()
	if delResp.StatusCode != 200 {
		t.Fatalf("expected 200 deleting avatar, got %d", delResp.StatusCode)
	}
	afterDelReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/auth/users/"+adminSess.User.ID+"/avatar", nil)
	afterDelReq.AddCookie(&http.Cookie{Name: httpx.CookieName, Value: peerTok})
	afterDelResp, _ := http.DefaultClient.Do(afterDelReq)
	afterDelResp.Body.Close()
	if afterDelResp.StatusCode != 404 {
		t.Fatalf("expected 404 after avatar deletion, got %d", afterDelResp.StatusCode)
	}
	afterDelCondReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/auth/users/"+adminSess.User.ID+"/avatar?v="+ver, nil)
	afterDelCondReq.AddCookie(&http.Cookie{Name: httpx.CookieName, Value: peerTok})
	afterDelCondReq.Header.Set("If-None-Match", `"`+ver+`"`)
	afterDelCondResp, _ := http.DefaultClient.Do(afterDelCondReq)
	afterDelCondResp.Body.Close()
	if afterDelCondResp.StatusCode != 404 {
		t.Fatalf("expected 404 for conditional GET after avatar deletion, got %d", afterDelCondResp.StatusCode)
	}

	// 6. Verify profile.updated hints fired on avatar upload, status update, and avatar deletion.
	if evs := hints.snapshot(); len(evs) != 3 {
		t.Fatalf("expected 3 profile update hints, got %d", len(evs))
	}
}
