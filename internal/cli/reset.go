package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/peuf0u/simsquad/internal/android"
	"github.com/peuf0u/simsquad/internal/contract"
	"github.com/peuf0u/simsquad/internal/ios"
	"github.com/peuf0u/simsquad/internal/progress"
)

func newResetCmd() *cobra.Command {
	var (
		name    string
		devices []string
	)

	cmd := &cobra.Command{
		Use:   "reset",
		Short: "Return apps to a clean state on a squad's devices (terminate + wipe data)",
		Args:  cobra.NoArgs,
		Long: "Terminates the installed app and wipes its data container on each ready\n" +
			"device in the squad, without re-provisioning — a consumer gets a virgin\n" +
			"app instance between test scenarios. iOS wipes the data container; Android\n" +
			"runs `pm clear`, and on a squad deployed from an app bundle installs the\n" +
			"squad's own APK set (builds.android.apks_path) again, to put back the\n" +
			"on-demand modules the clear removes; it warns and skips that when the\n" +
			"set is gone. Restrict to specific devices with --device (repeatable);\n" +
			"the default is every ready device. Emits the reset device ids as JSON.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runReset(cmd, name, devices)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "squad to reset (required)")
	cmd.Flags().StringArrayVar(&devices, "device", nil, "restrict to a device id (repeatable; default all ready)")
	_ = cmd.MarkFlagRequired("name")
	return cmd
}

func runReset(cmd *cobra.Command, name string, only []string) error {
	rec, devices, err := readySquadDevices("reset", name, only)
	if err != nil {
		return err
	}

	logger := progress.New()
	defer logger.Close()

	resetIDs := []string{}
	var failures []deviceFailure

	for _, dev := range devices {
		done := logger.Step("reset", progress.F("id", dev.UDID), progress.F("platform", string(dev.Platform)))
		var rerr error
		switch dev.Platform {
		case contract.PlatformIOS:
			rerr = ios.ResetApp(dev.UDID, dev.BundleID)
		case contract.PlatformAndroid:
			set, skip := resetAPKSet(rec)
			if skip != "" {
				logger.Warn("reset: "+skip, progress.F("id", dev.UDID),
					progress.F("apks", rec.Builds.Android.APKSetPath))
			}
			rerr = android.ResetApp(dev.UDID, dev.BundleID, set)
		default:
			rerr = fmt.Errorf("unknown platform %q", dev.Platform)
		}
		done(rerr)
		if rerr != nil {
			failures = append(failures, deviceFailure{ID: dev.UDID, Error: rerr.Error()})
			continue
		}
		resetIDs = append(resetIDs, dev.UDID)
	}
	logger.Close()

	out := map[string]any{"name": rec.Name, "reset": resetIDs}
	if len(failures) > 0 {
		out["errors"] = failures
	}
	return writeJSON(cmd, out)
}

// resetAPKSet returns the APK set reset installs again on an Android device
// after clearing it, since the clear deletes the on-demand modules' splits
// that install-apks left in external storage. It is "" for a squad without a
// bundle build, and "" with skip set to the reason (for a warning) when the
// set is gone. The recorded set is the squad's own copy under the cache root
// (android.StageAPKSet), which only the squad's next deploy replaces, so
// whatever is there is the set this squad's devices run.
func resetAPKSet(rec *contract.SquadRecord) (set, skip string) {
	const consequence = "; on-demand modules won't install until the next deploy"
	if rec.Builds.Android == nil || rec.Builds.Android.APKSetPath == "" {
		return "", ""
	}
	path := rec.Builds.Android.APKSetPath
	if _, err := os.Stat(path); err != nil {
		return "", "the squad's APK set no longer exists" + consequence
	}
	return path, ""
}
