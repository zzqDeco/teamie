import type { Attachment, SearchFileType } from "@teamie/api-client";

export type DatePreset = "any" | "today" | "7d" | "30d" | "custom";

export const SEARCH_FILE_TYPE_OPTIONS: ReadonlyArray<{
  value: "" | SearchFileType;
  label: string;
}> = [
  { value: "", label: "不限类型" },
  { value: "image", label: "图片" },
  { value: "video", label: "视频" },
  { value: "audio", label: "音频" },
  { value: "document", label: "文档" },
  { value: "other", label: "其他文件" },
];

const VALID_FILE_TYPES = new Set<string>([
  "image",
  "video",
  "audio",
  "document",
  "other",
]);

const VIDEO_EXT_RE = /\.(mp4|webm|mov|mkv|avi|m4v)$/i;
const AUDIO_EXT_RE = /\.(mp3|wav|m4a|flac|ogg|aac)$/i;
const DOCUMENT_EXT_RE =
  /\.(pdf|doc|docx|xls|xlsx|ppt|pptx|txt|md|csv|json|xml|rtf|pages|numbers|key)$/i;

export function parseSearchFileType(raw: string | null): "" | SearchFileType {
  const normalized = (raw || "").trim().toLowerCase();
  return VALID_FILE_TYPES.has(normalized)
    ? (normalized as SearchFileType)
    : "";
}

export function parseDatePreset(
  raw: string | null,
  after: string,
  before: string,
): DatePreset {
  if (raw === "today" || raw === "7d" || raw === "30d" || raw === "custom") {
    return raw;
  }
  if (after || before) return "custom";
  return "any";
}

export function parseTimeOfDay(
  rawTime: string,
): { hour: number; minute: number } | null {
  const match = /^(\d{2}):(\d{2})$/.exec(rawTime.trim());
  if (!match) return null;
  const hour = Number(match[1]);
  const minute = Number(match[2]);
  if (hour < 0 || hour > 23 || minute < 0 || minute > 59) return null;
  return { hour, minute };
}

export function isoDateTimeBoundary(
  rawDate: string,
  rawTime: string,
  endOfDay: boolean,
): string | undefined {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(rawDate.trim());
  if (!match) return undefined;
  const year = Number(match[1]);
  const month = Number(match[2]) - 1;
  const day = Number(match[3]);
  const parsedTime = rawTime ? parseTimeOfDay(rawTime) : null;
  const parsed = parsedTime
    ? new Date(
        year,
        month,
        day,
        parsedTime.hour,
        parsedTime.minute,
        endOfDay ? 59 : 0,
        endOfDay ? 999 : 0,
      )
    : endOfDay
      ? new Date(year, month, day, 23, 59, 59, 999)
      : new Date(year, month, day, 0, 0, 0, 0);
  if (
    Number.isNaN(parsed.getTime()) ||
    parsed.getFullYear() !== year ||
    parsed.getMonth() !== month ||
    parsed.getDate() !== day
  ) {
    return undefined;
  }
  return parsed.toISOString();
}

export function isInvertedDateTimeRange(
  afterDate: string,
  afterTime: string,
  beforeDate: string,
  beforeTime: string,
): boolean {
  if (!afterDate || !beforeDate) return false;
  const start = isoDateTimeBoundary(afterDate, afterTime, false);
  const end = isoDateTimeBoundary(beforeDate, beforeTime, true);
  if (!start || !end) return false;
  return start > end;
}

export function presetStartIso(
  preset: "today" | "7d" | "30d",
  nowMs = Date.now(),
): string {
  if (preset === "today") {
    const now = new Date(nowMs);
    return new Date(
      now.getFullYear(),
      now.getMonth(),
      now.getDate(),
      0,
      0,
      0,
      0,
    ).toISOString();
  }
  const days = preset === "7d" ? 7 : 30;
  return new Date(nowMs - days * 24 * 60 * 60 * 1000).toISOString();
}

/**
 * Frontend counterpart of backend `attachmentFileTypePredicate` SQL rules so
 * in-conversation result previews highlight only matching attachment kinds.
 */
export function matchesAttachmentFileType(
  attachment: Pick<Attachment, "filename" | "mediaType" | "image">,
  fileType: SearchFileType,
): boolean {
  const mt = (attachment.mediaType || "").split(";")[0]?.trim().toLowerCase() ?? "";
  const name = (attachment.filename || "").trim();
  const isImage = mt.startsWith("image/") || Boolean(attachment.image?.width && attachment.image.width > 0);
  const isVideo = mt.startsWith("video/") || VIDEO_EXT_RE.test(name);
  const isAudio =
    mt.startsWith("audio/") ||
    mt === "application/ogg" ||
    AUDIO_EXT_RE.test(name);
  const isDocument =
    mt === "application/pdf" ||
    mt.startsWith("text/") ||
    DOCUMENT_EXT_RE.test(name);

  switch (fileType) {
    case "image":
      return isImage;
    case "video":
      return isVideo;
    case "audio":
      return isAudio;
    case "document":
      return isDocument;
    case "other":
      return !isImage && !isVideo && !isAudio && !isDocument;
  }
}
