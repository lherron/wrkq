import type { WrkqCommitWaitParams, WrkqCommitWait } from "./commit.js";
import type {
  WrkqExtPutParams, WrkqExtPutResult, WrkqExtShowParams, WrkqExtShowResult,
  WrkqExtListViewParams, WrkqExtListView, WrkqExtDeleteParams, WrkqExtDeleteResult,
} from "./ext.js";

/**
 * wrkq/facade.ts — typed surface for the wrkq namespace (task ownership).
 *
 * This is a pure type. The concrete implementation lives in the root client
 * factory (src/client.ts). Subpath export `@wrkq/client/wrkq` re-exports this
 * type plus the wrkq DTOs.
 */

import type {
  WrkqAttachment,
  WrkqAttachmentAddParams,
  WrkqAttachmentListParams,
  WrkqAttachmentListResult,
  WrkqAttachmentRemoveParams,
  WrkqAttachmentShowParams,
} from "./attachment.js";
import type {
  WrkqCampaignPortfolio,
  WrkqCampaignTransitionResult,
  WrkqContainerCampaignActivateParams,
  WrkqContainerCampaignCloseParams,
  WrkqContainerCampaignConvertParams,
  WrkqContainerCampaignPortfolioParams,
  WrkqContainerCampaignUpdateParams,
} from "./campaign.js";
import type {
  WrkqEnvelope,
  WrkqEnvelopeAckParams,
  WrkqEnvelopeBirth,
  WrkqEnvelopeBirthEnvelopeParams,
  WrkqEnvelopeDeferParams,
  WrkqEnvelopeFailParams,
  WrkqEnvelopeInboxView,
  WrkqEnvelopeInboxViewParams,
  WrkqEnvelopeMemberPage,
  WrkqEnvelopeListView,
  WrkqEnvelopeListViewParams,
  WrkqEnvelopeMemberPageParams,
  WrkqEnvelopePendingView,
  WrkqEnvelopePendingViewParams,
  WrkqEnvelopePresentParams,
  WrkqEnvelopePresentResult,
  WrkqEnvelopeShowParams,
  WrkqEnvelopeWithdrawParams,
  WrkqEnvelopeWithdrawResult,
  WrkqRoom,
  WrkqRoomLabelParams,
  WrkqRoomListParams,
  WrkqRoomListResult,
  WrkqRoomLogView,
  WrkqRoomLogViewParams,
  WrkqRoomMemberParams,
  WrkqRoomMembersView,
  WrkqRoomMembersViewParams,
  WrkqRoomSayParams,
  WrkqRoomSayResult,
  WrkqRoomShowParams,
} from "./collaboration.js";
import type {
  WrkqComment,
  WrkqCommentAddParams,
  WrkqCommentUpdateParams,
  WrkqCommentDeleteParams,
  WrkqCommentListParams,
  WrkqCommentListResult,
  WrkqCommentShowParams,
} from "./comment.js";
import type {
  WrkqContainer,
  WrkqContainerCreateParams,
  WrkqContainerDeleteParams,
  WrkqContainerDeleteRecursiveParams,
  WrkqContainerDeleteRecursiveResult,
  WrkqContainerDeleteResult,
  WrkqContainerListParams,
  WrkqContainerListResult,
  WrkqContainerShowParams,
  WrkqContainerTaskCounts,
  WrkqContainerTaskCountsParams,
  WrkqContainerUpdateParams,
} from "./container.js";
import type {
  WrkqHandoff,
  WrkqHandoffAcknowledgeParams,
  WrkqHandoffCreateParams,
  WrkqHandoffCreateResult,
  WrkqHandoffGetParams,
  WrkqHandoffListResult,
  WrkqHandoffListViewParams,
} from "./handoff.js";
import type {
  WrkqLsListView,
  WrkqLsListViewParams,
  WrkqTreeView,
  WrkqTreeViewParams,
} from "./listing.js";
import type {
  WrkqProjectEntry,
  WrkqProjectListViewParams,
  WrkqProjectSetRootParams,
  WrkqProjectSetShortParams,
  WrkqProjectsListView,
} from "./project.js";
import type {
  WrkqProjectEvent,
  WrkqProjectEventGetParams,
  WrkqProjectEventPostParams,
  WrkqProjectEventPostResult,
  WrkqProjectEventTypesView,
  WrkqProjectEventTypesViewParams,
} from "./project-event.js";
import type {
  WrkqPromise,
  WrkqPromiseAddParams,
  WrkqPromiseDeleteParams,
  WrkqPromiseEditParams,
  WrkqPromiseListViewParams,
  WrkqPromiseListView,
  WrkqPromiseListParams,
  WrkqPromiseListResult,
  WrkqPromiseReadyParams,
  WrkqPromiseRetargetParams,
  WrkqPromiseReviewParams,
  WrkqPromiseShowParams,
} from "./promise.js";
import type {
  WrkqRelation,
  WrkqRelationAddParams,
  WrkqRelationListParams,
  WrkqRelationListResult,
  WrkqRelationRemoveParams,
} from "./relation.js";
import type {
  WrkqIndexLifecycleParams,
  WrkqIndexRebuildResult,
  WrkqIndexStateResult,
  WrkqIndexStatus,
  WrkqIndexUpdateResult,
  WrkqIndexVacuumResult,
  WrkqSearchListView,
  WrkqSearchListViewParams,
} from "./search.js";
import type {
  WrkqFindListView,
  WrkqFindListViewParams,
  WrkqTask,
  WrkqTaskAcknowledgeParams,
  WrkqTaskClaim,
  WrkqTaskClaimParams,
  WrkqTaskClaimValidateParams,
  WrkqTaskCopyParams,
  WrkqTaskCopyResult,
  WrkqTaskCreateFromWorkstreamParams,
  WrkqTaskCreateFromWorkstreamResult,
  WrkqTaskCreateLinkedParams,
  WrkqTaskCreateLinkedResult,
  WrkqTaskCreateParams,
  WrkqWorkstreamLinkTaskParams,
  WrkqWorkstreamLinkTaskResult,
  WrkqTaskDeleteParams,
  WrkqTaskListParams,
  WrkqTaskListResult,
  WrkqTaskMoveParams,
  WrkqTaskReleaseParams,
  WrkqTaskRestoreParams,
  WrkqTaskShowParams,
  WrkqTaskUpdateParams,
} from "./task.js";
import type {
  WrkqWorkstreamTaskSummaryParams,
  WrkqWorkstreamTaskSummaryResult,
  WrkqWorkstreamTaskGraphParams,
  WrkqWorkstreamTaskGraphResult,
  WrkqWorkstreamTaskDoneParams,
  WrkqWorkstreamTaskDoneResult,
  WrkqWorkstreamTimelineKeysParams,
  WrkqWorkstreamTimelineKeysResult,
  WrkqWorkstreamTimelineRowsParams,
  WrkqWorkstreamTimelineRowsResult,
} from "./workstream.js";
import type { WrkqContainerTimelineView, WrkqContainerTimelineViewParams } from "./timeline.js";
import type {
  WrkqWebhookListViewParams,
  WrkqWebhookMutateParams,
  WrkqWebhookMutateResult,
  WrkqWebhookRow,
} from "./webhook.js";
import type {
  WrkqWorkflowAttachParams,
  WrkqWorkflowAttachResult,
  WrkqWorkflowInspectParams,
  WrkqWorkflowInspectResult,
  WrkqWorkflowInstancesViewParams,
  WrkqWorkflowInstancesView,
  WrkqWorkflowInstancesParams,
  WrkqWorkflowInstancesResult,
  WrkqWorkflowRefreshParams,
  WrkqWorkflowSyncMetaParams,
  WrkqWorkflowSyncMetaResult,
  WrkqWorkflowTimelineParams,
  WrkqWorkflowTimelineResult,
} from "./workflow-binding.js";

