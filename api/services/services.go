package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/pool"
	"app/transfer"
	"app/vault"
)

type Services struct {
	Vault     *vault.Vault
	Pool      *pool.Pool
	Transfers *transfer.Manager
}

func New(env *config.Env, app *laravel.App) Services {
	keeper := env.Value("MEGA_VAULT_KEY", (*vault.Vault)(nil), func(raw string) (*vault.Vault, error) {
		return vault.FromBase64(raw)
	})

	accounts := pool.New(pool.Config{Dialer: newDialer(), Store: pool.DBStore{}, Vault: keeper})

	transfers := transfer.NewManager()
	transfers.UseAccounts(accounts)
	accounts.OnTreeChange(transfers.PublishTree)

	return Services{
		Vault:     keeper,
		Pool:      accounts,
		Transfers: transfers,
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
