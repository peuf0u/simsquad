package android

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The fixtures are uiautomator dumps of the Android 16 (API 36.1, Google
// Play image) enrollment flow, one per screen, captured on a pixel_9 AVD.
func TestNextEnrollStepWalksTheEnrollmentFlow(t *testing.T) {
	cases := []struct {
		fixture string
		kind    enrollStepKind
		x, y    int
		title   string
	}{
		{"pin", stepEnterPIN, 0, 0, "Enter your device PIN"},
		{"intro", stepTapForward, 911, 2266, "Set up Pixel Imprint"}, // MORE
		{"intro-scrolled", stepTapForward, 911, 2266, ""},            // I AGREE, not NO THANKS; the title has scrolled away
		{"sensor", stepTouchSensor, 0, 0, "Touch the sensor"},        // only DO IT LATER, bottom-left
		{"enrolling", stepTouchSensor, 0, 0, "Lift, then touch again"},
		// Enrolled by now, so the loop has stopped; DONE would be safe anyway.
		{"finished", stepTapForward, 911, 2266, "Fingerprint added"},
	}
	for _, tc := range cases {
		t.Run(tc.fixture, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join("testdata", "fingerprint_enroll", tc.fixture+".xml"))
			if err != nil {
				t.Fatal(err)
			}
			got, err := nextEnrollStep(b)
			if err != nil {
				t.Fatalf("nextEnrollStep: %v", err)
			}
			want := enrollStep{kind: tc.kind, x: tc.x, y: tc.y, title: tc.title}
			if got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestNextEnrollStepRefusesAnotherAppsScreen(t *testing.T) {
	dump := `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?><hierarchy rotation="0">` +
		`<node package="com.google.android.apps.nexuslauncher" bounds="[0,0][1080,2424]">` +
		`<node package="com.google.android.apps.nexuslauncher" clickable="true" bounds="[796,2203][1027,2329]"/>` +
		`</node></hierarchy>`
	_, err := nextEnrollStep([]byte(dump))
	if err == nil || !strings.Contains(err.Error(), "left Settings") {
		t.Fatalf("err = %v, want one saying the flow left Settings", err)
	}
}

func TestFingerprintCount(t *testing.T) {
	cases := map[string]int{
		`{"service":"FingerprintProvider\/default","prints":[{"id":0,"count":0,"accept":0}]}`:                     0,
		`{"service":"FingerprintProvider\/default","prints":[{"id":0,"count":1,"accept":1,"reject":1}]}`:          1,
		`{"prints":[{"id":0,"count":1,"accept":0},{"id":10,"count":2,"accept":0}]}`:                               3,
		"Dumping for sensorId: 0, provider: FingerprintProvider\nFps state: 0\nHAL deaths since last reboot: 0\n": 0,
	}
	for in, want := range cases {
		if got := fingerprintCount(in); got != want {
			t.Errorf("fingerprintCount(%q) = %d, want %d", in, got, want)
		}
	}
}
