package android

import (
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/peuf0u/simsquad/internal/progress"
	"github.com/peuf0u/simsquad/internal/util"
)

// Fingerprint on an emulator. The emulator console fakes the sensor (`adb
// emu finger touch <id>`), but Android accepts only a finger enrolled in
// Settings, and Settings enrolls one only behind a secure screen lock. The
// emulator images are user builds, without `adb root`, so the virtual
// sensor's enrollment can't be seeded: EnrollFingerprint sets a PIN and
// drives the Settings flow.

// ScreenPIN is the screen lock EnrollFingerprint sets. After a reboot
// Android unlocks only by this PIN, not by fingerprint.
const ScreenPIN = "1111"

const (
	// enrolledFinger is the finger EnrollFingerprint enrolls; any other id
	// is a finger the device doesn't know.
	enrolledFinger  = "1"
	unknownFinger   = "2"
	enrollTimeout   = 2 * time.Minute
	settingsPackage = "com.android.settings"
	// mobilecliServer is mobilecli's on-device server. It holds the
	// device's only UI automation connection for 30 minutes after its last
	// use, and `uiautomator dump` fails while it does; mobilecli starts it
	// again on its next command.
	mobilecliServer = "com.mobilenext.mobilecli.DeviceServer"
)

// ErrNoFingerprint is TouchFingerprint's error on a device with no enrolled
// finger, where a touch can't answer a prompt.
var ErrNoFingerprint = errors.New("no fingerprint enrolled: deploy with --biometrics or run `simsquad biometrics enroll`")

// EnrollFingerprint enrolls finger 1 on an emulator, so apps can offer a
// fingerprint login, and keeps the screen on: with the PIN set, a screen
// that turns off comes back on the lock screen. It returns early on a
// device that has a fingerprint already.
func EnrollFingerprint(serial string) error {
	if !strings.HasPrefix(serial, "emulator-") {
		return errors.New("fingerprint simulation needs an emulator")
	}
	if _, err := adbRun(serial, 10*time.Second, "shell", "svc", "power", "stayon", "true"); err != nil {
		return err
	}
	if n, err := fingerprints(serial); err != nil || n > 0 {
		return err
	}
	if err := setScreenPIN(serial); err != nil {
		return err
	}
	if err := UnlockScreen(serial); err != nil {
		return err
	}
	// pkill exits 1 when mobilecli's server isn't running.
	_, _ = adbRun(serial, 10*time.Second, "shell", "pkill", "-f", mobilecliServer)
	// A Settings task left in the background comes back at the screen it
	// was on, and input meant for the flow lands elsewhere; start afresh.
	_, _ = adbRun(serial, 10*time.Second, "shell", "am", "force-stop", settingsPackage)
	if _, err := adbRun(serial, 20*time.Second, "shell", "am", "start", "-W", "-a", "android.settings.FINGERPRINT_ENROLL"); err != nil {
		return err
	}
	defer func() { _, _ = adbRun(serial, 10*time.Second, "shell", "input", "keyevent", "KEYCODE_HOME") }()

	title := ""
	failedDumps := 0
	for deadline := time.Now().Add(enrollTimeout); time.Now().Before(deadline); {
		if n, err := fingerprints(serial); err == nil && n > 0 {
			return nil
		}
		dump, err := dumpUI(serial)
		if err != nil {
			if failedDumps++; failedDumps == 5 {
				return fmt.Errorf("read the enrollment screen: %w", err)
			}
			time.Sleep(time.Second)
			continue
		}
		failedDumps = 0
		step, err := nextEnrollStep(dump)
		if err != nil {
			return err
		}
		title = step.title
		switch step.kind {
		case stepEnterPIN:
			if err := typePIN(serial); err != nil {
				return err
			}
			time.Sleep(2 * time.Second)
		case stepTapForward:
			if _, err := adbRun(serial, 10*time.Second, "shell", "input", "tap",
				strconv.Itoa(step.x), strconv.Itoa(step.y)); err != nil {
				return err
			}
			time.Sleep(1500 * time.Millisecond)
		case stepTouchSensor:
			if err := touchFinger(serial, enrolledFinger); err != nil {
				return err
			}
		}
	}
	return fmt.Errorf("fingerprint enrollment did not finish within %s (last screen: %q)", enrollTimeout, title)
}

// TouchFingerprint puts a finger on the emulator's sensor and lifts it: the
// enrolled finger when match is true, an unknown one otherwise. Android
// locks biometrics for 30 s after five failed touches.
func TouchFingerprint(serial string, match bool) error {
	if !strings.HasPrefix(serial, "emulator-") {
		return errors.New("fingerprint simulation needs an emulator")
	}
	n, err := fingerprints(serial)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNoFingerprint
	}
	finger := unknownFinger
	if match {
		finger = enrolledFinger
	}
	return touchFinger(serial, finger)
}

