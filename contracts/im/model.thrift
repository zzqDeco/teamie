namespace go im

struct UserStatus {
  1: optional string emoji
  2: optional string text
  3: optional string expiresAt
  4: optional string availability
}

// IM participants remain independent from any future Agent runtime.
struct User {
  1: required string id
  2: required string email
  3: required string displayName
  4: required string kind
  5: required string createdAt
  6: required string platformRole
  7: optional string avatarVersion
  8: optional UserStatus status
}

struct PingRequest {}
struct PingResponse { 1: required bool ready }
