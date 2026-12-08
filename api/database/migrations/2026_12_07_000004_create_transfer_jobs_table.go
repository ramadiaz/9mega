package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createTransferJobsTable(ctx context.Context) error {
	return schema.Create(ctx, "transfer_jobs", func(table *schema.Blueprint) {
		table.String("id").Primary()
		table.String("operation")
		table.String("title")
		table.String("status").Index()
		table.BigInteger("bytes_done").Default(0)
		table.BigInteger("bytes_total").Default(0)
		table.BigInteger("items_done").Default(0)
		table.BigInteger("items_total").Default(0)
		table.String("source_label").Nullable()
		table.String("target_label").Nullable()
		table.Text("message").Nullable()
		table.Timestamp("started_at")
		table.Timestamp("finished_at").Nullable()
	})
}
