/**
 * @wrkq/client — unified Bun TypeScript client for the wrkq/wrkf RPC protocol.
 *
 * Root entrypoint. The concrete client factory lives here; namespace types are
 * also available via the `./wrkq` and `./wrkf` subpaths, and test doubles via
 * `./testing`.
 *
 * These types mirror the Go types in internal/wrkqapi and internal/wrkfapi.
 * Usage: packages/client/README.md.
 */

export { createClient } from "./client.js";
export type { WorkClient, CreateClientOptions } from "./client.js";

export { WorkRpcError, isWorkRpcError, isWrkqError, isWrkfError } from "./errors.js";
export type { WorkRpcErrorData } from "./errors.js";

export { PROTOCOL_VERSION, PROTOCOL_SCHEMA_HASH } from "./protocol.js";
export type { InitializeParams, InitializeResult } from "./protocol.js";

// Transport seam + wire types (for advanced/low-level consumers and tests).
export { StdioTransport } from "./stdio-transport.js";
export type { StdioSpawnOptions } from "./stdio-transport.js";
export { JsonRpcChannel } from "./json-rpc-channel.js";
export type {
  Transport,
  JsonRpcRequest,
  JsonRpcResponse,
  JsonRpcNotification,
  JsonRpcError,
} from "./transport.js";

// Namespace facade types + DTOs (also available via subpaths).
export type {
  WrkqAdminFacade,
  WrkqFacade,
  WrkqExtFacade,
} from "./wrkq/facade.js";
export type { WrkfFacade } from "./wrkf/facade.js";
export type * from "./wrkq/ext.js";
export type * from "./wrkq/attachment.js";
export type * from "./wrkq/campaign.js";
export type * from "./wrkq/collaboration.js";
export type * from "./wrkq/comment.js";
export type * from "./wrkq/container.js";
export type * from "./wrkq/handoff.js";
export type * from "./wrkq/listing.js";
export type * from "./wrkq/project.js";
export type * from "./wrkq/project-event.js";
export type * from "./wrkq/promise.js";
export type * from "./wrkq/relation.js";
export type * from "./wrkq/search.js";
export type * from "./wrkq/task.js";
export type * from "./wrkq/timeline.js";
export type * from "./wrkq/webhook.js";
export type * from "./wrkq/workflow-binding.js";
export type * from "./wrkf/action.js";
export type * from "./wrkf/check.js";
export type * from "./wrkf/effect.js";
export type * from "./wrkf/event.js";
export type * from "./wrkf/evidence.js";
export type * from "./wrkf/instance.js";
export type * from "./wrkf/ledger.js";
export type * from "./wrkf/obligation.js";
export type * from "./wrkf/role.js";
export type * from "./wrkf/run.js";
export type * from "./wrkf/template.js";
export type * from "./wrkf/transition.js";
export type * from "./wrkq/workstream.js";
