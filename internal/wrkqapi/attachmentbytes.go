//go:build wrkq_local

package wrkqapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lherron/wrkq/internal/attach"
)

const nsAttachmentAddBytes = "wrkq.attachment.addBytes"

// AttachmentGetBytes returns one chunk of an attachment's stored content as
// base64 protocol data, plus the whole-file metadata (size + checksum) the client
// needs to verify integrity. The bytes cross the RPC boundary as DATA — the
// server-local file path is never exposed. Callers stream by looping with an
// increasing offset until eof is true.
//
// A missing attachment row → WRKQ_NOT_FOUND. A missing file on disk (row present,
// bytes gone) → WRKQ_NOT_FOUND with kind "attachment file" so the client can
// reproduce legacy's "failed to copy attachment" failure as a clean error.
func (a *API) AttachmentGetBytes(ctx context.Context, p AttachmentGetBytesParams) (*WrkqAttachmentBytes, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" {
		return nil, NewValidationError("attachment id is required", map[string]any{"field": "id"})
	}
	if strings.TrimSpace(a.attachDir) == "" {
		return nil, NewValidationError(
			"attachment storage is not configured (set WRKQ_ATTACH_DIR)",
			map[string]any{"field": "attachDir"},
		)
	}
	if p.Offset < 0 {
		return nil, NewValidationError("offset must not be negative", map[string]any{"field": "offset"})
	}

	var (
		attachUUID, attachID, taskUUID, filename, relativePath string
		mimeType                                               string
	)
	row := a.db.QueryRow(
		"SELECT uuid, id, task_uuid, filename, relative_path, COALESCE(mime_type,'') FROM attachments WHERE id = ? OR uuid = ? LIMIT 1",
		p.ID, p.ID,
	)
	if scanErr := row.Scan(&attachUUID, &attachID, &taskUUID, &filename, &relativePath, &mimeType); scanErr != nil {
		if scanErr == sql.ErrNoRows {
			return nil, NewNotFoundError(p.ID, "attachment")
		}
		return nil, NewInternalError(scanErr)
	}

	absPath := attach.AbsolutePath(a.attachDir, relativePath)
	f, oerr := os.Open(absPath)
	if oerr != nil {
		if os.IsNotExist(oerr) {
			return nil, NewNotFoundError(p.ID, "attachment file")
		}
		return nil, NewInternalError(oerr)
	}
	defer func() { _ = f.Close() }()

	hasher := sha256.New()
	size, cerr := io.Copy(hasher, f)
	if cerr != nil {
		return nil, NewInternalError(cerr)
	}
	checksum := hex.EncodeToString(hasher.Sum(nil))

	limit := p.Limit
	if limit <= 0 || limit > AttachmentByteChunkBytes {
		limit = AttachmentByteChunkBytes
	}

	out := &WrkqAttachmentBytes{
		UUID:      attachUUID,
		ID:        attachID,
		TaskUUID:  taskUUID,
		Filename:  filename,
		MimeType:  mimeType,
		SizeBytes: size,
		Checksum:  checksum,
		Offset:    p.Offset,
		Content:   "",
		EOF:       true,
	}
	if p.Offset >= size {

		return out, nil
	}

	if _, serr := f.Seek(p.Offset, io.SeekStart); serr != nil {
		return nil, NewInternalError(serr)
	}
	buf := make([]byte, limit)
	n, rerr := io.ReadFull(f, buf)
	if rerr != nil && rerr != io.ErrUnexpectedEOF && rerr != io.EOF {
		return nil, NewInternalError(rerr)
	}
	out.Content = base64.StdEncoding.EncodeToString(buf[:n])
	out.EOF = p.Offset+int64(n) >= size
	return out, nil
}

