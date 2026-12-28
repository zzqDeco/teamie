package app

import (
	"context"
	"time"

	"teamie/services/identity/internal/domain"
)

func (s *Service) publishProfileUpdated(ctx context.Context, u domain.User) {
	if s.Hints != nil {
		s.Hints.PublishProfileUpdated(ctx, u)
	}
}

// UpdateStatus validates and updates a human user's personal status and availability.
func (s *Service) UpdateStatus(ctx context.Context, userID, emoji, text, availability, rawExpiresAt string) (domain.User, error) {
	status, err := domain.ValidateUserStatus(emoji, text, availability, rawExpiresAt, time.Now().UTC())
	if err != nil {
		return domain.User{}, err
	}
	u, err := s.Users.UpdateStatus(ctx, userID, status)
	if err != nil {
		return domain.User{}, err
	}
	s.publishProfileUpdated(ctx, u)
	return u, nil
}

// UploadAvatar processes and persists a human user's square avatar image.
func (s *Service) UploadAvatar(ctx context.Context, userID string, raw []byte) (domain.User, error) {
	if s.Avatars == nil {
		return domain.User{}, domain.ErrAvatarBusy()
	}
	mediaType, content, version, err := s.Avatars.ProcessAvatar(ctx, raw)
	if err != nil {
		return domain.User{}, err
	}
	var u domain.User
	err = s.Tx.WithinTx(ctx, func(txCtx context.Context) error {
		var setErr error
		u, setErr = s.Users.SetAvatar(txCtx, userID, version, mediaType, content)
		return setErr
	})
	if err != nil {
		return domain.User{}, err
	}
	s.publishProfileUpdated(ctx, u)
	return u, nil
}

// DeleteAvatar removes a human user's custom avatar, reverting to initials.
func (s *Service) DeleteAvatar(ctx context.Context, userID string) (domain.User, error) {
	var u domain.User
	err := s.Tx.WithinTx(ctx, func(txCtx context.Context) error {
		var delErr error
		u, delErr = s.Users.DeleteAvatar(txCtx, userID)
		return delErr
	})
	if err != nil {
		return domain.User{}, err
	}
	s.publishProfileUpdated(ctx, u)
	return u, nil
}

// GetAvatar loads a user's persisted avatar bytes and metadata.
func (s *Service) GetAvatar(ctx context.Context, userID string) (domain.UserAvatar, error) {
	if !domain.BoundedString(userID, 1, 128) {
		return domain.UserAvatar{}, domain.ErrAvatarNotFound()
	}
	av, found, err := s.Users.GetAvatar(ctx, userID)
	if err != nil {
		return domain.UserAvatar{}, err
	}
	if !found {
		return domain.UserAvatar{}, domain.ErrAvatarNotFound()
	}
	return av, nil
}

// GetAvatarVersion loads only a user's active avatar version without fetching image bytes.
func (s *Service) GetAvatarVersion(ctx context.Context, userID string) (string, error) {
	if !domain.BoundedString(userID, 1, 128) {
		return "", domain.ErrAvatarNotFound()
	}
	ver, found, err := s.Users.GetAvatarVersion(ctx, userID)
	if err != nil {
		return "", err
	}
	if !found {
		return "", domain.ErrAvatarNotFound()
	}
	return ver, nil
}
