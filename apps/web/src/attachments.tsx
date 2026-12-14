import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { Download, File as FileIcon, LoaderCircle, Paperclip, RefreshCw } from "lucide-react";
import { api } from "@teamie/api-client";
import type { Attachment, AttachmentLimits } from "@teamie/api-client";
import { errorText } from "./errors";
import { subscribeAttachmentPreview, subscribeAttachmentThumbnail } from "./attachment-previews";
import {
  addAttachmentDraftFiles, beginOfflineAttachmentStaging, consumeAttachmentDraft,
  consumeAttachmentDraftForSend, endOfflineAttachmentStaging, hasPendingOfflineStaging,
  hydrateStagedAttachmentDrafts, promoteStagedAttachmentDrafts, pruneExpiredAttachmentDrafts,
  queueAttachmentUpload, readAttachmentDraft, removeAttachmentDraftFile, subscribeAttachmentDrafts,
} from "./attachment-drafts";
import type { DraftFile } from "./attachment-drafts";
import { deleteStagedAttachment, OfflineAttachmentStoreError, stageOfflineAttachment } from "./pwa/offline-attachments";
import type { StagedAttachmentSummary } from "./pwa/offline-attachments";
import { chatStore } from "./store";
import { ICON } from "./icons";
import { toast } from "./toast";
import { AttachmentLightbox } from "./chat/attachment-lightbox";
import type { LightboxImageItem } from "./chat/attachment-lightbox";
import {
  formatAttachmentSize,
  imageIntake,
  isCompressibleImage,
  isPreviewableImage,
  validateAttachmentFile,
} from "./chat/attachment-intake";
import "./styles/attachments.css";

export { AttachmentDraft } from "./chat/attachment-draft-list";
export { isPreviewableImage };
export type { DraftFile } from "./attachment-drafts";
export const fileSize = formatAttachmentSize;
export const validateFile = validateAttachmentFile;

/**
 * Pending files for one conversation, backed by the module-level draft store
 * so they survive conversation switches and same-conversation remounts.
 */
