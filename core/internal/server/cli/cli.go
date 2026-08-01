// Package cli wires the res-remote binary's init/client/serve subcommands.
package cli

import "github.com/spf13/cobra"

// Execute runs the res-remote root command.
func Execute() error {
	root := &cobra.Command{
		Use:   "res-remote",
		Short: "res-remote VPS server",
		RunE:  serve,
	}

	root.AddCommand(
		&cobra.Command{
			Use:   "init",
			Short: "Generate the private CA, issue the server cert, and write config",
			RunE:  initServer,
		},
		&cobra.Command{
			Use:   "client <name>",
			Short: "Generate a cert bundle for a named device",
			Args:  cobra.ExactArgs(1),
			RunE:  client,
		},
		&cobra.Command{
			Use:   "serve",
			Short: "Run the QUIC listener, session registry, tmux bridge, and git endpoints",
			RunE:  serve,
		},
	)

	return root.Execute()
}

func initServer(cmd *cobra.Command, args []string) error {
	return nil
}

func client(cmd *cobra.Command, args []string) error {
	return nil
}

func serve(cmd *cobra.Command, args []string) error {
	return nil
}
