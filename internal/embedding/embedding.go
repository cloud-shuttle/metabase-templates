// Package embedding sets the instance embedding secret from the environment.
// The secret is never written to a file.
package embedding

import (
	"context"
	"encoding/hex"
	"fmt"
	"time"
)

// API is the Metabase surface this package uses.
type API interface {
	Put(ctx context.Context, path string, body any, timeout time.Duration) (any, error)
}

// Apply stores the embedding secret and turns static embedding on.
// secret must be a 64-character hex string. The value is not returned or logged.
func Apply(ctx context.Context, api API, secret string) error {
	if secret == "" {
		return fmt.Errorf("set METABASE_EMBEDDING_SECRET")
	}
	if len(secret) != 64 {
		return fmt.Errorf("METABASE_EMBEDDING_SECRET must be 64 hex characters")
	}
	if _, err := hex.DecodeString(secret); err != nil {
		return fmt.Errorf("METABASE_EMBEDDING_SECRET must be hex")
	}
	if _, err := api.Put(ctx, "/setting/embedding-secret-key", secret, 0); err != nil {
		return fmt.Errorf("embedding secret: %w", err)
	}
	if _, err := api.Put(ctx, "/setting/enable-embedding", true, 0); err != nil {
		return fmt.Errorf("enable embedding: %w", err)
	}
	return nil
}
