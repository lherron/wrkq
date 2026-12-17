package wrkqapi

import (
	"hash"
	"os"

	"github.com/lherron/wrkq/internal/attribution"
)

// attachmentUpload is the staged state for one chunked byte upload.
type attachmentUpload struct {
	replay      *WrkqAttachment
	replayHash  hash.Hash
	taskUUID    string
	filename    string
	mimeType    string
	attr        attribution.Attribution
	idemKey     string
	tmpPath     string
	file        *os.File
	nextSeq     int
	received    int64
	maxBytes    int64
	idemReqHash string
}
