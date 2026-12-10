package cli

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/peuf0u/simsquad/internal/contract"
	"github.com/peuf0u/simsquad/internal/progress"
	"github.com/peuf0u/simsquad/internal/util"
)

// mobilecli drives an iOS simulator through an agent: an XCTest runner it
// installs on the simulator and starts on the first command. Cold, that
// costs a worker its first minute or more (measured on Xcode 27.2: install
// 51 s with a download from GitHub, first screen read 34 s; warm, 2 s and
// 0.6 s), so deploy readies it instead. Android needs no agent.

// listWait bounds the wait for mobilecli to list a simulator: right after
// boot, its daemon reports "device not found" for several seconds.
const listWait = time.Minute

// prepareDriver installs and starts mobilecli's agent on the ready iOS
// simulators, all at once, when mobilecli is on PATH and new enough. It
// only warns: a worker installs the agent itself when it's missing.
func prepareDriver(logger *progress.Logger, iosDevices []contract.Device) {
	var sims []contract.Device
	for _, d := range iosDevices {
		if d.Status == contract.StatusReady && !d.Physical {
			sims = append(sims, d)
		}
	}
	if len(sims) == 0 {
		return
	}
	st := deployVia.mobilecli()
	switch {
	case !st.Found:
		logger.Info("mobilecli is not on PATH; its iOS agent installs on first use")
		return
	case !st.MeetsMinimum:
		logger.Warn("mobilecli is older than "+mobilecliMinimum+"; not installing its iOS agent",
			progress.F("version", st.Version))
		return
	}
	_, failures := runOnDevices(sims, "mobilecli-agent", logger, deployVia.prepareMobilecli)
	for _, f := range failures {
		logger.Warn("mobilecli-agent: the worker will install it", progress.F("id", f.ID),
			progress.F("error", f.Error))
	}
}

// prepareMobilecli installs mobilecli's agent on a simulator, or finds it
// installed, then reads the screen once, which starts it.
func prepareMobilecli(dev contract.Device) error {
	path, err := exec.LookPath("mobilecli")
	if err != nil {
		return err
	}
	for deadline := time.Now().Add(listWait); ; time.Sleep(3 * time.Second) {
		r, err := util.Run(path, []string{"agent", "install", "--device", dev.UDID},
			util.RunOpts{Timeout: 4 * time.Minute})
		if err == nil && r.Code == 0 {
			break
		}
		why := mobilecliFailure(r, err)
		if !strings.Contains(why, "device not found") || time.Now().After(deadline) {
			return fmt.Errorf("agent install: %s", why)
		}
	}
	r, err := util.Run(path, []string{"dump", "ui", "--device", dev.UDID, "--format", "text"},
		util.RunOpts{Timeout: 3 * time.Minute})
	if err != nil || r.Code != 0 {
		return fmt.Errorf("first screen read: %s", mobilecliFailure(r, err))
	}
	return nil
}

// mobilecliFailure is a one-line reason for a failed mobilecli command:
// the run error, or the `error` of the {"status": "error", "error": …}
// object mobilecli prints, or the first line of its output.
func mobilecliFailure(r util.RunResult, err error) string {
	if err != nil {
		return err.Error()
	}
	var res struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(r.Stdout), &res) == nil && res.Error != "" {
		return res.Error
	}
	out := strings.TrimSpace(r.Stdout + "\n" + r.Stderr)
	if i := strings.IndexByte(out, '\n'); i >= 0 {
		out = out[:i]
	}
	if out == "" {
		return fmt.Sprintf("exit %d, no output", r.Code)
	}
	return out
}
