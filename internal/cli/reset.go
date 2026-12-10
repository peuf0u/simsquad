package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/peuf0u/simsquad/internal/android"
	"github.com/peuf0u/simsquad/internal/contract"
	"github.com/peuf0u/simsquad/internal/ios"
	"github.com/peuf0u/simsquad/internal/progress"
	"github.com/peuf0u/simsquad/internal/state"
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

// deviceFailure is one device's error in the JSON of a command that acts on
// several devices (reset, biometrics).
type deviceFailure struct {
	ID    string `json:"id"`
	Error string `json:"error"`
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

// readySquadDevices loads the named squad and returns its ready devices, or
// those of them only names. An id in only that isn't in the squad is an
// error, so a typo fails loudly instead of acting on nothing, and so is a
// selection with no ready device. verb prefixes the errors.
func readySquadDevices(verb, name string, only []string) (*contract.SquadRecord, []contract.Device, error) {
	if name == "" {
		return nil, nil, fmt.Errorf("%s: --name is required", verb)
	}
	name = canonName(name)
	entry, ok, err := state.FindSquad(name)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: lookup squad: %w", verb, err)
	}
	if !ok {
		return nil, nil, fmt.Errorf("%s: no squad named %q", verb, name)
	}
	rec, err := state.LoadRecord(entry.Name)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: load record %s: %w", verb, entry.Name, err)
	}
	if rec == nil {
		return nil, nil, fmt.Errorf("%s: no state file for squad %s", verb, entry.Name)
	}

	want := map[string]bool{}
	for _, id := range only {
		want[id] = true
	}
	known := map[string]bool{}
	for _, dev := range rec.Devices {
		known[dev.UDID] = true
	}
	for _, id := range only {
		if !known[id] {
			return nil, nil, fmt.Errorf("%s: device %q is not in squad %s", verb, id, entry.Name)
		}
	}

	var devices []contract.Device
	for _, dev := range rec.Devices {
		if dev.Status != contract.StatusReady || dev.UDID == "" {
			continue
		}
		if len(want) > 0 && !want[dev.UDID] {
			continue
		}
		devices = append(devices, dev)
	}
	if len(devices) == 0 {
		return nil, nil, fmt.Errorf("%s: squad %s has no ready devices to act on", verb, entry.Name)
	}
	return rec, devices, nil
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
