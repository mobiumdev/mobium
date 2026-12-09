package main

import "github.com/spf13/cobra"

func newTextCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "text [target]",
		Short: "Read the text on screen, or of one element",
		Example: `  mobium text                  # everything readable on screen
  mobium text @e2              # the text of one mapped element
  mobium text testid=title     # the text of a matched element`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			toolArgs := map[string]interface{}{}
			if len(args) == 1 {
				toolArgs["target"] = args[0]
			}
			return runTool("app_text", toolArgs)
		},
	}
}

func newSourceCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "source",
		Short: "Print the raw hierarchy, as the device-side server sent it",
		Long: "The page source: the platform's own XML on a native screen,\n" +
			"the page's current markup in a WebView context. `map` is what to act on; this is\n" +
			"for when map leaves out the thing you need to see.\n\n" +
			"Password fields have their contents hidden, keeping the length. Geometry is in\n" +
			"the platform's units — pixels on Android, points on iOS, where map, taps and\n" +
			"screenshots are in pixels. --json says which, and the scale between them.\n\n" +
			"A source over 256KB is refused rather than cut; -o saves it whole.",
		Example: `  mobium source > screen.xml
  mobium source -o page.html
  mobium source --json | jq -r .units`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			a := map[string]interface{}{}
			if output != "" {
				a["path"] = output
			}
			return runTool("app_source", a)
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "Save the source to this file, whatever its size")
	return cmd
}
