package wrkqapi

// CommitWaitParams carries an ephemeral wake token, never a durable cursor.
type CommitWaitParams struct {
	Since     string `json:"since,omitempty"`
	TimeoutMs *int   `json:"timeoutMs,omitempty"`
}

// WrkqCommitWait is the wake result. A missing or stale token answers changed=true
// at once. A timeout, or a full waiter table (512), answers changed=false with the
// same token. Only commits made by this server process wake a waiter.
type WrkqCommitWait struct {
	Token   string `json:"token"`
	Changed bool   `json:"changed"`
}
