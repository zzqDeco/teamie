import { RotateCcw } from "lucide-react";
import type { SearchFileType } from "@teamie/api-client";
import { ICON } from "../icons";
import {
  SEARCH_FILE_TYPE_OPTIONS,
} from "./search-filters-util";
import type { DatePreset } from "./search-filters-util";

export type ConversationSenderOption = {
  userId: string;
  displayName: string;
  kind?: "human" | "agent";
};

export function ConversationSearchFilters({
  senders,
  senderId,
  datePreset,
  customAfter,
  customBefore,
  fileType,
  hasActiveFilters,
  onSenderChange,
  onDatePresetChange,
  onCustomAfterChange,
  onCustomBeforeChange,
  onFileTypeChange,
  onReset,
}: {
  senders: ConversationSenderOption[];
  senderId: string;
  datePreset: DatePreset;
  customAfter: string;
  customBefore: string;
  fileType: "" | SearchFileType;
  hasActiveFilters: boolean;
  onSenderChange: (senderId: string) => void;
  onDatePresetChange: (preset: DatePreset) => void;
  onCustomAfterChange: (value: string) => void;
  onCustomBeforeChange: (value: string) => void;
  onFileTypeChange: (value: "" | SearchFileType) => void;
  onReset: () => void;
}) {
  return (
    <div className="conv-search-filters" role="group" aria-label="会话搜索筛选">
      <div className="conv-search-filter-row">
        <select
          className="conv-search-filter-select"
          aria-label="按发送人筛选"
          value={senderId}
          onChange={(event) => onSenderChange(event.target.value)}
        >
          <option value="">全部发送人</option>
          {senders.map((member) => (
            <option key={member.userId} value={member.userId}>
              {member.displayName}
              {member.kind === "agent" ? " (Agent)" : ""}
            </option>
          ))}
        </select>

        <select
          className="conv-search-filter-select"
          aria-label="按时间范围筛选"
          value={datePreset}
          onChange={(event) =>
            onDatePresetChange(event.target.value as DatePreset)
          }
        >
          <option value="any">不限时间</option>
          <option value="today">今天</option>
          <option value="7d">近 7 天</option>
          <option value="30d">近 30 天</option>
          <option value="custom">自定义日期</option>
        </select>

        <select
          className="conv-search-filter-select"
          aria-label="按附件类型筛选"
          value={fileType}
          onChange={(event) =>
            onFileTypeChange(event.target.value as "" | SearchFileType)
          }
        >
          {SEARCH_FILE_TYPE_OPTIONS.map((opt) => (
            <option key={opt.value || "all"} value={opt.value}>
              {opt.value ? `附件：${opt.label}` : "全部附件类型"}
            </option>
          ))}
        </select>

        {hasActiveFilters && (
          <button
            type="button"
            className="conv-search-reset"
            onClick={onReset}
          >
            <RotateCcw size={ICON.xs} aria-hidden="true" />
            重置
          </button>
        )}
      </div>

      {datePreset === "custom" && (
        <div className="conv-search-dates">
          <input
            type="date"
            className="conv-search-filter-select"
            aria-label="起始日期"
            value={customAfter}
            onChange={(event) => onCustomAfterChange(event.target.value)}
          />
          <span aria-hidden="true">至</span>
          <input
            type="date"
            className="conv-search-filter-select"
            aria-label="结束日期"
            value={customBefore}
            onChange={(event) => onCustomBeforeChange(event.target.value)}
          />
        </div>
      )}
    </div>
  );
}
