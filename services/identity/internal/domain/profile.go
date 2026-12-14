package domain

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	MaxAvatarUploadBytes     = 2 * 1024 * 1024
	MaxAvatarStoredBytes     = 128 * 1024
	AvatarDimension          = 256
	MaxAvatarSourceDimension = 4096
	MaxAvatarDecodedBytes    = 16 * 1024 * 1024
	MaxStatusTextRunes       = 60
	MaxStatusExpiryWindow    = 365 * 24 * time.Hour

	AvailabilityAuto = "auto"
	AvailabilityBusy = "busy"
	AvailabilityDND  = "dnd"
)

// UserStatus represents a human user's optional personal status and availability preference.
type UserStatus struct {
	Emoji        string     `json:"emoji,omitempty"`
	Text         string     `json:"text,omitempty"`
	ExpiresAt    *time.Time `json:"expiresAt,omitempty"`
	Availability string     `json:"availability,omitempty"`
}

// UserAvatar stores a normalized square avatar image for a human account.
type UserAvatar struct {
	UserID    string
	Version   string
	MediaType string
	Content   []byte
	UpdatedAt time.Time
}

// ValidateStatusEmoji verifies that emoji is either empty or an exact Unicode 17.0 sequence.
func ValidateStatusEmoji(emoji string) error {
	if emoji == "" {
		return nil
	}
	if len(emoji) > 64 || !utf8.ValidString(emoji) {
		return ErrInvalidStatus()
	}
	if _, ok := slices.BinarySearch(reactionEmojiSequences, emoji); !ok {
		return ErrInvalidStatus()
	}
	return nil
}

// ValidateUserStatus validates and normalizes status emoji, text, availability, and expiry.
func ValidateUserStatus(rawEmoji, rawText, rawAvailability, rawExpiresAt string, now time.Time) (UserStatus, error) {
	emoji := strings.TrimSpace(rawEmoji)
	if err := ValidateStatusEmoji(emoji); err != nil {
		return UserStatus{}, err
	}
	text := strings.TrimSpace(rawText)
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > MaxStatusTextRunes {
		return UserStatus{}, ErrInvalidStatus()
	}
	for _, r := range text {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return UserStatus{}, ErrInvalidStatus()
		}
	}
	availability := strings.ToLower(strings.TrimSpace(rawAvailability))
	if availability == "" {
		availability = AvailabilityAuto
	}
	switch availability {
	case AvailabilityAuto, AvailabilityBusy, AvailabilityDND:
	default:
		return UserStatus{}, ErrInvalidStatus()
	}
	var expiresAt *time.Time
	rawExp := strings.TrimSpace(rawExpiresAt)
	if rawExp != "" {
		parsed, err := time.Parse(time.RFC3339Nano, rawExp)
		if err != nil {
			return UserStatus{}, ErrInvalidStatus()
		}
		utc := parsed.UTC()
		if !utc.After(now) || utc.After(now.Add(MaxStatusExpiryWindow)) {
			return UserStatus{}, ErrInvalidStatus()
		}
		expiresAt = &utc
	}
	if emoji == "" && text == "" && availability == AvailabilityAuto {
		expiresAt = nil
	}
	return UserStatus{
		Emoji:        emoji,
		Text:         text,
		ExpiresAt:    expiresAt,
		Availability: availability,
	}, nil
}

// EffectiveUserStatus projects persisted status columns at now, automatically
// hiding expired statuses without requiring background cleanup jobs.
func EffectiveUserStatus(emoji, text, availability string, expiresAt *time.Time, now time.Time) *UserStatus {
	if expiresAt != nil && !expiresAt.After(now) {
		return nil
	}
	avail := strings.ToLower(strings.TrimSpace(availability))
	if avail == "" {
		avail = AvailabilityAuto
	}
	if emoji == "" && text == "" && avail == AvailabilityAuto {
		return nil
	}
	var expCopy *time.Time
	if expiresAt != nil {
		utc := expiresAt.UTC()
		expCopy = &utc
	}
	return &UserStatus{
		Emoji:        emoji,
		Text:         text,
		ExpiresAt:    expCopy,
		Availability: avail,
	}
}