// UnlockScreen dismisses the lock screen if it shows, typing ScreenPIN when
// the lock asks for one. A cold boot of an emulator with the PIN set comes
// up locked, and Android keeps app data storage locked until the first
// unlock. A device whose `dumpsys window` doesn't report the lock screen
// is left as it is.
func UnlockScreen(serial string) error {
	if showing, err := keyguardShowing(serial); err != nil || !showing {
		return err
	}
	_, _ = adbRun(serial, 10*time.Second, "shell", "input", "keyevent", "KEYCODE_WAKEUP")
	_, _ = adbRun(serial, 10*time.Second, "shell", "wm", "dismiss-keyguard")
	time.Sleep(time.Second)
	// A lock without a PIN is gone now. Typing on a dismissed lock screen
	// would go to the home screen's search instead.
	if showing, err := keyguardShowing(serial); err != nil || !showing {
		return err
	}
	if err := typePIN(serial); err != nil {
		return err
	}
	for range 10 {
		time.Sleep(500 * time.Millisecond)
		if showing, err := keyguardShowing(serial); err == nil && !showing {
			return nil
		}
	}
	return fmt.Errorf("the lock screen did not unlock with PIN %s", ScreenPIN)
}

// unlockEnrolled unlocks an emulator with a fingerprint enrolled after a
// cold boot. Enrollment set ScreenPIN, so the boot comes up on the lock
// screen, and Android keeps app data locked until the first unlock. Any
// other emulator is left alone: its lock, if any, isn't simsquad's, and
// typing the PIN there would spend one of its owner's unlock attempts. A
// failure only warns; the device boots as it did before enrollment existed.
func unlockEnrolled(serial string, logger *progress.Logger) {
	if n, err := fingerprints(serial); err != nil || n == 0 {
		return
	}
	if err := UnlockScreen(serial); err != nil && logger != nil {
		logger.Warn("reuse-boot: unlock", progress.F("id", serial), progress.F("error", err.Error()))
	}
}

// setScreenPIN sets ScreenPIN as the screen lock, or accepts a lock that
// is that PIN already (an earlier enrollment's).
func setScreenPIN(serial string) error {
	if out, err := adbRun(serial, 15*time.Second, "shell", "locksettings", "set-pin", ScreenPIN); err == nil &&
		strings.Contains(out, "Pin set") {
		return nil
	}
	if _, err := adbRun(serial, 15*time.Second, "shell", "locksettings", "verify", "--old", ScreenPIN); err != nil {
		return fmt.Errorf("the device has a screen lock other than PIN %s; remove it to enroll a fingerprint", ScreenPIN)
	}
	return nil
}

func typePIN(serial string) error {
	if _, err := adbRun(serial, 10*time.Second, "shell", "input", "text", ScreenPIN); err != nil {
		return err
	}
	_, err := adbRun(serial, 10*time.Second, "shell", "input", "keyevent", "KEYCODE_ENTER")
	return err
}

func touchFinger(serial, finger string) error {
	if _, err := adbRun(serial, 10*time.Second, "emu", "finger", "touch", finger); err != nil {
		return err
	}
	time.Sleep(600 * time.Millisecond)
	if _, err := adbRun(serial, 10*time.Second, "emu", "finger", "remove", finger); err != nil {
		return err
	}
	time.Sleep(600 * time.Millisecond)
	return nil
}

// fingerprintCountRx reads the enrollments per user out of `dumpsys
// fingerprint`'s JSON line: {"prints":[{"id":0,"count":1,…}]}.
var fingerprintCountRx = regexp.MustCompile(`"count":(\d+)`)

func fingerprints(serial string) (int, error) {
	out, err := adbRun(serial, 15*time.Second, "shell", "dumpsys", "fingerprint")
	if err != nil {
		return 0, err
	}
	return fingerprintCount(out), nil
}

func fingerprintCount(dumpsys string) int {
	n := 0
	for _, m := range fingerprintCountRx.FindAllStringSubmatch(dumpsys, -1) {
		c, _ := strconv.Atoi(m[1])
		n += c
	}
	return n
}

var keyguardRx = regexp.MustCompile(`isKeyguardShowing=(true|false)`)

func keyguardShowing(serial string) (bool, error) {
	out, err := adbRun(serial, 15*time.Second, "shell", "dumpsys", "window")
	if err != nil {
		return false, err
	}
	m := keyguardRx.FindStringSubmatch(out)
	return m != nil && m[1] == "true", nil
}

