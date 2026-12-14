import { BellOff, MessageCircle } from "lucide-react";
import { userAvatarUrl } from "@teamie/api-client";
import type { Member, UserStatus } from "@teamie/api-client";
import {
  formatPresenceLabel,
  presenceClassName,
  useUserPresence,
} from "../engagement-store";
import { formatDateTime } from "../format-datetime";
import { ICON } from "../icons";
import { Avatar, BadgePill, Button, Modal } from "../ui";
import {
  activeStatus,
  availabilityLabel,
  statusSummaryText,
} from "./status-format";

export function UserStatusBadge({
  status,
  compact = false,
}: {
  status?: UserStatus | null;
  compact?: boolean;
}) {
  const effective = activeStatus(status);
  if (!effective) return null;
  const summary = statusSummaryText(effective);
  const isDnd = effective.availability === "dnd";
  return (
    <span
      className={`user-status-badge ${isDnd ? "user-status-dnd" : ""}`}
      title={summary}
    >
      <span className="sr-only">状态：{summary}</span>
      {effective.emoji ? (
        <span aria-hidden="true">{effective.emoji}</span>
      ) : isDnd ? (
        <BellOff size={ICON.xs} aria-hidden="true" />
      ) : null}
      {!compact && effective.text && (
        <span className="user-status-text" aria-hidden="true">
          {effective.text}
        </span>
      )}
    </span>
  );
}

export function UserProfileModal({
  member,
  isSelf = false,
  presenceEnabled = false,
  onStartDirect,
  onClose,
}: {
  member: Pick<
    Member,
    "userId" | "displayName" | "kind" | "role" | "avatarVersion" | "status"
  >;
  isSelf?: boolean;
  presenceEnabled?: boolean;
  onStartDirect?: () => void;
  onClose: () => void;
}) {
  const presenceState = useUserPresence(
    member.kind === "human" ? member.userId : undefined,
    presenceEnabled,
  );
  const effective = activeStatus(member.status);

  return (
    <Modal title="成员资料" onClose={onClose}>
      <div className="user-profile-card">
        <div className="user-profile-header">
          <Avatar
            name={member.displayName}
            seed={member.userId}
            avatarUrl={userAvatarUrl(member.userId, member.avatarVersion)}
            size="large"
          />
          <div className="user-profile-meta">
            <h3>{member.displayName}</h3>
            <div>
              <BadgePill>
                {member.role === "owner" ? "空间所有者" : "成员"}
              </BadgePill>
              {isSelf && <BadgePill tone="brand">你</BadgePill>}
              {presenceEnabled && member.kind === "human" && (
                <BadgePill
                  className={`member-presence-badge ${presenceClassName(presenceState)}`}
                >
                  <i
                    className={`presence-dot ${presenceClassName(presenceState)}`}
                    aria-hidden="true"
                  />
                  {formatPresenceLabel(presenceState)}
                </BadgePill>
              )}
            </div>
          </div>
        </div>
        {effective && (
          <div className="user-profile-status-box">
            <div>
              {effective.emoji && (
                <span aria-hidden="true">{effective.emoji} </span>
              )}
              <b>{effective.text || availabilityLabel(effective.availability)}</b>
              {effective.availability && effective.availability !== "auto" && (
                <BadgePill
                  tone={effective.availability === "dnd" ? "danger" : "warning"}
                >
                  {availabilityLabel(effective.availability)}
                </BadgePill>
              )}
            </div>
            {effective.expiresAt && (
              <small className="user-profile-status-expiry">
                自动清除于 {formatDateTime(effective.expiresAt, "full")}
              </small>
            )}
          </div>
        )}
        {!isSelf && onStartDirect && (
          <div className="user-profile-actions">
            <Button
              type="button"
              onClick={() => {
                onClose();
                onStartDirect();
              }}
            >
              <MessageCircle size={ICON.sm} aria-hidden="true" />
              发起私信
            </Button>
          </div>
        )}
      </div>
    </Modal>
  );
}
