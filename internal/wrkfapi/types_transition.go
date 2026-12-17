package wrkfapi

// TransitionApplyParams never runs hooks. Call wrkf.check.run first and pass its
// run ids in checkIds. A verdict is refused if the task, evidence or obligations
// changed since.
type TransitionApplyParams struct {
	TaskSelector   string   `json:"task"`
	InstanceID     string   `json:"instanceId,omitempty"`
	Transition     string   `json:"transition"`
	Role           string   `json:"role,omitempty"`
	PrincipalRef   string   `json:"principal_ref,omitempty"`
	ExpectRevision *int64   `json:"expectRevision,omitempty"`
	IdempotencyKey string   `json:"idempotencyKey,omitempty"`
	CheckIDs       []string `json:"checkIds,omitempty"`
	RunChecks      bool     `json:"runChecks,omitempty"`
	DryRun         bool     `json:"dryRun,omitempty"`
}

type codedError interface {
	Code() string
}
