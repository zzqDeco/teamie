// Package rpcclient adapts the Identity RPC client to the Chat domain IdentityDirectory port
// and provides session and principal token validation over Kitex.
package rpcclient

import (
	"context"
	"fmt"
	"time"

	"teamie/contracts/gen/im/kitex_gen/im"
	"teamie/contracts/gen/im/kitex_gen/im/identityservice"
	"teamie/pkg/httpx"
	"teamie/pkg/rpcx"
	"teamie/services/chat/internal/domain"
)

func optWireStr(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

// ToUser converts an httpx.User into the Kitex im.User wire struct.
func ToUser(u httpx.User) *im.User {
	var st *im.UserStatus
	if u.Status != nil {
		var exp *string
		if u.Status.ExpiresAt != nil {
			s := u.Status.ExpiresAt.UTC().Format(time.RFC3339Nano)
			exp = &s
		}
		st = &im.UserStatus{
			Emoji:        optWireStr(u.Status.Emoji),
			Text:         optWireStr(u.Status.Text),
			ExpiresAt:    exp,
			Availability: optWireStr(u.Status.Availability),
		}
	}
	return &im.User{
		Id:            u.ID,
		Email:         u.Email,
		DisplayName:   u.DisplayName,
		Kind:          u.Kind,
		PlatformRole:  u.PlatformRole,
		CreatedAt:     u.CreatedAt.Format(time.RFC3339Nano),
		AvatarVersion: optWireStr(u.AvatarVersion),
		Status:        st,
	}
}

// FromUser converts a Kitex im.User wire struct into an httpx.User.
func FromUser(u *im.User) httpx.User {
	if u == nil {
		return httpx.User{}
	}
	at, _ := time.Parse(time.RFC3339Nano, u.CreatedAt)
	var st *httpx.UserStatus
	if u.Status != nil {
		var exp *time.Time
		if rawExp := u.Status.GetExpiresAt(); rawExp != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, rawExp); err == nil {
				t := parsed.UTC()
				exp = &t
			}
		}
		st = &httpx.UserStatus{
			Emoji:        u.Status.GetEmoji(),
			Text:         u.Status.GetText(),
			ExpiresAt:    exp,
			Availability: u.Status.GetAvailability(),
		}
	}
	return httpx.User{
		ID:            u.Id,
		Email:         u.Email,
		DisplayName:   u.DisplayName,
		Kind:          u.Kind,
		PlatformRole:  u.PlatformRole,
		CreatedAt:     at,
		AvatarVersion: u.GetAvatarVersion(),
		Status:        st,
	}
}

// Identity wraps the Kitex IdentityService client with batch user resolution and session validation.
type Identity struct {
	Client identityservice.Client
}

// NewClient dials a new Identity RPC client at the given address.
func NewClient(addr string) (*Identity, error) {
	c, err := identityservice.NewClient("teamie.identity", rpcx.ClientOptions(addr, 3*time.Second, time.Second)...)
	return &Identity{Client: c}, err
}

func (c *Identity) Validate(ctx context.Context, token string) (httpx.Session, error) {
	if len(token) != 64 {
		return httpx.Session{}, httpx.Err(401, "unauthenticated", "Sign in to continue")
	}
	r, err := c.Client.ValidateSession(ctx, &im.SessionRequest{Token: token})
	if err != nil {
		return httpx.Session{}, httpx.Err(503, "identity_unavailable", "Identity service is temporarily unavailable")
	}
	if !r.Valid || r.User == nil {
		return httpx.Session{}, httpx.Err(401, "unauthenticated", "Session expired or revoked")
	}
	return httpx.Session{User: FromUser(r.User), CSRFToken: r.GetCsrfToken()}, nil
}

func (c *Identity) Users(ctx context.Context, ids []string) ([]httpx.User, error) {
	users, _, err := c.UsersWithActive(ctx, ids)
	return users, err
}

