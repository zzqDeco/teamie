package httpx

import "time"

// WireUserStatus matches the generated Thrift getter methods on *im.UserStatus
// without introducing a contracts/gen/im dependency into teamie/pkg.
type WireUserStatus interface {
	comparable
	GetEmoji() string
	GetText() string
	GetExpiresAt() string
	GetAvailability() string
}

// WireUser matches the generated Thrift getter methods on *im.User.
type WireUser[S WireUserStatus] interface {
	comparable
	GetId() string
	GetEmail() string
	GetDisplayName() string
	GetKind() string
	GetCreatedAt() string
	GetPlatformRole() string
	GetAvatarVersion() string
	IsSetStatus() bool
	GetStatus() S
}

// UserFromWire converts a generated Kitex/Thrift *im.User pointer into an httpx.User.
func UserFromWire[S WireUserStatus, U WireUser[S]](u U) User {
	var zeroU U
	if u == zeroU {
		return User{}
	}
	at, _ := time.Parse(time.RFC3339Nano, u.GetCreatedAt())
	var st *UserStatus
	if u.IsSetStatus() {
		rawSt := u.GetStatus()
		var zeroS S
		if rawSt != zeroS {
			var exp *time.Time
			if rawExp := rawSt.GetExpiresAt(); rawExp != "" {
				if parsed, err := time.Parse(time.RFC3339Nano, rawExp); err == nil {
					t := parsed.UTC()
					exp = &t
				}
			}
			st = &UserStatus{
				Emoji:        rawSt.GetEmoji(),
				Text:         rawSt.GetText(),
				ExpiresAt:    exp,
				Availability: rawSt.GetAvailability(),
			}
		}
	}
	return User{
		ID:            u.GetId(),
		Email:         u.GetEmail(),
		DisplayName:   u.GetDisplayName(),
		Kind:          u.GetKind(),
		PlatformRole:  u.GetPlatformRole(),
		CreatedAt:     at,
		AvatarVersion: u.GetAvatarVersion(),
		Status:        st,
	}
}
