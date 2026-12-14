const SAFE_IMAGE_MEDIA_TYPES = new Set([
  "image/png",
  "image/jpeg",
  "image/webp",
  "image/gif",
]);

const COMPRESSIBLE_IMAGE_MEDIA_TYPES = new Set([
  "image/png",
  "image/jpeg",
  "image/webp",
]);

const GENERIC_CLIPBOARD_IMAGE_NAMES = new Set([
  "image.png",
  "image.jpg",
  "image.jpeg",
  "image.webp",
  "image.gif",
  "blob",
  "pasted-image",
  "pasted-image.png",
]);

const MIME_EXTENSIONS: Record<string, string> = {
  "image/png": "png",
  "image/jpeg": "jpg",
  "image/webp": "webp",
  "image/gif": "gif",
};

const MAX_COMPRESS_EDGE = 2560;
const MIN_COMPRESS_EDGE = 800;
const INITIAL_QUALITIES = [0.86, 0.76, 0.64, 0.52];
const SCALED_QUALITIES = [0.78, 0.62, 0.48];
const SCALE_STEP = 0.75;

export function isPreviewableImage(mediaType: string): boolean {
  const base = mediaType.split(";")[0]?.trim().toLowerCase() ?? "";
  return SAFE_IMAGE_MEDIA_TYPES.has(base);
}

export function isCompressibleImage(
  file: Pick<File, "type">,
): boolean {
  const base = (file.type || "").split(";")[0]?.trim().toLowerCase() ?? "";
  return COMPRESSIBLE_IMAGE_MEDIA_TYPES.has(base);
}

export function formatAttachmentSize(bytes: number): string {
  return bytes >= 1024 * 1024
    ? `${(bytes / (1024 * 1024)).toFixed(1)} MiB`
    : bytes >= 1024
      ? `${Math.ceil(bytes / 1024)} KiB`
      : `${bytes} B`;
}

/**
 * Matches backend `pkg/imlimits/filename.go` validation rules so invalid
 * filenames fail locally before upload.
 */
export function validateAttachmentFile(
  file: Pick<File, "name" | "size">,
  limit: number,
): string {
  if (!file.size) return "不能上传空文件";
  if (file.size > limit) return `文件超过 ${formatAttachmentSize(limit)} 上限`;
  if (
    !file.name ||
    file.name === "." ||
    file.name === ".." ||
    Array.from(file.name).length > 180 ||
    new TextEncoder().encode(file.name).length > 512 ||
    /[/\\]/.test(file.name) ||
    Array.from(file.name).some((c) => {
      const cp = c.codePointAt(0)!;
      return cp < 0x20 || (cp >= 0x7f && cp <= 0x9f);
    }) ||
    /\p{Cf}/u.test(file.name) ||
    file.name.trim() !== file.name
  ) {
    return "文件名无效，请重命名后上传";
  }
  return "";
}