// AttachmentAddBytes accepts one chunk of a stdin/byte attachment upload. The
// FIRST call (UploadID == "") resolves the task, enforces the duplicate-filename
// rule, and opens a temp staging file; the server returns an uploadId. Subsequent
// calls echo the uploadId and append in monotonic seq order. The final chunk
// (Final == true) validates the accumulated size, atomically renames the temp
// file into the attach dir, inserts the metadata row + event, and returns the
// committed WrkqAttachment. On any rejection the temp file is cleaned up.
func (a *API) AttachmentAddBytes(ctx context.Context, p AttachmentAddBytesParams) (*WrkqAttachmentAddBytesResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(a.attachDir) == "" {
		return nil, NewValidationError(
			"attachment storage is not configured (set WRKQ_ATTACH_DIR)",
			map[string]any{"field": "attachDir"},
		)
	}

	if strings.TrimSpace(p.UploadID) == "" {
		return a.attachmentAddBytesBegin(ctx, p)
	}
	return a.attachmentAddBytesContinue(ctx, p)
}

// attachmentAddBytesBegin handles the first chunk: validation, staging, and (when
// the first chunk is also final) immediate finalize.
func (a *API) attachmentAddBytesBegin(ctx context.Context, p AttachmentAddBytesParams) (*WrkqAttachmentAddBytesResult, error) {
	if p.Seq != 0 {
		return nil, NewValidationError("first upload chunk must have seq 0", map[string]any{"field": "seq"})
	}

	taskUUID, err := a.resolveTaskUUID(p.Task)
	if err != nil {
		return nil, err
	}

	filename := strings.TrimSpace(p.Filename)
	if filename == "" {
		return nil, NewValidationError("--name is required when reading from stdin", map[string]any{"field": "filename"})
	}
	if verr := attach.ValidateFilename(filename); verr != nil {
		return nil, NewValidationError(verr.Error(), map[string]any{"field": "filename"})
	}
	// Check the caller before any byte is stored.
	attr, aerr := a.attributionFor(ctx, p.Actor)
	if aerr != nil {
		return nil, aerr
	}

	// The key identifies the begin metadata. Check the entire byte stream
	// at finalization, including retries that use different chunk boundaries.
	var replay *WrkqAttachment
	var requestHash string
	if p.IdempotencyKey != "" {
		hp := p
		hp.IdempotencyKey = ""
		hp.UploadID = ""
		hp.Content = ""
		hp.Seq = 0
		hp.Final = false
		requestHash = canonicalRequestHash(hp)
		if raw, ok, rerr := a.idempotentReplay(nsAttachmentAddBytes, p.IdempotencyKey, requestHash); rerr != nil {
			return nil, rerr
		} else if ok {
			var dto WrkqAttachment
			if uerr := json.Unmarshal(raw, &dto); uerr != nil {
				return nil, NewInternalError(uerr)
			}
			replay = &dto
		}
	}

	// Duplicate filename for a task → conflict. Legacy `attach put -` (runAttachPut)
	// formats this with the FRIENDLY task ID, so reproduce that wording exactly:
	// `attachment with filename "<f>" already exists for task <T-id>`.
	var existing int
	if scanErr := a.db.QueryRow(
		"SELECT COUNT(*) FROM attachments WHERE task_uuid = ? AND filename = ?",
		taskUUID, filename,
	).Scan(&existing); scanErr != nil {
		return nil, NewInternalError(scanErr)
	}
	if existing > 0 && replay == nil {
		var taskID string
		_ = a.db.QueryRow("SELECT id FROM tasks WHERE uuid = ?", taskUUID).Scan(&taskID)
		return nil, NewConflictError(
			fmt.Sprintf("attachment with filename %q already exists for task %s", filename, taskID),
			map[string]any{"filename": filename},
		)
	}

	mimeType := strings.TrimSpace(p.MimeType)
	if mimeType == "" {
		mimeType = attach.DetectMimeType(filename)
	}

	up := &attachmentUpload{
		replay:      replay,
		taskUUID:    taskUUID,
		filename:    filename,
		mimeType:    mimeType,
		attr:        attr,
		idemKey:     p.IdempotencyKey,
		idemReqHash: requestHash,

		nextSeq:  0,
		maxBytes: int64(a.attachMaxMB) * 1024 * 1024,
	}

	if replay != nil {
		up.replayHash = sha256.New()
	} else {
		if eerr := attach.EnsureTaskDir(a.attachDir, taskUUID); eerr != nil {
			return nil, NewInternalError(eerr)
		}

		tmpFile, terr := os.CreateTemp(attach.TaskDir(a.attachDir, taskUUID), ".upload-*")
		if terr != nil {
			return nil, NewInternalError(terr)
		}

		up.file, up.tmpPath = tmpFile, tmpFile.Name()
	}
	uploadID := uuid.NewString()
	up.touched = time.Now()
	// Hold mu until the session is registered, so an early expiry finds it.
	up.mu.Lock()
	up.expiry = time.AfterFunc(attachmentUploadIdle, func() { a.expireUpload(uploadID, up) })
	a.uploadsMu.Lock()
	a.uploads[uploadID] = up
	a.uploadsMu.Unlock()
	up.mu.Unlock()

	res, err := a.attachmentAddBytesWrite(ctx, uploadID, up, p)
	if err != nil {
		return nil, err
	}
	res.UploadID = uploadID
	if replay != nil && res.Committed {
		res.UploadID = "replayed"
	}
	return res, nil
}

