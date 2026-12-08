package commands

import (
	"context"
	"flag"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"app/handlers/integrations"
)

type IntegrationCreate struct {
	root string
}

func (*IntegrationCreate) Name() string { return "integration:create" }
func (*IntegrationCreate) Description() string {
	return "Create an integration client and print its token once"
}

func (c *IntegrationCreate) Flags(flags *flag.FlagSet) {
	flags.StringVar(&c.root, "root", "", "Folder path inside MEGA where this client stores its files")
}

func (*IntegrationCreate) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "name", Description: "A label for the client, such as Photos", Required: true},
	}
}

func (c *IntegrationCreate) Run(ctx context.Context, out *console.Console) error {
	client, token, err := integrations.Issue(ctx, out.Args[0], c.root)
	if err != nil {
		return err
	}

	out.Linef("Client: %s (%s)", client.Name, client.ID)
	out.Linef("Root:   %s", client.RootPath)
	out.Linef("Token:  %s", token)
	out.Line("Store the token now, it cannot be shown again.")

	return nil
}