export function useAttachmentDraft(
  conversationId: string,
  limits: AttachmentLimits,
  offline = false,
) {
  const files = useSyncExternalStore(subscribeAttachmentDrafts, () =>
    readAttachmentDraft(conversationId),
  );
  const stagingPending = useSyncExternalStore(subscribeAttachmentDrafts, () =>
    hasPendingOfflineStaging(conversationId),
  );
  const [error, setError] = useState({ conversationId, message: "" });
  const [compressing, setCompressing] = useState({ conversationId, count: 0 });
  const offlineRef = useRef(offline);
  const conversationRef = useRef(conversationId);
  useEffect(() => {
    conversationRef.current = conversationId;
  }, [conversationId]);
  useEffect(() => {
    let active = true;
    pruneExpiredAttachmentDrafts(conversationId);
    void hydrateStagedAttachmentDrafts(
      conversationId,
      !offline,
      limits.maxFilesPerMessage,
    ).then((overflow) => {
      if (active && overflow > 0) {
        setError({
          conversationId,
          message: `本地还有 ${overflow} 个暂存文件超出单条上限（${limits.maxFilesPerMessage} 个），发送或移除后将自动加载。`,
        });
      }
    });
    return () => {
      active = false;
    };
  }, [conversationId, offline, limits.maxFilesPerMessage]);
  useEffect(() => {
    offlineRef.current = offline;
    if (!offline) {
      promoteStagedAttachmentDrafts();
    }
  }, [offline]);
  const showError = (message: string) => setError({ conversationId, message });
  function enqueueAccepted(accepted: DraftFile[], isOfflineNow: boolean) {
    if (!accepted.length) return;
    if (!isOfflineNow) {
      addAttachmentDraftFiles(conversationId, accepted);
      return;
    }
    const userId = chatStore.getSnapshot().userId;
    const generation = chatStore.generation;
    if (!userId) return;
    beginOfflineAttachmentStaging(conversationId, userId);
    void (async () => {
      try {
        const staged: DraftFile[] = [];
        let lastErr = "";
        const baseCreatedAt = Date.now();
        for (let i = 0; i < accepted.length; i++) {
          const item = accepted[i];
          if (chatStore.generation !== generation) return;
          try {
            await stageOfflineAttachment({
              id: item.id,
              uploadKey: item.uploadKey,
              userId,
              conversationId,
              clientMessageId: "",
              name: item.file.name,
              type: item.file.type || "application/octet-stream",
              size: item.file.size,
              lastModified: item.file.lastModified || baseCreatedAt,
              blob: item.file,
              createdAt: baseCreatedAt + i,
            });
            if (chatStore.generation !== generation) {
              void deleteStagedAttachment(userId, item.id, true);
              for (const prev of staged) void deleteStagedAttachment(userId, prev.id, true);
              return;
            }
            staged.push(item);
          } catch (err) {
            lastErr =
              err instanceof OfflineAttachmentStoreError
                ? err.message
                : "暂存离线附件失败，请重试。";
            break;
          }
        }
        if (chatStore.generation !== generation) {
          for (const prev of staged) void deleteStagedAttachment(userId, prev.id, true);
          return;
        }
        const existingIds = new Set(
          readAttachmentDraft(conversationId).map((f) => f.id),
        );
        const novel = staged.filter((item) => !existingIds.has(item.id));
        const available = Math.max(
          0,
          limits.maxFilesPerMessage - existingIds.size,
        );
        const kept = novel.slice(0, available);
        const overflow = novel.slice(available);
        for (const extra of overflow) void deleteStagedAttachment(userId, extra.id, true);
        if (kept.length) {
          addAttachmentDraftFiles(conversationId, kept);
          if (!offlineRef.current) promoteStagedAttachmentDrafts();
        }
        if (overflow.length && !lastErr) {
          lastErr = `每条消息最多 ${limits.maxFilesPerMessage} 个文件`;
        }
        if (lastErr) showError(lastErr);
      } finally {
        endOfflineAttachmentStaging(conversationId, userId);
      }
    })();
  }
  function add(selected: FileList | File[]) {
    showError("");
    const isOfflineNow =
      offline ||
      api.sessionUnverified ||
      (typeof navigator !== "undefined" && navigator.onLine === false);
    const accepted: DraftFile[] = [];
    const toCompress: File[] = [];
    let count = readAttachmentDraft(conversationId).length;
    for (const file of Array.from(selected)) {
      if (count >= limits.maxFilesPerMessage) {
        showError(`每条消息最多 ${limits.maxFilesPerMessage} 个文件`);
        break;
      }
      if (file.size > limits.maxFileBytes && isCompressibleImage(file)) {
        const nameOnlyCheck = validateFile(
          { name: file.name, size: Math.min(file.size, limits.maxFileBytes) },
          limits.maxFileBytes,
        );
        if (nameOnlyCheck) {
          showError(`${file.name}：${nameOnlyCheck}`);
          continue;
        }
        toCompress.push(file);
        count++;
        continue;
      }
      const failure = validateFile(file, limits.maxFileBytes);
      if (failure) {
        showError(`${file.name}：${failure}`);
        continue;
      }
      accepted.push({
        id: crypto.randomUUID(),
        uploadKey: crypto.randomUUID(),
        file,
        state: isOfflineNow ? "staged" : "uploading",
        ...(isOfflineNow ? { stagedOffline: true } : {}),
      });
      count++;
    }
    enqueueAccepted(accepted, isOfflineNow);
    if (!toCompress.length) return;
    const generation = chatStore.generation;
    const targetConversation = conversationId;
    setCompressing((prev) => ({
      conversationId: targetConversation,
      count:
        (prev.conversationId === targetConversation ? prev.count : 0) +
        toCompress.length,
    }));
    void (async () => {
      try {
        for (const source of toCompress) {
          const result = await imageIntake.compressOversizedImage(
            source,
            limits.maxFileBytes,
          );
          if (
            chatStore.generation !== generation ||
            conversationRef.current !== targetConversation
          ) {
            return;
          }
          setCompressing((prev) => ({
            conversationId: targetConversation,
            count:
              prev.conversationId === targetConversation
                ? Math.max(0, prev.count - 1)
                : 0,
          }));
          const failure = validateFile(result.file, limits.maxFileBytes);
          if (failure) {
            showError(`${source.name}：${failure}`);
            continue;
          }
          if (
            readAttachmentDraft(targetConversation).length >=
            limits.maxFilesPerMessage
          ) {
            showError(`每条消息最多 ${limits.maxFilesPerMessage} 个文件`);
            break;
          }
          const offlineNow =
            offlineRef.current ||
            api.sessionUnverified ||
            (typeof navigator !== "undefined" && navigator.onLine === false);
          enqueueAccepted(
            [
              {
                id: crypto.randomUUID(),
                uploadKey: crypto.randomUUID(),
                file: result.file,
                state: offlineNow ? "staged" : "uploading",
                ...(offlineNow ? { stagedOffline: true } : {}),
              },
            ],
            offlineNow,
          );
          if (result.compressed) {
            toast.info(
              `已自动压缩大图：${source.name}（${fileSize(result.originalSize)} → ${fileSize(result.file.size)}）`,
            );
          }
        }
      } finally {
        if (conversationRef.current === targetConversation) {
          setCompressing((prev) =>
            prev.conversationId === targetConversation
              ? { conversationId: targetConversation, count: 0 }
              : prev,
          );
        }
      }
    })();
  }
  const canSendStaged =
    offline ||
    api.sessionUnverified ||
    (typeof navigator !== "undefined" && navigator.onLine === false);
  const overFileLimit = files.length > limits.maxFilesPerMessage;
  const isSendable = (f: DraftFile) =>
    f.state === "ready" || (canSendStaged && f.state === "staged");
  const hydrateOverflow = () => {
    const generation = chatStore.generation;
    void hydrateStagedAttachmentDrafts(
      conversationId,
      !offlineRef.current,
      limits.maxFilesPerMessage,
    ).then((overflow) => {
      if (chatStore.generation !== generation) return;
      if (overflow > 0) {
        showError(
          `本地还有 ${overflow} 个暂存文件超出单条上限（${limits.maxFilesPerMessage} 个），发送或移除后将自动加载。`,
        );
      }
    });
  };
  const compressingCount =
    compressing.conversationId === conversationId ? compressing.count : 0;
  return {
    files,
    error: error.conversationId === conversationId ? error.message : "",
    compressingCount,
    add,
    remove: (id: string) => {
      void removeAttachmentDraftFile(conversationId, id).finally(hydrateOverflow);
    },
    retry: (file: DraftFile) => queueAttachmentUpload(conversationId, file.id),
    consume: () => {
      showError("");
      const result = consumeAttachmentDraft(conversationId);
      hydrateOverflow();
      return result;
    },
    consumeForSend: (allowedStagedIds?: Set<string>) => {
      showError("");
      const result = consumeAttachmentDraftForSend(
        conversationId,
        allowedStagedIds,
      );
      hydrateOverflow();
      return result;
    },
    ready:
      !stagingPending &&
      compressingCount === 0 &&
      files.length > 0 &&
      !overFileLimit &&
      files.every(isSendable),
    blocked:
      stagingPending ||
      compressingCount > 0 ||
      overFileLimit ||
      files.some((f) => !isSendable(f)),
  };
}

