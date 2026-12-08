package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createIntegrationFilesTable(ctx context.Context) error {
	return schema.Create(ctx, "integration_files", func(table *schema.Blueprint) {
		table.ID()
		table.String("client_id")
		table.String("external_id")
		table.String("account_id")
		table.String("node_id")
		table.Text("path").Default("")
		table.String("name")
		table.BigInteger("size").Default(0)
		table.String("mime_type")
		table.BigInteger("captured_at").Default(0)
		table.Timestamps()

		table.Unique("client_id", "external_id")
	})
}