export interface WrkqExtFacade {
  put(params: WrkqExtPutParams): Promise<WrkqExtPutResult>;
  show(params: WrkqExtShowParams): Promise<WrkqExtShowResult>;
  listView(params?: WrkqExtListViewParams): Promise<WrkqExtListView>;
  delete(params: WrkqExtDeleteParams): Promise<WrkqExtDeleteResult>;
}

export interface WrkqTaskFacade {
 lsView(params: WrkqLsListViewParams): Promise<WrkqLsListView>;
 treeView(params: WrkqTreeViewParams): Promise<WrkqTreeView>;
  create(params: WrkqTaskCreateParams): Promise<WrkqTask>;
  createLinked(params: WrkqTaskCreateLinkedParams): Promise<WrkqTaskCreateLinkedResult>;
  createFromWorkstream(params: WrkqTaskCreateFromWorkstreamParams): Promise<WrkqTaskCreateFromWorkstreamResult>;
  show(params: WrkqTaskShowParams): Promise<WrkqTask>;
  list(params?: WrkqTaskListParams): Promise<WrkqTaskListResult>;
  findListView(params?: WrkqFindListViewParams): Promise<WrkqFindListView>;
  update(params: WrkqTaskUpdateParams): Promise<WrkqTask>;
  claim(params: WrkqTaskClaimParams): Promise<WrkqTaskClaim>;
  claimValidate(params: WrkqTaskClaimValidateParams): Promise<WrkqTaskClaim>;
  release(params: WrkqTaskReleaseParams): Promise<WrkqTaskClaim>;
  move(params: WrkqTaskMoveParams): Promise<WrkqTask>;
  acknowledge(params: WrkqTaskAcknowledgeParams): Promise<WrkqTask>;
  delete(params: WrkqTaskDeleteParams): Promise<WrkqTask>;
  restore(params: WrkqTaskRestoreParams): Promise<WrkqTask>;
  copy(params: WrkqTaskCopyParams): Promise<WrkqTaskCopyResult>;
}

