package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// IdemReserve atomically claims an idempotency key.
//
// It returns true when the caller now owns the key and must perform the effect,
// or false when the key already exists, in which case the caller must read the
// stored result with IdemLock.
//
// The serialisation that makes concurrent duplicates safe comes from the unique
// index: a conflicting INSERT ... ON CONFLICT DO NOTHING blocks until the
// transaction that inserted the key commits or rolls back. So a second identical
// request waits for the first one's outcome instead of racing it, and if the
// first one rolled back the key disappears and the second one takes ownership.
func (b base) IdemReserve(ctx context.Context, key string, requestHash []byte, method, path string, expires time.Time) (bool, error) {
	// An expired key may legitimately be reused, so it is cleared first.
	if _, err := b.q.Exec(ctx,
		`DELETE FROM idempotency_keys WHERE key = $1 AND expires_at <= now()`, key); err != nil {
		return false, err
	}
	tag, err := b.q.Exec(ctx,
		`INSERT INTO idempotency_keys (key, request_hash, method, path, expires_at)
		 VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (key) DO NOTHING`, key, requestHash, method, path, expires)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// IdemLock reads and locks an existing idempotency record.
func (b base) IdemLock(ctx context.Context, key string) (*IdemRecord, error) {
	var r IdemRecord
	err := b.q.QueryRow(ctx,
		`SELECT key, request_hash, state, status_code, response_body, resource_id, expires_at
		   FROM idempotency_keys WHERE key = $1 FOR UPDATE`, key).
		Scan(&r.Key, &r.RequestHash, &r.State, &r.StatusCode, &r.ResponseBody, &r.ResourceID, &r.ExpiresAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &r, nil
}

// IdemComplete stores the response so later retries replay it verbatim.
func (b base) IdemComplete(ctx context.Context, key string, statusCode int, body []byte, resourceID string) error {
	var res *string
	if resourceID != "" {
		res = &resourceID
	}
	_, err := b.q.Exec(ctx,
		`UPDATE idempotency_keys
		    SET state = 'COMPLETED', status_code = $2, response_body = $3, resource_id = $4
		  WHERE key = $1`, key, statusCode, body, res)
	return err
}
