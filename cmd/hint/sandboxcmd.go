package main

import (
	"fmt"

	"github.com/mrYush/hint/internal/sandbox"
	"github.com/spf13/cobra"
)

func newSandboxCommand(env environment) *cobra.Command {
	var connect string
	group := &cobra.Command{Use: "sandbox", Short: "Inspect shell isolation"}
	status := &cobra.Command{Use: "status", Short: "Show native shell and Docker backend availability", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if connect == "" {
			fmt.Fprintln(cmd.OutOrStdout(), sandbox.Status())
			return nil
		}
		client, _, err := dialCore(cmd.Context(), options{env: env, connect: connect})
		if err != nil {
			return err
		}
		defer func() { _ = client.Close() }()
		if !client.HasShellPolicy() {
			return fmt.Errorf("connected core predates shell isolation")
		}
		result, err := client.CoreSandbox(cmd.Context())
		if err == nil {
			fmt.Fprintln(cmd.OutOrStdout(), result.Text)
		}
		return err
	}}
	status.Flags().StringVar(&connect, "connect", "", "Read status from a running core (auto or an explicit address)")
	status.Flags().Lookup("connect").NoOptDefVal = connectAuto
	group.AddCommand(status)
	return group
}
