package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createMegaAccountsTable(ctx context.Context) error {
	return schema.Create(ctx, "mega_accounts", func(table *schema.Blueprint) {
		table.String("id").Primary()
		table.String("email")
		table.String("label")
		table.Text("session")
		table.Timestamps()
	})
}