// attachmentAddBytesContinue handles a non-first chunk.
func (a *API) attachmentAddBytesContinue(ctx context.Context, p AttachmentAddBytesParams) (*WrkqAttachmentAddBytesResult, error) {
	a.uploadsMu.Lock()
	up := a.uploads[p.UploadID]
	a.uploadsMu.Unlock()
	if up == nil {
		return nil, newUploadGoneError(p.UploadID)
	}
	res, err := a.attachmentAddBytesWrite(ctx, p.UploadID, up, p)
	if err != nil {
		return nil, err
	}
	res.UploadID = p.UploadID
	return res, nil
}

// attachmentAddBytesWrite appends one chunk, enforcing monotonic seq + the size
// limit, and finalizes when the chunk is marked final. On any error it discards
// the upload session and removes the temp file.
func (a *API) attachmentAddBytesWrite(ctx context.Context, uploadID string, up *attachmentUpload, p AttachmentAddBytesParams) (*WrkqAttachmentAddBytesResult, error) {
	up.mu.Lock()
	defer up.mu.Unlock()
	if up.closed {
		return nil, newUploadGoneError(uploadID)
	}
	defer func() { up.touched = time.Now() }()
	if p.Seq != up.nextSeq {
		a.discardUpload(uploadID, up)
		return nil, NewValidationError("upload chunk out of order", map[string]any{
			"field":    "seq",
			"expected": up.nextSeq,
			"actual":   p.Seq,
		})
	}

	if p.Content != "" {
		decoded, derr := base64.StdEncoding.DecodeString(p.Content)
		if derr != nil {
			a.discardUpload(uploadID, up)
			return nil, NewValidationError("invalid base64 chunk content", map[string]any{"field": "contentBase64"})
		}
		var dst io.Writer = up.file
		if up.replay != nil {
			dst = up.replayHash
		}
		if _, werr := dst.Write(decoded); werr != nil {
			a.discardUpload(uploadID, up)
			return nil, NewInternalError(werr)
		}
		up.received += int64(len(decoded))

		if verr := attach.ValidateSize(up.received, int64(a.attachMaxMB)); verr != nil {
			a.discardUpload(uploadID, up)
			return nil, NewValidationError(verr.Error(), map[string]any{"field": "content"})
		}
	}
	up.nextSeq++

	if !p.Final {
		return &WrkqAttachmentAddBytesResult{
			Seq:           p.Seq,
			BytesReceived: up.received,
			Committed:     false,
		}, nil
	}

	dto, err := a.finalizeUpload(ctx, uploadID, up)
	if err != nil {
		return nil, err
	}
	return &WrkqAttachmentAddBytesResult{
		Seq:           p.Seq,
		BytesReceived: up.received,
		Committed:     true,
		Attachment:    dto,
	}, nil
}

