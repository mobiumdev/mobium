package main

import "github.com/spf13/cobra"

func newBiometricCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "biometric [status|enroll|unenroll|reset|match|nomatch|cancel]",
		Short: "Enroll and present a face or finger (emulators and simulators)",
		Long: "With no argument, says whether a face or finger is enrolled. enroll and unenroll\n" +
			"set it: a simulator as its Features menu does; an emulator through Settings,\n" +
			"setting PIN 1111 first when it has no screen lock — unenroll removes both.\n" +
			"reset restarts an emulator's fingerprint driver, which counts failed touches\n" +
			"and lengthens the cooldown after each until it restarts, and checks PIN 1111,\n" +
			"which clears Android's count of failures in a row (the fifth locks the\n" +
			"device); not while a prompt is up, and only on an image with su (Google APIs).\n" +
			"match and nomatch present a matching or a stranger's face or finger to the\n" +
			"prompt that is up, and say what the device made of it: accepted, not\n" +
			"recognized, or locked out. With no prompt up, nothing is sent. Whether the\n" +
			"app signed in is the app's to show. A real phone refuses, except to an\n" +
			"app's gray box: an app built with MOBIUM_GRAYBOX_BIOMETRICS=1 and launched\n" +
			"with --gray-box signs in through GrayBox.authenticate, and match, nomatch\n" +
			"and cancel answer it in the app — never the phone's own sensor.",
		Example: `  mobium biometric
  mobium biometric enroll
  mobium biometric match
  mobium biometric nomatch
  mobium biometric reset     # an emulator: a fresh count of failed touches
  mobium biometric cancel    # a gray-box sign-in on a real phone`,
		Args:      cobra.MaximumNArgs(1),
		ValidArgs: []string{"status", "enroll", "unenroll", "reset", "match", "nomatch", "cancel"},
		RunE: func(cmd *cobra.Command, args []string) error {
			call := map[string]interface{}{}
			if len(args) == 1 {
				call["action"] = args[0]
			}
			return runTool("app_biometric", call)
		},
	}
}
