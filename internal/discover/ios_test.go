package discover

import (
	"os"
	"path/filepath"
	"testing"
)

func loadRuntimesFixture(t *testing.T) []byte {
	t.Helper()
	return loadFixture(t, "simctl_runtimes.json")
}

func loadFixture(t *testing.T, name string) []byte {
	t.Helper()
	p := filepath.Join("testdata", name)
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return raw
}

func TestResolveRuntimeIdentifierFromGolden(t *testing.T) {
	raw := loadRuntimesFixture(t)

	cases := []struct {
		name, input, want string
	}{
		{
			name:  "name match returns full id",
			input: "iOS 26.4",
			want:  "com.apple.CoreSimulator.SimRuntime.iOS-26-4",
		},
		{
			name:  "version match returns full id",
			input: "26.4",
			want:  "com.apple.CoreSimulator.SimRuntime.iOS-26-4",
		},
		{
			name:  "full id passes through unchanged",
			input: "com.apple.CoreSimulator.SimRuntime.iOS-17-0",
			want:  "com.apple.CoreSimulator.SimRuntime.iOS-17-0",
		},
		{
			name:  "short id suffix match",
			input: "iOS-26-4",
			want:  "com.apple.CoreSimulator.SimRuntime.iOS-26-4",
		},
		{
			name:  "unavailable runtime is rejected (no match → input echoed)",
			input: "iOS 18.0",
			want:  "iOS 18.0",
		},
		{
			name:  "unknown runtime echoes input",
			input: "iOS 99.0",
			want:  "iOS 99.0",
		},
		{
			name:  "non-iOS platform ignored even if name matches",
			input: "watchOS 11.0",
			want:  "watchOS 11.0",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveRuntimeIdentifierFrom(raw, tc.input, "")
			if got != tc.want {
				t.Errorf("ResolveRuntimeIdentifier(%q) = %q; want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestResolveRuntimeIdentifierShortCircuitsFullID(t *testing.T) {
	// Don't even consult the fixture — pre-resolved values must pass through
	// without invoking simctl. We assert this by passing a deliberately
	// malformed-looking but SimRuntime-containing string.
	input := "com.apple.CoreSimulator.SimRuntime.iOS-99-9"
	got := ResolveRuntimeIdentifier(input, "")
	if got != input {
		t.Errorf("expected pass-through for full id; got %q", got)
	}
}

func TestParseIosRuntimesSortAndFilter(t *testing.T) {
	raw := loadRuntimesFixture(t)
	runtimes := parseIosRuntimes(raw)
	if len(runtimes) != 3 {
		// 2 iOS available + 1 iOS unavailable; watchOS is filtered out.
		t.Fatalf("expected 3 iOS runtimes; got %d", len(runtimes))
	}
	// Newest first: 26.4, then 18.0 (unavailable), then 17.0.
	if runtimes[0].Version != "26.4" {
		t.Errorf("expected newest first to be 26.4; got %q", runtimes[0].Version)
	}
	if runtimes[len(runtimes)-1].Version != "17.0" {
		t.Errorf("expected oldest last to be 17.0; got %q", runtimes[len(runtimes)-1].Version)
	}
}

// Xcode 27.2 installs two runtimes named "iOS 27.2": a device-specific one
// that runs only the iPhone Duo (listed first in the fixture, so order can't
// decide) and the generic one. The resolver must pick by device type.
func TestResolveRuntimeIdentifierPicksRuntimeThatRunsDevice(t *testing.T) {
	raw := loadFixture(t, "simctl_runtimes_xcode27.json")
	const (
		generic = "com.apple.CoreSimulator.SimRuntime.iOS-27-2"
		duoOnly = "com.apple.CoreSimulator.SimRuntime.iOS-27-2-iPhone19-4"
	)
	cases := []struct {
		name, runtime, device, want string
	}{
		{"name with device identifier", "iOS 27.2", "com.apple.CoreSimulator.SimDeviceType.iPhone-17", generic},
		{"name with device name", "iOS 27.2", "iPhone 17", generic},
		{"version with device identifier", "27.2", "com.apple.CoreSimulator.SimDeviceType.iPhone-17", generic},
		{"device-specific runtime for its device", "iOS 27.2", "com.apple.CoreSimulator.SimDeviceType.iPhone-Duo", duoOnly},
		{"unknown device takes the generic runtime", "iOS 27.2", "", generic},
		{"device no runtime runs takes the generic runtime", "iOS 27.2", "iPhone 3G", generic},
		{"short id suffix stays exact", "iOS-27-2", "iPhone 17", generic},
		{"unavailable duplicate is skipped", "iOS 26.5", "iPhone 17", "com.apple.CoreSimulator.SimRuntime.iOS-26-5"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveRuntimeIdentifierFrom(raw, tc.runtime, tc.device); got != tc.want {
				t.Errorf("resolve(%q, %q) = %q; want %q", tc.runtime, tc.device, got, tc.want)
			}
		})
	}
}

// Runtimes sharing a name collapse into one wizard choice (the wizard stores
// the name), and an available runtime wins over an unavailable one.
func TestParseIosRuntimesCollapsesSameName(t *testing.T) {
	runtimes := parseIosRuntimes(loadFixture(t, "simctl_runtimes_xcode27.json"))
	if len(runtimes) != 2 {
		t.Fatalf("expected 2 runtimes (iOS 27.2, iOS 26.5); got %+v", runtimes)
	}
	if runtimes[0].Name != "iOS 27.2" || runtimes[1].Name != "iOS 26.5" {
		t.Errorf("names = %q, %q; want iOS 27.2, iOS 26.5", runtimes[0].Name, runtimes[1].Name)
	}
	if !runtimes[1].Available {
		t.Errorf("iOS 26.5 should be the available runtime; got %+v", runtimes[1])
	}
}
