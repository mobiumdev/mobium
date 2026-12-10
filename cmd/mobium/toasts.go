package main

import (
	"time"

	"github.com/spf13/cobra"
)

func newToastsCmd() *cobra.Command {
	var text, app string
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "toasts",
		Short: "Read Android's system toasts, or wait for one",
		Long: "A system toast is drawn in a window the screen's tree does not hold, so\n" +
			"`mobium text`, `find` and `wait` cannot see it. A toast or snackbar the\n" +
			"app draws itself is ordinary text, and those read it.\n\n" +
			"With no flags, lists the toasts up now: the one on screen first, then\n" +
			"any queued behind it. A toast is gone in 2 to 3.5 seconds, so --text\n" +
			"waits for a toast holding that text: run it straight after the action\n" +
			"that raises one.\n\n" +
			"--app reads only that app's toasts. A real Android phone's toasts are\n" +
			"its owner's, so there --app is required. iOS has no system toasts.",
		Example: `  mobium toasts
  mobium tap testid=save && mobium toasts --text "Saved"
  mobium toasts --app com.example.shop --text "Added to cart" --timeout 10s`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			call := map[string]interface{}{}
			if text != "" {
				call["text"] = text
			}
			if app != "" {
				call["app"] = app
			}
			if cmd.Flags().Changed("timeout") {
				call["timeout_ms"] = int(timeout / time.Millisecond)
			}
			return runTool("app_toasts", call)
		},
	}
	cmd.Flags().StringVar(&text, "text", "", "Wait for a toast whose text contains this")
	cmd.Flags().StringVar(&app, "app", "", "Read only this app's toasts (required on a real Android phone)")
	cmd.Flags().DurationVar(&timeout, "timeout", 5*time.Second, "With --text, how long to wait before failing")
	return cmd
}
