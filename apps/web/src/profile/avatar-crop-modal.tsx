import { useEffect, useRef, useState } from "react";
import type { PointerEvent } from "react";
import { ZoomIn } from "lucide-react";
import { api } from "@teamie/api-client";
import type { User } from "@teamie/api-client";
import { errorText } from "../errors";
import { ICON } from "../icons";
import { toast } from "../toast";
import { Button, Modal, Notice } from "../ui";

const STAGE_SIZE = 256;

export function AvatarCropModal({
  file,
  onClose,
  onUploaded,
}: {
  file: File;
  onClose: () => void;
  onUploaded: (user: User) => void;
}) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const imgRef = useRef<HTMLImageElement | null>(null);
  const dragRef = useRef<{ x: number; y: number; ox: number; oy: number } | null>(
    null,
  );
  const [zoom, setZoom] = useState(1);
  const [offset, setOffset] = useState({ x: 0, y: 0 });
  const [ready, setReady] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    let url = "";
    try {
      url = URL.createObjectURL(file);
    } catch {
      setError("当前浏览器无法预览此图片文件。");
      return;
    }
    const img = new Image();
    img.onload = () => {
      imgRef.current = img;
      setZoom(1);
      setOffset({ x: 0, y: 0 });
      setReady(true);
      setError("");
    };
    img.onerror = () => {
      imgRef.current = null;
      setReady(false);
      setError("无法解码该图片，请选择 PNG、JPEG 或 WebP 图片。");
    };
    img.src = url;
    return () => {
      imgRef.current = null;
      try {
        URL.revokeObjectURL(url);
      } catch {
        // Ignore cleanup errors.
      }
    };
  }, [file]);

  function clampOffset(
    nextX: number,
    nextY: number,
    scaleFactor: number,
    img: HTMLImageElement,
  ) {
    const baseScale = STAGE_SIZE / Math.min(img.naturalWidth, img.naturalHeight);
    const drawW = img.naturalWidth * baseScale * scaleFactor;
    const drawH = img.naturalHeight * baseScale * scaleFactor;
    const maxX = Math.max(0, (drawW - STAGE_SIZE) / 2);
    const maxY = Math.max(0, (drawH - STAGE_SIZE) / 2);
    return {
      x: Math.max(-maxX, Math.min(maxX, nextX)),
      y: Math.max(-maxY, Math.min(maxY, nextY)),
    };
  }

  useEffect(() => {
    const canvas = canvasRef.current;
    const img = imgRef.current;
    if (!canvas || !img || !ready) return;
    const ctx = canvas.getContext("2d");
    if (!ctx) return;
    const baseScale = STAGE_SIZE / Math.min(img.naturalWidth, img.naturalHeight);
    const drawW = img.naturalWidth * baseScale * zoom;
    const drawH = img.naturalHeight * baseScale * zoom;
    const clamped = clampOffset(offset.x, offset.y, zoom, img);
    const dx = (STAGE_SIZE - drawW) / 2 + clamped.x;
    const dy = (STAGE_SIZE - drawH) / 2 + clamped.y;
    ctx.clearRect(0, 0, STAGE_SIZE, STAGE_SIZE);
    ctx.drawImage(img, dx, dy, drawW, drawH);
  }, [ready, zoom, offset]);

  function onPointerDown(event: PointerEvent<HTMLCanvasElement>) {
    if (!ready || busy) return;
    event.currentTarget.setPointerCapture?.(event.pointerId);
    dragRef.current = {
      x: event.clientX,
      y: event.clientY,
      ox: offset.x,
      oy: offset.y,
    };
  }

  function onPointerMove(event: PointerEvent<HTMLCanvasElement>) {
    const drag = dragRef.current;
    const img = imgRef.current;
    if (!drag || !img) return;
    const next = clampOffset(
      drag.ox + (event.clientX - drag.x),
      drag.oy + (event.clientY - drag.y),
      zoom,
      img,
    );
    setOffset(next);
  }

  function onPointerUp(event: PointerEvent<HTMLCanvasElement>) {
    if (dragRef.current) {
      event.currentTarget.releasePointerCapture?.(event.pointerId);
      dragRef.current = null;
    }
  }

  async function saveAvatar() {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      let uploadBlob: Blob = file;
      let filename = file.name || "avatar.png";
      const canvas = canvasRef.current;
      if (canvas && ready && typeof canvas.toBlob === "function") {
        const pngBlob = await new Promise<Blob | null>((resolve) =>
          canvas.toBlob(resolve, "image/png"),
        );
        if (pngBlob && pngBlob.size > 0 && pngBlob.size <= 2 * 1024 * 1024) {
          uploadBlob = pngBlob;
          filename = "avatar.png";
        } else {
          const jpegBlob = await new Promise<Blob | null>((resolve) =>
            canvas.toBlob(resolve, "image/jpeg", 0.9),
          );
          if (jpegBlob && jpegBlob.size > 0) {
            uploadBlob = jpegBlob;
            filename = "avatar.jpg";
          }
        }
      }
      const res = await api.uploadAvatar(uploadBlob, filename);
      onUploaded(res.user);
      toast.success("头像已更新");
      onClose();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal
      title="调整头像"
      subtitle="拖动图片调整位置，缩放至合适的正方形裁剪范围。"
      onClose={onClose}
      busy={busy}
    >
      <div className="avatar-crop-body">
        <Notice kind="error">{error}</Notice>
        <div className="avatar-crop-stage">
          <canvas
            ref={canvasRef}
            width={STAGE_SIZE}
            height={STAGE_SIZE}
            className="avatar-crop-canvas"
            aria-label="头像裁剪预览"
            onPointerDown={onPointerDown}
            onPointerMove={onPointerMove}
            onPointerUp={onPointerUp}
            onPointerCancel={onPointerUp}
          />
        </div>
        <label className="avatar-crop-zoom">
          <span className="avatar-crop-zoom-label">
            <ZoomIn size={ICON.sm} aria-hidden="true" />
            缩放 {Math.round(zoom * 100)}%
          </span>
          <input
            type="range"
            min={1}
            max={3}
            step={0.05}
            value={zoom}
            disabled={!ready || busy}
            aria-label="缩放头像"
            onChange={(event) => {
              const nextZoom = Number(event.target.value);
              setZoom(nextZoom);
              if (imgRef.current) {
                setOffset((cur) =>
                  clampOffset(cur.x, cur.y, nextZoom, imgRef.current!),
                );
              }
            }}
          />
        </label>
        <div className="avatar-crop-actions">
          <Button variant="secondary" disabled={busy} onClick={onClose}>
            取消
          </Button>
          <Button
            busy={busy}
            disabled={busy || (!ready && !!error)}
            onClick={() => void saveAvatar()}
          >
            保存头像
          </Button>
        </div>
      </div>
    </Modal>
  );
}