export function AttachmentPicker({
  onSelect,
  disabled,
  limit,
}: {
  onSelect: (files: FileList) => void;
  disabled: boolean;
  limit: number;
}) {
  const input = useRef<HTMLInputElement>(null);
  return (
    <>
      <input
        className="attachment-input"
        hidden
        ref={input}
        type="file"
        multiple
        aria-label="选择聊天文件"
        onChange={(event) => {
          if (event.target.files) onSelect(event.target.files);
          event.target.value = "";
        }}
      />
      <button
        type="button"
        className="attachment-add"
        disabled={disabled}
        onClick={() => input.current?.click()}
        aria-label="添加文件"
        title={`添加文件，每个最多 ${fileSize(limit)}`}
      >
        <Paperclip size={ICON.md} />
      </button>
    </>
  );
}

export function StagedMessageAttachments({
  items,
}: {
  items: StagedAttachmentSummary[];
}) {
  return (
    <ul className="message-staged-attachments" aria-label="等待上传的附件">
      {items.map((item) => (
        <li key={item.id} className="message-staged-attachment">
          <FileIcon size={ICON.md} aria-hidden="true" />
          <span className="attachment-details">
            <span className="attachment-name">{item.filename}</span>
            <span className="attachment-meta">
              {fileSize(item.sizeBytes)} ·{" "}
              <span className="staged-attachment-tag">
                {item.attachment ? "已上传" : "待上传"}
              </span>
            </span>
          </span>
        </li>
      ))}
    </ul>
  );
}

export const THUMBNAIL_MAX_WIDTH = 320;
export const THUMBNAIL_MAX_HEIGHT = 220;
/** Reserved display box for a thumbnail from the descriptor's `image` size. */
export function thumbnailBox(width: number, height: number) {
  const safeWidth = Math.max(1, width);
  const safeHeight = Math.max(1, height);
  const displayWidth = Math.max(
    1,
    Math.round(
      Math.min(THUMBNAIL_MAX_WIDTH, safeWidth, (THUMBNAIL_MAX_HEIGHT * safeWidth) / safeHeight),
    ),
  );
  return { width: `${displayWidth}px`, aspectRatio: `${safeWidth} / ${safeHeight}` };
}

