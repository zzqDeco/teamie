import { useState } from "react";

export const AVATAR_TONES = [
  "avatar-tone-1",
  "avatar-tone-2",
  "avatar-tone-3",
  "avatar-tone-4",
  "avatar-tone-5",
  "avatar-tone-6",
] as const;
export type AvatarTone = (typeof AVATAR_TONES)[number];

/** Deterministic FNV-1a 32-bit hash mapped onto the 6-hue avatar token palette. */
export function avatarTone(seed: string): AvatarTone {
  let hash = 0x811c9dc5;
  for (let i = 0; i < seed.length; i++) {
    hash ^= seed.charCodeAt(i);
    hash = Math.imul(hash, 0x01000193) >>> 0;
  }
  return AVATAR_TONES[hash % AVATAR_TONES.length]!;
}

export function Avatar({
  name,
  size = "",
  seed = "",
  avatarUrl = "",
  className = "",
}: {
  name: string;
  size?: "small" | "large" | "";
  seed?: string;
  avatarUrl?: string;
  className?: string;
}) {
  const [failedUrl, setFailedUrl] = useState("");
  const showImage = !!avatarUrl && failedUrl !== avatarUrl;
  return (
    <span
      className={`avatar ${size} ${avatarTone(seed || name)} ${className}`.trim()}
      aria-hidden="true"
    >
      {showImage ? (
        <img
          className="avatar-img"
          src={avatarUrl}
          alt=""
          loading="lazy"
          decoding="async"
          onError={() => setFailedUrl(avatarUrl)}
        />
      ) : (
        Array.from(name.trim())[0]?.toUpperCase() || "T"
      )}
    </span>
  );
}
