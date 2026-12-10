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

// mobilecli drives an iOS simulator through an agent: an XCTest runner
// that `mobilecli agent install` downloads, installs on the simulator, and
// starts on the next command. mobilecli doesn't reliably install it on
// first use (issue #43), and cold it costs a worker its first minute or
// more (measured on Xcode 27.2: install 51 s with a download from GitHub,
// first screen read 34 s; warm, 2 s and 0.6 s), so deploy readies it.
// Android needs no agent.

// The timeouts are about twice the cold times measured above, so a hung
// mobilecli holds deploy up for minutes, not forever. mobilecliListWait
// bounds the retries while mobilecli's daemon, right after boot, reports
// "device not found" for several seconds.
const (
	mobilecliListWait       = 30 * time.Second
	mobilecliInstallLimit   = 2 * time.Minute
	mobilecliFirstReadLimit = 90 * time.Second
)

// prepareMobilecliAgents installs and starts mobilecli's agent on the ready
// iOS simulators, all at once, when mobilecli is on PATH and new enough. A
// failure only warns and the simulator stays ready: as an error it would
// make the next deploy refuse the squad, and a squad this deploy created
// with no simulator left ready is deleted, so a Mac that can't reach
// GitHub would lose a squad it drives by hand, which needs no agent. The
// worker installs the agent itself when mobilecli says it's missing
// (worker.md, "iOS quirks").
func prepareMobilecliAgents(logger *progress.Logger, iosDevices []contract.Device) {
	ready, _ := pickReady(iosDevices)
	var sims []contract.Device
	for _, d := range ready {
		if !d.Physical {
			sims = append(sims, d)
		}
	}
	if len(sims) == 0 {
		return
	}
	st := deployVia.probeMobilecli()
	switch {
	case !st.Found:
		logger.Info("mobilecli is not on PATH; skipped installing its iOS agent, which workers need")
		return
	case !st.MeetsMinimum:
		logger.Warn("mobilecli is older than "+mobilecliMinimum+"; skipped installing its iOS agent",
			progress.F("version", st.Version))
		return
	}
	_, failures := runOnDevices(sims, "mobilecli-agent", logger, deployVia.installMobilecliAgent)
	for _, f := range failures {
		logger.Warn("mobilecli-agent: not installed; a worker installs it when mobilecli asks",
			progress.F("id", f.ID), progress.F("error", f.Error))
	}
}

// installMobilecliAgent installs mobilecli's agent on a simulator, or finds
// it installed, then reads the screen once, which starts it.
func installMobilecliAgent(dev contract.Device) error {
	path, err := exec.LookPath("mobilecli")
	if err != nil {
		return err
	}
	for deadline := time.Now().Add(mobilecliListWait); ; time.Sleep(3 * time.Second) {
		r, err := util.Run(path, []string{"agent", "install", "--device", dev.UDID},
			util.RunOpts{Timeout: mobilecliInstallLimit})
		if err == nil && r.Code == 0 {
			break
		}
		why := mobilecliFailure(r, err)
		if !strings.Contains(why, "device not found") || time.Now().After(deadline) {
			return fmt.Errorf("install: %s", why)
		}
	}
	r, err := util.Run(path, []string{"dump", "ui", "--device", dev.UDID, "--format", "text"},
		util.RunOpts{Timeout: mobilecliFirstReadLimit})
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
