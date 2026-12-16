import type { KeyboardEvent } from "react";
import { CornerUpLeft } from "lucide-react";
import type { Attachment, Message, SearchFileType } from "@teamie/api-client";
import { AgentBadge } from "../agent-ui";
import { MessageAttachments } from "../attachments";
import { plainPreview, searchSnippet } from "../chat/plain-preview";
import { formatDateTime } from "../format-datetime";
import { ICON } from "../icons";
import { matchesAttachmentFileType } from "./search-filters-util";

function resolveSnippet(body: string, query: string) {
  const preview = plainPreview(body);
  const queryLower = query.toLowerCase();
  const source =
    preview &&
    (!queryLower ||
      preview.toLowerCase().includes(queryLower) ||
      !body.toLowerCase().includes(queryLower))
      ? preview
      : body;
  return searchSnippet(source, query, 120);
}

function formatSnippetText(body: string, query: string): string {
  const snippet = resolveSnippet(body, query);
  return `${snippet.truncatedStart ? "…" : ""}${snippet.text}${snippet.truncatedEnd ? "…" : ""}`;
}

/** Plain-text window around the first match, with literal matches marked. */
function Snippet({ body, query }: { body: string; query: string }) {
  const snippet = resolveSnippet(body, query);
  const literal = query.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const parts = query
    ? snippet.text.split(new RegExp(`(${literal})`, "giu"))
    : [snippet.text];
  return (
    <>
      {snippet.truncatedStart && "…"}
      {parts.map((part, i) => (i % 2 ? <mark key={i}>{part}</mark> : part))}
      {snippet.truncatedEnd && "…"}
    </>
  );
}

export function matchingAttachments(
  message: Message,
  termLower: string,
  fileType: "" | SearchFileType = "",
): Attachment[] {
  const files = [
    ...(message.attachments || []),
    ...(message.forwarded?.attachments || []),
  ].filter((file) => !fileType || matchesAttachmentFileType(file, fileType));
  return termLower
    ? files.filter((file) => file.filename.toLowerCase().includes(termLower))
    : files;
}

export function matchesMessageBody(
  message: Message,
  termLower: string,
): boolean {
  if (!termLower) return false;
  if (message.body.toLowerCase().includes(termLower)) return true;
  if (message.forwarded?.body.toLowerCase().includes(termLower)) return true;
  if (message.forwardedBundle) {
    if (message.forwardedBundle.title.toLowerCase().includes(termLower)) {
      return true;
    }
    if (
      message.forwardedBundle.preview.some(
        (row) =>
          row.preview.toLowerCase().includes(termLower) ||
          row.senderName.toLowerCase().includes(termLower),
      )
    ) {
      return true;
    }
  }
  return false;
}

export function ConversationSearchResultItem({
  conversationId,
  message,
  mode,
  term,
  termLower,
  fileType,
  onLocate,
  onResultKey,
}: {
  conversationId: string;
  message: Message;
  mode: "messages" | "files";
  term: string;
  termLower: string;
  fileType: "" | SearchFileType;
  onLocate: (messageId: string) => void;
  onResultKey: (event: KeyboardEvent<HTMLButtonElement>) => void;
}) {
  const sent = formatDateTime(message.createdAt, "datetime");
  const forwarded = message.forwarded;
  const forwardedMatches = Boolean(
    forwarded?.body &&
      (!termLower || forwarded.body.toLowerCase().includes(termLower)),
  );
  const bundle = message.forwardedBundle;
  const snippetParts: string[] = [];
  if (message.body || (!forwardedMatches && !bundle)) {
    const text = formatSnippetText(message.body, term);
    if (text) snippetParts.push(text);
  }
  if (bundle) {
    snippetParts.push(`[聊天记录] ${bundle.title}（共 ${bundle.itemCount} 条）`);
  }
  if (forwardedMatches && forwarded) {
    snippetParts.push(
      `转发自 ${forwarded.senderName}：${formatSnippetText(forwarded.body, term)}`,
    );
  }
  const accessibleLabel = snippetParts.length
    ? `${message.senderName} · ${sent} · ${snippetParts.join(" · ")}`
    : `${message.senderName} · ${sent}`;

  return (
    <li>
      <div className="search-result-meta">
        <b>{message.senderName}</b>
        {message.senderKind === "agent" && <AgentBadge />}
        <time
          dateTime={message.createdAt}
          title={formatDateTime(message.createdAt, "full")}
        >
          {sent}
        </time>
      </div>
      {mode === "messages" ? (
        <button
          type="button"
          data-search-result=""
          className="search-message-result"
          onClick={() => onLocate(message.id)}
          onKeyDown={onResultKey}
          aria-label={accessibleLabel}
        >
          {(message.body || (!forwardedMatches && !bundle)) && (
            <span className="search-comment-snippet">
              <Snippet body={message.body} query={term} />
            </span>
          )}
          {bundle && (
            <span className="search-forwarded-snippet">
              <span className="search-forwarded-label">
                [聊天记录] {bundle.title}（共 {bundle.itemCount} 条
                {bundle.attachmentCount ? ` · ${bundle.attachmentCount} 个附件` : ""}）
              </span>
            </span>
          )}
          {forwardedMatches && forwarded && (
            <span className="search-forwarded-snippet">
              <span className="search-forwarded-label">
                转发自 {forwarded.senderName}：
              </span>
              <Snippet body={forwarded.body} query={term} />
            </span>
          )}
        </button>
      ) : (
        <>
          {matchingAttachments(message, termLower, fileType).length > 0 && (
            <MessageAttachments
              conversationId={conversationId}
              attachments={matchingAttachments(message, termLower, fileType)}
            />
          )}
          {bundle && (bundle.attachmentCount || 0) > 0 && (
            <div className="search-forwarded-snippet">
              <span className="search-forwarded-label">
                [聊天记录] {bundle.title}（含 {bundle.attachmentCount} 个附件）
              </span>
            </div>
          )}
        </>
      )}
      {mode === "messages" &&
        fileType &&
        matchingAttachments(message, termLower, fileType).length > 0 && (
          <MessageAttachments
            conversationId={conversationId}
            attachments={matchingAttachments(message, termLower, fileType)}
          />
        )}
      {mode === "files" && (
        <button
          type="button"
          data-search-result=""
          className="search-source"
          onClick={() => onLocate(message.id)}
          onKeyDown={onResultKey}
        >
          <CornerUpLeft size={ICON.xs} /> 查看消息
        </button>
      )}
    </li>
  );
}
