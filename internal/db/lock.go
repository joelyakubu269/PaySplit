package db

import (
	"context"
	"sort"

	"github.com/google/uuid"
)

// LockWallets acquires row-level locks on the given wallets in deterministic
// ascending ID order and holds them until the surrounding transaction commits or
// rolls back. This serializes concurrent postings against the same wallets.
func (q *Queries) LockWallets(ctx context.Context, ids []uuid.UUID) error {
	unique := make([]uuid.UUID, 0, len(ids))
	seen := make(map[uuid.UUID]struct{})
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	sort.Slice(unique, func(i, j int) bool { return unique[i].String() < unique[j].String() })
	for _, id := range unique {
		row := q.db.QueryRow(ctx, "SELECT id FROM wallets WHERE id = $1 FOR UPDATE", id)
		var got uuid.UUID
		if err := row.Scan(&got); err != nil {
			return err
		}
	}
	return nil
}
