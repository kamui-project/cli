package cmd

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"
)

func parseBuildFlags(settings []string) (map[string]bool, error) {
	flags := make(map[string]bool, len(settings))
	for _, setting := range settings {
		key, value, ok := strings.Cut(setting, "=")
		if !ok || key == "" || (value != "true" && value != "false") {
			return nil, fmt.Errorf("expected a build setting in the form KEY=true or KEY=false")
		}
		if _, duplicate := flags[key]; duplicate {
			return nil, fmt.Errorf("specify each build setting only once")
		}
		flags[key] = value == "true"
	}
	return flags, nil
}

func newBuildEnvCommand(parent *AppsCommand) *cobra.Command {
	var settings []string
	cmd := &cobra.Command{
		Use:     "build-env APP_ID",
		Short:   "Show build-time access or change selected keys and redeploy",
		Example: "  kamui apps build-env APP_ID\n  kamui apps build-env APP_ID --set SITE_LANGUAGE=true --set COLOR=false",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			flags, err := parseBuildFlags(settings)
			if err != nil {
				return err
			}
			state, changed, err := parent.Root().Container().AppService().BuildEnv(cmd.Context(), args[0], flags)
			if err != nil {
				return err
			}
			if changed {
				fmt.Fprintln(cmd.ErrOrStderr(), "Deployment queued.")
			}
			if resolveOutputFormat(cmd) == "json" {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(state)
			}
			keys := make([]string, 0, len(state))
			for key := range state {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				fmt.Fprintf(cmd.OutOrStdout(), "%s=%t\n", key, state[key])
			}
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&settings, "set", nil, "Change build-time access for a registered key, KEY=true|false (repeatable)")
	return cmd
}
