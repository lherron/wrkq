package workrpc

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/lherron/wrkq/internal/wrkfapi"
)

const (
	codeParseError     = -32700
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternal       = -32603

	CodeWRKQNotFound          = "WRKQ_NOT_FOUND"
	CodeWRKQValidation        = "WRKQ_VALIDATION"
	CodeWRKQConflict          = "WRKQ_CONFLICT"
	CodeWRKQForbidden         = "WRKQ_FORBIDDEN"
	CodeWRKQPermissionDenied  = "WRKQ_PERMISSION_DENIED"
	CodeWRKQMigrationRequired = "WRKQ_DB_MIGRATION_REQUIRED"
	CodeWRKQDBBusy            = "WRKQ_DB_BUSY"
	CodeWRKQAlreadyClaimed    = "WRKQ_ALREADY_CLAIMED"
	CodeWRKQWrongState        = "WRKQ_WRONG_STATE"
	CodeWRKQClaimSuperseded   = "WRKQ_CLAIM_SUPERSEDED"
	CodeWRKQNodeIdentity      = "WRKQ_NODE_IDENTITY_REQUIRED"
	CodeWRKQCursorInvalid     = "WRKQ_CURSOR_INVALID"
	CodeWRKQAlreadyPresented  = "WRKQ_ALREADY_PRESENTED"
	CodeWorkRPCInternal       = "WORKRPC_INTERNAL"
	// CodeWorkRPCTimeout is the typed, retryable answer to a bounded read that
	// outlived its server-side deadline (T-09997). Like WRKQ_DB_BUSY it is an
	// infrastructure signal, so it stays out of ErrorCodeCatalog and the
	// protocol schema hash; clients surface it through the generic domain code.
	CodeWorkRPCTimeout = "WORKRPC_TIMEOUT"
)

// domainRPCCode gives each domain code its JSON-RPC number and meaning. Callers
// branch on data.code and data.retryable, never on the message. A code missing
// here, such as WRKF_EFFECT_DELIVERY_FAILED, is sent with -32603. Lines that
// say retryable carry data.retryable true, and the others carry false.
var domainRPCCode = map[string]int{
	"WRKQ_EXT_INVALID":                codeInvalidParams, // bad extension subject, ns, kind, id, body or params
	"WRKQ_EXT_QUOTA":                  codeInvalidParams, // the task or room already holds its maximum of extension records
	"WRKQ_META_KEY_RESERVED":          codeInvalidParams, // task meta accepts only wrkq's own keys; use wrkq.ext.put
	"WRKQ_COVERS_REQUIRES_WORKSTREAM": codeInvalidParams, // only a workstream can have covers
	"WRKQ_WORKSTREAM_NOT_CLAIMABLE":   codeInvalidParams, // a workstream cannot be claimed
	"WRKQ_WORKSTREAM_KIND_FIXED":      codeInvalidParams, // a task cannot change to or from kind workstream

	CodeWRKQNotFound:                 -32004, // the named resource does not exist
	CodeWRKQValidation:               -32602, // malformed params or an invalid mutation
	CodeWRKQConflict:                 -32021, // retryable: stale etag, unique-name clash, or an idempotency key reused with a different request
	CodeWRKQForbidden:                -32031, // the caller does not own the resource
	CodeWRKQPermissionDenied:         -32022, // reserved; nothing returns it today
	CodeWRKQMigrationRequired:        -32023, // reserved; nothing returns it today
	CodeWRKQDBBusy:                   -32024, // retryable: SQLite write contention outlasted busy_timeout
	CodeWRKQAlreadyClaimed:           -32027, // another holder has the claim; data names it
	CodeWRKQWrongState:               -32028, // the resource's state does not allow the operation
	CodeWRKQClaimSuperseded:          -32029, // the supplied claim credentials are stale; data names the holder
	CodeWRKQNodeIdentity:             -32030, // the request carried no per-node token
	CodeWRKQCursorInvalid:            -32032, // the ledger was replaced; drop the cursor and start again
	CodeWRKQAlreadyPresented:         -32033, // the envelope was already presented
	CodeWorkRPCTimeout:               -32034, // retryable: see CodeWorkRPCTimeout; data.reason is read_deadline or abandoned_reads_saturated
	wrkfapi.CodeNotFound:             -32004, // the template, instance, run, evidence or effect does not exist
	wrkfapi.CodeValidation:           -32602, // malformed params, an invalid template or an unsupported protocolVersion
	wrkfapi.CodeStaleRevision:        -32009, // retryable: expectRevision does not match the instance
	wrkfapi.CodeTransitionBlocked:    -32011, // data.blocksOn lists what stops the transition
	wrkfapi.CodeRoleDenied:           -32012, // the role or its binding does not allow the transition
	wrkfapi.CodeIdempotencyMismatch:  -32013, // the key was used with a different request
	wrkfapi.CodeLeaseConflict:        -32014, // retryable: wrong or expired lease token, or an unacknowledged predecessor run (data.predecessor)
	wrkfapi.CodeEffectNotDeliverable: -32015, // the effect's status does not allow delivery
	wrkfapi.CodeHookFailed:           -32016, // a hook or check failed to run; read data.retryable
	wrkfapi.CodeKindRoleDenied:       -32018, // the role may not produce this evidence kind
	wrkfapi.CodeLinkageUnresolved:    -32019, // a linkage field in the evidence names no evidence on the instance
	wrkfapi.CodeLinkageStale:         -32020, // a linkage field names evidence that has been superseded
	wrkfapi.CodeSuspensionNotFound:   -32025, // no active suspension has this id, or it is already resolved
	wrkfapi.CodeSuspended:            -32026, // the instance is suspended; data.suspension has the record
	wrkfapi.CodeInternal:             -32603,
	CodeWorkRPCInternal:              -32603,
}

