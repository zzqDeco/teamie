// Package redisinfra publishes best-effort profile update hints to Realtime over Redis pub/sub.
package redisinfra

import (
	"context"
	"encoding/json"
	"time"

	"github.com/redis/go-redis/v9"
	"teamie/services/identity/internal/domain"
)

const hintChannel = "teamie:im:hints:v1"

// Publisher implements domain.ProfileHintPublisher using a disposable Redis pub/sub client.
type Publisher struct {
	Client *redis.Client
}

type profileStatusHint struct {
	Emoji        string `json:"emoji,omitempty"`
	Text         string `json:"text,omitempty"`
	ExpiresAt    string `json:"expiresAt,omitempty"`
	Availability string `json:"availability,omitempty"`
}

type profileUpdatedHint struct {
	Type          string             `json:"type"`
	UserID        string             `json:"userId"`
	DisplayName   string             `json:"displayName,omitempty"`
	AvatarVersion string             `json:"avatarVersion"`
	Status        *profileStatusHint `json:"status,omitempty"`
}

// PublishProfileUpdated sends a best-effort profile.updated hint to Realtime.
func (p Publisher) PublishProfileUpdated(ctx context.Context, user domain.User) {
	if p.Client == nil || user.ID == "" {
		return
	}
	msg := profileUpdatedHint{
		Type:          "profile.updated",
		UserID:        user.ID,
		DisplayName:   user.DisplayName,
		AvatarVersion: user.AvatarVersion,
	}
	if user.Status != nil {
		st := &profileStatusHint{
			Emoji:        user.Status.Emoji,
			Text:         user.Status.Text,
			Availability: user.Status.Availability,
		}
		if user.Status.ExpiresAt != nil {
			st.ExpiresAt = user.Status.ExpiresAt.UTC().Format(time.RFC3339Nano)
		}
		msg.Status = st
	}
	payload, err := json.Marshal(msg)
	if err != nil {
		return
	}
	pubCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_ = p.Client.Publish(pubCtx, hintChannel, payload).Err()
}
