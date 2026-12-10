package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/peuf0u/simsquad/internal/contract"
)

// biometricsCLI runs `simsquad biometrics` in-process against a fake
// sensor, which fails the ids in fail. It returns the parsed stdout, the
// (device, action) pairs the sensor saw, the exit code (0, an ExitError
// code, or -1 for a plain error) and the error.
func biometricsCLI(t *testing.T, fail map[string]bool, args ...string) (map[string]any, []string, int, error) {
	t.Helper()
	var mu sync.Mutex
	var calls []string
	prev := biometricsVia
	t.Cleanup(func() { biometricsVia = prev })
	biometricsVia = func(dev contract.Device, action string) error {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, dev.UDID+" "+action)
		if fail[dev.UDID] {
			return errors.New("sensor gone")
		}
		return nil
	}

	root := NewRootCmd()
	out := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs(append([]string{"biometrics"}, args...))
	err := root.Execute()
	var got map[string]any
	if out.Len() > 0 {
		if uerr := json.Unmarshal(out.Bytes(), &got); uerr != nil {
			t.Fatalf("unmarshal stdout: %v\n%s", uerr, out.String())
		}
	}
	code := 0
	var ee *ExitError
	switch {
	case errors.As(err, &ee):
		code, err = ee.Code, nil
	case err != nil:
		code = -1
	}
	return got, calls, code, err
}

// seedBiometricsSquad saves a squad with a ready simulator, a ready
// emulator, a ready physical phone and an emulator that failed to deploy.
func seedBiometricsSquad(t *testing.T) {
	t.Helper()
	t.Setenv("SIMSQUAD_CACHE_DIR", t.TempDir())
	phone := seededAndroid("s", testAndImage, contract.StatusReady)
	phone.UDID, phone.Physical, phone.Port = "R5CT1234", true, 0
	broken := seededAndroid("s", testAndImage, contract.StatusError)
	broken.UDID, broken.Port = "emulator-5556", 5556
	seedSquad(t, &contract.SquadRecord{Name: "s", Devices: []contract.Device{
		seededIOS("s", contract.StatusReady),
		seededAndroid("s", testAndImage, contract.StatusReady),
		phone,
		broken,
	}})
}

func TestBiometricsActsOnReadySimulatorsAndEmulators(t *testing.T) {
	seedBiometricsSquad(t)
	got, calls, code, err := biometricsCLI(t, nil, "enroll", "--name", "s")
	if err != nil || code != 0 {
		t.Fatalf("code %d err %v", code, err)
	}
	want := map[string]any{"name": "s", "action": "enroll", "devices": []any{"ios-old-0", "emulator-5554"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stdout = %v, want %v", got, want)
	}
	if len(calls) != 2 {
		t.Fatalf("sensor calls = %v, want the simulator and the ready emulator only", calls)
	}
}

func TestBiometricsDeviceAndExitCodes(t *testing.T) {
	cases := []struct {
		name     string
		fail     map[string]bool
		args     []string
		wantCode int
		wantErr  string
	}{
		{"one device", nil, []string{"fail", "--name", "s", "--device", "emulator-5554"}, 0, ""},
		{"some fail", map[string]bool{"ios-old-0": true}, []string{"enroll", "--name", "s"}, 2, ""},
		{"all fail", map[string]bool{"ios-old-0": true, "emulator-5554": true}, []string{"enroll", "--name", "s"}, 1, ""},
		{"unknown action", nil, []string{"wipe", "--name", "s"}, -1, "invalid argument"},
		{"no action", nil, []string{"--name", "s"}, -1, "accepts 1 arg"},
		{"unknown device", nil, []string{"match", "--name", "s", "--device", "emulator-9999"}, -1, "not in squad"},
		{"only a physical device", nil, []string{"match", "--name", "s", "--device", "R5CT1234"}, -1, "no simulator or emulator"},
		{"unknown squad", nil, []string{"enroll", "--name", "nope"}, -1, "no squad named"},
		{"match without a device", nil, []string{"match", "--name", "s"}, -1, "match needs --device"},
		{"fail without a device", nil, []string{"fail", "--name", "s"}, -1, "fail needs --device"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			seedBiometricsSquad(t)
			got, _, code, err := biometricsCLI(t, c.fail, c.args...)
			if code != c.wantCode || (c.wantErr == "") != (err == nil) ||
				(err != nil && !strings.Contains(err.Error(), c.wantErr)) {
				t.Fatalf("code %d err %v, want code %d err containing %q", code, err, c.wantCode, c.wantErr)
			}
			if c.wantCode > 0 {
				if errs, _ := got["errors"].([]any); len(errs) != len(c.fail) {
					t.Fatalf("errors = %v, want one per failed device", got["errors"])
				}
			}
		})
	}
}
