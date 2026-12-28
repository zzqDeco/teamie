package pg

import (
	"context"
	_ "embed"
	"errors"
	"fmt"

	"teamie/pkg/postgres"
)

const RuntimeSchemaVersion = 17
const RuntimeWriterSchemaSetting = "teamie.runtime_writer_schema"

var ErrUnsupportedRuntimeSchema = errors.New("unsupported runtime schema")

var (
	//go:embed migrations/001_runtime.sql
	SchemaSQL string
	//go:embed migrations/002_native_v3.sql
	SchemaV2SQL string
	//go:embed migrations/003_context_budget.sql
	SchemaV3SQL string
	//go:embed migrations/003a_context_archive.sql
	ContextArchiveSchemaSQL string
	//go:embed migrations/003b_context_recovery.sql
	ContextRecoverySchemaSQL string
	//go:embed migrations/004_output_budget.sql
	SchemaV4SQL string
	//go:embed migrations/005_current_input.sql
	SchemaV5SQL string
	//go:embed migrations/006_history_coalescing.sql
	SchemaV6SQL string
	//go:embed migrations/007_notification_coalescing.sql
	SchemaV7SQL string
	//go:embed migrations/008_long_context.sql
	SchemaV8SQL string
	//go:embed migrations/009_calibrated_budget.sql
	SchemaV9SQL string
	//go:embed migrations/010_event_driven_budget.sql
	SchemaV10SQL string
	//go:embed migrations/011_web_budget.sql
	SchemaV11SQL string
	//go:embed migrations/012_schedule.sql
	SchemaV12SQL string
	//go:embed migrations/013_direct_messages.sql
	SchemaV13SQL string
	//go:embed migrations/014_conversational_style.sql
	SchemaV14SQL string
	//go:embed migrations/015_human_presence_v2.sql
	SchemaV15SQL string
	//go:embed migrations/016_human_presence_v3.sql
	SchemaV16SQL string
	//go:embed migrations/017_vision_inputs.sql
	SchemaV17SQL string
)

type runtimeMigration struct {
	Version int
	SQL     string
}

func runtimeMigrations() []runtimeMigration {
	return []runtimeMigration{
		{Version: 1, SQL: SchemaSQL},
		{Version: 2, SQL: SchemaV2SQL},
		{Version: 3, SQL: SchemaV3SQL + "\n" + ContextArchiveSchemaSQL + "\n" + ContextRecoverySchemaSQL},
		{Version: 4, SQL: SchemaV4SQL},
		{Version: 5, SQL: SchemaV5SQL},
		{Version: 6, SQL: SchemaV6SQL},
		{Version: 7, SQL: SchemaV7SQL},
		{Version: 8, SQL: SchemaV8SQL},
		{Version: 9, SQL: SchemaV9SQL},
		{Version: 10, SQL: SchemaV10SQL},
		{Version: 11, SQL: SchemaV11SQL},
		{Version: 12, SQL: SchemaV12SQL},
		{Version: 13, SQL: SchemaV13SQL},
		{Version: 14, SQL: SchemaV14SQL},
		{Version: 15, SQL: SchemaV15SQL},
		{Version: 16, SQL: SchemaV16SQL},
		{Version: 17, SQL: SchemaV17SQL},
	}
}

func inspectRuntimeSchema(ctx context.Context, q postgres.Querier) (int, error) {
	var exists bool
	if err := q.QueryRow(ctx, `SELECT to_regclass('agent_runtime_schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		return 0, err
	}
	if !exists {
		return 0, nil
	}
	rows, err := q.Query(ctx, `SELECT version FROM agent_runtime_schema_migrations ORDER BY version`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	want := 1
	for rows.Next() {
		var version int
		if err = rows.Scan(&version); err != nil {
			return 0, err
		}
		if version != want || version > RuntimeSchemaVersion {
			return 0, fmt.Errorf("%w: found version %d, expected %d through %d", ErrUnsupportedRuntimeSchema, version, want, RuntimeSchemaVersion)
		}
		want++
	}
	if err = rows.Err(); err != nil {
		return 0, err
	}
	if want == 1 {
		return 0, fmt.Errorf("%w: existing ledger is empty", ErrUnsupportedRuntimeSchema)
	}
	return want - 1, nil
}

// ValidateRuntimeSchema validates the schema ledger before any DDL, including
// replacement of the writer guard. The ledger is written atomically by Open, so
// an existing empty or gapped ledger is an incomplete schema rather than a fresh
// database to silently repair.
func ValidateRuntimeSchema(ctx context.Context, q postgres.Querier) error {
	_, err := inspectRuntimeSchema(ctx, q)
	return err
}

// OpenRepository opens the Agent Runtime PostgreSQL pool, validates the schema
// ledger before any DDL, and applies only pending forward migrations under
// advisory lock 704205.
func OpenRepository(ctx context.Context, url string) (*Repository, error) {
	pool, err := OpenPool(ctx, url, RuntimeWriterSchemaSetting, RuntimeSchemaVersion)
	if err != nil {
		return nil, err
	}
	repo := NewFromPool(pool)
	err = repo.db.WithinTx(ctx, func(txCtx context.Context) error {
		if err := repo.db.AdvisoryXactLock(txCtx, 704205); err != nil {
			return err
		}
		conn := repo.db.Conn(txCtx)
		head, err := inspectRuntimeSchema(txCtx, conn)
		if err != nil {
			return err
		}
		if head == RuntimeSchemaVersion {
			return nil
		}
		for _, m := range runtimeMigrations() {
			if m.Version <= head {
				continue
			}
			if _, err := conn.Exec(txCtx, m.SQL); err != nil {
				return fmt.Errorf("agent-runtime schema migration %d: %w", m.Version, err)
			}
			if _, err := conn.Exec(txCtx, `INSERT INTO agent_runtime_schema_migrations(version) VALUES($1) ON CONFLICT DO NOTHING`, m.Version); err != nil {
				return fmt.Errorf("record agent-runtime schema migration %d: %w", m.Version, err)
			}
		}
		return nil
	})
	if err != nil {
		repo.Close()
		return nil, err
	}
	return repo, nil
}
