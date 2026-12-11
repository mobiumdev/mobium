package main

import (
	"github.com/mobiumdev/mobium/internal/agent"
	"github.com/spf13/cobra"
)

func newPressCmd() *cobra.Command {
	var gesture bool
	cmd := &cobra.Command{
		Use:   "press <back | home | recents | volume-up | volume-down | dpad-up | dpad-down | dpad-left | dpad-right | select | play-pause | stop | next | previous | rewind | fast-forward | a Mac key>",
		Short: "Press a hardware button, or a key on a Mac",
		Long: "On Android, back is primary navigation — an app that opened a detail\n" +
			"screen expects it, and no amount of tapping substitutes for it.\n\n" +
			"iOS has no back button by design: navigation back is a per-app\n" +
			"affordance there, and `press back` is refused rather than sent as a\n" +
			"swipe. --gesture asks for the swipe by name, on either platform: in\n" +
			"from the left edge, in the navigation bar on iOS. On Android it is\n" +
			"refused where the device navigates with buttons, since an edge swipe\n" +
			"is not back there.\n\n" +
			"Back says what it did: whether it left the app, what is in front now,\n" +
			"and on iOS what the navigation bar says.\n\n" +
			"The D-pad and select are how a TV is driven: a D-pad press says where\n" +
			"focus went, or that it did not move, and select activates what has\n" +
			"focus. The media keys go to whichever app holds the media session, and\n" +
			"are reported as sent. iOS has none of them.\n\n" +
			"On a Mac it presses keys: a named key (escape, return, tab, up, f5) or\n" +
			"one character, after modifiers joined by + (cmd+shift+r), sent as the\n" +
			"tool's keys. They are sent, not confirmed. A phone refuses keys;\n" +
			"type text with app_type.\n\n" +
			"Any press can move the screen, so refs from the last map are discarded.",
		Example: `  mobium press back
  mobium press back --gesture
  mobium press home
  mobium press recents
  mobium press dpad-down
  mobium press select
  mobium press cmd+shift+r       # a shortcut, on a Mac
  mobium press escape            # closes a Mac menu`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			call := map[string]interface{}{"button": args[0]}
			if agent.PressIsKeys(args[0]) {
				call = map[string]interface{}{"keys": args[0]}
			}
			if gesture {
				call["gesture"] = true
			}
			return runTool("app_press", call)
		},
	}
	cmd.Flags().BoolVar(&gesture, "gesture", false, "back as a swipe in from the left edge, not the key")
	return cmd
}

func newLockCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "lock [lock | unlock]",
		Short: "Read whether the screen is locked, or lock and unlock it",
		Long: "With no argument, prints whether the screen is locked.\n\n" +
			"A state rather than a power-button press: power is a toggle, so asking\n" +
			"for it twice leaves the device where it started and you cannot tell\n" +
			"which way it went. Both directions are confirmed against the device.\n\n" +
			"A device with a PIN, pattern or password cannot be unlocked from\n" +
			"outside, and mobium says so rather than reporting success. An emulator\n" +
			"with mobium's PIN, 1111, set to enroll a fingerprint, is the exception:\n" +
			"mobium types it on the lock screen.",
		Example: `  mobium lock            # is it locked?
  mobium lock lock
  mobium lock unlock`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			call := map[string]interface{}{}
			if len(args) == 1 {
				call["state"] = args[0]
			}
			return runTool("app_lock", call)
		},
	}
}
