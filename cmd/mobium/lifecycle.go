package main

import (
	"math"
	"strconv"
	"strings"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/spf13/cobra"
)

func newLaunchCmd() *cobra.Command {
	var hitTest, grayBox, fresh, timed bool
	var activity, action, data string
	var arguments, env, extras, stringExtras []string
	cmd := &cobra.Command{
		Use:   "launch <package | bundle-id>",
		Short: "Bring an app to the foreground",
		Long: "Brings an app to the front, starting it if it is not running.\n\n" +
			"Launch options start it afresh. On iOS, --arg and --env are its launch arguments\n" +
			"and environment. On Android, --activity, --action, --data and --extra make its\n" +
			"intent; --extra key=value is true/false, a number or a string by its value, and\n" +
			"--extra-string keeps it a string. --timed reports how long an Android activity\n" +
			"took to draw its first frame, and --fresh stops the app first, for a cold start.",
		Example: `  mobium launch com.google.android.dialer
  mobium launch com.apple.Preferences
  mobium launch --hit-test dev.mobium.mobiumapp
  mobium launch --gray-box dev.mobium.mobiumapp
  mobium launch --arg -UseStagingAPI --env API_URL=http://localhost:8080 com.example.Shop
  mobium launch --activity .CartActivity --extra items=3 --extra-string code=007 com.example.shop
  mobium launch --fresh --timed com.example.shop`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			call := map[string]interface{}{"app": args[0]}
			if hitTest {
				call["hit_test"] = true
			}
			if grayBox {
				call["gray_box"] = true
			}
			if fresh {
				call["fresh"] = true
			}
			if timed {
				call["timed"] = true
			}
			for k, v := range map[string]string{"activity": activity, "action": action, "data": data} {
				if v != "" {
					call[k] = v
				}
			}
			if len(arguments) > 0 {
				list := make([]interface{}, len(arguments))
				for i, a := range arguments {
					list[i] = a
				}
				call["arguments"] = list
			}
			if len(env) > 0 {
				m, err := keyValues("--env", env, false)
				if err != nil {
					return err
				}
				call["environment"] = m
			}
			if len(extras) > 0 || len(stringExtras) > 0 {
				m, err := keyValues("--extra", extras, true)
				if err != nil {
					return err
				}
				s, err := keyValues("--extra-string", stringExtras, false)
				if err != nil {
					return err
				}
				for k, v := range s {
					m[k] = v
				}
				call["extras"] = m
			}
			return runTool("app_launch", call)
		},
	}
	cmd.Flags().BoolVar(&fresh, "fresh", false, "Stop the app first, so it starts as a new process")
	cmd.Flags().BoolVar(&timed, "timed", false, "Android: report how long the activity took to draw its first frame")
	cmd.Flags().StringVar(&activity, "activity", "", "Android: the activity to start, \".CartActivity\" or a full class name")
	cmd.Flags().StringVar(&action, "action", "", "Android: the intent's action")
	cmd.Flags().StringVar(&data, "data", "", "Android: the intent's data URI")
	cmd.Flags().StringArrayVar(&extras, "extra", nil, "Android: an extra, key=value; true/false, a number or a string by its value (repeatable)")
	cmd.Flags().StringArrayVar(&stringExtras, "extra-string", nil, "Android: an extra kept a string, key=value (repeatable)")
	cmd.Flags().StringArrayVar(&arguments, "arg", nil, "iOS: a launch argument (repeatable)")
	cmd.Flags().StringArrayVar(&env, "env", nil, "iOS: a launch environment variable, KEY=VALUE (repeatable)")
	cmd.Flags().BoolVar(&hitTest, "hit-test", false, "On an iOS simulator, load the hit probe into the app as it "+
		"launches, so every tap on an element in it asks UIKit where the touch goes first (docs/guides/autowait.md)")
	cmd.Flags().BoolVar(&grayBox, "gray-box", false, "Launch the app with Mobium's gray-box library on, so "+
		"every action waits for the app to say it is idle (docs/guides/graybox.md)")
	return cmd
}

func newTerminateCmd() *cobra.Command {
	return &cobra.Command{
		Use:        "terminate <package | bundle-id>",
		Short:      "Stop a running app",
		SuggestFor: []string{"stop"},
		Example:    `  mobium terminate com.google.android.dialer`,
		Args:       cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTool("app_terminate", map[string]interface{}{"app": args[0]})
		},
	}
}

func newInstallCmd() *cobra.Command {
	var noGrant bool
	cmd := &cobra.Command{
		Use:   "install <path>",
		Short: "Install an app from a local .apk, .app, .ipa or .zip",
		Long: "On iOS a .zip that holds one .app, at its top level or under Payload/, is\n" +
			"unpacked and the .app installed: neither simctl nor devicectl takes the zip.\n\n" +
			"On Android the install grants every runtime permission the app declares,\n" +
			"so its first launch asks for nothing. --no-grant installs without, to test\n" +
			"the prompts; uninstall first, since a copy already installed keeps what it\n" +
			"was granted. iOS grants none.",
		Example: `  mobium install ./build/app-debug.apk
  mobium install --no-grant ./build/app-debug.apk
  mobium install ./build/Shop.app
  mobium install MorphoMarket-ios-simulator.zip`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			call := map[string]interface{}{"path": args[0]}
			if noGrant {
				call["grant"] = false
			}
			return runTool("app_install", call)
		},
	}
	cmd.Flags().BoolVar(&noGrant, "no-grant", false, "Android: grant no runtime permission, so the app asks")
	return cmd
}

func newOpenCmd() *cobra.Command {
	var app string
	cmd := &cobra.Command{
		Use:   "open <url>",
		Short: "Open a URL or deep link",
		Long: "The quickest way to reach a specific screen without tapping through\n" +
			"to it, when the app exposes a deep link for it.",
		Example: `  mobium open https://example.com
  mobium open myapp://cart
  mobium open myapp://cart --app com.example.shop   # to that app only`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			call := map[string]interface{}{"url": args[0]}
			if app != "" {
				call["app"] = app
			}
			return runTool("app_open_url", call)
		},
	}
	cmd.Flags().StringVar(&app, "app", "", "Give the link to this app only (package or bundle id); on iOS a web link arrives as a URL, not a universal link")
	return cmd
}

func newCurrentCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "current",
		Short: "Show the app in the foreground",
		Example: `  mobium current
  # com.google.android.dialer`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTool("app_current", map[string]interface{}{})
		},
	}
}

// keyValues reads key=value flags. typed makes true/false a bool and a
// number a number, as JSON would carry them; otherwise every value is a
// string.
func keyValues(flag string, pairs []string, typed bool) (map[string]interface{}, error) {
	out := map[string]interface{}{}
	for _, p := range pairs {
		k, v, ok := strings.Cut(p, "=")
		if !ok || k == "" {
			return nil, mobiumerr.New(mobiumerr.InvalidArgument, "%s %q: want key=value", flag, p)
		}
		out[k] = v
		if !typed {
			continue
		}
		if b, err := strconv.ParseBool(v); err == nil && (v == "true" || v == "false") {
			out[k] = b
		} else if f, err := strconv.ParseFloat(v, 64); err == nil && !math.IsInf(f, 0) && !math.IsNaN(f) {
			out[k] = f
		}
	}
	return out, nil
}
