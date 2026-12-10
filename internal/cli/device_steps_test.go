package cli

import (
	"slices"
	"testing"

	"github.com/peuf0u/simsquad/internal/contract"
)

// pickReady finds the ready devices across groups, and markFailed changes
// the device in its group, which is what deploy saves afterwards.
func TestPickReadyAndMarkFailed(t *testing.T) {
	ios := []contract.Device{
		{UDID: "ios-0", Status: contract.StatusReady},
		{UDID: "ios-1", Status: contract.StatusError},
	}
	android := []contract.Device{{UDID: "emulator-5554", Status: contract.StatusReady}}

	ready, byID := pickReady(ios, android)
	var ids []string
	for _, d := range ready {
		ids = append(ids, d.UDID)
	}
	if want := []string{"ios-0", "emulator-5554"}; !slices.Equal(ids, want) {
		t.Fatalf("ready = %v, want %v", ids, want)
	}

	markFailed(byID, []deviceFailure{{ID: "emulator-5554", Error: "no sensor"}}, "biometrics: ")
	if got := android[0]; got.Status != contract.StatusError || got.ErrorMessage != "biometrics: no sensor" {
		t.Fatalf("failed device = %s %q, want error %q", got.Status, got.ErrorMessage, "biometrics: no sensor")
	}
	if ios[0].Status != contract.StatusReady {
		t.Fatalf("untouched device = %s, want ready", ios[0].Status)
	}
}
