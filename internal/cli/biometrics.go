package cli

import (
	"fmt"
	"sync"

	"github.com/spf13/cobra"

	"github.com/peuf0u/simsquad/internal/android"
	"github.com/peuf0u/simsquad/internal/contract"
	"github.com/peuf0u/simsquad/internal/ios"
	"github.com/peuf0u/simsquad/internal/progress"
)

// Biometric actions: the positional argument of `simsquad biometrics`.
const (
	bioEnroll = "enroll"
	bioMatch  = "match"
	bioFail   = "fail"
)

func newBiometricsCmd() *cobra.Command {
	var (
		name    string
		devices []string
	)

	cmd := &cobra.Command{
		Use:       "biometrics enroll|match|fail",
		Short:     "Fake Face ID, Touch ID or a fingerprint on a squad's devices, for apps with a biometric login",
		Args:      cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		ValidArgs: []string{bioEnroll, bioMatch, bioFail},
		Long: "Fakes the biometric sensor of a squad's ready simulators and emulators:\n" +
			"Face ID or Touch ID on iOS, the fingerprint sensor on Android.\n\n" +
			"  enroll  enrolls a face or finger, so the app offers its biometric login.\n" +
			"          deploy --biometrics, or biometrics = true under [project] in\n" +
			"          simsquad.toml, does it on every device. On Android it sets the\n" +
			"          screen lock to PIN " + android.ScreenPIN + ", which Android needs before it\n" +
			"          enrolls a fingerprint, and keeps the screen on.\n" +
			"  match   answers the app's biometric prompt as the enrolled user.\n" +
			"  fail    answers it as someone else. Android locks biometrics for\n" +
			"          30 s after five failures.\n\n" +
			"Restrict to specific devices with --device (repeatable); the default is\n" +
			"every ready device. Physical devices are skipped: their sensors can't be\n" +
			"faked. Emits the device ids acted on as JSON; exits 0 when every device\n" +
			"succeeded, 2 when some failed, 1 when all failed.",
		Example: "  simsquad biometrics match --name qa-myapp --device emulator-5554",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBiometrics(cmd, args[0], name, devices)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "squad whose devices to act on (required)")
	cmd.Flags().StringArrayVar(&devices, "device", nil, "restrict to a device id (repeatable; default all ready)")
	_ = cmd.MarkFlagRequired("name")
	return cmd
}

func runBiometrics(cmd *cobra.Command, action, name string, only []string) error {
	rec, devices, err := readySquadDevices("biometrics", name, only)
	if err != nil {
		return err
	}
	logger := progress.New()
	defer logger.Close()

	targets := withoutPhysical(devices, logger)
	if len(targets) == 0 {
		return fmt.Errorf("biometrics: squad %s has no simulator or emulator among the selected devices", rec.Name)
	}
	ids, failures := runOnDevices(targets, "biometrics-"+action, logger,
		func(dev contract.Device) error { return biometricsVia(dev, action) })
	logger.Close()

	if ids == nil {
		ids = []string{}
	}
	out := map[string]any{"name": rec.Name, "action": action, "devices": ids}
	if len(failures) > 0 {
		out["errors"] = failures
	}
	if err := writeJSON(cmd, out); err != nil {
		return err
	}
	switch {
	case len(failures) == 0:
		return nil
	case len(ids) == 0:
		return &ExitError{Code: 1}
	default:
		return &ExitError{Code: 2}
	}
}

// biometricsVia is biometricsOn; tests swap it to run the command without
// a device.
var biometricsVia = biometricsOn

// biometricsOn performs one biometric action on one simulator or emulator.
func biometricsOn(dev contract.Device, action string) error {
	switch dev.Platform {
	case contract.PlatformIOS:
		if action == bioEnroll {
			return ios.EnrollBiometrics(dev.UDID)
		}
		return ios.SimulateBiometrics(dev.UDID, action == bioMatch)
	case contract.PlatformAndroid:
		if action == bioEnroll {
			return android.EnrollFingerprint(dev.UDID)
		}
		return android.TouchFingerprint(dev.UDID, action == bioMatch)
	default:
		return fmt.Errorf("unknown platform %q", dev.Platform)
	}
}

// withoutPhysical drops physical devices, whose sensors can't be faked,
// with a warning for each.
func withoutPhysical(devices []contract.Device, logger *progress.Logger) []contract.Device {
	var out []contract.Device
	for _, dev := range devices {
		if dev.Physical {
			logger.Warn("biometrics: skipped a physical device; its sensor can't be faked",
				progress.F("id", dev.UDID))
			continue
		}
		out = append(out, dev)
	}
	return out
}

// runOnDevices runs fn on every device at once, each as a progress step
// named step, and returns the ids it succeeded on and the failures, both in
// the devices' order.
func runOnDevices(devices []contract.Device, step string, logger *progress.Logger,
	fn func(contract.Device) error) ([]string, []deviceFailure) {
	errs := make([]error, len(devices))
	var wg sync.WaitGroup
	for i, dev := range devices {
		wg.Go(func() {
			done := logger.Step(step, progress.F("id", dev.UDID), progress.F("platform", string(dev.Platform)))
			errs[i] = fn(dev)
			done(errs[i])
		})
	}
	wg.Wait()

	var ids []string
	var failures []deviceFailure
	for i, dev := range devices {
		if errs[i] != nil {
			failures = append(failures, deviceFailure{ID: dev.UDID, Error: errs[i].Error()})
			continue
		}
		ids = append(ids, dev.UDID)
	}
	return ids, failures
}
