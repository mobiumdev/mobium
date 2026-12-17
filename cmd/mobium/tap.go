package main

import (
	"fmt"
	"strconv"

	"github.com/spf13/cobra"
)

// Two verbs, one tool — the same shape as `check` and `uncheck`. A double tap
// is app_tap with one argument set, because everything else about it is
// identical: the ref is resolved the same way, against a fresh snapshot, and
// refused the same way when the screen has moved. A second tool would have
// duplicated all of that to change which driver method gets the coordinates.
func newTapCmd() *cobra.Command {
	var fingers int
	var button string
	cmd := &cobra.Command{
		Use:   "tap <@ref | locator | x y>",
		Short: "Tap an element or a point",
		Example: `  mobium tap @e2                 # tap the ref from the last map
  mobium tap text="Sign In"      # tap by visible text
  mobium tap testid=submit_btn   # tap by resource-id
  mobium tap 540 1200            # tap raw device coordinates
  mobium tap @e2 --fingers 2     # a two-finger tap
  mobium tap @e2 --button right  # a right-click, on a Mac; click reads better there`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			call := map[string]interface{}{}
			if len(args) == 1 {
				call["target"] = args[0]
			} else {
				x, y, err := point(args)
				if err != nil {
					return err
				}
				call["x"], call["y"] = x, y
			}
			if cmd.Flags().Changed("fingers") {
				call["fingers"] = fingers
			}
			if cmd.Flags().Changed("button") {
				call["button"] = button
			}
			return runTool("app_tap", call)
		},
	}
	cmd.Flags().IntVar(&fingers, "fingers", 1,
		"how many fingers tap at once, side by side (1 to 5)")
	cmd.Flags().StringVar(&button, "button", "left",
		"right for a secondary click, which opens a context menu (a desktop only)")
	return cmd
}

func newDoubleTapCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "double-tap <@ref | locator | x y>",
		Short: "Tap an element or a point twice, as one gesture",
		Long: "Two taps close enough together that the platform reads them as one\n" +
			"gesture rather than as two taps. The window is narrow — AOSP puts it\n" +
			"between 40 and 300ms — so the whole chain is sent in a single request\n" +
			"and played back device-side, with no round trip inside it.\n\n" +
			"Refused by the uiautomator dump backend, which taps through one adb\n" +
			"call at a time and so cannot promise the interval.",
		Example: `  mobium double-tap @e2
  mobium double-tap text="Photo"
  mobium double-tap 540 1200`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(_ *cobra.Command, args []string) error {
			call := map[string]interface{}{}
			if len(args) == 1 {
				call["target"] = args[0]
			} else {
				x, y, err := point(args)
				if err != nil {
					return err
				}
				call["x"], call["y"] = x, y
			}
			call["double"] = true
			return runTool("app_tap", call)
		},
	}
}

// newClickCmd is tap under a mouse's name for it, with the double click and
// the right-click a mouse has.
func newClickCmd() *cobra.Command {
	var double bool
	var button string
	cmd := &cobra.Command{
		Use:   "click <@ref | locator | x y>",
		Short: "Click an element or a point",
		Long: "The same as tap, under the name a mouse has for it. Either works on\n" +
			"either kind of device: a click on a phone is a tap.",
		Example: `  mobium click @e2
  mobium click text="Sign In"
  mobium click @e2 --double        # a double click
  mobium click @e2 --button right  # a right-click, on a Mac`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			call := map[string]interface{}{}
			if len(args) == 1 {
				call["target"] = args[0]
			} else {
				x, y, err := point(args)
				if err != nil {
					return err
				}
				call["x"], call["y"] = x, y
			}
			if double {
				call["double"] = true
			}
			if cmd.Flags().Changed("button") {
				call["button"] = button
			}
			return runTool("app_tap", call)
		},
	}
	cmd.Flags().BoolVar(&double, "double", false, "click twice, as one gesture")
	cmd.Flags().StringVar(&button, "button", "left",
		"right for a secondary click, which opens a context menu (a desktop only)")
	return cmd
}

func newHoverCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "hover <@ref | locator | x y>",
		Short: "Rest the pointer on an element, without clicking (a desktop only)",
		Long: "Moves the pointer onto an element and leaves it there, which brings up\n" +
			"what an app shows on hover. It stays until the pointer moves: run map\n" +
			"next to see it. A phone has no pointer, and refuses.",
		Example: `  mobium hover @e2
  mobium hover text="Help"
  mobium hover 540 1200`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(_ *cobra.Command, args []string) error {
			call := map[string]interface{}{}
			if len(args) == 1 {
				call["target"] = args[0]
			} else {
				x, y, err := point(args)
				if err != nil {
					return err
				}
				call["x"], call["y"] = x, y
			}
			return runTool("app_hover", call)
		},
	}
}

// point reads two arguments as a point.
func point(args []string) (x, y int, err error) {
	if x, err = strconv.Atoi(args[0]); err != nil {
		return 0, 0, fmt.Errorf("%q is not a coordinate", args[0])
	}
	if y, err = strconv.Atoi(args[1]); err != nil {
		return 0, 0, fmt.Errorf("%q is not a coordinate", args[1])
	}
	return x, y, nil
}
