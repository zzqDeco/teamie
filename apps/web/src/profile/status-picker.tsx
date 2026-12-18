import { useState } from "react";
import type { FormEvent } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { X } from "lucide-react";
import { api } from "@teamie/api-client";
import type { UserAvailability } from "@teamie/api-client";
import { useAuth } from "../auth";
import { errorText } from "../errors";
import { ICON } from "../icons";
import { toast } from "../toast";
import { Button, Modal, Notice } from "../ui";
import {
  activeStatus,
  AVAILABILITY_OPTIONS,
  computeStatusExpiresAt,
  patchCachedUserProfile,
  STATUS_EMOJIS,
  STATUS_EXPIRY_OPTIONS,
  STATUS_PRESETS,
} from "./status-format";
import type { StatusExpiryPreset } from "./status-format";

const MAX_STATUS_RUNES = 60;

export function StatusEditor({ onSaved }: { onSaved?: () => void }) {
  const { user, updateUser } = useAuth();
  const queryClient = useQueryClient();
  const initial = activeStatus(user?.status);
  const [emoji, setEmoji] = useState(initial?.emoji || "");
  const [text, setText] = useState(initial?.text || "");
  const [availability, setAvailability] = useState<UserAvailability>(
    initial?.availability || "auto",
  );
  const [expiry, setExpiry] = useState<StatusExpiryPreset>("none");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [savedNotice, setSavedNotice] = useState("");

  if (!user) return null;

  const runeCount = Array.from(text.trim()).length;
  const hasCurrentStatus = !!activeStatus(user.status);

  async function save(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    if (runeCount > MAX_STATUS_RUNES) {
      setError(`状态文字最多 ${MAX_STATUS_RUNES} 个字符。`);
      return;
    }
    setBusy(true);
    setError("");
    setSavedNotice("");
    try {
      const expiresAt = computeStatusExpiresAt(expiry);
      const res = await api.updateStatus({
        emoji: emoji.trim(),
        text: text.trim(),
        availability,
        ...(expiresAt ? { expiresAt } : {}),
      });
      updateUser(res.user);
      patchCachedUserProfile(
        queryClient,
        {
          userId: res.user.id,
          displayName: res.user.displayName,
          avatarVersion: res.user.avatarVersion || "",
          status: res.user.status,
        },
        user!.id,
      );
      setSavedNotice("个人状态已更新。");
      toast.success("个人状态已更新");
      onSaved?.();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  async function clearStatus() {
    if (busy) return;
    setBusy(true);
    setError("");
    setSavedNotice("");
    try {
      const res = await api.updateStatus({
        emoji: "",
        text: "",
        availability: "auto",
      });
      setEmoji("");
      setText("");
      setAvailability("auto");
      setExpiry("none");
      updateUser(res.user);
      patchCachedUserProfile(
        queryClient,
        {
          userId: res.user.id,
          displayName: res.user.displayName,
          avatarVersion: res.user.avatarVersion || "",
          status: res.user.status,
        },
        user!.id,
      );
      setSavedNotice("个人状态已清除。");
      toast.success("个人状态已清除");
      onSaved?.();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <form className="status-editor" noValidate onSubmit={(e) => void save(e)}>
      <Notice kind="error">{error}</Notice>
      <Notice kind="success">{savedNotice}</Notice>
      <div className="status-presets" role="group" aria-label="快捷状态预设">
        {STATUS_PRESETS.map((preset) => (
          <button
            key={preset.id}
            type="button"
            className="status-preset-btn"
            disabled={busy}
            onClick={() => {
              setEmoji(preset.emoji);
              setText(preset.text);
              setAvailability(preset.availability);
              setExpiry(preset.expiry);
              setSavedNotice("");
            }}
          >
            <span aria-hidden="true">{preset.emoji}</span>
            <span>{preset.text}</span>
          </button>
        ))}
      </div>
      <div className="status-emoji-row" role="group" aria-label="常用状态表情">
        {STATUS_EMOJIS.map((item) => (
          <button
            key={item}
            type="button"
            className={`status-emoji-chip ${emoji === item ? "selected" : ""}`}
            aria-label={`选择表情 ${item}`}
            aria-pressed={emoji === item}
            disabled={busy}
            onClick={() => setEmoji((cur) => (cur === item ? "" : item))}
          >
            {item}
          </button>
        ))}
      </div>
      <div className="status-inputs-row">
        <input
          type="text"
          className="status-emoji-input"
          value={emoji}
          aria-label="状态表情"
          placeholder="😀"
          maxLength={16}
          disabled={busy}
          onChange={(e) => setEmoji(e.target.value)}
        />
        <div className="status-text-field">
          <input
            type="text"
            value={text}
            aria-label="状态文字"
            placeholder="正在做什么？（最多 60 字）"
            maxLength={MAX_STATUS_RUNES}
            disabled={busy}
            onChange={(e) => {
              setText(e.target.value);
              setSavedNotice("");
            }}
          />
          <span className="status-char-count" aria-hidden="true">
            {runeCount}/{MAX_STATUS_RUNES}
          </span>
        </div>
      </div>
      <div
        className="status-availability-group"
        role="group"
        aria-label="可用性与通知偏好"
      >
        {AVAILABILITY_OPTIONS.map((opt) => (
          <button
            key={opt.value}
            type="button"
            className={`status-availability-btn ${availability === opt.value ? "selected" : ""}`}
            aria-pressed={availability === opt.value}
            disabled={busy}
            onClick={() => setAvailability(opt.value)}
          >
            <b>{opt.label}</b>
            <small>{opt.hint}</small>
          </button>
        ))}
      </div>
      <label className="status-expiry-field">
        自动清除时间
        <select
          value={expiry}
          disabled={busy}
          onChange={(e) => setExpiry(e.target.value as StatusExpiryPreset)}
        >
          {STATUS_EXPIRY_OPTIONS.map((opt) => (
            <option key={opt.value} value={opt.value}>
              {opt.label}
            </option>
          ))}
        </select>
      </label>
      <div className="status-editor-actions">
        {hasCurrentStatus && (
          <Button
            type="button"
            variant="ghost"
            disabled={busy}
            onClick={() => void clearStatus()}
          >
            <X size={ICON.sm} aria-hidden="true" />
            清除状态
          </Button>
        )}
        <Button type="submit" busy={busy} disabled={busy}>
          保存状态
        </Button>
      </div>
    </form>
  );
}

export function StatusPickerModal({
  onClose,
  fallbackFocus,
}: {
  onClose: () => void;
  fallbackFocus?: () => HTMLElement | null | undefined;
}) {
  return (
    <Modal
      title="设置个人状态"
      subtitle="让同工作空间成员了解你当前的状态；选择「勿扰」时将自动静音 Web Push 提醒。"
      onClose={onClose}
      fallbackFocus={fallbackFocus}
    >
      <StatusEditor onSaved={onClose} />
    </Modal>
  );
}