export interface WrkqCommentFacade {
  add(params: WrkqCommentAddParams): Promise<WrkqComment>;
  update(params: WrkqCommentUpdateParams): Promise<WrkqComment>;
  list(params: WrkqCommentListParams): Promise<WrkqCommentListResult>;
  show(params: WrkqCommentShowParams): Promise<WrkqComment>;
  delete(params: WrkqCommentDeleteParams): Promise<WrkqComment>;
}

export interface WrkqAttachmentFacade {
  add(params: WrkqAttachmentAddParams): Promise<WrkqAttachment>;
  list(params: WrkqAttachmentListParams): Promise<WrkqAttachmentListResult>;
  show(params: WrkqAttachmentShowParams): Promise<WrkqAttachment>;
  remove(params: WrkqAttachmentRemoveParams): Promise<WrkqAttachment>;
}

export interface WrkqRelationFacade {
  add(params: WrkqRelationAddParams): Promise<WrkqRelation>;
  list(params: WrkqRelationListParams): Promise<WrkqRelationListResult>;
  remove(params: WrkqRelationRemoveParams): Promise<WrkqRelation>;
}

export interface WrkqPromiseFacade {
  add(params: WrkqPromiseAddParams): Promise<WrkqPromise>;
  show(params: WrkqPromiseShowParams): Promise<WrkqPromise>;
  listView(params?: WrkqPromiseListViewParams): Promise<WrkqPromiseListView>;
  list(params?: WrkqPromiseListParams): Promise<WrkqPromiseListResult>;
  ready(params?: WrkqPromiseReadyParams): Promise<WrkqPromiseListResult>;
  edit(params: WrkqPromiseEditParams): Promise<WrkqPromise>;
  renew(params: WrkqPromiseReviewParams): Promise<WrkqPromise>;
  resolve(params: WrkqPromiseReviewParams): Promise<WrkqPromise>;
  abandon(params: WrkqPromiseReviewParams): Promise<WrkqPromise>;
  attach(params: WrkqPromiseRetargetParams): Promise<WrkqPromise>;
  detach(params: WrkqPromiseRetargetParams): Promise<WrkqPromise>;
  delete(params: WrkqPromiseDeleteParams): Promise<WrkqPromise>;
}

