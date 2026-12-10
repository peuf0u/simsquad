package ios

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/peuf0u/simsquad/internal/util"
)

// Face ID and Touch ID on a simulator answer to BiometricKit's simulator
// notifications, posted with notifyutil inside the simulator: what
// Simulator.app's Features menu did before Xcode 27 removed the app. It
// works on every Xcode simsquad supports (checked on 27.2, iOS 27.2).
// Xcode 27's `devicectl device settings biometrics` and `devicectl device
// simulate biometrics` do the same through CoreDevice, on Xcode 27 only;
// they are the fallback if Apple retires these notifications.

const enrollmentKey = "com.apple.BiometricKit.enrollmentChanged"

// ErrNotEnrolled is SimulateBiometrics' error on a simulator without an
// enrolled face or finger, where the event can't answer a prompt.
var ErrNotEnrolled = errors.New("no Face ID or Touch ID enrolled (a simulator forgets it when it shuts down): " +
	"deploy with --biometrics or run `simsquad biometrics enroll`")

// enrollTimeout bounds EnrollBiometrics' wait for the enrollment to stick.
const enrollTimeout = 30 * time.Second

// EnrollBiometrics enrolls the simulator's Face ID or Touch ID, so apps can
// offer a biometric login. The simulator must be booted, and forgets the
// enrollment when it shuts down; deploy enrolls again.
//
// Right after boot the simulator drops the enrollment state it is given:
// it reads back 0, and the app finds no face enrolled. On iOS 27.2 it
// sticks 3–5 s after `simctl bootstatus` returns, so the state is set
// until it reads back.
func EnrollBiometrics(udid string) error {
	for deadline := time.Now().Add(enrollTimeout); ; time.Sleep(time.Second) {
		if err := notifyutil(udid, "-s", enrollmentKey, "1"); err != nil {
			return err
		}
		if err := notifyutil(udid, "-p", enrollmentKey); err != nil {
			return err
		}
		out, err := notifyutilOut(udid, "-g", enrollmentKey)
		if err != nil {
			return err
		}
		if enrolledState(out) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the simulator did not keep its Face ID or Touch ID enrollment within %s", enrollTimeout)
		}
	}
}

// SimulateBiometrics answers the app's pending Face ID or Touch ID prompt
// with a match, or a non-match when match is false. It posts both
// sensors' events; a simulator reacts to its own device's sensor only.
func SimulateBiometrics(udid string, match bool) error {
	r, err := notifyutilOut(udid, "-g", enrollmentKey)
	if err != nil {
		return err
	}
	if !enrolledState(r) {
		return ErrNotEnrolled
	}
	result := "nomatch"
	if match {
		result = "match"
	}
	for _, sensor := range []string{"pearl", "fingerTouch"} {
		if err := notifyutil(udid, "-p", "com.apple.BiometricKit_Sim."+sensor+"."+result); err != nil {
			return err
		}
	}
	return nil
}

// enrolledState reads `notifyutil -g`'s "<key> <state>" line: EnrollBiometrics
// sets the state to 1, and a fresh boot starts it at 0.
func enrolledState(out string) bool {
	f := strings.Fields(out)
	return len(f) == 2 && f[1] == "1"
}

func notifyutil(udid string, args ...string) error {
	_, err := notifyutilOut(udid, args...)
	return err
}

func notifyutilOut(udid string, args ...string) (string, error) {
	r, err := util.Run("xcrun", append([]string{"simctl", "spawn", udid, "notifyutil"}, args...),
		util.RunOpts{Timeout: 15 * time.Second})
	if err != nil {
		return "", fmt.Errorf("notifyutil %s: %w", strings.Join(args, " "), err)
	}
	if r.Code != 0 {
		return "", fmt.Errorf("notifyutil %s: %s", strings.Join(args, " "), strings.TrimSpace(r.Stderr+r.Stdout))
	}
	return r.Stdout, nil
}