function AttachmentThumbnailPreview({
  conversationId,
  item,
  onOpenPreview,
  onReadyUrl,
  onFailed,
}: {
  conversationId: string;
  item: Attachment;
  onOpenPreview: (item: Attachment) => void;
  onReadyUrl: (id: string, url: string | undefined) => void;
  onFailed: (id: string) => void;
}) {
  const [blobUrl, setBlobUrl] = useState("");
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    setBlobUrl("");
    setFailed(false);
    const unsubscribe = subscribeAttachmentThumbnail(
      conversationId,
      item.id,
      item.mediaType,
      (preview) => {
        if (preview.url) {
          setBlobUrl(preview.url);
          onReadyUrl(item.id, preview.url);
        } else if (typeof preview.retryable === "boolean") {
          setFailed(true);
          onReadyUrl(item.id, undefined);
          onFailed(item.id);
        }
      },
    );
    return () => {
      unsubscribe();
      onReadyUrl(item.id, undefined);
    };
  }, [conversationId, item.id, item.mediaType, onReadyUrl, onFailed]);

  if (failed || !item.image) return null;
  const { width, height } = item.image;
  return (
    <button
      type="button"
      className="attachment-thumbnail-button reserved"
      // Server dimensions reserve the final box before the blob loads, so
      // rows never change height when thumbnails arrive.
      style={thumbnailBox(width, height)}
      disabled={!blobUrl}
      onClick={() => {
        if (blobUrl) onOpenPreview(item);
      }}
      aria-label={`预览图片 ${item.filename}`}
    >
      {blobUrl && (
        <img
          className="attachment-thumbnail"
          src={blobUrl}
          width={width}
          height={height}
          alt={item.filename}
          loading="lazy"
          onError={() => {
            setFailed(true);
            onReadyUrl(item.id, undefined);
            onFailed(item.id);
          }}
        />
      )}
    </button>
  );
}