// dumpUI returns a uiautomator dump of the screen. A dump that doesn't
// report writing its file has failed, whatever its exit code, and the file
// then holds an earlier screen.
func dumpUI(serial string) ([]byte, error) {
	const path = "/sdcard/simsquad-ui.xml"
	out, err := adbRun(serial, 20*time.Second, "shell", "uiautomator", "dump", path)
	if err == nil && !strings.Contains(out, "dumped to") {
		err = fmt.Errorf("uiautomator dump: %q", strings.TrimSpace(out))
	}
	if err != nil {
		return nil, fmt.Errorf("%w (another tool may hold the device's UI automation)", err)
	}
	dump, err := adbRun(serial, 10*time.Second, "exec-out", "cat", path)
	return []byte(dump), err
}

type enrollStepKind int

const (
	stepTouchSensor enrollStepKind = iota
	stepEnterPIN
	stepTapForward
)

// enrollStep is what to do on one screen of the enrollment flow; x, y is
// where to tap for stepTapForward, and title is the screen's title.
type enrollStep struct {
	kind  enrollStepKind
	x, y  int
	title string
}

type uiNode struct {
	Text       string   `xml:"text,attr"`
	ResourceID string   `xml:"resource-id,attr"`
	Package    string   `xml:"package,attr"`
	Clickable  string   `xml:"clickable,attr"`
	Password   string   `xml:"password,attr"`
	Bounds     string   `xml:"bounds,attr"`
	Nodes      []uiNode `xml:"node"`
}

var boundsRx = regexp.MustCompile(`^\[(-?\d+),(-?\d+)\]\[(-?\d+),(-?\d+)\]$`)

// nextEnrollStep picks the action for a uiautomator dump of the enrollment
// flow by the screen's layout, never its text, which changes with the
// language and the Settings version:
//   - a password field is the PIN check: type the PIN;
//   - a button in the bottom-right corner moves the flow forward (MORE,
//     then I AGREE): tap it. The ways out (NO THANKS, DO IT LATER) sit
//     bottom-left;
//   - otherwise the screen waits for the sensor: touch it.
//
// A screen from another app means the flow was left; acting on it would
// type the PIN or tap into that app.
func nextEnrollStep(dump []byte) (enrollStep, error) {
	var h struct {
		Nodes []uiNode `xml:"node"`
	}
	if err := xml.Unmarshal(dump, &h); err != nil {
		return enrollStep{}, fmt.Errorf("parse the screen dump: %w", err)
	}
	if len(h.Nodes) == 0 {
		return enrollStep{}, errors.New("the screen dump is empty")
	}
	root := h.Nodes[0]
	if root.Package != settingsPackage {
		return enrollStep{}, fmt.Errorf("fingerprint enrollment left Settings: %s is on screen", root.Package)
	}
	_, _, width, height, ok := parseBounds(root.Bounds)
	if !ok {
		return enrollStep{}, fmt.Errorf("unreadable screen bounds %q", root.Bounds)
	}

	step := enrollStep{kind: stepTouchSensor}
	var walk func(n uiNode)
	walk = func(n uiNode) {
		if step.title == "" && strings.HasSuffix(n.ResourceID, ":id/suc_layout_title") {
			step.title = n.Text
		}
		if n.Password == "true" {
			step.kind = stepEnterPIN
		}
		if n.Clickable == "true" && step.kind != stepEnterPIN {
			if x1, y1, x2, y2, ok := parseBounds(n.Bounds); ok {
				cx, cy := (x1+x2)/2, (y1+y2)/2
				if cx > width/2 && cy > height*85/100 && (step.kind != stepTapForward || cx > step.x) {
					step.kind, step.x, step.y = stepTapForward, cx, cy
				}
			}
		}
		for _, c := range n.Nodes {
			walk(c)
		}
	}
	walk(root)
	if step.kind != stepTapForward {
		step.x, step.y = 0, 0
	}
	return step, nil
}

func parseBounds(s string) (x1, y1, x2, y2 int, ok bool) {
	m := boundsRx.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, 0, 0, false
	}
	x1, _ = strconv.Atoi(m[1])
	y1, _ = strconv.Atoi(m[2])
	x2, _ = strconv.Atoi(m[3])
	y2, _ = strconv.Atoi(m[4])
	return x1, y1, x2, y2, true
}

// adbRun runs adb against serial and returns its stdout; a non-zero exit
// is an error carrying adb's output.
func adbRun(serial string, timeout time.Duration, args ...string) (string, error) {
	adb, err := ADB()
	if err != nil {
		return "", err
	}
	r, err := util.Run(adb, append([]string{"-s", serial}, args...), util.RunOpts{Timeout: timeout})
	if err != nil {
		return "", fmt.Errorf("adb %s: %w", strings.Join(args, " "), err)
	}
	if r.Code != 0 {
		return "", fmt.Errorf("adb %s: %s", strings.Join(args, " "), strings.TrimSpace(r.Stderr+r.Stdout))
	}
	return r.Stdout, nil
}
