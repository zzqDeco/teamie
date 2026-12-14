import type { QueryClient } from "@tanstack/react-query";
import type {
  Bootstrap,
  Member,
  User,
  UserAvailability,
  UserStatus,
} from "@teamie/api-client";

export type StatusExpiryPreset = "none" | "30m" | "1h" | "4h" | "today";

export type StatusPreset = {
  id: string;
  emoji: string;
  text: string;
  availability: UserAvailability;
  expiry: StatusExpiryPreset;
};

export const STATUS_PRESETS: readonly StatusPreset[] = [
  { id: "focus", emoji: "💻", text: "专注中", availability: "busy", expiry: "1h" },
  { id: "meeting", emoji: "🗓", text: "会议中", availability: "busy", expiry: "1h" },
  { id: "lunch", emoji: "🍽", text: "午休中", availability: "auto", expiry: "1h" },
  { id: "vacation", emoji: "🌴", text: "休假中", availability: "dnd", expiry: "today" },
  { id: "dnd", emoji: "🔕", text: "请勿打扰", availability: "dnd", expiry: "1h" },
];

export const STATUS_EMOJIS: readonly string[] = [
  "💻",
  "🗓",
  "🍽",
  "🌴",
  "🔕",
  "🚀",
  "🎯",
  "🎧",
  "🏠",
  "🤒",
  "✨",
  "☕",
];

export const STATUS_EXPIRY_OPTIONS: readonly {
  value: StatusExpiryPreset;
  label: string;
}[] = [
  { value: "none", label: "不自动清除" },
  { value: "30m", label: "30 分钟后" },
  { value: "1h", label: "1 小时后" },
  { value: "4h", label: "4 小时后" },
  { value: "today", label: "今天结束" },
];

export const AVAILABILITY_OPTIONS: readonly {
  value: UserAvailability;
  label: string;
  hint: string;
}[] = [
  { value: "auto", label: "自动", hint: "正常接收推送通知" },
  { value: "busy", label: "忙碌", hint: "向同事展示忙碌状态" },
  { value: "dnd", label: "勿扰", hint: "静音 Web Push 推送提醒" },
];

export function computeStatusExpiresAt(
  preset: StatusExpiryPreset,
  now: Date = new Date(),
): string | undefined {
  if (preset === "none") return undefined;
  const ms = now.getTime();
  if (preset === "30m") return new Date(ms + 30 * 60_000).toISOString();
  if (preset === "1h") return new Date(ms + 60 * 60_000).toISOString();
  if (preset === "4h") return new Date(ms + 4 * 60 * 60_000).toISOString();
  const endOfDay = new Date(now);
  endOfDay.setHours(23, 59, 59, 0);
  if (endOfDay.getTime() <= ms + 60_000) {
    endOfDay.setDate(endOfDay.getDate() + 1);
  }
  return endOfDay.toISOString();
}

export function activeStatus(
  status?: UserStatus | null,
  nowMs: number = Date.now(),
): UserStatus | undefined {
  if (!status) return undefined;
  if (status.expiresAt) {
    const parsed = Date.parse(status.expiresAt);
    if (Number.isFinite(parsed) && parsed <= nowMs) {
      return undefined;
    }
  }
  const emoji = status.emoji?.trim() || "";
  const text = status.text?.trim() || "";
  const availability = status.availability || "auto";
  if (!emoji && !text && availability === "auto") {
    return undefined;
  }
  return {
    ...(emoji ? { emoji } : {}),
    ...(text ? { text } : {}),
    ...(status.expiresAt ? { expiresAt: status.expiresAt } : {}),
    availability,
  };
}

export function availabilityLabel(availability?: UserAvailability): string {
  if (availability === "dnd") return "勿扰";
  if (availability === "busy") return "忙碌";
  return "自动";
}

export function statusSummaryText(
  status?: UserStatus | null,
  nowMs: number = Date.now(),
): string {
  const effective = activeStatus(status, nowMs);
  if (!effective) return "";
  const parts: string[] = [];
  if (effective.emoji) parts.push(effective.emoji);
  if (effective.text) {
    parts.push(effective.text);
  } else if (effective.availability && effective.availability !== "auto") {
    parts.push(availabilityLabel(effective.availability));
  }
  return parts.join(" ");
}

export type ProfileUpdatedHint = {
  type: "profile.updated";
  userId?: string;
  displayName?: string;
  avatarVersion?: string;
  status?: UserStatus;
};

/**
 * Patches all cached workspace member lists (and current user / bootstrap if
 * the updated principal is the signed-in account) immediately on profile edits
 * or `profile.updated` WebSocket frames.
 */
export function patchCachedUserProfile(
  queryClient: QueryClient,
  patch: {
    userId: string;
    displayName?: string;
    avatarVersion?: string;
    status?: UserStatus;
  },
  currentUserId?: string,
  updateCurrentUser?: (next: User) => void,
): void {
  const { userId, displayName, avatarVersion, status } = patch;
  if (!userId) return;
  const hasAvatar = typeof avatarVersion === "string";
  const effectiveStatus = activeStatus(status);

  queryClient.setQueriesData<{ members: Member[] }>(
    { queryKey: ["members"] },
    (old) => {
      if (!old?.members?.length) return old;
      let changed = false;
      const nextMembers = old.members.map((member) => {
        if (member.userId !== userId) return member;
        changed = true;
        const updated: Member = {
          ...member,
          ...(displayName ? { displayName } : {}),
        };
        if (hasAvatar) {
          if (avatarVersion) updated.avatarVersion = avatarVersion;
          else delete updated.avatarVersion;
        }
        if (effectiveStatus) updated.status = effectiveStatus;
        else delete updated.status;
        return updated;
      });
      return changed ? { ...old, members: nextMembers } : old;
    },
  );

  if (currentUserId && userId === currentUserId) {
    let nextBootstrapUser: User | null = null;
    queryClient.setQueryData<Bootstrap>(["bootstrap", currentUserId], (old) => {
      if (!old?.user || old.user.id !== userId) return old;
      const updatedUser: User = {
        ...old.user,
        ...(displayName ? { displayName } : {}),
      };
      if (hasAvatar) {
        if (avatarVersion) updatedUser.avatarVersion = avatarVersion;
        else delete updatedUser.avatarVersion;
      }
      if (effectiveStatus) updatedUser.status = effectiveStatus;
      else delete updatedUser.status;
      nextBootstrapUser = updatedUser;
      return { ...old, user: updatedUser };
    });
    if (nextBootstrapUser && updateCurrentUser) {
      updateCurrentUser(nextBootstrapUser);
    }
  }
}

export function applyProfileUpdatedHint(
  hint: ProfileUpdatedHint,
  currentUserId: string,
  queryClient: QueryClient,
  updateCurrentUser?: (next: User) => void,
): void {
  if (hint.type !== "profile.updated" || typeof hint.userId !== "string") {
    return;
  }
  patchCachedUserProfile(
    queryClient,
    {
      userId: hint.userId,
      displayName:
        typeof hint.displayName === "string" && hint.displayName.trim()
          ? hint.displayName
          : undefined,
      avatarVersion:
        typeof hint.avatarVersion === "string" ? hint.avatarVersion : undefined,
      status: hint.status,
    },
    currentUserId,
    updateCurrentUser,
  );
}