// finalizeUpload flushes the staging file, validates the total size, publishes it
// with its metadata row + event, and returns the committed DTO. The session + temp
// file are always removed.
func (a *API) finalizeUpload(ctx context.Context, uploadID string, up *attachmentUpload) (*WrkqAttachment, error) {
	a.closeUpload(uploadID, up)

	if prior := up.replay; prior != nil {

		stored, err := a.loadAttachment(prior.UUID)
		if err != nil {
			return nil, err
		}
		checksum, err := checksumFile(attach.AbsolutePath(a.attachDir, stored.RelativePath))
		if err != nil {
			return nil, NewInternalError(err)
		}
		if stored.SizeBytes != up.received || stored.Checksum != checksum || hex.EncodeToString(up.replayHash.Sum(nil)) != checksum {
			return nil, newError(CodeConflict, "upload key already used with different bytes", false, map[string]any{"idempotencyKey": up.idemKey, "attachmentId": prior.ID}, nil)
		}
		return prior, nil
	}

	cleanup := func() { _ = os.Remove(up.tmpPath) }

	if cerr := up.file.Close(); cerr != nil {
		cleanup()
		return nil, NewInternalError(cerr)
	}

	if verr := attach.ValidateSize(up.received, int64(a.attachMaxMB)); verr != nil {
		cleanup()
		return nil, NewValidationError(verr.Error(), map[string]any{"field": "content"})
	}

	// Re-check duplicate filename at finalize (a concurrent add may have raced).
	var existing int
	if scanErr := a.db.QueryRow(
		"SELECT COUNT(*) FROM attachments WHERE task_uuid = ? AND filename = ?",
		up.taskUUID, up.filename,
	).Scan(&existing); scanErr != nil {
		cleanup()
		return nil, NewInternalError(scanErr)
	}
	if existing > 0 {
		cleanup()
		return nil, NewConflictError("attachment with this filename already exists for the task", map[string]any{
			"filename": up.filename,
		})
	}

	checksum, herr := checksumFile(up.tmpPath)
	if herr != nil {
		cleanup()
		return nil, NewInternalError(herr)
	}

	attachUUID, err := a.createAttachment(stagedAttachment{
		taskUUID:   up.taskUUID,
		filename:   up.filename,
		stagedPath: up.tmpPath,
		mimeType:   up.mimeType,
		size:       up.received,
		checksum:   checksum,
	}, up.attr, up.taskUUID)
	if err != nil {
		cleanup()
		return nil, err
	}

	dto, lerr := a.loadAttachment(attachUUID)
	if lerr != nil {
		return nil, lerr
	}
	if up.idemKey != "" {
		if serr := a.idempotentStore(nsAttachmentAddBytes, up.idemKey, up.idemReqHash, dto); serr != nil {
			return nil, serr
		}
	}
	return dto, nil
}

// attachmentUploadIdle is how long an unfinished upload waits for its next piece.
var attachmentUploadIdle = 15 * time.Minute

func newUploadGoneError(uploadID string) error {
	return newError(CodeNotFound, fmt.Sprintf("upload %s is unknown or expired: an upload is dropped after %s without a new piece; start again from seq 0", uploadID, attachmentUploadIdle), false,
		map[string]any{"ref": uploadID, "kind": "upload"}, nil)
}

// expireUpload drops a session that has had no new piece for the idle limit. A
// piece that arrived while the timer was firing rearms it instead.
func (a *API) expireUpload(uploadID string, up *attachmentUpload) {
	up.mu.Lock()
	defer up.mu.Unlock()
	if up.closed {
		return
	}
	if left := attachmentUploadIdle - time.Since(up.touched); left > 0 {
		up.expiry.Reset(left)
		return
	}
	a.discardUpload(uploadID, up)
}

// closeUpload ends a session: no later piece or expiry touches it. The caller
// holds up.mu.
func (a *API) closeUpload(uploadID string, up *attachmentUpload) {
	up.closed = true
	up.expiry.Stop()
	a.uploadsMu.Lock()
	delete(a.uploads, uploadID)
	a.uploadsMu.Unlock()
}

// discardUpload tears down a failed or expired upload session and removes its
// temp file. The caller holds up.mu.
func (a *API) discardUpload(uploadID string, up *attachmentUpload) {
	a.closeUpload(uploadID, up)
	if up.file != nil {
		_ = up.file.Close()
	}
	if up.tmpPath != "" {
		_ = os.Remove(up.tmpPath)
	}
}

// checksumFile computes the sha256 of a file's contents as a hex string.
func checksumFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}