type DomainError struct {
	code      string
	message   string
	retryable bool
	data      any
}

func NewValidationError(message string, data any) *DomainError {
	return NewDomainError(CodeWRKQValidation, message, false, data)
}

func NewDomainError(code, message string, retryable bool, data any) *DomainError {
	if code == "" {
		code = CodeWorkRPCInternal
	}
	if message == "" {
		message = "request failed"
	}
	return &DomainError{code: code, message: message, retryable: retryable, data: data}
}

func (e *DomainError) Error() string {
	if e == nil {
		return ""
	}
	return e.message
}

func (e *DomainError) Code() string {
	if e == nil {
		return CodeWorkRPCInternal
	}
	return e.code
}

func (e *DomainError) Retryable() bool {
	if e == nil {
		return false
	}
	return e.retryable
}

func (e *DomainError) Data() any {
	if e == nil {
		return nil
	}
	return e.data
}

type errorData interface {
	Data() any
}

func MapError(err error) *RPCError {
	if err == nil {
		return nil
	}
	// SQLite write contention that outlasted busy_timeout always maps to the
	// typed, retryable WRKQ_DB_BUSY — never a generic internal error — no
	// matter which layer wrapped it (T-05066). This
	// is checked first because a busy error is always an infrastructure
	// contention signal, never a semantic conflict/validation failure.
	if isSQLiteBusy(err) {
		return domainError(CodeWRKQDBBusy, "database is busy due to write contention; retry", true, map[string]any{"reason": "sqlite_busy"})
	}
	var validation *ValidationError
	if errors.As(err, &validation) {
		code := validation.Code
		if code == "" {
			code = CodeWRKQValidation
		}
		return domainError(code, validation.Error(), false, validation.Data)
	}
	var workErr *DomainError
	if errors.As(err, &workErr) {
		return domainError(workErr.Code(), workErr.Error(), workErr.Retryable(), workErr.Data())
	}
	var apiErr wrkfapi.Error
	if !errors.As(err, &apiErr) {
		return domainError(CodeWorkRPCInternal, "internal error", false, nil)
	}
	msg := apiErr.Error()
	if apiErr.Code() == wrkfapi.CodeInternal {
		msg = "internal error"
	}
	var data any
	var carrier errorData
	if errors.As(err, &carrier) {
		data = carrier.Data()
	}
	return domainError(apiErr.Code(), msg, apiErr.Retryable(), data)
}

func domainError(code, message string, retryable bool, data any) *RPCError {
	if message == "" {
		message = "request failed"
	}
	payload := dataMap(data)
	payload["code"] = code
	payload["retryable"] = retryable
	raw, _ := json.Marshal(payload)
	rpcCode, ok := domainRPCCode[code]
	if !ok {
		rpcCode = codeInternal
	}
	return &RPCError{Code: rpcCode, Message: message, Data: raw}
}

func dataMap(data any) map[string]any {
	out := map[string]any{}
	if data == nil {
		return out
	}
	b, err := json.Marshal(data)
	if err != nil {
		return out
	}
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.UseNumber()
	_ = decoder.Decode(&out)
	return out
}

func protocolError(code int, message string, data any) *RPCError {
	if message == "" {
		message = "JSON-RPC protocol error"
	}
	var raw json.RawMessage
	if data != nil {
		raw, _ = json.Marshal(data)
	}
	return &RPCError{Code: code, Message: message, Data: raw}
}
