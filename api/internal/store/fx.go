package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// GetFXRate returns the most recent stored rate for a currency pair. Rates are
// exact rationals, so no floating point is ever involved in a conversion.
func (b base) GetFXRate(ctx context.Context, base, quote string) (*FXRate, error) {
	var r FXRate
	err := b.q.QueryRow(ctx,
		`SELECT base, quote, rate_num, rate_den, source, effective_at
		   FROM fx_rates
		  WHERE base = $1 AND quote = $2
		  ORDER BY effective_at DESC, id DESC
		  LIMIT 1`, base, quote).
		Scan(&r.Base, &r.Quote, &r.RateNum, &r.RateDen, &r.Source, &r.EffectiveAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &r, nil
}
