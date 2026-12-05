import type { WrkqComment } from "./comment.js";
import type { WrkqTaskState } from "./task.js";

export interface WrkqWorkstreamTaskSelector {
  id: string;
  project: string;
}

export interface WrkqWorkstreamTaskRow extends WrkqWorkstreamTaskSelector {
  title: string;
  state: WrkqTaskState;
  path: string;
  createdAt: string;
  completedAt?: string;
  archivedAt?: string;
  outcome?: string;
  assigneePrincipalRef?: string;
}

export interface WrkqWorkstreamActiveTaskRow extends WrkqWorkstreamTaskRow {
  updatedAt: string;
  claimedScope?: string;
}

export interface WrkqWorkstreamTaskSummaryParams {
  workstreamIds: string[];
}

export interface WrkqWorkstreamTaskSummaryResult {
  workstreams: {
    workstreamId: string;
    coverageEtag: number;
    active: WrkqWorkstreamActiveTaskRow[];
    doneCount: number;
  }[];
}

export interface WrkqWorkstreamTaskGraphParams extends WrkqWorkstreamTaskSummaryParams {
  originTaskIds?: string[];
}

export interface WrkqWorkstreamTaskGraphResult {
  workstreams: {
    workstreamId: string;
    coverageEtag: number;
    active: WrkqWorkstreamTaskSelector[];
  }[];
  activeOrigins: WrkqWorkstreamTaskSelector[];
}

export interface WrkqWorkstreamTimelineKeysParams {
  workstreamId: string;
}

export interface WrkqWorkstreamTaskDoneParams extends WrkqWorkstreamTimelineKeysParams {
  cursor?: string;
  limit?: number;
}

export interface WrkqWorkstreamTaskDoneResult {
  workstreamId: string;
  coverageEtag: number;
  doneCount: number;
  items: WrkqWorkstreamTaskRow[];
  nextCursor?: string;
}

export interface WrkqWorkstreamTimelineCommentKey {
  id: string;
  createdAt: string;
  createdByPrincipalRef?: string;
  etag: number;
  thoughtRefs: string[];
  taskRefs: string[];
  meta?: Record<string, unknown>;
}

export interface WrkqWorkstreamTimelineTaskKey {
  id: string;
  createdAt: string;
  completedAt?: string;
  state: WrkqTaskState;
  etag: number;
}

export interface WrkqWorkstreamTimelineAttachment {
  id: string;
  mimeType?: string;
  sizeBytes: number;
  checksum?: string;
}

export interface WrkqWorkstreamTimelineKeysResult {
  workstreamId: string;
  coverageEtag: number;
  sourceRevision: string;
  comments: WrkqWorkstreamTimelineCommentKey[];
  tasks: WrkqWorkstreamTimelineTaskKey[];
  actionLinks: Record<string, unknown> | null;
  evidence: Record<string, unknown> | null;
  attachments: WrkqWorkstreamTimelineAttachment[];
}

export interface WrkqWorkstreamTimelineRowsParams extends WrkqWorkstreamTimelineKeysParams {
  sourceRevision: string;
  commentIds: string[];
  taskIds: string[];
}

export interface WrkqWorkstreamTimelineRowsResult {
  sourceRevision: string;
  comments: WrkqComment[];
  tasks: WrkqWorkstreamTaskRow[];
}