export interface WrkqContainerFacade {
  create(params: WrkqContainerCreateParams): Promise<WrkqContainer>;
  update(params: WrkqContainerUpdateParams): Promise<WrkqContainer>;
  campaignConvert(
    params: WrkqContainerCampaignConvertParams,
  ): Promise<WrkqCampaignTransitionResult>;
  campaignActivate(
    params: WrkqContainerCampaignActivateParams,
  ): Promise<WrkqCampaignTransitionResult>;
  campaignUpdate(
    params: WrkqContainerCampaignUpdateParams,
  ): Promise<WrkqContainer>;
  campaignClose(
    params: WrkqContainerCampaignCloseParams,
  ): Promise<WrkqCampaignTransitionResult>;
  campaignPortfolio(
    params?: WrkqContainerCampaignPortfolioParams,
  ): Promise<WrkqCampaignPortfolio>;
  timelineView(
    params: WrkqContainerTimelineViewParams,
  ): Promise<WrkqContainerTimelineView>;
  delete(params: WrkqContainerDeleteParams): Promise<WrkqContainerDeleteResult>;
  deleteRecursive(
    params: WrkqContainerDeleteRecursiveParams,
  ): Promise<WrkqContainerDeleteRecursiveResult>;
  show(params: WrkqContainerShowParams): Promise<WrkqContainer>;
  list(params?: WrkqContainerListParams): Promise<WrkqContainerListResult>;
  taskCounts(
    params?: WrkqContainerTaskCountsParams,
  ): Promise<WrkqContainerTaskCounts>;
}

/** Top-level project discovery and host-portable checkout-root registry. */
export interface WrkqProjectFacade {
  listView(params?: WrkqProjectListViewParams): Promise<WrkqProjectsListView>;
  setRoot(params: WrkqProjectSetRootParams): Promise<WrkqProjectEntry>;
  setShort(params: WrkqProjectSetShortParams): Promise<WrkqProjectEntry>;
}

export interface WrkqProjectEventFacade {
  post(params: WrkqProjectEventPostParams): Promise<WrkqProjectEventPostResult>;
  get(params: WrkqProjectEventGetParams): Promise<WrkqProjectEvent>;
  typesView(
    params?: WrkqProjectEventTypesViewParams,
  ): Promise<WrkqProjectEventTypesView>;
}

/**
 * Global webhook subscriptions on the singleton root container (DEDICATED family,
 * T-05119). add/remove are PRODUCER mutations; listView is a CLI compatibility
 * list projection. NOT wrkq.container.update (which rejects webhookUrls).
 */
export interface WrkqWebhookFacade {
  add(params: WrkqWebhookMutateParams): Promise<WrkqWebhookMutateResult>;
  remove(params: WrkqWebhookMutateParams): Promise<WrkqWebhookMutateResult>;
  listView(params?: WrkqWebhookListViewParams): Promise<WrkqWebhookRow[]>;
}

export interface WrkqWorkflowFacade {
  attach(params: WrkqWorkflowAttachParams): Promise<WrkqWorkflowAttachResult>;
  inspect(
    params: WrkqWorkflowInspectParams,
  ): Promise<WrkqWorkflowInspectResult>;
  instancesView(params?: WrkqWorkflowInstancesViewParams): Promise<WrkqWorkflowInstancesView>;
  instances(
    params: WrkqWorkflowInstancesParams,
  ): Promise<WrkqWorkflowInstancesResult>;
  timeline(
    params: WrkqWorkflowTimelineParams,
  ): Promise<WrkqWorkflowTimelineResult>;
  refresh(
    params: WrkqWorkflowRefreshParams,
  ): Promise<WrkqWorkflowInspectResult>;
  syncMeta(
    params?: WrkqWorkflowSyncMetaParams,
  ): Promise<WrkqWorkflowSyncMetaResult>;
}

