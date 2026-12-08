package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000002_create_jobs_table", Run: createJobsTable},
	{Name: "2026_12_07_000001_create_admin_table", Run: createAdminTable},
	{Name: "2026_12_07_000002_create_mega_accounts_table", Run: createMegaAccountsTable},
	{Name: "2026_12_07_000003_create_app_settings_table", Run: createAppSettingsTable},
	{Name: "2026_12_07_000004_create_transfer_jobs_table", Run: createTransferJobsTable},
	{Name: "2026_12_08_000001_create_integration_clients_table", Run: createIntegrationClientsTable},
	{Name: "2026_12_08_000002_create_integration_files_table", Run: createIntegrationFilesTable},
}
