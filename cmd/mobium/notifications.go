package main

import (
	"time"

	"github.com/spf13/cobra"
)

func newNotificationsCmd() *cobra.Command {
	var post, title, tag, shade, app, waitFor string
	var since int64
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "notifications",
		Short: "Read the notification shade, post to it, or open it",
		Long: "With no flags, lists what is currently in the shade — which is how you\n" +
			"assert an app posted what it should.\n\n" +
			"--post is an interruption arriving from somewhere else, confirmed by\n" +
			"reading the shade back: `cmd notification post` prints what it thinks it\n" +
			"built and says nothing about whether the system accepted it.\n\n" +
			"--shade open pulls the panel down, which is what makes a notification\n" +
			"tappable: until then it is not on screen and `mobium map` cannot see it.\n\n" +
			"--app reads only that app's notifications. A real Android phone's shade is\n" +
			"its owner's, so there --app is required.\n\n" +
			"--wait-for waits for a notification whose title or text holds that text.\n" +
			"On Android a banner is not in the screen's tree, so this is how to wait\n" +
			"for one. --since skips anything posted before that device time: pass the\n" +
			"now_ms of a read taken before the action (--json shows it).",
		Example: `  mobium notifications
  mobium notifications --post "your code is 123456"
  mobium notifications --shade open && mobium map
  mobium notifications --shade close
  mobium notifications --app com.example.shop
  mobium notifications --app com.example.shop --wait-for "code is" --since 1796930257616`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			call := map[string]interface{}{}
			if post != "" {
				call["text"] = post
			}
			if title != "" {
				call["title"] = title
			}
			if tag != "" {
				call["tag"] = tag
			}
			if shade != "" {
				call["shade"] = shade
			}
			if app != "" {
				call["app"] = app
			}
			if waitFor != "" {
				call["wait_for"] = waitFor
			}
			if cmd.Flags().Changed("since") {
				call["since_ms"] = since
			}
			if cmd.Flags().Changed("timeout") {
				call["timeout_ms"] = int(timeout / time.Millisecond)
			}
			return runTool("app_notifications", call)
		},
	}
	cmd.Flags().StringVar(&post, "post", "", "Post a notification with this body")
	cmd.Flags().StringVar(&title, "title", "", "Title for --post (default \"Mobium\")")
	cmd.Flags().StringVar(&tag, "tag", "", "Tag for --post (default \"mobium\")")
	cmd.Flags().StringVar(&shade, "shade", "", "\"open\" or \"close\" the notification panel")
	cmd.Flags().StringVar(&app, "app", "", "Read only this app's notifications (required on a real Android phone)")
	cmd.Flags().StringVar(&waitFor, "wait-for", "", "Wait for a notification whose title or text contains this")
	cmd.Flags().Int64Var(&since, "since", 0, "Only notifications posted at or after this device time, in ms since the epoch (Android)")
	cmd.Flags().DurationVar(&timeout, "timeout", 10*time.Second, "With --wait-for, how long to wait before failing")
	return cmd
}
