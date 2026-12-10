package ios

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/peuf0u/simsquad/internal/contract"
)

// TestWaitForInstalld_Ready exercises the success path: the probe flips to
// true on its third invocation. waitForInstalld should return true; the
// elapsed time should land near 2 * poll (two failed polls before the third
// succeeds).
func TestWaitForInstalld_Ready(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	probe := func(_ string) bool {
		return calls.Add(1) >= 3
	}

	start := time.Now()
	ok := waitForInstalld("udid-1", 200*time.Millisecond, 10*time.Millisecond, probe)
	elapsed := time.Since(start)

	if !ok {
		t.Fatal("waitForInstalld returned false, want true")
	}
	if calls.Load() != 3 {
		t.Fatalf("probe call count = %d, want 3", calls.Load())
	}
	if elapsed < 20*time.Millisecond {
		t.Fatalf("elapsed = %s, expected at least ~20ms after 2 polls", elapsed)
	}
}

// TestWaitForInstalld_ImmediateReady verifies no unnecessary sleeping on the
// happy path: a probe that returns true on the first call should return in
// well under one poll interval.
func TestWaitForInstalld_ImmediateReady(t *testing.T) {
	t.Parallel()

	probe := func(_ string) bool { return true }

	start := time.Now()
	ok := waitForInstalld("udid-2", 200*time.Millisecond, 50*time.Millisecond, probe)
	elapsed := time.Since(start)

	if !ok {
		t.Fatal("waitForInstalld returned false on always-ready probe")
	}
	if elapsed > 40*time.Millisecond {
		t.Fatalf("elapsed = %s, expected well under one poll interval (50ms)", elapsed)
	}
}

// TestWaitForInstalld_Timeout exercises the landmine path: probe never reports
// installd ready. The function must NOT sleep past the deadline, must return
// false, and must have called the probe at least once.
func TestWaitForInstalld_Timeout(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	probe := func(_ string) bool {
		calls.Add(1)
		return false
	}

	start := time.Now()
	ok := waitForInstalld("udid-3", 60*time.Millisecond, 20*time.Millisecond, probe)
	elapsed := time.Since(start)

	if ok {
		t.Fatal("waitForInstalld returned true on never-ready probe")
	}
	if calls.Load() < 1 {
		t.Fatal("probe never invoked")
	}
	// Should not run substantially past the timeout — the loop is designed to
	// stop polling within one poll interval of the deadline.
	if elapsed > 100*time.Millisecond {
		t.Fatalf("elapsed = %s, expected well under 100ms (timeout 60ms)", elapsed)
	}
}

func TestInstalldListed(t *testing.T) {
	cases := []struct {
		name string
		out  string
		want bool
	}{
		{"on-demand, not running", "PID\tStatus\tLabel\n-\t-9\tcom.apple.mobile.installd\n", true},
		{"running", "PID\tStatus\tLabel\n412\t0\tcom.apple.mobile.installd\n", true},
		{"legacy label", "-\t0\tcom.apple.installd\n", true},
		{"only neighbours", "-\t-9\tcom.apple.installcoordinationd\n17348\t0\tcom.apple.MobileInstallationHelperService\n", false},
		{"empty", "", false},
	}
	for _, tc := range cases {
		if got := installdListed(tc.out); got != tc.want {
			t.Errorf("%s: installdListed = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// With --window, each ready device this deploy touched is shown in Device
// Hub through its devices:// link; a failed open is only a warning (issue #33).
func TestShowInDeviceHub(t *testing.T) {
	t.Parallel()

	devices := []contract.Device{
		{Name: "a", UDID: "UDID-A", Status: contract.StatusReady},
		{Name: "b", UDID: "UDID-B", Status: contract.StatusError},
		{Name: "c", UDID: "", Status: contract.StatusReady},
		{Name: "d", UDID: "UDID-D", Status: contract.StatusReady},
	}
	var calls []string
	failed := showInDeviceHub(devices, func(name string, args []string) error {
		calls = append(calls, name+" "+strings.Join(args, " "))
		if strings.HasSuffix(args[len(args)-1], "UDID-D") {
			return errors.New("open failed")
		}
		return nil
	})
	want := []string{
		"open devices://device/open?id=UDID-A",
		"open devices://device/open?id=UDID-D",
	}
	if !slices.Equal(calls, want) {
		t.Fatalf("calls = %q, want %q", calls, want)
	}
	if len(failed) != 1 || failed[0].udid != "UDID-D" {
		t.Fatalf("failed = %+v, want UDID-D only", failed)
	}
}

// wipeContainer empties an app the way `idb file rm` did: Documents, Library
// and tmp go, the container's own files stay, and a second wipe is a no-op.
func TestWipeContainer(t *testing.T) {
	t.Parallel()

	container := filepath.Join(t.TempDir(), "UDID", "data", "Containers", "Data", "Application", "APP-UUID")
	for _, f := range []string{
		"Documents/session.json",
		"Library/Preferences/com.example.myapp.plist",
		"tmp/upload.part",
		"SystemData/keep.txt",
		".com.apple.mobile_container_manager.metadata.plist",
	} {
		p := filepath.Join(container, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	for round := 1; round <= 2; round++ {
		if err := wipeContainer(container); err != nil {
			t.Fatalf("wipe %d: %v", round, err)
		}
	}
	for _, gone := range []string{"Documents", "Library", "tmp"} {
		if _, err := os.Stat(filepath.Join(container, gone)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s still there (err %v)", gone, err)
		}
	}
	for _, kept := range []string{"SystemData/keep.txt", ".com.apple.mobile_container_manager.metadata.plist"} {
		if _, err := os.Stat(filepath.Join(container, kept)); err != nil {
			t.Errorf("%s was deleted: %v", kept, err)
		}
	}
}

// Odd simctl output must never become a delete relative to the working
// directory or above an app's own container.
func TestWipeContainerRefusesNonContainerPaths(t *testing.T) {
	t.Parallel()

	for _, p := range []string{
		"",
		"Containers/Data/Application/APP",
		"/",
		"/Users/me/Library",
		"/Users/me/data/Containers/Data/Application",
		"/Users/me/data/Containers/Data/Application/",
	} {
		if err := wipeContainer(p); err == nil {
			t.Errorf("wipeContainer(%q) = nil, want a refusal", p)
		}
	}
}