func (c *Identity) UsersWithActive(ctx context.Context, ids []string) ([]httpx.User, map[string]bool, error) {
	unique := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	out := []httpx.User{}
	active := make(map[string]bool, len(unique))
	for start := 0; start < len(unique); start += 1000 {
		end := min(start+1000, len(unique))
		r, err := c.Client.GetUsers(ctx, &im.UsersRequest{Ids: unique[start:end]})
		if err != nil || r == nil {
			return nil, nil, httpx.Err(503, "identity_unavailable", "Identity service is temporarily unavailable")
		}
		batchActive := r.GetActiveById()
		for _, u := range r.Users {
			if u == nil {
				continue
			}
			out = append(out, FromUser(u))
			if batchActive != nil {
				active[u.Id] = batchActive[u.Id]
			} else {
				active[u.Id] = true
			}
		}
	}
	return out, active, nil
}

func (c *Identity) Ping(ctx context.Context) error {
	r, err := c.Client.Ping(ctx, &im.PingRequest{})
	if err != nil {
		return err
	}
	if !r.Ready {
		return fmt.Errorf("identity not ready")
	}
	return nil
}

func (c *Identity) ValidatePrincipal(ctx context.Context, token, key string) (httpx.Session, error) {
	r, err := c.Client.ValidatePrincipalToken(ctx, &im.PrincipalAuthRequest{Token: token, ServiceToken: key})
	if err != nil {
		return httpx.Session{}, httpx.Err(503, "identity_unavailable", "Identity service is temporarily unavailable")
	}
	if !r.Valid || r.User == nil {
		return httpx.Session{}, httpx.Err(401, "unauthenticated", "Participant credential expired or revoked")
	}
	return httpx.Session{User: FromUser(r.User), ServicePrincipal: true}, nil
}

// IdentityAdapter implements domain.IdentityDirectory over httpx.Identity.
type IdentityAdapter struct {
	Identity httpx.Identity
}

func NewIdentity(id httpx.Identity) IdentityAdapter {
	return IdentityAdapter{Identity: id}
}

func (a IdentityAdapter) Users(ctx context.Context, ids []string) ([]domain.User, error) {
	if a.Identity == nil {
		return nil, nil
	}
	us, err := a.Identity.Users(ctx, ids)
	if err != nil {
		return nil, err
	}
	return toDomainUsers(us), nil
}

type activeUsersProvider interface {
	UsersWithActive(ctx context.Context, ids []string) ([]httpx.User, map[string]bool, error)
}

func (a IdentityAdapter) UsersWithActive(ctx context.Context, ids []string) ([]domain.User, map[string]bool, error) {
	if a.Identity == nil {
		return nil, nil, httpx.Err(503, "identity_unavailable", "Identity service is temporarily unavailable")
	}
	if p, ok := a.Identity.(activeUsersProvider); ok {
		us, active, err := p.UsersWithActive(ctx, ids)
		if err != nil {
			return nil, nil, err
		}
		return toDomainUsers(us), active, nil
	}
	us, err := a.Identity.Users(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	active := make(map[string]bool, len(us))
	for _, u := range us {
		active[u.ID] = true
	}
	return toDomainUsers(us), active, nil
}

func toDomainUserStatus(st *httpx.UserStatus) *domain.UserStatus {
	if st == nil {
		return nil
	}
	var exp *time.Time
	if st.ExpiresAt != nil {
		t := st.ExpiresAt.UTC()
		exp = &t
	}
	return &domain.UserStatus{
		Emoji:        st.Emoji,
		Text:         st.Text,
		ExpiresAt:    exp,
		Availability: st.Availability,
	}
}

func toDomainUsers(us []httpx.User) []domain.User {
	out := make([]domain.User, 0, len(us))
	for _, u := range us {
		out = append(out, domain.User{
			ID:            u.ID,
			Email:         u.Email,
			DisplayName:   u.DisplayName,
			Kind:          u.Kind,
			PlatformRole:  u.PlatformRole,
			CreatedAt:     u.CreatedAt,
			AvatarVersion: u.AvatarVersion,
			Status:        toDomainUserStatus(u.Status),
		})
	}
	return out
}

func (a IdentityAdapter) Ping(ctx context.Context) error {
	if a.Identity == nil {
		return nil
	}
	return a.Identity.Ping(ctx)
}
