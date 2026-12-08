package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createAdminTable(ctx context.Context) error {
	return schema.Create(ctx, "admin", func(table *schema.Blueprint) {
		table.ID()
		table.String("email").Unique()
		table.String("password_hash")
		table.RememberToken()
		table.Text("totp_secret").Nullable()
		table.Boolean("totp_enabled").Default(false)
		table.BigInteger("last_totp_step").Default(0)
		table.Timestamps()
	})
}
