package main

import (
	"fmt"
	"os"
	"time"

	"github.com/mobiumdev/mobium/internal/agent"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/spf13/cobra"
)

func newMCPCmd() *cobra.Command {
	var readOnly bool
	var apps string
	var allowLinks, denyLinks []string
	var markDeviceText bool
	var maxCalls int
	var maxDuration time.Duration
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run as an MCP server on stdio",
		Long: "Serves the same tools the CLI uses, over the Model Context Protocol.\n\n" +
			"Register with an agent, for example:\n" +
			"  claude mcp add mobium -- mobium mcp\n\n" +
			"--read-only, --apps and --device limit what the agent can do, and only the\n" +
			"command line can lift them: a refused call is not_permitted. --max-calls and\n" +
			"--max-duration bound a run: past either, every call is refused. Under --device,\n" +
			"a call that names another device is refused. MOBIUM_READ_ONLY and\n" +
			"MOBIUM_APPS in the environment do the same as the first two, and they add up.",
		Example: `  mobium mcp
  mobium mcp --device emulator-5554
  mobium mcp --read-only
  mobium mcp --apps dev.mobium.shop
  mobium mcp --max-calls 200 --max-duration 30m`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// The MCP server runs in this process rather than proxying to the
			// daemon: an editor's client owns its own long-lived session, and
			// stdio is already the connection that keeps it alive.
			srv := agent.NewServer(version)
			if maxCalls < 0 || maxDuration < 0 {
				return mobiumerr.New(mobiumerr.InvalidArgument, "--max-calls and --max-duration are 0, for no limit, or more")
			}
			rules, err := agent.ParseLinkRules(allowLinks)
			if err != nil {
				return err
			}
			if err := agent.CheckPolicyEnv(); err != nil {
				return err
			}
			policy := agent.Policy{ReadOnly: readOnly, Apps: agent.SplitApps(apps), Device: deviceSerial,
				MaxCalls: maxCalls, MaxDuration: maxDuration, AllowLinks: rules, DenyLinks: denyLinks}
			if err := agent.PolicyFromEnv().Merge(policy).CheckLinkRules(); err != nil {
				return err
			}
			srv.SetPolicy(policy)
			// The environment sets the marking, which is on unless it says
			// 0; the flag, given, decides.
			if cmd.Flags().Changed("mark-device-text") {
				srv.SetMarkDeviceText(markDeviceText)
			}
			if deviceSerial != "" {
				srv.SetDefaultDevice(deviceSerial)
			}
			if backendName != "" {
				b, err := agent.ParseBackend(backendName)
				if err != nil {
					return err
				}
				srv.SetBackend(b)
			}
			// stdout carries the protocol, so progress goes to stderr.
			srv.SetProgress(func(msg string) {
				fmt.Fprintf(os.Stderr, "%s...\n", msg)
			})
			defer srv.Close()
			return srv.Run()
		},
	}
	cmd.Flags().BoolVar(&readOnly, "read-only", false, "Allow only calls that read: every call that acts is refused as not_permitted, and tools that only act are not listed")
	cmd.Flags().BoolVar(&markDeviceText, "mark-device-text", true, "Add device_text to answers that carry the app's own words, naming those fields as data rather than instructions; =false, or MOBIUM_MARK_DEVICE_TEXT=0, turns it off")
	cmd.Flags().IntVar(&maxCalls, "max-calls", 0, "The most tool calls the agent may make, each step of a batch counted; past it every call is refused (0, no limit)")
	cmd.Flags().DurationVar(&maxDuration, "max-duration", 0, "How long after it starts the agent may make calls, e.g. 30m; past it every call is refused (0, no limit)")
	cmd.Flags().StringArrayVar(&allowLinks, "allow-link", nil, "pattern=app: give links that match the pattern (* is any run of characters) to that app only; repeat for more. Under --apps the app must be allowed")
	cmd.Flags().StringArrayVar(&denyLinks, "deny-link", nil, "A link pattern app_open_url always refuses (* is any run of characters), e.g. 'tel:*'; repeat for more")
	cmd.Flags().StringVar(&apps, "apps", "", "Comma-separated app ids: the only apps a call may name or act on (an action on the screen needs one of them in front)")
	return cmd
}
