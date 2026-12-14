// @vitest-environment jsdom
import { act, useEffect } from "react";
import { createRoot } from "react-dom/client";
import type { Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, defaultAttachmentLimits } from "@teamie/api-client";
import type { Attachment } from "@teamie/api-client";
import {
  AttachmentDraft,
  useAttachmentDraft,
  validateFile,
} from "../attachments";
import { discardAttachmentDrafts } from "../attachment-drafts";
import { chatStore } from "../store";
import { toast } from "../toast";
import { attachmentTransport } from "./attachment-upload";
import {
  extractClipboardFiles,
  extractDroppedFiles,
  imageIntake,
} from "./attachment-intake";

const fakeAttachment: Attachment = {
  id: "att-1",
  filename: "compressed.webp",
  mediaType: "image/webp",
  sizeBytes: 1200,
  sha256: "b".repeat(64),
};

let root: Root | undefined;
let host: HTMLDivElement;
let draft: ReturnType<typeof useAttachmentDraft>;

function Harness({ conversationId = "conv-intake" }: { conversationId?: string }) {
  const value = useAttachmentDraft(conversationId, defaultAttachmentLimits);
  useEffect(() => {
    draft = value;
  });
  return (
    <AttachmentDraft
      files={value.files}
      compressingCount={value.compressingCount}
      error={value.error}
      onRemove={value.remove}
      onRetry={value.retry}
    />
  );
}

async function mount() {
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  await act(async () => {
    root!.render(<Harness />);
  });
}

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
});

