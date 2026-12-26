// Command mobium automates mobile apps on devices, virtual and real.
//
// Step 1 scope: Android emulators, via adb and uiautomator, with the map/@ref
// model that the rest of the tool will be built on.
package main

import (
	"fmt"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"os"
	"path/filepath"

	"github.com/mobiumdev/mobium/internal/agent"
	"github.com/mobiumdev/mobium/internal/daemon"
	"github.com/spf13/cobra"
)

var version = "dev"

// Global flags, mirroring vibium's shape so the two CLIs feel like siblings.
var (
	deviceSerial string
	backendName  string
	jsonOutput   bool
	verbose      bool
)

func main() {
	progName := filepath.Base(os.Args[0])
	agent.Version = version

	root := &cobra.Command{
		Use:           progName,
		Short:         "Mobile app automation for AI agents and people",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
		// Runs only once cobra has accepted the command line, so a failure
		// with this still false was the command line's, and exits 2.
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			commandRan = true
			if remoteNode == "" {
				remoteNode = os.Getenv("MOBIUM_REMOTE")
			}
			top := cmd
			for top.Parent() != nil && top.Parent().Parent() != nil {
				top = top.Parent()
			}
			if localOnly[top.Name()] {
				return nil
			}
			if remoteNode != "" {
				return openRemote(remoteNode)
			}
			// A grid routes at the first call, which is where a run says
			// what it wants: a serial, or a platform to start a session on.
			gridActive = len(gridNodes()) > 0
			return nil
		},
		Long: "Mobium automates mobile apps — native, hybrid, cross-platform and pages in a\n" +
			"mobile browser — on Android emulators and phones, iOS simulators\n" +
			"and iPhones, using the same map/@ref workflow as vibium:\n\n" +
			"  mobium map && mobium tap @e1 && mobium map",
	}

	root.PersistentFlags().StringVar(&deviceSerial, "device", "",
		"Target device serial or UDID (default: the only running device — an Android one, when any is connected)")
	root.PersistentFlags().StringVar(&backendName, "driver", "",
		"Driver: uiautomator2 (default, Android), uiautomator (Android, installs nothing), "+
			"wda (WebDriverAgent: iOS simulators and iPhones), macos (apps on this Mac), windows (apps on this PC), or the name of a third-party driver "+
			"installed as mobium-driver-<name>")
	root.PersistentFlags().BoolVar(&jsonOutput, "json", false, "Emit JSON instead of text")
	root.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "Log what mobium is doing to stderr")
	root.PersistentFlags().StringVar(&remoteNode, "remote", "",
		"Drive the devices of another machine, reached over SSH ([user@]host; default $MOBIUM_REMOTE)")

	// Slow one-time setup (downloading and installing the UiAutomator2
	// server) is reported to stderr as it happens, so a first run explains
	// itself instead of appearing to hang.
	daemon.OnProgress = func(msg string) {
		fmt.Fprintf(os.Stderr, "%s...\n", msg)
	}

	root.AddCommand(
		newDevicesCmd(),
		newDoctorCmd(),
		newSkillCmd(),
		newMapCmd(),
		newTapCmd(),
		newDoubleTapCmd(),
		newClickCmd(),
		newHoverCmd(),
		newTextCmd(),
		newDialogsCmd(),
		newSourceCmd(),
		newFindCmd(),
		newWaitCmd(),
		newScrollToCmd(),
		newLaunchCmd(),
		newTerminateCmd(),
		newInstallCmd(),
		newUninstallCmd(),
		newClearDataCmd(),
		newAppsCmd(),
		newOpenCmd(),
		newCurrentCmd(),
		newGrantCmd(),
		newRevokeCmd(),
		newResetPermissionsCmd(),
		newAppearanceCmd(),
		newAccessibilityCmd(),
		newOrientationCmd(),
		newScreenCmd(),
		newLocaleCmd(),
		newPressCmd(),
		newLockCmd(),
		newSessionCmd(),
		newCallCmd(),
		newSMSCmd(),
		newTimezoneCmd(),
		newLocationCmd(),
		newClipboardCmd(),
		newAlertCmd(),
		newSetCmd(),
		newClaimCheckCmd(),
		newRecordingCmd(),
		newVerdictCmd(),
		newUnsetCmd(),
		newZoomCmd(),
		newRotateCmd(),
		newDragCmd(),
		newPressTapCmd(),
		newPressDragCmd(),
		newNotificationsCmd(),
		newToastsCmd(),
		newLogsCmd(),
		newCrashesCmd(),
		newKeyboardCmd(),
		newRecordCmd(),
		newAudioCmd(),
		newTraceCmd(),
		newEvalCmd(),
		newCookiesCmd(),
		newStorageCmd(),
		newContextsCmd(),
		newContextCmd(),
		newTypeCmd(),
		newFillCmd(),
		newSwipeCmd(),
		newLongPressCmd(),
		newScreenshotCmd(),
		newDaemonCmd(),
		newPipeCmd(),
		newMCPCmd(),
		newGridCmd(),
		newBatchCmd(),
		newStateCmd(),
		newBackgroundCmd(),
		newBatteryCmd(),
		newTimeCmd(),
		newShakeCmd(),
		newBiometricCmd(),
		newHitTestCmd(),
		newHookCmd(),
		newAuditCmd(),
		newAssistantCmd(),
		newSpeechCmd(),
		newNetworkCmd(),
		newTestCmd(),
		newShowReportCmd(),
		newInspectCmd(),
		newBootCmd(),
		newShutdownCmd(),
		newUploadCmd(),
		newDownloadCmd(),
	)

	err := root.Execute()
	runCleanups()
	if err != nil {
		if !commandRan && mobiumerr.CodeOf(err) == mobiumerr.Unclassified {
			err = mobiumerr.Wrap(mobiumerr.InvalidArgument, err, "")
		}
		printError(err)
		os.Exit(exitStatus(err))
	}
}

func logf(format string, args ...interface{}) {
	if verbose {
		fmt.Fprintf(os.Stderr, "[mobium] "+format+"\n", args...)
	}
}