/** Admin namespace placeholder; legacy actor admin methods were removed in T-05381. */
export interface WrkqAdminFacade {}

/**
 * Handoff family (wrkq.handoff.*). Scope is CALLER-owned but NOT project-root:
 * callers resolve the effective agent/project scope (and enforce self-scope for
 * create) and pass EXPLICIT scope/actor fields. The server reads no agent-runtime
 * env. searchView is DEFERRED until the search/index slice lands.
 */
export interface WrkqHandoffFacade {
  create(params: WrkqHandoffCreateParams): Promise<WrkqHandoffCreateResult>;
  get(params: WrkqHandoffGetParams): Promise<WrkqHandoff>;
  listView(params: WrkqHandoffListViewParams): Promise<WrkqHandoffListResult>;
  acknowledge(params: WrkqHandoffAcknowledgeParams): Promise<WrkqHandoff>;
}

/**
 * wrkq.search.* — the server-owned search read surface (T-05114). The SERVER owns
 * the derived sidecar + dense embedder; the client owns ONLY project-root path
 * scoping (paths pre-scoped) + presentation, NEVER the sidecar.
 */
export interface WrkqSearchFacade {
  listView(params: WrkqSearchListViewParams): Promise<WrkqSearchListView>;
}

/**
 * wrkq.index.* — the server-owned search index lifecycle (T-05114). update/rebuild
 * kickstart ONLY the server host's configured embedder (EnsureLlamaReady) — never
 * the caller's. The client owns presentation only.
 */
export interface WrkqIndexFacade {
  status(): Promise<WrkqIndexStatus>;
  update(params?: WrkqIndexLifecycleParams): Promise<WrkqIndexUpdateResult>;
  rebuild(params?: WrkqIndexLifecycleParams): Promise<WrkqIndexRebuildResult>;
  vacuum(params?: WrkqIndexLifecycleParams): Promise<WrkqIndexVacuumResult>;
  pause(params?: WrkqIndexLifecycleParams): Promise<WrkqIndexStateResult>;
  resume(params?: WrkqIndexLifecycleParams): Promise<WrkqIndexStateResult>;
}

/**
 * wrkq.room.* — the collaboration ledger's rooms. A room is a durable
 * conversation keyed by a work identity, created lazily on the first `say`.
 * Rooms are readable by any principal: membership is identity and attendance,
 * never an ACL.
 *
 * Only `say({to})` fires. A say without `to` is a log entry and nobody is
 * presented; there is no mute and no subscription. Following a room is arming
 * `wrkq monitor watch <room-key>`, not a durable watch object.
 */
export interface WrkqRoomFacade {
  say(params: WrkqRoomSayParams): Promise<WrkqRoomSayResult>;
  show(params: WrkqRoomShowParams): Promise<WrkqRoom>;
  list(params?: WrkqRoomListParams): Promise<WrkqRoomListResult>;
  logView(params: WrkqRoomLogViewParams): Promise<WrkqRoomLogView>;
  /**
   * Set / clear the `hidden` discovery label. It changes what the DEFAULT
   * `list` returns and nothing else: a hidden room accepts says, delivers, and
   * gates turns exactly like any other. Rooms have no lifecycle: there is no
   * `close` or `reopen`.
   */
  hide(params: WrkqRoomLabelParams): Promise<WrkqRoom>;
  unhide(params: WrkqRoomLabelParams): Promise<WrkqRoom>;
  join(params: WrkqRoomMemberParams): Promise<WrkqRoomMembersView>;
  leave(params: WrkqRoomMemberParams): Promise<WrkqRoomMembersView>;
  membersView(params: WrkqRoomMembersViewParams): Promise<WrkqRoomMembersView>;
}

/**
 * wrkq.envelope.* — one object for chat and obligation, addressed to exactly
 * one recipient.
 *
 * `present`, `pendingView`, and `fail` are the HRC-FACING surface: the
 * kicker's wake set, the stop-hook predicate, and unsuccessful termination. Nothing
 * else should call them. There is no agent-facing ack — for an agent the reply
 * IS the ack — so `ack` here is the operator verb, intended for a human
 * principal clearing failed mail.
 */