afterEach(async () => {
  if (root) await act(async () => root!.unmount());
  root = undefined;
  host?.remove();
  vi.spyOn(api, "deletePendingAttachment").mockResolvedValue(undefined);
  await discardAttachmentDrafts();
  if (chatStore.getSnapshot().userId) chatStore.clear();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("attachment intake helpers", () => {
  it("matches backend filename validation for dots, C1 controls, and whitespace", () => {
    expect(validateFile({ name: ".", size: 10 }, 1024)).toContain("文件名无效");
    expect(validateFile({ name: "..", size: 10 }, 1024)).toContain("文件名无效");
    expect(validateFile({ name: "bad\u0085name.png", size: 10 }, 1024)).toContain("文件名无效");
    expect(validateFile({ name: "bad\u009fname.png", size: 10 }, 1024)).toContain("文件名无效");
    expect(validateFile({ name: " leading.png", size: 10 }, 1024)).toContain("文件名无效");
    expect(validateFile({ name: "valid-截图_01.png", size: 10 }, 1024)).toBe("");
  });

  it("extracts clipboardData.items, deduplicates, auto-names unnamed/colliding images, and distinguishes mixed text", () => {
    const unnamed = new File(["img"], "", { type: "image/png", lastModified: 10 });
    const dupGeneric = new File(["img2"], "image.png", {
      type: "image/png",
      lastModified: 20,
    });
    const fakeData = {
      files: [dupGeneric],
      items: [
        { kind: "file", getAsFile: () => dupGeneric },
        { kind: "file", getAsFile: () => unnamed },
      ],
      getData: (type: string) => (type === "text/plain" ? "附带说明文字" : ""),
    } as unknown as DataTransfer;

    const extracted = extractClipboardFiles(
      fakeData,
      ["image.png"],
      new Date("2026-12-14T10:15:30"),
    );
    expect(extracted.files).toHaveLength(2);
    expect(extracted.files[0].name).toBe("pasted-image-20261214-101530.png");
    expect(extracted.files[1].name).toBe("pasted-image-20261214-101530-2.png");
    expect(extracted.hasDistinctText).toBe(true);

    // Finder filename echo in text/plain should NOT count as distinct text.
    const namedFile = new File(["pdf"], "report.pdf", {
      type: "application/pdf",
    });
    const finderData = {
      files: [namedFile],
      items: [],
      getData: (type: string) => (type === "text/plain" ? "report.pdf" : ""),
    } as unknown as DataTransfer;
    const finderExtracted = extractClipboardFiles(finderData);
    expect(finderExtracted.files).toEqual([namedFile]);
    expect(finderExtracted.hasDistinctText).toBe(false);
  });

  it("rejects dropped directories while keeping sibling regular files", () => {
    const realFile = new File(["hello"], "note.txt", { type: "text/plain" });
    const dropData = {
      files: [realFile],
      items: [
        {
          kind: "file",
          webkitGetAsEntry: () => ({ isDirectory: true }),
          getAsFile: () => new File([], "folder"),
        },
        {
          kind: "file",
          webkitGetAsEntry: () => ({ isDirectory: false }),
          getAsFile: () => realFile,
        },
      ],
    } as unknown as DataTransfer;

    const result = extractDroppedFiles(dropData);
    expect(result.rejectedDirectories).toBe(1);
    expect(result.files).toEqual([realFile]);
  });

  it("compresses oversized raster images via Canvas fallback and updates extension", async () => {
    const closeSpy = vi.fn();
    vi.stubGlobal(
      "createImageBitmap",
      vi.fn().mockResolvedValue({ width: 3840, height: 2160, close: closeSpy }),
    );
    const drawImage = vi.fn();
    const clearRect = vi.fn();
    const fillRect = vi.fn();
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({
      drawImage,
      clearRect,
      fillRect,
      fillStyle: "",
    } as unknown as CanvasRenderingContext2D);
    vi.spyOn(HTMLCanvasElement.prototype, "toBlob").mockImplementation(
      (cb, type) => {
        cb(new Blob([new Uint8Array(900)], { type: type || "image/webp" }));
      },
    );

    const oversized = new File([new Uint8Array(5 * 1024 * 1024)], "retina.png", {
      type: "image/png",
    });
    const result = await imageIntake.compressOversizedImage(
      oversized,
      defaultAttachmentLimits.maxFileBytes,
    );
    expect(result.compressed).toBe(true);
    expect(result.originalSize).toBe(5 * 1024 * 1024);
    expect(result.file.size).toBe(900);
    expect(result.file.type).toBe("image/webp");
    expect(result.file.name).toBe("retina.webp");
    expect(drawImage).toHaveBeenCalledWith(expect.anything(), 0, 0, 2560, 1440);
    expect(closeSpy).toHaveBeenCalledTimes(1);
  });
});

describe("composer draft thumbnails and oversized image auto-compression", () => {
  it("renders local image thumbnail, opens preview modal, and revokes object URL on removal/unmount", async () => {
    vi.spyOn(attachmentTransport, "upload").mockResolvedValue({
      attachment: fakeAttachment,
    });
    vi.spyOn(api, "deletePendingAttachment").mockResolvedValue(undefined);
    const createUrl = vi.fn(() => "blob:draft-thumb-1");
    const revokeUrl = vi.fn();
    vi.stubGlobal(
      "URL",
      class extends URL {
        static createObjectURL = createUrl;
        static revokeObjectURL = revokeUrl;
      },
    );

    await mount();
    const imgFile = new File([new Uint8Array([1, 2, 3])], "screen.png", {
      type: "image/png",
    });
    await act(async () => {
      draft.add([imgFile]);
    });

    const thumbBtn = host.querySelector<HTMLButtonElement>(
      'button.attachment-draft-thumb[aria-label="预览待发送图片 screen.png"]',
    );
    expect(thumbBtn).not.toBeNull();
    expect(thumbBtn?.querySelector("img")?.getAttribute("src")).toBe(
      "blob:draft-thumb-1",
    );

    // Click thumbnail -> opens local preview modal
    await act(async () => {
      thumbBtn!.click();
    });
    expect(document.body.querySelector(".attachment-draft-preview-img")).not.toBeNull();

    // Remove draft -> revokes blob URL and closes modal
    await act(async () => {
      draft.remove(draft.files[0].id);
    });
    expect(revokeUrl).toHaveBeenCalledWith("blob:draft-thumb-1");
    expect(document.body.querySelector(".attachment-draft-preview-img")).toBeNull();
  });

  it("auto-compresses >4 MiB raster image in useAttachmentDraft and emits toast", async () => {
    const uploadSpy = vi
      .spyOn(attachmentTransport, "upload")
      .mockResolvedValue({ attachment: fakeAttachment });
    const toastSpy = vi.spyOn(toast, "info");
    const compressedFile = new File([new Uint8Array(1200)], "big-shot.webp", {
      type: "image/webp",
    });
    const compressSpy = vi
      .spyOn(imageIntake, "compressOversizedImage")
      .mockResolvedValue({
        file: compressedFile,
        compressed: true,
        originalSize: 5 * 1024 * 1024,
      });

    await mount();
    const hugePng = new File([new Uint8Array(5 * 1024 * 1024)], "big-shot.png", {
      type: "image/png",
    });
    await act(async () => {
      draft.add([hugePng]);
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(compressSpy).toHaveBeenCalledWith(
      hugePng,
      defaultAttachmentLimits.maxFileBytes,
    );
    expect(uploadSpy).toHaveBeenCalledTimes(1);
    expect(uploadSpy.mock.calls[0][1]).toBe(compressedFile);
    expect(toastSpy).toHaveBeenCalledWith(
      expect.stringContaining("已自动压缩大图"),
    );
    expect(draft.ready).toBe(true);
    expect(draft.compressingCount).toBe(0);
  });

  it("does not compress oversized GIFs and reports normal limit error", async () => {
    const uploadSpy = vi.spyOn(attachmentTransport, "upload");
    const compressSpy = vi.spyOn(imageIntake, "compressOversizedImage");

    await mount();
    const hugeGif = new File([new Uint8Array(5 * 1024 * 1024)], "anim.gif", {
      type: "image/gif",
    });
    await act(async () => {
      draft.add([hugeGif]);
    });

    expect(compressSpy).not.toHaveBeenCalled();
    expect(uploadSpy).not.toHaveBeenCalled();
    expect(draft.error).toContain("上限");
  });
});
