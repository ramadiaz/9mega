package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createIntegrationClientsTable(ctx context.Context) error {
	return schema.Create(ctx, "integration_clients", func(table *schema.Blueprint) {
		table.String("id").Primary()
		table.String("name")
		table.String("token_hash").Unique()
		table.String("root_path").Default("")
		table.Timestamp("last_used_at").Nullable()
		table.Timestamp("revoked_at").Nullable()
		table.Timestamps()
	})
}
