package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
)

// InsertAudit appends an audit record. Audit rows never contain request bodies,
// only resource identifiers and field-level diffs, so logs stay free of PII.
func (b base) InsertAudit(ctx context.Context, e *AuditEntry) error {
	before, err := jsonOrNil(e.Before)
	if err != nil {
		return err
	}
	after, err := jsonOrNil(e.After)
	if err != nil {
		return err
	}
	_, err = b.q.Exec(ctx,
		`INSERT INTO audit_log (actor, action, resource, request_id, before, after)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		e.Actor, e.Action, e.Resource, e.RequestID, before, after)
	return err
}

func jsonOrNil(v any) ([]byte, error) {
	if v == nil {
		return nil, nil
	}
	return json.Marshal(v)
}

// GetAPIKeyByHash resolves a SHA-256 key hash to its key record. Only hashes are
// stored, so a database leak does not expose usable credentials.
func (b base) GetAPIKeyByHash(ctx context.Context, hash []byte) (*APIKey, error) {
	var k APIKey
	err := b.q.QueryRow(ctx,
		`SELECT id, name, scopes, rate_limit_per_minute, status FROM api_keys WHERE key_hash = $1`, hash).
		Scan(&k.ID, &k.Name, &k.Scopes, &k.RateLimitPerMinute, &k.Status)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &k, nil
}

// TouchAPIKey records last use for operational visibility.
func (b base) TouchAPIKey(ctx context.Context, id string) error {
	_, err := b.q.Exec(ctx, `UPDATE api_keys SET last_used_at = now() WHERE id = $1`, id)
	return err
}