function timestampSlug(now: Date): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`;
}

function extensionForMime(mediaType: string): string {
  const base = mediaType.split(";")[0]?.trim().toLowerCase() ?? "";
  return MIME_EXTENSIONS[base] ?? (base.startsWith("image/") ? "png" : "bin");
}

function uniqueClipboardFilename(
  mediaType: string,
  usedNames: Set<string>,
  now: Date,
): string {
  const ext = extensionForMime(mediaType);
  const stamp = timestampSlug(now);
  const prefix = mediaType.toLowerCase().startsWith("image/")
    ? "pasted-image"
    : "pasted-file";
  let candidate = `${prefix}-${stamp}.${ext}`;
  let suffix = 2;
  while (usedNames.has(candidate.toLowerCase())) {
    candidate = `${prefix}-${stamp}-${suffix}.${ext}`;
    suffix++;
  }
  usedNames.add(candidate.toLowerCase());
  return candidate;
}

function normalizeClipboardFile(
  file: File,
  usedNames: Set<string>,
  now: Date,
): File {
  const trimmed = file.name.trim();
  const lower = trimmed.toLowerCase();
  const needsName =
    !trimmed ||
    trimmed === "." ||
    trimmed === ".." ||
    (GENERIC_CLIPBOARD_IMAGE_NAMES.has(lower) && usedNames.has(lower));
  if (!needsName) {
    usedNames.add(lower);
    return file;
  }
  const nextName = uniqueClipboardFilename(file.type || "", usedNames, now);
  return new File([file], nextName, {
    type: file.type,
    lastModified: file.lastModified || now.getTime(),
  });
}

export type ClipboardExtraction = {
  files: File[];
  /** True when clipboard also carries meaningful text distinct from filenames. */
  hasDistinctText: boolean;
};

/**
 * Extracts pasted files from both `clipboardData.items` and
 * `clipboardData.files`, deduplicates identical entries, generates safe names
 * for unnamed/colliding screenshots, and detects mixed text+image clipboards.
 */
export function extractClipboardFiles(
  data: DataTransfer | null | undefined,
  existingNames: Iterable<string> = [],
  now = new Date(),
): ClipboardExtraction {
  if (!data) return { files: [], hasDistinctText: false };
  const raw: File[] = [];
  const seenRefs = new Set<File>();
  const seenKeys = new Set<string>();

  const pushUnique = (file: File | null | undefined) => {
    if (!file || seenRefs.has(file)) return;
    const key = `${file.name}\u0000${file.size}\u0000${file.type}\u0000${file.lastModified}`;
    if (seenKeys.has(key)) return;
    seenRefs.add(file);
    seenKeys.add(key);
    raw.push(file);
  };

  if (data.files && data.files.length > 0) {
    for (const file of Array.from(data.files)) pushUnique(file);
  }
  if (data.items && data.items.length > 0) {
    for (const item of Array.from(data.items)) {
      if (item.kind === "file") {
        pushUnique(item.getAsFile());
      }
    }
  }

  const usedNames = new Set<string>();
  for (const name of existingNames) {
    const trimmed = name.trim().toLowerCase();
    if (trimmed) usedNames.add(trimmed);
  }
  const files = raw.map((file) => normalizeClipboardFile(file, usedNames, now));

  const plainText =
    typeof data.getData === "function"
      ? (data.getData("text/plain") || "").trim()
      : "";
  let hasDistinctText = false;
  if (plainText) {
    const fileNames = new Set(
      raw.map((f) => f.name.trim()).filter(Boolean),
    );
    const lines = plainText
      .split(/\r?\n/)
      .map((line) => line.trim())
      .filter(Boolean);
    const onlyFilenameEcho =
      lines.length > 0 &&
      fileNames.size > 0 &&
      lines.every((line) => fileNames.has(line));
    hasDistinctText = !onlyFilenameEcho;
  }

  return { files, hasDistinctText };
}

type WebkitEntryLike = { isDirectory?: boolean };
type DataTransferItemWithEntry = DataTransferItem & {
  webkitGetAsEntry?: () => WebkitEntryLike | null;
};

export type DroppedFilesExtraction = {
  files: File[];
  rejectedDirectories: number;
};

/**
 * Extracts dropped files while explicitly rejecting dropped directories via
 * `webkitGetAsEntry()?.isDirectory` instead of letting 0-byte directory stubs
 * fail with confusing upload errors.
 */
export function extractDroppedFiles(
  data: DataTransfer | null | undefined,
): DroppedFilesExtraction {
  if (!data) return { files: [], rejectedDirectories: 0 };
  const items = data.items ? Array.from(data.items) : [];
  let rejectedDirectories = 0;
  const fromItems: File[] = [];
  let inspectedItems = false;

  for (const item of items) {
    if (item.kind !== "file") continue;
    inspectedItems = true;
    const withEntry = item as DataTransferItemWithEntry;
    const entry =
      typeof withEntry.webkitGetAsEntry === "function"
        ? withEntry.webkitGetAsEntry()
        : null;
    if (entry?.isDirectory) {
      rejectedDirectories++;
      continue;
    }
    const file = item.getAsFile();
    if (file) fromItems.push(file);
  }

  if (inspectedItems) {
    return { files: fromItems, rejectedDirectories };
  }
  return {
    files: Array.from(data.files || []),
    rejectedDirectories: 0,
  };
}

export type ImageCompressionResult = {
  file: File;
  compressed: boolean;
  originalSize: number;
};

type DecodedImage = {
  width: number;
  height: number;
  draw: (ctx: CanvasRenderingContext2D, w: number, h: number) => void;
  close: () => void;
};

async function decodeImageForCanvas(file: File): Promise<DecodedImage | null> {
  if (typeof createImageBitmap === "function") {
    try {
      const bitmap = await createImageBitmap(file);
      if (bitmap.width > 0 && bitmap.height > 0) {
        return {
          width: bitmap.width,
          height: bitmap.height,
          draw: (ctx, w, h) => ctx.drawImage(bitmap, 0, 0, w, h),
          close: () => bitmap.close(),
        };
      }
      bitmap.close();
    } catch {
      // Fall through to HTMLImageElement decoding.
    }
  }
  if (
    typeof Image === "undefined" ||
    typeof URL.createObjectURL !== "function"
  ) {
    return null;
  }
  let objectUrl = "";
  try {
    objectUrl = URL.createObjectURL(file);
  } catch {
    return null;
  }
  try {
    const img = await new Promise<HTMLImageElement>((resolve, reject) => {
      const el = new Image();
      el.onload = () => resolve(el);
      el.onerror = () => reject(new Error("image_decode_failed"));
      el.src = objectUrl;
    });
    const width = img.naturalWidth || img.width;
    const height = img.naturalHeight || img.height;
    if (width <= 0 || height <= 0) {
      URL.revokeObjectURL(objectUrl);
      return null;
    }
    return {
      width,
      height,
      draw: (ctx, w, h) => ctx.drawImage(img, 0, 0, w, h),
      close: () => URL.revokeObjectURL(objectUrl),
    };
  } catch {
    URL.revokeObjectURL(objectUrl);
    return null;
  }
}

function canvasToBlob(
  canvas: HTMLCanvasElement,
  mimeType: string,
  quality: number,
): Promise<Blob | null> {
  return new Promise((resolve) => {
    try {
      canvas.toBlob((blob) => resolve(blob), mimeType, quality);
    } catch {
      resolve(null);
    }
  });
}

function replaceImageExtension(filename: string, mimeType: string): string {
  const ext = extensionForMime(mimeType);
  const dot = filename.lastIndexOf(".");
  const stem = dot > 0 ? filename.slice(0, dot) : filename || "pasted-image";
  const next = `${stem}.${ext}`;
  return Array.from(next).length <= 180 ? next : `compressed-image.${ext}`;
}

async function defaultCompressOversizedImage(
  file: File,
  maxBytes: number,
): Promise<ImageCompressionResult> {
  const originalSize = file.size;
  if (
    originalSize <= maxBytes ||
    !isCompressibleImage(file) ||
    typeof document === "undefined"
  ) {
    return { file, compressed: false, originalSize };
  }

  const decoded = await decodeImageForCanvas(file);
  if (!decoded) {
    return { file, compressed: false, originalSize };
  }

  try {
    const canvas = document.createElement("canvas");
    const ctx = canvas.getContext("2d");
    if (!ctx) return { file, compressed: false, originalSize };

    let targetW = decoded.width;
    let targetH = decoded.height;
    const longest = Math.max(targetW, targetH);
    if (longest > MAX_COMPRESS_EDGE) {
      const ratio = MAX_COMPRESS_EDGE / longest;
      targetW = Math.max(1, Math.round(targetW * ratio));
      targetH = Math.max(1, Math.round(targetH * ratio));
    }

    const mimeCandidates: string[] = ["image/webp", "image/jpeg"];
    let bestBlob: Blob | null = null;
    let pass = 0;

    while (pass < 4) {
      canvas.width = targetW;
      canvas.height = targetH;
      const qualities = pass === 0 ? INITIAL_QUALITIES : SCALED_QUALITIES;

      for (const mime of mimeCandidates) {
        ctx.clearRect(0, 0, targetW, targetH);
        if (mime === "image/jpeg") {
          ctx.fillStyle = "#ffffff";
          ctx.fillRect(0, 0, targetW, targetH);
        }
        decoded.draw(ctx, targetW, targetH);

        for (const quality of qualities) {
          const blob = await canvasToBlob(canvas, mime, quality);
          if (!blob || blob.size <= 0) continue;
          // Some browsers silently fall back to image/png when webp is unsupported.
          if (mime === "image/webp" && blob.type !== "image/webp") break;
          if (!bestBlob || blob.size < bestBlob.size) {
            bestBlob = blob;
          }
          if (blob.size <= maxBytes) {
            const nextName = replaceImageExtension(file.name, blob.type || mime);
            const compressedFile = new File([blob], nextName, {
              type: blob.type || mime,
              lastModified: file.lastModified,
            });
            return {
              file: compressedFile,
              compressed: true,
              originalSize,
            };
          }
        }
      }

      const nextLongest = Math.round(Math.max(targetW, targetH) * SCALE_STEP);
      if (nextLongest < MIN_COMPRESS_EDGE) break;
      targetW = Math.max(1, Math.round(targetW * SCALE_STEP));
      targetH = Math.max(1, Math.round(targetH * SCALE_STEP));
      pass++;
    }

    if (bestBlob && bestBlob.size <= maxBytes) {
      const mime = bestBlob.type || "image/jpeg";
      const compressedFile = new File(
        [bestBlob],
        replaceImageExtension(file.name, mime),
        { type: mime, lastModified: file.lastModified },
      );
      return { file: compressedFile, compressed: true, originalSize };
    }
    return { file, compressed: false, originalSize };
  } finally {
    decoded.close();
  }
}

export const imageIntake = {
  compressOversizedImage: defaultCompressOversizedImage,
};
