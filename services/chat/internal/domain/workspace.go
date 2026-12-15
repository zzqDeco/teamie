package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	MaxWorkspaceMembers = 500
	MaxGroupMembers     = 50
)

type UserStatus struct {
	Emoji        string     `json:"emoji,omitempty"`
	Text         string     `json:"text,omitempty"`
	ExpiresAt    *time.Time `json:"expiresAt,omitempty"`
	Availability string     `json:"availability,omitempty"`
}

type User struct {
	ID            string      `json:"id"`
	Email         string      `json:"email"`
	DisplayName   string      `json:"displayName"`
	Kind          string      `json:"kind"`
	PlatformRole  string      `json:"platformRole"`
	CreatedAt     time.Time   `json:"createdAt"`
	AvatarVersion string      `json:"avatarVersion,omitempty"`
	Status        *UserStatus `json:"status,omitempty"`
}

type Workspace struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedBy string    `json:"createdBy"`
	OwnerID   string    `json:"ownerId,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

func (w Workspace) EffectiveOwnerID() string {
	if w.OwnerID != "" {
		return w.OwnerID
	}
	return w.CreatedBy
}

type Member struct {
	UserID        string      `json:"userId"`
	DisplayName   string      `json:"displayName"`
	Role          string      `json:"role"`
	Kind          string      `json:"kind"`
	AvatarVersion string      `json:"avatarVersion,omitempty"`
	Status        *UserStatus `json:"status,omitempty"`
}

func NewID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func RandomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func HashString(v string) string {
	h := sha256.Sum256([]byte(v))
	return hex.EncodeToString(h[:])
}

func BoundedString(v string, min, max int) bool {
	n := len([]rune(strings.TrimSpace(v)))
	return n >= min && n <= max
}

func ValidServiceKey(expected, provided string) bool {
	return expected != "" && provided != "" && subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) == 1
}

func NormalizedIDs(ids []string) []string {
	set := map[string]bool{}
	for _, id := range ids {
		if id != "" {
			set[id] = true
		}
	}
	out := []string{}
	for id := range set {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