export function MessageAttachments({
  conversationId,
  attachments,
}: {
  conversationId: string;
  attachments: Attachment[];
}) {
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [previewUrls, setPreviewUrls] = useState<Record<string, string>>({});
  const [thumbUrls, setThumbUrls] = useState<Record<string, string>>({});
  const [thumbFallbacks, setThumbFallbacks] = useState<Record<string, boolean>>({});
  const [previewFile, setPreviewFile] = useState<Attachment | null>(null);
  const imageIdsKey = attachments
    .filter((attachment) => isPreviewableImage(attachment.mediaType) && !attachment.image)
    .map((attachment) => attachment.id)
    .join("\u0000");

  const listRef = useRef<HTMLUListElement>(null);
  const retryPreview = useRef<(id: string) => void>(() => {});
  const [previewErrors, setPreviewErrors] = useState<Record<string, boolean>>({});
  const session = api.csrfToken;
  useEffect(() => {
    setPreviewFile(null);
    setPreviewUrls({});
    setThumbUrls({});
    setThumbFallbacks({});
    setPreviewErrors({});
    let active = true;
    const subscriptions = new Map<string, () => void>();
    function start(id: string) {
      subscriptions.get(id)?.();
      subscriptions.set(id, subscribeAttachmentPreview(conversationId, id, (preview) => {
        if (!active || session !== api.csrfToken) return;
        setPreviewUrls((previous) => {
          const next = { ...previous };
          if (preview.url) next[id] = preview.url; else delete next[id];
          return next;
        });
        setPreviewErrors((previous) => ({ ...previous, [id]: !!preview.retryable }));
        if (!preview.url) setPreviewFile((current) => current?.id === id ? null : current);
      }));
    }
    retryPreview.current = start;
    const observer = typeof IntersectionObserver === "undefined" ? null : new IntersectionObserver((observations) => {
      for (const observation of observations) {
        const id = (observation.target as HTMLElement).dataset.previewId!;
        if (observation.isIntersecting && !subscriptions.has(id)) start(id);
        else if (!observation.isIntersecting && subscriptions.has(id)) {
          subscriptions.get(id)!();
          subscriptions.delete(id);
          setPreviewFile((current) => current?.id === id ? null : current);
          setPreviewUrls((previous) => { const next = { ...previous }; delete next[id]; return next; });
        }
      }
    // Only previews about three screens away are released (and cached by
    // the preview LRU), so ordinary scrolling never unloads/refetches them.
    }, { rootMargin: "300% 0px" });
    for (const element of listRef.current?.querySelectorAll<HTMLElement>("[data-preview-id]") ?? []) {
      if (observer) observer.observe(element); else start(element.dataset.previewId!);
    }
    return () => {
      active = false;
      retryPreview.current = () => {};
      observer?.disconnect();
      for (const unsubscribe of subscriptions.values()) unsubscribe();
    };
  }, [conversationId, imageIdsKey, session]);

  async function download(attachment: Attachment) {
    setBusy(attachment.id);
    setError("");
    try {
      const blob = await api.attachmentContent(conversationId, attachment.id);
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = attachment.filename;
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy("");
    }
  }
  const handleReadyUrl = useCallback((id: string, url: string | undefined) => {
    setThumbUrls((prev) => {
      if (url && prev[id] === url) return prev;
      if (!url && !(id in prev)) return prev;
      const next = { ...prev };
      if (url) next[id] = url;
      else delete next[id];
      return next;
    });
  }, []);
  const handleFailed = useCallback((id: string) => {
    setThumbFallbacks((prev) => (prev[id] ? prev : { ...prev, [id]: true }));
  }, []);
  const lightboxItems: LightboxImageItem[] = attachments
    .filter((attachment) => isPreviewableImage(attachment.mediaType))
    .map((attachment) => ({
      attachment,
      conversationId,
      thumbnailUrl: thumbUrls[attachment.id] || previewUrls[attachment.id],
    }));
  const lightboxIndex = previewFile
    ? lightboxItems.findIndex((item) => item.attachment.id === previewFile.id)
    : -1;
  return (
    <>
      <ul ref={listRef} className="message-attachments" aria-label="消息附件">
        {attachments.map((attachment) => {
          const hasImageMeta =
            isPreviewableImage(attachment.mediaType) &&
            Boolean(attachment.image) &&
            !thumbFallbacks[attachment.id];
          const previewUrl = previewUrls[attachment.id];
          const needsBlobObserver =
            isPreviewableImage(attachment.mediaType) && !attachment.image;
          return (
            <li
              key={attachment.id}
              data-preview-id={needsBlobObserver ? attachment.id : undefined}
              className={
                hasImageMeta || previewUrl ? "attachment-image-item" : undefined
              }
            >
              {hasImageMeta && (
                <AttachmentThumbnailPreview
                  conversationId={conversationId}
                  item={attachment}
                  onOpenPreview={(item) => setPreviewFile(item)}
                  onReadyUrl={handleReadyUrl}
                  onFailed={handleFailed}
                />
              )}
              {!hasImageMeta && previewUrl && (
                <button
                  type="button"
                  className="attachment-thumbnail-button"
                  onClick={() => setPreviewFile(attachment)}
                  aria-label={`预览图片 ${attachment.filename}`}
                >
                  <img
                    className="attachment-thumbnail"
                    src={previewUrl}
                    width={attachment.image?.width}
                    height={attachment.image?.height}
                    alt={attachment.filename}
                    loading="lazy"
                  />
                </button>
              )}
              {previewErrors[attachment.id] && (
                <button type="button" aria-label={`重试预览 ${attachment.filename}`} onClick={() => retryPreview.current(attachment.id)}>
                  <RefreshCw size={ICON.sm} /> 重试预览
                </button>
              )}
              <button
                type="button"
                disabled={!!busy}
                onClick={() => void download(attachment)}
                aria-label={`下载文件 ${attachment.filename}`}
              >
                <FileIcon size={ICON.lg} />
                <span className="attachment-details">
                  <span className="attachment-name">{attachment.filename}</span>
                  <span className="attachment-meta">
                    {fileSize(attachment.sizeBytes)}
                  </span>
                </span>
                {busy === attachment.id ? (
                  <LoaderCircle className="spin" size={ICON.sm} />
                ) : (
                  <Download size={ICON.sm} />
                )}
              </button>
            </li>
          );
        })}
      </ul>
      {lightboxIndex >= 0 && (
        <AttachmentLightbox
          items={lightboxItems}
          index={lightboxIndex}
          onIndexChange={(nextIndex) => {
            const next = lightboxItems[nextIndex];
            if (next) setPreviewFile(next.attachment);
          }}
          onClose={() => setPreviewFile(null)}
          onDownload={(att) => void download(att)}
          downloadingId={busy}
        />
      )}
      {error && (
        <p role="alert" className="attachment-error">
          {error}
        </p>
      )}
    </>
  );
}