export interface WrkqEnvelopeFacade {
  show(params: WrkqEnvelopeShowParams): Promise<WrkqEnvelope>;
  listView(params?: WrkqEnvelopeListViewParams): Promise<WrkqEnvelopeListView>;
  /** Bounded cross-room reverse history / forward catch-up for one exact member. */
  memberPage(
    params: WrkqEnvelopeMemberPageParams,
  ): Promise<WrkqEnvelopeMemberPage>;
  inboxView(
    params?: WrkqEnvelopeInboxViewParams,
  ): Promise<WrkqEnvelopeInboxView>;
  defer(params: WrkqEnvelopeDeferParams): Promise<WrkqEnvelope>;
  withdraw(
    params: WrkqEnvelopeWithdrawParams,
  ): Promise<WrkqEnvelopeWithdrawResult>;
  ack(params: WrkqEnvelopeAckParams): Promise<WrkqRoomLogView>;
  present(
    params: WrkqEnvelopePresentParams,
  ): Promise<WrkqEnvelopePresentResult>;
  /**
   * The kicker wake set and the stop-hook predicate. `includeFyi` additionally
   * reports pending fyi envelopes in `items`; they never enter `blocking` and
   * never summon, so a consumer presents them only into a live generation.
   */
  pendingView(
    params?: WrkqEnvelopePendingViewParams,
  ): Promise<WrkqEnvelopePendingView>;
  fail(params: WrkqEnvelopeFailParams): Promise<WrkqEnvelope>;
  /**
   * The birth envelope of one target scope — HRC's registry host reads it to
   * designate, once, the node a virgin scope is born on. `null` when nothing
   * has ever fired at the scope.
   */
  birthEnvelope(
    params: WrkqEnvelopeBirthEnvelopeParams,
  ): Promise<WrkqEnvelopeBirth | null>;
}

export interface WrkqCommitFacade {
  wait(params?: WrkqCommitWaitParams): Promise<WrkqCommitWait>;
}

export interface WrkqWorkstreamFacade {
  taskSummary(params: WrkqWorkstreamTaskSummaryParams): Promise<WrkqWorkstreamTaskSummaryResult>;
  taskGraph(params: WrkqWorkstreamTaskGraphParams): Promise<WrkqWorkstreamTaskGraphResult>;
  taskDone(params: WrkqWorkstreamTaskDoneParams): Promise<WrkqWorkstreamTaskDoneResult>;
  timelineKeys(params: WrkqWorkstreamTimelineKeysParams): Promise<WrkqWorkstreamTimelineKeysResult>;
  timelineRows(params: WrkqWorkstreamTimelineRowsParams): Promise<WrkqWorkstreamTimelineRowsResult>;
  linkTask(params: WrkqWorkstreamLinkTaskParams): Promise<WrkqWorkstreamLinkTaskResult>;
}

export interface WrkqFacade {
  readonly commit: WrkqCommitFacade;
  readonly ext: WrkqExtFacade;
  readonly task: WrkqTaskFacade;
  readonly workstream: WrkqWorkstreamFacade;
  readonly comment: WrkqCommentFacade;
  readonly attachment: WrkqAttachmentFacade;
  readonly relation: WrkqRelationFacade;
  readonly promise: WrkqPromiseFacade;
  readonly room: WrkqRoomFacade;
  readonly envelope: WrkqEnvelopeFacade;
  readonly container: WrkqContainerFacade;
  readonly project: WrkqProjectFacade;
  readonly projectEvent: WrkqProjectEventFacade;
  readonly webhook: WrkqWebhookFacade;
  readonly workflow: WrkqWorkflowFacade;
  readonly handoff: WrkqHandoffFacade;
  readonly search: WrkqSearchFacade;
  readonly index: WrkqIndexFacade;
  readonly admin: WrkqAdminFacade;
}
