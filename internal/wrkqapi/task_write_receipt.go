//go:build wrkq_local

package wrkqapi

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/lherron/wrkq/internal/store"
)

// taskWriteWithReceipt serializes replay, mutation and receipt persistence.
func taskWriteWithReceipt[T any](a *API, namespace, key, hash string, legacyReplay func(*sql.Tx) (*T, error), mutate func(*sql.Tx, *store.TaskWriter) (*T, error)) (*T, error) {
	var result *T
	err := a.store.Tasks.WithTaskTransaction("rpc", func(tx *sql.Tx, writer *store.TaskWriter) error {
		if key != "" {
			raw, found, err := idempotentReplayOn(tx, namespace, key, hash)
			if err != nil {
				var conflict Error
				if legacyReplay != nil && errors.As(err, &conflict) && conflict.Code() == CodeConflict {
					result, err = legacyReplay(tx)
				}
				return err
			}
			if found {
				result = new(T)
				if err := json.Unmarshal(raw, result); err != nil {
					return NewInternalError(err)
				}
				return nil
			}
		}
		var err error
		result, err = mutate(tx, writer)
		if err != nil {
			return err
		}
		if key != "" {
			return idempotentStoreOn(tx, namespace, key, hash, result)
		}
		return nil
	})
	if err != nil {
		return nil, mapStoreError(err, "")
	}
	return result, nil
}
