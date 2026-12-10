package cli

import (
	"fmt"
	"sync"

	"github.com/peuf0u/simsquad/internal/contract"
	"github.com/peuf0u/simsquad/internal/progress"
	"github.com/peuf0u/simsquad/internal/state"
)

// This file holds what the verbs that act on several devices at once share:
// reset and biometrics on a squad's ready devices, and deploy's per-device
// steps after provisioning (biometrics, mobilecli's iOS agent).

// deviceFailure is one device's error in the JSON of a command that acts on
// several devices (reset, biometrics).
type deviceFailure struct {
	ID    string `json:"id"`
	Error string `json:"error"`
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

// pickReady returns the ready devices among groups, and a pointer to
// each one in its group by id, so a step can mark the devices it fails on.
func pickReady(groups ...[]contract.Device) ([]contract.Device, map[string]*contract.Device) {
	var ready []contract.Device
	byID := map[string]*contract.Device{}
	for _, g := range groups {
		for i := range g {
			if g[i].Status == contract.StatusReady {
				ready = append(ready, g[i])
				byID[g[i].UDID] = &g[i]
			}
		}
	}
	return ready, byID
}

// markFailed turns the devices a deploy step failed on into errors, with
// the step's prefix on the reason.
func markFailed(byID map[string]*contract.Device, failures []deviceFailure, prefix string) {
	for _, f := range failures {
		d := byID[f.ID]
		d.Status = contract.StatusError
		d.ErrorMessage = prefix + f.Error
	}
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
