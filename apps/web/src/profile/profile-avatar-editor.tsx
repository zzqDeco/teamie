import { useRef, useState } from "react";
import type { ChangeEvent } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Camera, Trash2 } from "lucide-react";
import { api, userAvatarUrl } from "@teamie/api-client";
import type { User } from "@teamie/api-client";
import { useAuth } from "../auth";
import { errorText } from "../errors";
import { ICON } from "../icons";
import { toast } from "../toast";
import { Avatar, Button, Notice } from "../ui";
import { AvatarCropModal } from "./avatar-crop-modal";
import { patchCachedUserProfile } from "./status-format";

const MAX_PICK_BYTES = 10 * 1024 * 1024;
const ALLOWED_IMAGE_TYPES = new Set(["image/png", "image/jpeg", "image/webp"]);

export function ProfileAvatarEditor() {
  const { user, updateUser } = useAuth();
  const queryClient = useQueryClient();
  const fileRef = useRef<HTMLInputElement | null>(null);
  const [cropFile, setCropFile] = useState<File | null>(null);
  const [removing, setRemoving] = useState(false);
  const [error, setError] = useState("");

  if (!user) return null;

  function applyUpdatedUser(nextUser: User) {
    updateUser(nextUser);
    patchCachedUserProfile(
      queryClient,
      {
        userId: nextUser.id,
        displayName: nextUser.displayName,
        avatarVersion: nextUser.avatarVersion || "",
        status: nextUser.status,
      },
      user!.id,
    );
  }

  function onFileSelected(event: ChangeEvent<HTMLInputElement>) {
    const picked = event.target.files?.[0];
    event.target.value = "";
    if (!picked) return;
    setError("");
    if (picked.type && !ALLOWED_IMAGE_TYPES.has(picked.type)) {
      setError("仅支持 PNG、JPEG 或 WebP 格式的图片。");
      return;
    }
    if (picked.size > MAX_PICK_BYTES) {
      setError("所选图片过大（超过 10 MiB），请换一张较小的图片。");
      return;
    }
    setCropFile(picked);
  }

  async function removeAvatar() {
    if (removing || !user?.avatarVersion) return;
    setRemoving(true);
    setError("");
    try {
      const res = await api.deleteAvatar();
      applyUpdatedUser(res.user);
      toast.success("已恢复默认首字母头像");
    } catch (e) {
      setError(errorText(e));
    } finally {
      setRemoving(false);
    }
  }

  return (
    <div className="profile-avatar-editor">
      <div className="profile-avatar-preview">
        <Avatar
          name={user.displayName}
          seed={user.id}
          avatarUrl={userAvatarUrl(user.id, user.avatarVersion)}
          size="large"
        />
        <div className="profile-avatar-actions">
          <input
            ref={fileRef}
            type="file"
            accept="image/png,image/jpeg,image/webp"
            className="profile-avatar-input"
            aria-label="选择头像图片"
            onChange={onFileSelected}
          />
          <Button
            type="button"
            variant="secondary"
            size="sm"
            disabled={removing}
            onClick={() => fileRef.current?.click()}
          >
            <Camera size={ICON.sm} aria-hidden="true" />
            更换头像
          </Button>
          {user.avatarVersion && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              busy={removing}
              onClick={() => void removeAvatar()}
            >
              <Trash2 size={ICON.sm} aria-hidden="true" />
              移除头像
            </Button>
          )}
        </div>
      </div>
      <Notice kind="error">{error}</Notice>
      {cropFile && (
        <AvatarCropModal
          file={cropFile}
          onClose={() => setCropFile(null)}
          onUploaded={applyUpdatedUser}
        />
      )}
    </div>
  );
}
