import { IDL_ROUTES } from "./generated";
import { executeTransportRequest, part, routePath } from "./transport";
import type { HttpTransportState } from "./transport";
import type { UpdateStatusInput, User } from "./types";

/**
 * Returns the browser-loadable immutable avatar URL when a user has a custom
 * avatar version, or an empty string when the user should render initials.
 */
export function userAvatarUrl(
  userId?: string | null,
  avatarVersion?: string | null,
): string {
  if (!userId || !avatarVersion) return "";
  return `/api/v1${routePath(IDL_ROUTES.GetUserAvatar, { id: userId })}?v=${part(avatarVersion)}`;
}

export function createProfileClient(state: HttpTransportState) {
  const request = <T>(path: string, options?: RequestInit): Promise<T> =>
    executeTransportRequest<T>(state, path, options, "json");

  return {
    updateStatus: (input: UpdateStatusInput) =>
      request<{ user: User }>(IDL_ROUTES.UpdateStatus.clientPath, {
        method: IDL_ROUTES.UpdateStatus.method,
        body: JSON.stringify(input),
      }),
    uploadAvatar: (file: Blob, filename = "avatar.png", signal?: AbortSignal) => {
      const form = new FormData();
      form.append("file", file, filename);
      return request<{ user: User }>(IDL_ROUTES.UploadAvatar.clientPath, {
        method: IDL_ROUTES.UploadAvatar.method,
        body: form,
        signal,
      });
    },
    deleteAvatar: () =>
      request<{ user: User }>(IDL_ROUTES.DeleteAvatar.clientPath, {
        method: IDL_ROUTES.DeleteAvatar.method,
      }),
    userAvatarUrl,
  };
}
