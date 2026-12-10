import { useEffect, useId, useRef, useState } from "react";
import type { KeyboardEvent as ReactKeyboardEvent } from "react";
import { Check, ChevronDown, Paperclip, RotateCcw, Search, X } from "lucide-react";
import type { Conversation, Workspace } from "@teamie/api-client";
import { ICON } from "../icons";
import { conversationName } from "../messages";
import type { Participant } from "../participants";

export type DatePreset = "any" | "7d" | "30d" | "custom";

function isSenderSearchComposing(
  event: Pick<ReactKeyboardEvent<HTMLInputElement>, "keyCode"> & {
    nativeEvent?: { isComposing?: boolean; keyCode?: number };
  },
) {
  return Boolean(
    event.nativeEvent?.isComposing ||
      event.keyCode === 229 ||
      event.nativeEvent?.keyCode === 229,
  );
}

export function GlobalSearchFilters({
  workspaces,
  workspaceMap,
  scopedConversations,
  membersByWorkspace,
  allSenders,
  filteredSenders,
  userId,
  effectiveWorkspaceId,
  effectiveConversationId,
  senderId,
  senderFilterText,
  hasFiles,
  datePreset,
  customAfter,
  customBefore,
  hasAnyFilter,
  onWorkspaceChange,
  onConversationChange,
  onSenderFilterTextChange,
  onSenderChange,
  onDatePresetChange,
  onCustomAfterChange,
  onCustomBeforeChange,
  onToggleHasFiles,
  onReset,
}: {
  workspaces: Workspace[];
  workspaceMap: Map<string, Workspace>;
  scopedConversations: Conversation[];
  membersByWorkspace: Map<string, Participant[]>;
  allSenders?: Participant[];
  filteredSenders: Participant[];
  userId: string;
  effectiveWorkspaceId: string;
  effectiveConversationId: string;
  senderId: string;
  senderFilterText: string;
  hasFiles: boolean;
  datePreset: DatePreset;
  customAfter: string;
  customBefore: string;
  hasAnyFilter: boolean;
  onWorkspaceChange: (workspaceId: string) => void;
  onConversationChange: (conversationId: string) => void;
  onSenderFilterTextChange: (text: string) => void;
  onSenderChange: (senderId: string) => void;
  onDatePresetChange: (preset: DatePreset) => void;
  onCustomAfterChange: (date: string) => void;
  onCustomBeforeChange: (date: string) => void;
  onToggleHasFiles: () => void;
  onReset: () => void;
}) {
  const [senderOpen, setSenderOpen] = useState(false);
  const senderComposingRef = useRef(false);
  const senderWrapRef = useRef<HTMLDivElement>(null);
  const senderSearchRef = useRef<HTMLInputElement>(null);
  const senderListId = useId();
  const wsSelectId = useId();
  const convSelectId = useId();
  const dateSelectId = useId();
  const afterInputId = useId();
  const beforeInputId = useId();

  const senderPool = allSenders ?? filteredSenders;
  const selectedSender = senderId
    ? senderPool.find((member) => member.userId === senderId)
    : undefined;
  const senderLabel = senderId
    ? selectedSender
      ? `${selectedSender.displayName}${selectedSender.kind === "agent" ? " (Agent)" : ""}`
      : "已选成员"
    : "全部成员";

  useEffect(() => {
    if (!senderOpen) return;
    senderSearchRef.current?.focus({ preventScroll: true });
    const onPointerDown = (event: PointerEvent) => {
      if (
        event.target instanceof Node &&
        !senderWrapRef.current?.contains(event.target)
      ) {
        setSenderOpen(false);
      }
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (
        event.key === "Escape" &&
        !senderComposingRef.current &&
        !event.isComposing &&
        event.keyCode !== 229
      ) {
        event.stopPropagation();
        setSenderOpen(false);
        senderWrapRef.current
          ?.querySelector<HTMLButtonElement>("#global-search-sender-select")
          ?.focus({ preventScroll: true });
      }
    };
    document.addEventListener("pointerdown", onPointerDown);
    document.addEventListener("keydown", onKeyDown, true);
    return () => {
      senderComposingRef.current = false;
      document.removeEventListener("pointerdown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown, true);
    };
  }, [senderOpen]);

  function selectSender(nextId: string) {
    onSenderChange(nextId);
    setSenderOpen(false);
    senderWrapRef.current
      ?.querySelector<HTMLButtonElement>("#global-search-sender-select")
      ?.focus({ preventScroll: true });
  }

  return (
    <div className="global-search-filters" role="group" aria-label="搜索筛选条件">
      <div className="search-filter-field">
        <label htmlFor={wsSelectId}>工作空间</label>
        <select
          id={wsSelectId}
          aria-label="按工作空间筛选"
          value={effectiveWorkspaceId}
          onChange={(event) => onWorkspaceChange(event.target.value)}
        >
          <option value="">全部工作空间</option>
          {workspaces.map((space) => (
            <option key={space.id} value={space.id}>
              {space.name}
            </option>
          ))}
        </select>
      </div>

      <div className="search-filter-field">
        <label htmlFor={convSelectId}>对话</label>
        <select
          id={convSelectId}
          aria-label="按对话筛选"
          value={effectiveConversationId}
          onChange={(event) => onConversationChange(event.target.value)}
        >
          <option value="">全部对话</option>
          {scopedConversations.map((conv) => {
            const wsName = workspaceMap.get(conv.workspaceId)?.name;
            const label = conversationName(
              conv,
              userId,
              membersByWorkspace.get(conv.workspaceId) || [],
            );
            const prefix = conv.type === "channel" ? "# " : "";
            return (
              <option key={conv.id} value={conv.id}>
                {effectiveWorkspaceId || !wsName
                  ? `${prefix}${label}`
                  : `${wsName} / ${prefix}${label}`}
              </option>
            );
          })}
        </select>
      </div>

      <div className="search-filter-field search-sender-field" ref={senderWrapRef}>
        <label htmlFor="global-search-sender-select">发送人</label>
        <button
          id="global-search-sender-select"
          type="button"
          className={`search-sender-trigger${senderId ? " is-selected" : ""}`}
          aria-label={`按发送人筛选：${senderLabel}`}
          aria-haspopup="listbox"
          aria-expanded={senderOpen}
          aria-controls={senderOpen ? senderListId : undefined}
          onClick={() => setSenderOpen((open) => !open)}
        >
          <span className="search-sender-trigger-label">{senderLabel}</span>
          <ChevronDown size={ICON.xs} aria-hidden="true" />
        </button>
        {senderOpen && (
          <div className="search-sender-popover" role="dialog" aria-label="选择发送人">
            <div className="search-sender-search-box">
              <Search size={ICON.xs} aria-hidden="true" />
              <input
                ref={senderSearchRef}
                type="search"
                value={senderFilterText}
                onChange={(event) => onSenderFilterTextChange(event.target.value)}
                onCompositionStart={() => {
                  senderComposingRef.current = true;
                }}
                onCompositionEnd={() => {
                  senderComposingRef.current = false;
                }}
                onBlur={() => {
                  senderComposingRef.current = false;
                }}
                onKeyDown={(event) => {
                  if (event.key === "Enter") {
                    if (
                      senderComposingRef.current ||
                      isSenderSearchComposing(event)
                    ) {
                      return;
                    }
                    if (filteredSenders.length === 1) {
                      event.preventDefault();
                      selectSender(filteredSenders[0]!.userId);
                    }
                  }
                }}
                placeholder="输入拼音或姓名搜索成员"
                aria-label="按拼音或姓名过滤发送人列表"
                className="search-sender-filter-input"
              />
              {senderFilterText && (
                <button
                  type="button"
                  className="search-sender-clear"
                  aria-label="清空发送人筛选"
                  onClick={() => {
                    onSenderFilterTextChange("");
                    senderSearchRef.current?.focus();
                  }}
                >
                  <X size={ICON.xs} aria-hidden="true" />
                </button>
              )}
            </div>
            <div
              id={senderListId}
              className="search-sender-options"
              role="listbox"
              aria-label="发送人列表"
            >
              <button
                type="button"
                role="option"
                aria-selected={!senderId}
                className={`search-sender-option${!senderId ? " selected" : ""}`}
                onClick={() => selectSender("")}
              >
                <span>全部成员</span>
                {!senderId && <Check size={ICON.xs} aria-hidden="true" />}
              </button>
              {senderId &&
                !filteredSenders.some((member) => member.userId === senderId) && (
                  <button
                    type="button"
                    role="option"
                    aria-selected
                    className="search-sender-option selected"
                    onClick={() => selectSender(senderId)}
                  >
                    <span>{senderLabel}</span>
                    <Check size={ICON.xs} aria-hidden="true" />
                  </button>
                )}
              {filteredSenders.map((member) => {
                const isSelected = member.userId === senderId;
                return (
                  <button
                    key={member.userId}
                    type="button"
                    role="option"
                    aria-selected={isSelected}
                    className={`search-sender-option${isSelected ? " selected" : ""}`}
                    onClick={() => selectSender(member.userId)}
                  >
                    <span>
                      {member.displayName}
                      {member.kind === "agent" ? " (Agent)" : ""}
                    </span>
                    {isSelected && <Check size={ICON.xs} aria-hidden="true" />}
                  </button>
                );
              })}
              {filteredSenders.length === 0 && (
                <div className="search-sender-empty">没有匹配的成员</div>
              )}
            </div>
          </div>
        )}
      </div>

      <div className="search-filter-field">
        <label htmlFor={dateSelectId}>时间范围</label>
        <select
          id={dateSelectId}
          aria-label="按时间范围筛选"
          value={datePreset}
          onChange={(event) =>
            onDatePresetChange(event.target.value as DatePreset)
          }
        >
          <option value="any">不限时间</option>
          <option value="7d">近 7 天</option>
          <option value="30d">近 30 天</option>
          <option value="custom">自定义日期</option>
        </select>
      </div>

      {datePreset === "custom" && (
        <div className="search-filter-dates">
          <div className="search-filter-field">
            <label htmlFor={afterInputId}>起始日期</label>
            <input
              id={afterInputId}
              type="date"
              aria-label="起始日期"
              value={customAfter}
              onChange={(event) => onCustomAfterChange(event.target.value)}
            />
          </div>
          <div className="search-filter-field">
            <label htmlFor={beforeInputId}>结束日期</label>
            <input
              id={beforeInputId}
              type="date"
              aria-label="结束日期"
              value={customBefore}
              onChange={(event) => onCustomBeforeChange(event.target.value)}
            />
          </div>
        </div>
      )}

      <div className="search-filter-actions">
        <button
          type="button"
          className={`search-filter-chip ${hasFiles ? "active" : ""}`}
          aria-pressed={hasFiles}
          onClick={onToggleHasFiles}
        >
          <Paperclip size={ICON.xs} aria-hidden="true" />
          仅含附件
        </button>

        {hasAnyFilter && (
          <button type="button" className="search-filter-reset" onClick={onReset}>
            <RotateCcw size={ICON.xs} aria-hidden="true" />
            重置筛选
          </button>
        )}
      </div>
    </div>
  );
}
