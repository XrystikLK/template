package trip

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/XrystikLK/template/internal/infra/postgres/transaction"
)

func (r *Repository) HasProcessedCommand(ctx context.Context, commandID uuid.UUID) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	executor := transaction.GetExecutor(ctx, r.pool)
	var exists bool
	err := executor.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM processed_commands WHERE command_id = $1)`, commandID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("failed to check processed command: %w", err)
	}
	return exists, nil
}

func (r *Repository) InsertProcessedCommand(ctx context.Context, commandID, tripID uuid.UUID) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	executor := transaction.GetExecutor(ctx, r.pool)
	tag, err := executor.Exec(
		ctx,
		`INSERT INTO processed_commands (command_id, trip_id) VALUES ($1, $2) ON CONFLICT (command_id) DO NOTHING`,
		commandID,
		tripID,
	)
	if err != nil {
		return false, fmt.Errorf("failed to insert processed command: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}
