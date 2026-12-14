import { useEffect, useState } from "react";
import { Clock, File as FileIcon, LoaderCircle, RefreshCw, X } from "lucide-react";
import type { DraftFile } from "../attachment-drafts";
import { ICON } from "../icons";
import { Modal } from "../ui";
import { formatAttachmentSize, isPreviewableImage } from "./attachment-intake";

function DraftImageThumb({
  file,
  onPreview,
}: {
  file: File;
  onPreview: (url: string, file: File) => void;
}) {
  const [url, setUrl] = useState("");

  useEffect(() => {
    if (typeof URL.createObjectURL !== "function") {
      setUrl("");
      return;
    }
    let nextUrl = "";
    try {
      nextUrl = URL.createObjectURL(file);
    } catch {
      setUrl("");
      return;
    }
    setUrl(nextUrl);
    return () => {
      if (typeof URL.revokeObjectURL === "function") {
        URL.revokeObjectURL(nextUrl);
      }
    };
  }, [file]);

  if (!url) {
    return <FileIcon size={ICON.md} aria-hidden="true" />;
  }

  return (
    <button
      type="button"
      className="attachment-draft-thumb"
      aria-label={`预览待发送图片 ${file.name}`}
      onClick={() => onPreview(url, file)}
    >
      <img src={url} alt={file.name} />
    </button>
  );
}

export function AttachmentDraft({
  files,
  error,
  compressingCount = 0,
  onRemove,
  onRetry,
}: {
  files: DraftFile[];
  error: string;
  compressingCount?: number;
  onRemove: (id: string) => void;
  onRetry: (file: DraftFile) => void;
}) {
  const [preview, setPreview] = useState<{
    id: string;
    url: string;
    name: string;
    size: number;
  } | null>(null);

  const activePreview =
    preview && files.some((item) => item.id === preview.id) ? preview : null;

  return (
    <>
      {(files.length > 0 || compressingCount > 0) && (
        <ul className="attachment-drafts" aria-label="待发送文件">
          {files.map((file) => {
            const mediaType =
              file.file.type || file.attachment?.mediaType || "";
            const isImage = isPreviewableImage(mediaType);
            return (
              <li
                key={file.id}
                className={`attachment-draft ${file.state}${isImage ? " is-image" : ""}`}
              >
                {isImage ? (
                  <DraftImageThumb
                    file={file.file}
                    onPreview={(url, target) =>
                      setPreview({
                        id: file.id,
                        url,
                        name: target.name,
                        size: target.size,
                      })
                    }
                  />
                ) : (
                  <FileIcon size={ICON.md} aria-hidden="true" />
                )}
                <span className="attachment-details">
                  <span className="attachment-name">{file.file.name}</span>
                  <span
                    className="attachment-meta"
                    role={file.state === "failed" ? "alert" : "status"}
                  >
                    {file.state === "staged"
                      ? file.error
                        ? `${file.error}（已暂存，可重试）`
                        : `${formatAttachmentSize(file.file.size)} · 已暂存，联网后自动上传`
                      : file.state === "uploading"
                        ? file.progress === undefined
                          ? "正在上传…"
                          : `正在上传… ${file.progress}%`
                        : file.state === "ready"
                          ? `${formatAttachmentSize(file.attachment?.sizeBytes ?? file.file.size)} · 已就绪`
                          : file.error || "上传失败"}
                  </span>
                  {file.state === "uploading" && (
                    <span
                      className="attachment-progress"
                      role="progressbar"
                      aria-label={`${file.file.name} 上传进度`}
                      aria-valuemin={0}
                      aria-valuemax={100}
                      aria-valuenow={file.progress ?? 0}
                    >
                      <span style={{ width: `${file.progress ?? 0}%` }} />
                    </span>
                  )}
                </span>
                {file.state === "staged" && !file.error && (
                  <Clock size={ICON.sm} aria-hidden="true" />
                )}
                {file.state === "uploading" && (
                  <LoaderCircle size={ICON.sm} className="spin" />
                )}
                {(file.state === "failed" ||
                  (file.state === "staged" && Boolean(file.error))) && (
                  <button
                    type="button"
                    aria-label={`重试上传 ${file.file.name}`}
                    onClick={() => onRetry(file)}
                  >
                    <RefreshCw size={ICON.sm} />
                  </button>
                )}
                <button
                  type="button"
                  aria-label={`移除文件 ${file.file.name}`}
                  onClick={() => onRemove(file.id)}
                >
                  <X size={ICON.sm} />
                </button>
              </li>
            );
          })}
          {compressingCount > 0 && (
            <li
              className="attachment-draft attachment-compressing"
              role="status"
              aria-live="polite"
            >
              <LoaderCircle
                size={ICON.md}
                className="spin"
                aria-hidden="true"
              />
              <span className="attachment-details">
                <span className="attachment-name">正在自动压缩大图…</span>
                <span className="attachment-meta">
                  剩余 {compressingCount} 张图片，压至上传上限内后自动加入
                </span>
              </span>
            </li>
          )}
        </ul>
      )}
      {error && (
        <p role="alert" className="attachment-error">
          {error}
        </p>
      )}
      {activePreview && (
        <Modal
          title={activePreview.name}
          onClose={() => setPreview(null)}
          className="attachment-draft-preview-modal"
        >
          <div className="attachment-draft-preview-body">
            <img
              className="attachment-draft-preview-img"
              src={activePreview.url}
              alt={activePreview.name}
            />
            <p className="attachment-meta">
              {formatAttachmentSize(activePreview.size)} · 待发送预览
            </p>
          </div>
        </Modal>
      )}
    </>
  );
}
