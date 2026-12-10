# Agent device tooling for mobile QA: does anything beat simsquad's stack?

Research date: 2026-12-10. Scope: how an LLM agent reads and drives headless
iOS simulators and Android emulators, many at once on one Mac, and whether an
end-to-end agentic QA system should replace simsquad's run pipeline or its
provisioning.

**How to read this.** Every claim links to the source it came from: official
docs, release notes, repo READMEs, source code, issues and vendor pages read
on the research date. Claims marked **verified locally** come from read-only
checks on the maintainer's Mac on the same day (macOS 27.2, Xcode 27.2, Apple
Silicon). **Inferred** marks our own reasoning. Where sources disagree, both
are given. No device was created or driven for this report.

simsquad's current stack, for reference: `simctl` and the Android SDK
provision fresh named squads; one `claude -p` or `codex exec` worker per
device drives the app with
[mobilecli](https://github.com/mobile-next/mobilecli) (`dump ui --format
text` with `@eN` refs, `io tap|text|swipe|button`, `screenshot`, `apps
launch`); simsquad validates the results and issues the verdict. See
[agent-testing.md](../agent-testing.md) and
[ADR 0002](../adr/0002-mobilecli-not-mcp.md).

---

## TL;DR

**Recommendation: keep mobilecli as the one driver for both platforms, and
don't rebuild simsquad around anything else yet.** It is still the only tool
that meets all of these at once:

- iOS and Android behind one interface;
- a shell CLI with element refs;
- no telemetry in its source;
- releases about weekly, with Xcode 27 fixes shipped within weeks;
- **verified locally** on Xcode 27.2 / iOS 27 (version 1.0.27) and on an
  Android 16 emulator.

Make three changes around it:

1. **Pre-install the iOS agent during `deploy`.** This takes the first-use
   network fetch and the ~11 s install out of the workers.
2. **Give simsquad its own device-state verbs** (biometrics, location,
   appearance, permissions), built on first-party tools: `devicectl device
   simulate|settings` and `adb emu`, `pm`, `cmd uimode`. Every driver is
   patchy here, and the platform tools are stable.
3. **Keep the driver behind a narrow seam in `worker.md`:** read screen,
   tap, type, swipe, button, screenshot, launch. A swap then means rewriting
   one section, not the pipeline.

**Runner-up 1: Callstack [agent-device](https://github.com/callstack/agent-device)**
(MIT, v0.22.0). It is the only full-parity competitor with:

- a CLI with `@eN` refs, plus MCP;
- biometrics, permission, appearance and location commands on both
  platforms;
- record/replay, and export to Maestro YAML.

Its costs are a Node daemon, 0.x churn (177 open issues), and slower iOS
actions in its own measurements: about 0.77 s per press and about 2 s per
fill. Run the head-to-head spike below before deciding.

**Runner-up 2: Mobilewright CLI**
([mobile-next/mobilewright](https://github.com/mobile-next/mobilewright),
Apache-2.0, 1.0 on 2026-12-02). It uses the same engine as mobilecli and
prints the Playwright-style test code for each action an agent takes. That
makes it the cheapest route to "agent runs become deterministic regression
tests", without changing drivers.

**Watch, don't adopt yet:**
- **Google's Android CLI** (`android layout` / `android input`, plus
  Journeys run by any terminal agent) is a credible first-party Android
  driver. It is Android-only.
- **Apple's Xcode 27 DeviceInteraction tools** have four drawbacks:
  - they are MCP-only;
  - they tap by coordinates, with no refs;
  - the headless server needs a sudo setup and is an "early preview";
  - nothing documents running several simulators at once.

  The Xcode 27.3 beta reportedly narrows them to simulators.

**Whole concept:** no product replaces "local, fresh simulators, your own
Claude/Codex workers, free". The commercial systems sell three things:
scale (cloud and real devices), step caching, and app memory. The closest
matches are:
- **Revyl's "proof of changes":** PR in, verdict out, exit 0 / 1 / 2. Cloud
  devices only.
- **Autosana and Momentic:** their agents can run on your local simulators,
  but they replace your workers and bill per step.

**Biggest surprise:** both platform owners converged on simsquad's own
design, and each covers only its own platform.
- Apple's built-in Xcode skill tells the main agent to hand each subagent
  "exclusive use" of one device session.
- Google's Journeys are natural-language test files that any terminal agent
  runs through Android CLI.

So a cross-platform driver is still third-party territory, which is
mobilecli's main reason to exist in this stack.

---

## Criteria

Each criterion traces back to a usage scenario in [CLAUDE.md](../../CLAUDE.md):
local dev, CI per PR, the AI orchestrator (main), concurrent users, and
multi-persona squads.

| # | Criterion | Why it matters | Weight |
|---|---|---|---|
| C1 | iOS + Android behind one interface | One `worker.md`, one skill, one mental model for workers on either platform | Must |
| C2 | Headless | CI and agent runs; `deploy` boots headless by default | Must |
| C3 | N devices in parallel on one Mac | One worker per device, all at once (scenarios 3 and 5) | Must |
| C4 | Agent-native interface | CLI usable from `claude -p` / `codex exec` without MCP; tokens per screen state; element refs rather than coordinates | Must |
| C5 | Reliability on Xcode 27.2 / iOS 27 and current Android images (API 36 / 36.1 / 37) | The machine the tool actually runs on | Must |
| C6 | Speed per action | A worker makes 40+ actions per exploration | High |
| C7 | Setup burden | Helper apps, signing, first-use network, extra runtimes (Node, Java) | High |
| C8 | License, telemetry, maintenance, cost | simsquad is MIT and installed through Homebrew; workers handle credentials | High |
| C9 | Device control beyond taps | Biometrics, location, rotation, dark mode, permissions | Medium |
| C10 | Real-device path | Secondary | Low |
| C11 | Agent runs → deterministic regression tests | Nice to have | Low |

---

## Comparison

### Interface and platform coverage

| Tool (version, date) | iOS simulator: how | Android emulator: how | One interface (C1) | Interface (C4) | Screen state | Targeting | Parallel on one Mac (C3) |
|---|---|---|---|---|---|---|---|
| **mobilecli** 1.0.27, 2026-12-10 | XCTest runner app ("devicekit") installed per simulator | `app_process` DeviceServer pushed over adb; no install | Yes | CLI + per-user daemon; also JSON-RPC/HTTP | Indented text tree with `@eN` refs; JSON with rects | Refs or `x,y` | Per-simulator agent port (`DEVICEKIT_LISTEN_PORT`); real-device port bug [#507](https://github.com/mobile-next/mobilecli/issues/507) |
| **agent-device** 0.22.0, 2026-12-10 | Private-API accessibility snapshot bridge + XCTest runner for input | Instrumentation snapshot-helper APK + adb; test IME | Yes | CLI, MCP, Node API; daemon | Compact `@eN` snapshot, ~420 tokens per read (vendor) | Refs, selectors, coordinates | Sessions, device claims, `--ios-simulator-device-set` |
| **Mobilewright CLI** 1.1.0, 2026-12-10 | mobilecli | mobilecli | Yes | CLI (+ MCP = mobile-mcp) | Role tree `- button "Sign in" [ref=e9]`; prints the code it ran | Refs, Playwright-style locators | `-s <session>` per device |
| **Xcode 27.2 DeviceInteraction** | Xcode's own; iOS, watchOS, tvOS | None | iOS only | MCP via `xcrun mcpbridge` | Files: screenshot, thumbnail, hierarchy with `hitPoint`s | Coordinates only | Unknown (no source) |
| **Android CLI** 1.1, Dec 2026 | None | Not documented | Android only | CLI + skill | JSON; interactive nodes only by default | Selectors (`text=`, `id=`…), center coordinates | `--device` per command |
| **AXe** 2.2.0, 2026-11-25 | Private accessibility APIs + CoreDevice HID touch | None | iOS only | CLI, `serve` mode | `ref\|actions\|role\|label\|value` rows | Refs, coordinates | Per-device lock |
| **Appium** 4.1 + XCUITest 13.9.1 / UiAutomator2 10.8 | WebDriverAgent (XCTest) | UiAutomator2 server APK | Yes (WebDriver) | HTTP; MCP via appium-mcp 3.0.0 | XML page source | Opaque element UUIDs from find calls; coordinates | Unique ports per session (documented) |
| **Maestro** 2.13.0, 2026-11-27 | XCTest runner | Instrumentation APK (UiAutomator) | Yes (YAML) | Flow CLI; MCP takes YAML only | Compact JSON / CSV | Text or id selectors, no refs | CLI sharding works; MCP with several iOS sims unsafe ([#3611](https://github.com/mobile-dev-inc/maestro/issues/3611)) |
| **argent** 0.38.0, 2026-12-09 | Closed-source `simulator-server` / `ax-service` | Helper that holds UiAutomation | Yes | MCP + CLI | Diffed tree, normalized coordinates | Coordinates | Device claims are informational only |
| **MobileBuildMCP** 2.7.1, 2026-09-23 | Bundled AXe 1.8.0 | None | iOS only | MCP + CLI | `rs/1` snapshot with element refs | Refs | Per simulator (inferred) |

### Fitness on this Mac, cost and health

| Tool | Xcode 27.2 / iOS 27 (C5) | Android API 36/37 (C5) | Speed per action (C6) | Setup (C7) | License / telemetry (C8) | Maintenance (C8) | Beyond taps (C9) | Real devices (C10) | Deterministic replay (C11) |
|---|---|---|---|---|---|---|---|---|---|
| **mobilecli** | **Verified locally** on 1.0.27; 1.0.13 hung | **Verified locally**: Android 16 dump in 3 s, no install | Not published | Homebrew tap; iOS agent fetched from GitHub on first use (~11 s, network) | FSL-1.1-ALv2; no telemetry found in source | 15 releases from 2026-09-21 to 12-10; one maintainer wrote ~89% of commits; 30 open issues | Location, orientation, appearance, fold, VoiceOver; **no biometrics** | Yes (iOS needs a provisioning profile) | Via Mobilewright |
| **agent-device** | Actively fixed; open edge bugs ([#5504](https://github.com/callstack/agent-device/issues/5504), [#5240](https://github.com/callstack/agent-device/issues/5240)) | Measured on API 36; [#5444](https://github.com/callstack/agent-device/issues/5444) open | Android tap p50 52 ms; iOS press ~770 ms, fill ~2.0 s, screenshot ~608 ms | Node ≥ 22.12, daemon, XCTest runner built on first use ([#4570](https://github.com/callstack/agent-device/issues/4570) timeouts) | MIT; npm update check, no analytics found | Near-daily 0.x releases; 177 open issues; migration guides | Biometrics, location, appearance, permissions, locale, timezone | Yes (runner signing) | `.ad` record/replay; export to Maestro YAML |
| **Mobilewright** | As mobilecli | As mobilecli | Not published | Node ≥ 22.12 | Apache-2.0 (bundles FSL mobilecli); PostHog + Scarf on by default | 1.0 on 2026-12-02 | Orientation, geolocation; biometrics "planned" | Yes | **Yes**: Playwright-style tests, CLI prints code |
| **Xcode DeviceInteraction** | "Early preview"; no public tracker | n/a | Not published | `sudo xcrun mcp-server enable`, approvals | Xcode license; no tool-specific terms found | Apple; changes not in 27.1–27.3 release notes | Orientation, hinge; biometrics via `devicectl` | 27.2 yes; 27.3 beta reportedly simulators only | None (write XCUIAutomation tests) |
| **Android CLI** | n/a | 2026 regressions fixed; no independent data | Idle wait 200–1000 ms by default | `brew tap android/tap` | License not stated; usage metrics on by default (`--no-metrics`) | Releases every few weeks since 2026-04 | Emulator lifecycle; others via adb | Local adb; remote paid | None |
| **AXe** | Actively fixed; [#110](https://github.com/cameroncooke/AXe/issues/110) open | n/a | Tap 0.08 s; read + tap ~176 ms in `serve` | Homebrew; no helper app | **GPL-3.0-only** since 2026-11-17; no telemetry mentioned | 2.0 to 2.2 in November | Settings through devicectl; no biometrics | Yes, 5–7 s/action | `batch --file` |
| **Appium** | Works; open: deep links ([#3184](https://github.com/appium/appium-xcuitest-driver/issues/3184)), orientation HTTP 500, keyboard flicker | Android 17 epic closed clean; CI on API 36 | iOS page source 0.5–2.1 s (25–200 elements) | Node, Appium 4, two drivers, WDA, ports | Apache-2.0; no telemetry found (inferred) | Very active | Biometrics, location, appearance, permissions (`mobile:` commands) | Yes | Code an LLM writes |
| **Maestro** | Open: `inputText` kills the driver ([#3757](https://github.com/mobile-dev-inc/maestro/issues/3757)) | Port collision on API 36 ([#3684](https://github.com/mobile-dev-inc/maestro/issues/3684)) | Tap ~1.2 s iOS, ~2.5 s Android | Java 17 | Apache-2.0; PostHog on by default | Monthly releases; 344 open issues | Location, orientation, dark mode, permissions; no biometrics | Android yes; physical iOS no | **Yes**: YAML flows |
| **argent** | Xcode 27 input bug closed | No data | n/a | Wants to prepare or boot sims itself ([#2396](https://github.com/software-mansion/argent/issues/2396) open) | Apache-2.0 + proprietary binaries; telemetry on by default | About weekly | Permissions, appearance, network conditions | Yes | Record/replay |
| **MobileBuildMCP** | Taps report success with no effect ([#569](https://github.com/getsentry/MobileBuildMCP/issues/569), [#570](https://github.com/getsentry/MobileBuildMCP/issues/570), [#573](https://github.com/getsentry/MobileBuildMCP/issues/573)) | n/a | n/a | Node or Homebrew | MIT; Sentry error reports | Slowing: last release 2026-09-23 | Location, appearance, status bar | Build only | None |

### Device control beyond taps (C9)

| Capability | First-party, iOS simulator | First-party, Android emulator | mobilecli | agent-device | Appium | Maestro |
|---|---|---|---|---|---|---|
| Biometrics | `devicectl device settings biometrics --enable`, then `devicectl device simulate biometrics --success\|--failure` (**verified locally** against a Face ID prompt) | `adb emu finger touch <id>` after `locksettings set-pin` and enrolling in Settings (**verified locally**; [console doc](https://developer.android.com/studio/run/emulator-console)) | None | `settings faceid\|touchid\|fingerprint match\|nonmatch` | `mobile: sendBiometricMatch`, `mobile: fingerprint` | None |
| Location | `devicectl device simulate` (location) | `adb emu geo fix <lon> <lat>` | `device location set` | `settings location set` | `setSimulatedLocation`, `setGeolocation` | `setLocation`, `travel` |
| Rotation | `devicectl` `orientation` | Console `rotate`; `UiAutomation.setRotation` | `device orientation set` | `orientation` | `orientation` (iOS returns HTTP 500) | `setOrientation` |
| Dark mode | `devicectl` `settings` (AXe drives appearance through it) | `cmd uimode night yes` ([AOSP source](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/main/services/core/java/com/android/server/UiModeManagerService.java)) | `device settings apply --appearance=dark` | `settings appearance dark` | `setAppearance`, `setUiMode` | `setDarkMode` |
| Runtime permissions | Not checked here (`simctl privacy`, inferred) | `pm grant` / `pm revoke`, `install -g` ([adb doc](https://developer.android.com/tools/adb)) | `apps clear` resets them; Android app links only | `settings permission grant\|deny\|reset` | `setPermission`, `changePermissions` | `setPermissions` |

Sources for the driver columns: [mobilecli source and README](https://github.com/mobile-next/mobilecli), [agent-device commands.md](https://github.com/callstack/agent-device/blob/main/website/docs/docs/commands.md), [Appium UiAutomator2 execute methods](https://github.com/appium/appium-uiautomator2-driver/blob/master/docs/reference/execute-methods.md), [Appium XCUITest execute methods](https://github.com/appium/appium-xcuitest-driver/blob/master/docs/reference/execute-methods.md), [Maestro commands](https://docs.maestro.dev/reference/commands-available).

**Takeaway (inferred):** the first-party commands cover every row on both
platforms. simsquad already owns provisioning, so it can call them directly.
Workers would then not depend on whichever driver happens to support
biometrics this month.

---

## Candidates

### mobilecli (the current stack)

Assessed in full in
[Staying with mobilecli](#staying-with-mobilecli-a-fair-assessment). In
short:
- **Interface:** a single Go binary with a daemon. The iOS agent is an
  XCTest runner from [devicekit-ios](https://github.com/mobile-next/devicekit-ios)
  0.0.38, downloaded from GitHub with a pinned SHA-256
  ([`internal/commands/agent.go`](https://github.com/mobile-next/mobilecli/blob/main/internal/commands/agent.go)).
- **Android:** no install; an `app_process` server holds the device's only
  UiAutomation connection ([README, Daemon](https://github.com/mobile-next/mobilecli#daemon-)).
- **Xcode 27 fixes**, shipped within weeks of Xcode 27:
  - "background the test runner on iOS 27 simulators" (1.0.15, 2026-09-28);
  - "bundle XCTest frameworks in the runner when Xcode 27 doesn't"
    (1.0.20, 2026-10-14);
  - iOS 15 minimum "required to build devicekit with Xcode 27" (1.0.26).

  Sources: [releases](https://github.com/mobile-next/mobilecli/releases).

### Callstack agent-device: the strongest alternative driver

- **What:** "token-efficient accessibility snapshots" with refs and
  selectors, available as a CLI, MCP or Node API. It credits Vercel's
  agent-browser for its inspect-act-verify loop
  ([README](https://github.com/callstack/agent-device)). MIT, 5,688 stars,
  created 2026-01-30, v0.22.0 on the research date after near-daily
  v0.21.x releases.
- **How it drives:**
  - iOS: "a local accessibility bridge for iOS Simulator snapshots and
    XCTest for iOS interactions". The bridge is private-API Objective-C
    ([snapshot-bridge README](https://github.com/callstack/agent-device/blob/main/apple/snapshot-bridge/README.md)).
  - Android: an instrumentation APK that serializes `UiAutomation.getWindows()`
    ([snapshot-helper README](https://github.com/callstack/agent-device/blob/main/android/snapshot-helper/README.md)),
    so it takes the one UiAutomation slot, exactly like mobilecli
    ([#4646](https://github.com/callstack/agent-device/issues/4646)).
- **Measured:**
  - Android, Pixel 7 API 36 emulator: observe 28 ms, tap 52.5 ms, fill
    275 ms, screenshot 69 ms (p50)
    ([evidence](https://github.com/callstack/agent-device/blob/main/docs/evidence/android-automation-performance-2026-10-19.md)).
  - iOS 27.0 simulator: ordinary presses 770 ms median, screenshot
    607.5 ms ([evidence](https://github.com/callstack/agent-device/blob/main/docs/evidence/ios-other-paths-latency-2026-10-19.md)).
  - "12 screen reads using UI snapshots cost us only 5k tokens total"
    ([Callstack blog](https://www.callstack.com/blog/how-we-optimized-agent-device-for-mobile-app-automation),
    a vendor figure).
- **Beyond taps:** the richest set among the drivers. Face ID and Touch ID
  on iOS simulators, fingerprint on Android emulators, location, appearance,
  permissions, timezone and locale
  ([commands.md](https://github.com/callstack/agent-device/blob/main/website/docs/docs/commands.md)).
- **Deterministic path:** record `.ad` scripts, then `replay`, `test`, and
  "export strict Maestro YAML"
  ([replay-e2e.md](https://github.com/callstack/agent-device/blob/main/website/docs/docs/replay-e2e.md)).
- **Risks:**
  - Node ≥ 22.12 and a daemon; the install docs point at `agent-device@nightly-0.22`
    ([installation.md](https://github.com/callstack/agent-device/blob/main/website/docs/docs/installation.md)).
  - First use builds an XCTest runner: in one dogfood run, 13 of 36 first
    `open`s timed out ([#4570](https://github.com/callstack/agent-device/issues/4570)).
  - With Device Hub attached, fills fail on Xcode 27.2
    ([#5504](https://github.com/callstack/agent-device/issues/5504)). That
    matters for `deploy --window`.
  - Sessions default to one per worktree and platform, so parallel workers
    in one folder need an explicit `--session` and `--udid`/`--serial`
    ([commands.md](https://github.com/callstack/agent-device/blob/main/website/docs/docs/commands.md)).
- **Fit (inferred):** a drop-in replacement for the `worker.md` command
  section. It beats mobilecli on device controls and the deterministic
  path, loses on iOS speed and setup, and is unproven on this Mac.

### Mobilewright (mobilecli's vendor): the deterministic add-on

- **What:** "Playwright for mobile", in four packages: Test, CLI, MCP and
  Library. It "includes mobilecli". 1.0.0 shipped 2026-12-02 ("Mobilewright
  is STABLE"); 1.1.0 on 2026-12-10 upgraded to mobilecli 1.0.27
  ([CHANGELOG](https://github.com/mobile-next/mobilewright/blob/main/CHANGELOG.md)).
- **Agent CLI:** compact role trees with refs. After every action it prints
  "the Mobilewright code it ran". The docs say: "Collect these lines and you
  have a test"
  ([agent CLI docs](https://github.com/mobile-next/mobilewright/blob/main/docs/src/agent-cli/introduction.md)).
  It ships a `mobilewright-write-tests` skill for Claude Code and Codex
  ([README](https://github.com/mobile-next/mobilewright)).
- **Parallelism:** Playwright workers, one device each, and sharding. The
  vendor's own sizing: "each Mac can only run as many simulators as its RAM
  allows (typically 2–4 before performance degrades)"
  ([sharding.md](https://github.com/mobile-next/mobilewright/blob/main/docs/src/test/sharding.md)).
- **Costs:** Node 22.12. Telemetry "via PostHog and Scarf" is on by default
  (`DO_NOT_TRACK=1` or `MOBILEWRIGHT_DISABLE_TELEMETRY`)
  ([README, Telemetry](https://github.com/mobile-next/mobilewright#telemetry)).
- **Sources disagree:** the [ROADMAP](https://github.com/mobile-next/mobilewright/blob/main/ROADMAP.md)
  still lists the CLI and MCP as "Planned" while the README ships them.
  Biometrics, push and device settings remain "Planned".

### Apple: Xcode 27 agent tools and the headless MCP server

What Apple says:
- **Capabilities:** "Agents can now boot simulators, install and launch
  apps, synthesize touch events, and capture screenshots to verify UI
  behavior"
  ([Xcode 27 release notes](https://developer.apple.com/documentation/xcode-release-notes/xcode-27-release-notes)).
- **Headless server:** "Xcode 27 Beta 5 adds a preview of a new MCP server
  experience that runs without requiring an open Xcode workspace". You turn
  it on with `sudo xcrun mcp-server enable`, and "Developers running agents
  in unattended environments can approve all permissions upfront with `sudo
  xcrun mcp-server enable --unsafe-always-allow-all-agents`. This is not a
  recommended configuration for at-desk use" (same page).
- **Later release notes:** the 27.1, 27.2 and 27.3 RC notes say nothing
  more about these tools. Apple's how-to page still says to open the project
  in Xcode first ([Giving external agents access to Xcode](https://developer.apple.com/documentation/xcode/giving-external-agents-access-to-xcode)).

**Tools.** Xcode 27.2's built-in skill `device-interaction`, exported with
`xcrun agent skills export`, is the only Apple text that documents them:

- The tools are `DeviceInteractionStartWorkspaceSession`, which is needed
  for `DeviceInteractionInstallAndRun`, and `DeviceInteractionStartSession`,
  which works without a workspace on an installed app. The skill then names
  `DeviceEventSynthesize` and `DeviceInteractionEndSession`.
- The synthesize tool takes a compact command string: `t x y` (tap),
  `d x y` (double tap), `t x1 y1 f x2 y2 dur` (swipe), `drag`, `mt`
  (multitouch), `b h|p|u|d` (buttons), `sender keyboard kbd <text>`,
  `w dur`, `orientation …`. It returns a hierarchy with computed `hitPoint`
  coordinates plus a screenshot. The skill says: "Always prefer the hitPoint
  coordinates".
- The skill is written for subagents: "provide that session identifier to a
  subagent for exclusive use by that subagent." That is simsquad's
  orchestrator-plus-worker model.

**Sources disagree on one tool name.** A third-party capture of the live
tool list, 54 tools in headless mode on 27.2, names the action tool
`DeviceInteractionSynthesize`, not `DeviceEventSynthesize`
([artemnovichkov/xcode-tools-docs, `tools-headless-27.2.json`](https://github.com/artemnovichkov/xcode-tools-docs)).

**From the captured schema:**
- The synthesize tool takes `interactSessionKey`, `interactionCommand` and
  `activationBundleId`.
- It returns `screenshotPath`, `thumbnailScreenshotPath`, `hierarchyPath`,
  `logsPath` and `applicationState`.
- The end-session text warns: "Keeping a device interaction session alive
  is expensive and affects the user-facing UI."

The same repo's changelog says 27.3 beta descriptions switch from
"device/simulator" to "simulator", which suggests physical devices are
dropped there. That reading is third-party.

**Verified locally (read-only):**
- `xcrun mcp-server` offers `open`, `stop`, `enable` (sudo), `disable`,
  `approve`, `allow-folder`, `clear-permissions`, `reset-all`, `deny`,
  `status` and `show-logs`.
- `status` reports "Permission: disabled; mcp-server: not running".
- `xcrun mcpbridge` is a stdio bridge with `run-agent claude`, and reads
  `MCP_XCODE_PID` / `MCP_XCODE_SESSION_ID`.
- Headless mode was not enabled (it needs sudo), so the live tool list and
  parallel behaviour are untested.

**Third-party field reports:**
- [Blake Crosley](https://blakecrosley.com/blog/xcode-headless-mcp-server-permissions):
  the service answered with Xcode closed on 27.2.
- [Mehmet Baykar](https://mehmetbaykar.com/posts/how-to-run-xcode-27-mcp-server-headless-with-claude-code/):
  the first workspace open raises a macOS prompt, and "nothing else works
  until it is answered".
- [Alumnium](https://github.com/alumnium-hq/alumnium) already drives these
  sessions programmatically, and only on simulators.

**Assessment (inferred):**

| Criterion | Assessment |
|---|---|
| C1 | Fails: no Android. |
| C2 | Plausible after a one-time sudo setup. |
| C3 | Unknown: no source covers concurrent sessions. |
| C4 | Weak for simsquad: MCP only, coordinates only, and every action writes files that the agent must then read. |
| C10 | In flux. |
| C11 | None. |

It is worth one spike: it is the only first-party iOS path with a future.

### Google: Android CLI and Journeys

**Android CLI** ([docs](https://developer.android.com/tools/agents/android-cli),
[release notes](https://developer.android.com/tools/agents/android-cli/release-notes)):
- **History:** first released 2026-04 and stable at I/O 2026. `android input`
  arrived in October 2026; 1.1 (November) prints JSON results.
- **`android layout`:** "captures the live UI hierarchy of the active screen
  … and outputs it in JSON format", with only interactive elements unless
  `--full` is given ([layout](https://developer.android.com/tools/agents/android-cli/commands/layout)).
- **`android input tap|text|scroll|swipe|key`:** targets by selector:
  "Selectors match against the app's live accessibility node hierarchy".
  `--match=single` "Fails with an error and lists all matching elements".
  Each action waits for the target to stay still for 200 ms, at most
  1000 ms ([input](https://developer.android.com/tools/agents/android-cli/commands/input)).
- **Other commands:** emulator lifecycle, including `start --headless`, and
  a numbered-box screenshot mode (`android screen capture --annotate`).
- **Install:** `brew tap android/tap && brew install android-cli`.
- **Telemetry:** on by default. It collects command names, flag names and
  agent names "such as `GEMINI`, `CLAUDE`, or `CODEX`"; opt out with
  `--no-metrics`.

**Journeys** are natural-language `.journey.xml` tests:
- "To run Journeys from the command line with any agent, use Android CLI"
  ([Journeys](https://developer.android.com/studio/gemini/journeys)).
- Google's own `android-cli` skill tells the agent to use `android layout` /
  `android screen` and adb input. The result is a Markdown report with the
  commands and screenshots ([android/skills](https://github.com/android/skills)).
- There is no deterministic replay.

**Android Studio** hosts outside agents (Claude, Codex) over ACP since
Rabbit 2. It is an MCP client, not a server that drives devices
([blog](https://developer.android.com/blog/posts/ai-agents-android-studio-integration),
[MCP page](https://developer.android.com/studio/gemini/add-mcp-server)).

**Assessment (inferred):** Android CLI is a maintained first-party Android
driver, shaped like mobilecli but using selectors instead of refs. It fails
C1, and nothing documents whether it holds UiAutomation. If it does, it
cannot share an emulator with mobilecli (see the spike).

### AXe: the best iOS-only driver, now GPL

[cameroncooke/AXe](https://github.com/cameroncooke/AXe) 2.2.0 (2026-11-25):
- **How it works:** a Swift CLI on IDB's simulator frameworks, using private
  accessibility APIs. On Xcode 27 it injects touches through CoreDevice's
  HID service, so it needs no helper app and no Simulator.app.
- **Agent mode:** emits `ref|actions|role|label|value` rows and checks that
  the target is unchanged before acting.
- **Speed:** tap 0.08 s; read plus tap about 176 ms through `axe serve`
  ([v2.2.0 release](https://github.com/cameroncooke/AXe/releases/tag/v2.2.0)).
- **License:** **GPL-3.0-only since 2026-11-17**. "Running `axe` to test an
  app does not put that app under the GPL. If you distribute AXe, or
  software that contains AXe's code, you must do so under the GPL"
  ([README](https://github.com/cameroncooke/AXe#license)).
- **Fit (inferred):** calling it as an external tool is fine; bundling it in
  simsquad's formula is not. It is iOS-only, so it fails C1. It is the
  fastest iOS option if simsquad ever splits drivers by platform.

### Appium (XCUITest, UiAutomator2) and appium-mcp

- **Versions:** Appium 4.1.0 (2026-12-09; 4.0 had many breaking changes),
  XCUITest driver 13.9.1, WebDriverAgent 17.2.3 (now in the `appium/appium-ios`
  monorepo, with prebuilt simulator zips), UiAutomator2 driver 10.8.0
  ([XCUITest release](https://github.com/appium/appium-xcuitest-driver/releases/tag/v13.9.1),
  [WDA release](https://github.com/appium/appium-ios/releases/tag/appium-webdriveragent%4017.2.3)).
- **Xcode 27:** the epic closed on 2026-09-20; `isHeadless` works around
  Device Hub ([appium#22368](https://github.com/appium/appium/issues/22368)).
  WDA's nightly suite runs on Xcode 27.2
  ([appium-ios#229](https://github.com/appium/appium-ios/issues/229)).
- **Parallel:** unique `udid`, `wdaLocalPort` and `derivedDataPath` per iOS
  session; unique `systemPort` per Android session
  ([iOS guide](https://appium.github.io/appium-xcuitest-driver/latest/guides/parallel-tests/),
  [Android guide](https://appium.github.io/appium-uiautomator2-driver/latest/guides/parallel-tests/)).
- **Speed:** on an iOS 27.2 simulator, page source took 0.49 s with 25
  links and 2.1 s with 200
  ([appium-ios#174](https://github.com/appium/appium-ios/issues/174)).
- **appium-mcp 3.0.0** ([repo](https://github.com/appium/appium-mcp)):
  - The page source tool returns "full XML inline by default".
  - Element ids come from per-locator find calls.
  - One user measured about 80 calls ≈ "15 million input tokens"
    ([#571](https://github.com/appium/appium-mcp/issues/571)).
  - Test generation is an LLM instruction, not a recorder.
- **Fit (inferred):** Appium is the most capable layer (parity, biometrics,
  real devices) and the heaviest: a Node server, two helper apps and port
  bookkeeping. Its screen state is the least token-efficient. Not worth
  switching to for agent workers.

### Maestro

[mobile-dev-inc/maestro](https://github.com/mobile-dev-inc/maestro) 2.13.0
(2026-11-27), Apache-2.0:
- **Format:** one YAML language for both platforms. It is the only tool
  whose agent actions are themselves a regression format.
- **On this Mac it has open blockers:**
  - iOS 27.2 `inputText` "intermittently kills the driver"
    ([#3757](https://github.com/mobile-dev-inc/maestro/issues/3757)).
  - Its MCP server shares iOS driver port 22087 across simulators, so "MCP
    calls can read and tap the wrong Simulator"
    ([#3611](https://github.com/mobile-dev-inc/maestro/issues/3611)).
  - There is no per-action CLI
    ([#3280](https://github.com/mobile-dev-inc/maestro/issues/3280)).
  - MCP tap tools were dropped in 2.5.0 in favour of running YAML.
- **Speed:** median `tapOn` is 2.51 s on an API 36 emulator and 1.18 s on
  iOS ([#3631](https://github.com/mobile-dev-inc/maestro/issues/3631)).
- **Telemetry:** PostHog analytics on by default
  ([Analytics.kt](https://github.com/mobile-dev-inc/maestro/blob/main/maestro-cli/src/main/java/maestro/cli/analytics/Analytics.kt)).
- **AI commands** go through Maestro Cloud
  ([AI configuration](https://docs.maestro.dev/api-reference/configuration/ai-configuration)).
- **Fit (inferred):** a good *target format* for regression tests (see
  agent-device's Maestro export), and a poor worker driver today.

### One or two lines on the rest

- **mobile-mcp 1.0.21** ([repo](https://github.com/mobile-next/mobile-mcp)):
  an Apache-2.0 MCP wrapper over mobilecli, via Mobilewright. Telemetry
  "via PostHog and Scarf" is on by default. ADR 0002 still holds.
- **argent 0.38.0** ([repo](https://github.com/software-mansion/argent)):
  - iOS and Android through MCP and CLI, with record/replay.
  - Its key binaries are proprietary ("Decompiling, reverse-engineering, or
    redistributing them … is prohibited") and telemetry is on by default.
  - Accessibility only works on simulators argent prepared before boot,
    which clashes with simsquad provisioning
    ([#2396](https://github.com/software-mansion/argent/issues/2396)).
- **MobileBuildMCP 2.7.1** (renamed from XcodeBuildMCP,
  [repo](https://github.com/getsentry/MobileBuildMCP)): pins AXe 1.8.0, has
  open iOS 27.2 "tap succeeds but nothing happens" bugs, and no Android.
- **ios-simulator-mcp 2.2.1** ([repo](https://github.com/joshuayoes/ios-simulator-mcp)):
  idb-based and MCP-only. simsquad just dropped idb.
- **sim-use 0.16.1** ([lycorp-jp/sim-use](https://github.com/lycorp-jp/sim-use)):
  an Apache-2.0 CLI for the iOS Simulator and Android with `tap @N` aliases.
  Small; links IDB frameworks.
- **Midscene.js 1.19.2** ([repo](https://github.com/web-infra-dev/midscene)):
  vision-first and needs a separate grounding model. iOS runs through a WDA
  you build yourself. Its MCP servers are retired. The vendor notes "a
  typical command needs about 1 minute"
  ([skill](https://github.com/web-infra-dev/midscene-skills/blob/main/skills/android-automation/SKILL.md)).
- **Mobilerun (formerly DroidRun) 0.7.5** ([repo](https://github.com/droidrun/mobilerun)):
  - An Android accessibility-service Portal app, which is **AGPL-3.0**
    ([LICENSE](https://github.com/droidrun/mobilerun-portal/blob/main/LICENSE)).
  - Its iOS Portal repo is archived.
  - Telemetry defaults to on, although its docstring says "opt-in"
    ([tracker.py](https://github.com/droidrun/mobilerun/blob/main/mobilerun/telemetry/tracker.py)).
  - It is an agent, not a driver.
- **minitap mobile-use 4.0.0** ([repo](https://github.com/minitap-ai/mobile-use)):
  a LangGraph agent on python-uiautomator2 and idb. It uninstalls Maestro
  because of the UiAutomation clash. An agent, not a driver.
- **AskUI** ([python-sdk](https://github.com/askui/python-sdk)): needs an
  account; the SDK supports Android via ADB, and iOS appears only in an
  Enterprise or Team pricing row.
- **Vercel agent-browser** ([iOS page](https://agent-browser.dev/ios)): iOS
  Safari only, through Appium. No native apps.
- **Arbigent 0.89.0** ([repo](https://github.com/takahirom/arbigent)): its
  own LLM loop on top of Maestro, pinned to Maestro 2.7.0, which predates
  the Xcode 27 fixes.
- **AppClaw** ([repo](https://github.com/appclawhq/AppClaw)): an agent on
  appium-mcp with an `/export` to specs.
- **Gemini computer use** ([docs](https://aistudio.google.com/docs/computer-use)):
  a screenshot-only "mobile" environment with coordinates normalized to
  0–999. A model capability, not a driver.

---

## Whole-concept alternatives

Could something replace simsquad's run pipeline (ticket to Gherkin to
workers to verdict), its provisioning, or both?

| System | iOS / Android | Where devices run | Whose agent | Deterministic output | Price (published) | Replaces |
|---|---|---|---|---|---|---|
| **Revyl** ([docs](https://docs.revyl.com), [proof](https://docs.revyl.com/agents/proof.md)) | Both | Revyl cloud only | Revyl's; "use your own model" in early access | YAML tests | 1,200 free minutes/month, then $0.075/min ([pricing](https://revyl.com/pricing)) | Pipeline + provisioning |
| **Autosana** ([local testing](https://docs.autosana.ai/local-testing.md)) | Both | **Every booted local simulator and emulator**, or its cloud | Autosana's (hosted MCP) | Step cache only | $0 / $500 per month; $0.03 per AI step ([pricing](https://autosana.ai/pricing)) | Pipeline |
| **Momentic** ([iOS simulators](https://momentic.ai/docs/platforms/ios/simulators.md)) | Both | Local Xcode simulators or AVDs, or hosted | Momentic's (local MCP) | `.test.yaml` + cloud step cache | $0 / $500 per month, per-step fees ([pricing](https://momentic.ai/pricing)) | Pipeline |
| **Firebase App Testing agent** ([doc](https://firebase.google.com/docs/app-distribution/android/app-testing-agent)) | **Android only**, preview | Google's devices | Gemini | Cached replay | Free, 200 tests/month/project | Pipeline, Android only |
| **Maestro Cloud** ([pricing](https://www.maestro.dev/pricing)) | Both | Maestro cloud | Your MCP agent locally; AI asserts in the cloud | YAML | $250 per device per month | Provisioning, for flows |
| **MobileBoost**, formerly GPT Driver ([PR testing](https://www.mobileboost.io/pr-testing)) | Both | Their cloud | Theirs (hosted MCP) | pytest + Appium export | Not published; vendor estimate ≈ $2.19 per validation | Pipeline + provisioning |
| **TestMu Kane CLI** ([doc](https://www.testmuai.com/docs/kane-cli-mobile.md)) | Both | Local simulators on Apple Silicon, or cloud real devices | Theirs | `test.md`; Appium export (beta) | $17–199/month; local credit use unclear ([pricing](https://www.testmuai.com/pricing/)) | Pipeline |
| **QA Wolf** ([pricing](https://www.qawolf.com/pricing)) | Both | Their cloud (real iPhones) | Theirs | Not stated | Pack $150/month (annual) | Pipeline + provisioning |
| **Expo EAS Simulator** ([blog](https://expo.dev/blog/introducing-expo-simulators-cloud-simulators-built-for-agents.md)) | Both | Expo cloud | Yours (through agent-device, argent or Appium) | n/a | $0.10/min on paid plans | **Provisioning only** |
| **mobile-agent-testers** ([repo](https://github.com/pierridotite/mobile-agent-testers)) | Both | One device per GitHub Actions runner | Claude Code | Android traces compile to Maestro | Free runners on public repos + model cost ("$0.15 to $0.55 per phone") | Pipeline + provisioning, CI only |

**Gain and loss against "local, one Mac, fresh simulators, your own agents,
free":**

- **Revyl.** Its "proof of changes" takes the PR diff and description and
  returns Passed / Found a problem / Couldn't verify; `revyl agent proof`
  exits 0 / 1 / 2, the same shape as simsquad's verdict.
  - *Gain:* devices off your Mac, a PR bot, a confidence score, and "Atlas"
    app memory (an answer to workers relearning navigation on every run).
  - *Lose:* devices are never local, builds and screens go to Revyl, and you
    pay per minute after the free tier.
- **Autosana.** "Auto-detects … all booted Simulators (via `xcrun simctl`)"
  and "starts a separate session for each (with its own tunnel and Appium
  server)".
  - *Gain:* could run on simsquad-provisioned squads (inferred), with step
    caching and PR comments.
  - *Lose:* your Claude/Codex workers, per-step cost, and squad isolation,
    since it takes *every* booted device (inferred). The docs don't say
    what leaves the machine.
- **Momentic.**
  - *Gain:* tests in the repo, and the "Mo" exploratory agent.
  - *Lose:* AI steps send screenshots and accessibility snapshots to model
    providers even on local runs; traces are "retained indefinitely by
    default" ([AI data use](https://momentic.ai/docs/account/ai-data-use.md)).
    Its QA Bench claim (Mo beats Claude Code) is a web-only vendor
    benchmark.
- **Firebase App Testing agent.**
  - *Gain:* free, hosted, cached replay.
  - *Lose:* no iOS, a preview with no SLA, a 5-minute test timeout, and
    `FLAG_SECURE` screens appear blank.
- **Maestro Cloud.**
  - *Gain:* scale for deterministic flows.
  - *Lose:* it doesn't do agent QA; the AI commands are experimental.
- **mobile-agent-testers.** Closest in spirit; it appeared on 2026-11-16 and
  reached about 4.3k stars in three weeks.
  - *Gain:* horizontal scale on free CI runners, personas, and replay
    without a model.
  - *Lose:* CI only (no local dev loop, scenario 1), GitHub-specific, and no
    squad or context model.
- **Device-farm vendors** (BrowserStack, Sauce Labs, Kobiton, AWS Device
  Farm): MCP servers and AI add-ons for *their* real devices. Useful only
  for the real-device path (C10); no local option.

**Verdict on the whole concept (inferred).** Keep simsquad's model. No
product offers your own agents, free and local, with fresh named squads and
an infra-versus-app verdict. The useful ideas to borrow:

- **App memory** (Revyl Atlas): persist navigation knowledge across runs,
  for example a generated section in `qa/README.md`.
- **Step caching and replay** (Autosana, Momentic, Firebase, Arbigent):
  replay a passing worker's actions and fall back to the agent on drift.
- **One device per CI runner** (mobile-agent-testers) for scenario 2 when
  one Mac runs out of RAM.
- **Cloud provisioning as an optional backend** (Expo EAS Simulator) later,
  if CI needs burst capacity.

---

## Platform direction

### Apple

- **WWDC26 State of the Union:** "the all-new Device Hub replaces
  Simulator"; agents "can even drive your running app. Tap, scroll, swipe
  and type to test it end-to-end". It names Anthropic, OpenAI and Google
  agents ([session 122](https://developer.apple.com/videos/play/wwdc2026/122/)).
  The Device Hub session says: "For scripts and automation, use devicectl"
  ([session 260](https://developer.apple.com/videos/play/wwdc2026/260/)).
- **Xcode 27 added:**
  - the DeviceInteraction tools;
  - the headless MCP preview;
  - watchOS and tvOS verification;
  - `XCUIVoiceOverService`.
- **Xcode 27.3 RC:** "supports writing UI tests with Swift Testing and
  `XCUIAutomation`". Apple announced no agent-run recorder.
- **We could not confirm** the WWDC26 lab claim that the accessibility tree
  is returned. Apple's own skill shows a text hierarchy with `hitPoint`s,
  which is close: element labels and frames, but no refs.

### Google

- **Android CLI stable at I/O 2026.** Google named Claude Code and Codex
  ([I/O recap](https://android-developers.googleblog.com/2026/05/17-things-android-developers-google-io.html)).
  October's Dev Summit added Claude/Codex plugins and device streaming, and
  demoed Claude Code running "each journey on a separate device running in
  parallel"
  ([Dev Summit post](https://developer.android.com/blog/posts/android-dev-summit-26-developer-tools-performance)).
  That was a demo, not a benchmark.
- **Studio brings agents in (ACP); it doesn't export device control (no
  MCP server).** Firebase's agent stays Android-only and in preview.
- **Emulator:** from 36.6.11, API 37 phone AVDs "require a strict minimum
  of 4GB of RAM"; 37.3.10 fixed "Severe UI and performance lag on macOS
  caused by App Nap"
  ([emulator release notes](https://developer.android.com/studio/releases/emulator)).
  Inferred: about 4–5 API 37 emulators on a 32 GB Mac, before iOS
  simulators.
- **The one-UiAutomation rule still holds in AOSP main:** "Only one may be
  registered at a time"
  ([UiAutomationManager.java](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/main/services/accessibility/java/com/android/server/accessibility/UiAutomationManager.java)).

### What it implies for building on a third-party driver (inferred)

1. **The design is validated.** Both vendors now ship "CLI or MCP plus a
   skill, one agent per device, screenshot plus hierarchy". simsquad's
   pipeline is the shape the platforms expect, not a workaround.
2. **Parity is the third-party driver's job.** Apple won't drive Android
   and Google won't drive iOS. One cross-platform `worker.md` needs mobilecli
   or an equal (agent-device, Appium). Expect this for years.
3. **Every Xcode major breaks iOS drivers for weeks.** Xcode 27 broke
   mobilecli (1.0.13 hang), AXe
   ([#71](https://github.com/cameroncooke/AXe/issues/71)), Maestro
   ([#3701](https://github.com/mobile-dev-inc/maestro/issues/3701)),
   MobileBuildMCP (still broken) and argent
   ([#1176](https://github.com/software-mansion/argent/issues/1176)).
   simsquad's `skill status` minimum-version gate is the right defence. Add
   a "known-good with Xcode N" line per release.
4. **Device state is moving into first-party CLIs** (`devicectl device
   simulate/settings`, `adb emu`, Android CLI). simsquad should own these
   verbs rather than wait for drivers.
5. **Revisit Apple's tools at the Xcode 28 betas** (WWDC 2027). Re-check
   three things: concurrent sessions, element refs, and whether physical
   devices return.

---

## Staying with mobilecli: a fair assessment

### Strengths

- **Parity (C1):** one command set across the iOS simulator, Android
  emulator and both kinds of real device
  ([README](https://github.com/mobile-next/mobilecli)).
- **Agent-native (C4):** `snapshot` / `dump ui --format text` gives a text
  tree with `@eN` refs. Recent releases trimmed it:
  - System UI is left out on Android (1.0.23);
  - field values appear after a colon (1.0.24);
  - `io fill` was added (1.0.21).

  ADR 0002's case for a shell CLI over MCP is echoed independently:
  - Mobilewright's agent CLI docs: "the agent runs short shell commands
    instead of calling structured MCP tools";
  - Google ships Android CLI as a CLI plus a skill;
  - Callstack leads with a CLI and offers MCP beside it.
- **Parallel (C3):** each simulator's agent gets its own port
  (`DEVICEKIT_LISTEN_PORT` in
  [`simulator_process_test.go`](https://github.com/mobile-next/mobilecli/blob/main/internal/devices/simulator_process_test.go)).
  1.0.27 fixed port checks "on 127.0.0.1, where agents listen".
- **Reliability (C5):** **verified locally** on 1.0.27. The agent installs
  in about 11 s, and every command the worker uses was tested OK. Android 16
  was read in 3 s with no install.
- **Maintenance (C8), cadence:**
  - 15 releases from 2026-09-21 to 2026-12-10;
  - 309 commits from June to December 2026;
  - outside contributors in most releases;
  - a fix shipped for every Xcode 27 break found.

  Sources: `git log` and [releases](https://github.com/mobile-next/mobilecli/releases).
- **Telemetry (C8):** a grep of the Go source at `51b36e2` (2026-12-10)
  finds no telemetry or analytics code.
  - Network endpoints: GitHub releases, for the iOS agent zip with a pinned
    SHA-256.
  - `app.mobilenext.ai` OAuth and `wss://api.mobilenext.ai/ws`, used by the
    `auth` and `remote` (cloud device) commands; inferred from the call
    sites.

  Telemetry lives in the wrappers: mobile-mcp and Mobilewright, both
  "PostHog and Scarf", on by default.
- **Beyond taps (C9):** `device location`, `orientation`, `settings apply
  --animations=off --appearance=dark`, `fold`, VoiceOver (iOS 27+), app
  clear (which resets permissions), webviews, logs and crashes. There is
  **no biometrics** (**verified locally**).
- **Real devices (C10):** yes. iOS needs a development provisioning
  profile.
- **Deterministic path (C11):** Mobilewright 1.x on the same engine.

### Risks

- **Bus factor.** One maintainer has 537 of the ~600 commits by the top
  contributors ([contributors](https://github.com/mobile-next/mobilecli/graphs/contributors)).
  The vendor is a startup selling a device cloud (`remote allocate`,
  [Mobile Next Cloud](https://mobilenext.ai/cloud)). Inferred: the free CLI
  is funnel and engine for that business. That keeps it alive while the
  business is, and makes its direction the vendor's.
- **License (FSL-1.1-ALv2).**
  - Permitted Purpose is "any purpose other than a Competing Use", and
    Competing Use means "making the Software available to others in a
    commercial product or service" that substitutes for it or for the
    licensor's other products ([LICENSE](https://github.com/mobile-next/mobilecli/blob/main/LICENSE)).
  - simsquad is free and MIT, and its tap downloads the official zip, so
    simsquad's use reads as permitted.
  - The risk would be a *paid hosted* simsquad service competing with Mobile
    Next Cloud (inferred; not legal advice).
  - Each version becomes Apache-2.0 two years after release: 1.0.27 on
    2028-12-10.
  - GitHub's API reports the license as `NOASSERTION`, which can trip
    automated license scanners.
- **Per-device helper app.**
  - iOS needs an XCTest runner per simulator, fetched from GitHub on first
    use (network). Xcode majors break it until mobilecli ships a fix.
  - One more process per device to time out. In dry run 002, the app sat on
    its splash screen after `agent install`.
  - On Android, the DeviceServer holds the device's only UiAutomation and
    "suppresses other accessibility services while it runs"
    ([#568](https://github.com/mobile-next/mobilecli/issues/568)).
- **Open issues that touch simsquad directly:**
  - [#629](https://github.com/mobile-next/mobilecli/issues/629) and
    [#454](https://github.com/mobile-next/mobilecli/issues/454): with the
    *same Flutter app* on two simulators, `dump ui --device B` returns A's
    screen. simsquad installs the same build on N simulators by design, so
    **Flutter projects would get wrong dumps**.
  - [#447](https://github.com/mobile-next/mobilecli/issues/447): `io text`
    silently does nothing on an iOS simulator (reported on 1.0.9 and Xcode
    16.4; still open).
  - [#621](https://github.com/mobile-next/mobilecli/issues/621): the Android
    dump includes invisible views.
  - [#507](https://github.com/mobile-next/mobilecli/issues/507) and
    [#557](https://github.com/mobile-next/mobilecli/issues/557):
    real-device problems with two iPhones and with iOS 27.2 agent readiness.
- **Issue trend.** About 10 to 13 new issues a month since September
  (11 / 13 / 8, plus 10 in the first ten days of December); 30 open issues,
  67 counting PRs.
- **Tokens per screen are unmeasured.** No vendor figure was found for
  mobilecli; measure it (spike 1).

### mobilecli against the best alternative, per criterion

| Criterion | mobilecli | Best alternative | Who wins |
|---|---|---|---|
| C1 parity | Yes | agent-device, Appium (yes) | Tie with agent-device |
| C2 headless | Yes | All | Tie |
| C3 parallel | Per-simulator ports; N untested past dry runs | Appium (documented ports), agent-device (sessions) | Tie (inferred) |
| C4 interface | CLI, text tree, refs | agent-device (CLI + refs + settle diffs, ~420 tokens per read, vendor figure) | Unclear until measured |
| C5 iOS 27.2 | **Verified locally** | AXe, agent-device (actively fixed, open edge bugs) | mobilecli (only one verified here) |
| C5 Android 36/37 | **Verified locally** (Android 16) | agent-device (measured on API 36) | Tie |
| C6 speed | Unmeasured | AXe 0.08 s tap (iOS only); agent-device 52 ms tap on Android, ~770 ms on iOS | Unknown |
| C7 setup | Go binary via brew; network on first iOS use | AXe (no helper); Android CLI (one binary) | mobilecli, among parity tools |
| C8 license / telemetry | FSL; no telemetry | agent-device MIT, no analytics | agent-device |
| C8 maintenance | Weekly releases; one main maintainer | agent-device (near-daily, more churn); Appium (most mature) | Appium on maturity; mobilecli on stability |
| C9 beyond taps | No biometrics | agent-device (all five rows) | agent-device |
| C10 real devices | Yes | Appium (most mature) | Appium |
| C11 deterministic | Via Mobilewright | Maestro YAML; agent-device `.ad` → Maestro | Tie |

**Bottom line (inferred):** staying is right on the evidence. Switching
would trade a driver verified on this exact machine for one whose wins (C8
license, C9 controls, C11 export) are real but either secondary or fixable
around mobilecli. That holds if simsquad owns the device-state verbs and
Mobilewright covers export. Reopen the question if any of these happens:
- mobilecli stalls for more than one Xcode cycle;
- the FSL becomes a blocker for a commercial user;
- the spike shows agent-device using clearly fewer tokens, or being more
  reliable, on the same screens.

---

## Next spikes

None of these were run for this report. Each states how to run it and what
to decide from it. Use a dedicated squad name, and keep simsquad's `--out`
convention.

### 1. Head-to-head driver spike: mobilecli vs agent-device (and Android CLI on Android)

**Goal:** measure tokens per screen state, latency per action, and
first-use cost, on the same app screens.

```sh
# Two iOS sims and two Android emulators, headless. Each driver gets its own
# device per platform, because both Android drivers need the device's only
# UiAutomation connection.
simsquad deploy --name driver-spike \
  --ios-spec 'iPhone 17:iOS 27.2:2' \
  --android-spec 'pixel_7:system-images;android-36;google_apis;arm64-v8a:2' \
  --ios-repo <ios repo> --android-repo <android repo> --out /tmp/driver-spike.json > /dev/null
simsquad devices --name driver-spike --ready

npm install -g agent-device@0.22.0          # pin; the docs suggest a nightly tag
agent-device doctor
agent-device prepare ios-runner --platform ios   # pre-build the runner; time it
```

On three screens (login, a long list, a form), for each driver:

```sh
# mobilecli (device A of each platform)
time mobilecli dump ui --device "$MOBILE_A" --format text > mcli-$SCREEN.txt
time mobilecli io tap --device "$MOBILE_A" @e5

# agent-device (device B of each platform), one named session per device
agent-device open <bundle id> --platform ios --udid "$UDID_B" --session ios-b
agent-device open <package> --platform android --serial emulator-5556 --session android-b
time agent-device snapshot -i --session ios-b > ad-ios-$SCREEN.txt
time agent-device snapshot -i --session android-b > ad-android-$SCREEN.txt
time agent-device press @e5 --settle --session ios-b

wc -c mcli-*.txt ad-*.txt   # bytes as a token proxy; or use a token-counting API on the files
```

Then run the same Gherkin feature twice per driver with real workers, and
compare pass rate, wall time and worker token usage from `worker.log`.

**Decide:** switch only if agent-device wins on tokens *and* reliability,
not on features alone.

### 2. Pre-install the iOS agent in `deploy`, and test offline behaviour

```sh
time mobilecli agent install --device <udid>   # after simsquad's install step
mobilecli agent status --device <udid>
ls -la ~/.mobilecli/                           # is the devicekit zip cached? (inferred location: MOBILECLI_HOME)
# With the network off, install on a second fresh simulator: does it fail?
```

**Decide:** move `agent install` into `deploy` (iOS, after install), and
document whether the first deploy needs network.

### 3. Device-state verbs in simsquad, built on first-party tools

Already **verified locally**:

```sh
xcrun devicectl device settings biometrics --enable   # plus the device selector, as in today's check
xcrun devicectl device simulate biometrics --success  # or --failure
adb -s emulator-5554 shell locksettings set-pin 1111  # then enroll a fingerprint in Settings
adb -s emulator-5554 emu finger touch 1
```

Then prototype `simsquad device <biometrics|location|appearance|permission>
--name X --device Y …`. Each one shells out to `devicectl` or `simctl` on
iOS, and to `adb emu`, `cmd uimode` or `pm grant` on Android. Add these
verbs to the worker's allow-list.

**Decide:** whether simsquad's verb surface (and contract) grows, or the
commands just go into `worker.md`.

### 4. Apple headless MCP: parallel sessions

Use a disposable macOS user, or a time when nothing else runs.

```sh
sudo xcrun mcp-server enable          # or --unsafe-always-allow-all-agents on a dedicated machine only
xcrun mcp-server status
# in a scratch folder:
claude mcp add --transport stdio xcode -- xcrun mcpbridge
```

Start two `claude -p` processes at once, with `--allowedTools
'mcp__xcode__*'`:
- each calls `DeviceInteractionStartSession` with a different simulator
  UDID;
- then `DeviceInteractionSynthesize` / `DeviceEventSynthesize` with an
  empty command, to capture;
- then `t x y` taps.

Record:
- whether the sessions interfere;
- whether any approval prompt appears;
- latency per call;
- hierarchy file size.

Clean up with `xcrun mcp-server stop` and `sudo xcrun mcp-server disable`.

**Decide:** whether Apple's path is viable for parallel headless workers.
It is iOS-only either way.

### 5. Android CLI on a squad emulator, and the UiAutomation clash

```sh
brew tap android/tap && brew install android-cli
android layout --device emulator-5554 --pretty --no-metrics   # check flag placement with android -h
android input tap 'text=Sign in' --device emulator-5554 --no-metrics
# Clash test on ONE emulator:
mobilecli dump ui --device <avd name> --format text   # mobilecli's DeviceServer takes UiAutomation
android layout --device emulator-5554 --no-metrics    # does it fail with "already registered"?
mobilecli daemon stop                                 # hands the device back
```

**Decide:** whether Android CLI can be a fallback on the same squad, or
needs its own devices.

### 6. Mobilewright: from agent run to regression test

```sh
npm install -g @mobilewright/cli@1.1.0
export DO_NOT_TRACK=1
mobilewright-cli -s w1 --device <udid> launch <bundle id>
mobilewright-cli -s w1 snapshot
mobilewright-cli -s w1 tap e9          # collect each "### Ran Mobilewright code" block
```

Paste the collected lines into a `@mobilewright/test` spec, then run it
against the squad:

```sh
npx mobilewright test --workers 2
```

**Decide:** whether a passing worker should also emit a `replay.spec.ts`
next to `result.json`, as an optional artifact.

### 7. Capacity on this Mac

Deploy squads of 2, 4 and 6 mixed devices. Measure:
- dump latency under load;
- `memory_pressure`;
- whether workers time out.

API 37 AVDs need at least 4 GB each.

**Decide:** the documented default and maximum squad size. Mobilewright's
docs say "typically 2–4" simulators per Mac.

### 8. (Optional) Autosana local mode against a simsquad squad

Dismiss other squads first: it picks up *every* booted device. Then run
`autosana up` and `autosana run <flow> --local`
([docs](https://docs.autosana.ai/local-testing.md)).

**Decide:** whether a hosted agent finds things our workers miss, at its
per-step price.

---

## Searched but not found

- **Apple:**
  - any Apple document listing the Xcode MCP tool names, the
    `interactionCommand` grammar or the hierarchy schema (only the built-in
    skill has them);
  - any statement on concurrent DeviceInteraction sessions;
  - per-action timing or token figures;
  - terms specific to the tools;
  - the WWDC26 lab statement that the accessibility tree is returned;
  - a WWDC26 session on recording agent runs as UI tests.
- **Google:**
  - an official adb or emulator MCP server;
  - Android Studio acting as an MCP server for outside agents;
  - how `android layout` / `android input` reach the hierarchy;
  - the Android CLI binary's license;
  - token figures per screen state;
  - an iOS guide for the Firebase App Testing agent (the URL returns 404);
  - any export of Journeys or App Testing agent runs to Espresso or
    UI Automator code;
  - any Android 16/17 API allowing more than one UiAutomation client;
  - official guidance on emulators per Mac below API 37.
- **mobilecli:**
  - any published token count or latency per action;
  - a documented maximum number of simulators per daemon.
- **agent-device:** a documented maximum of parallel devices.
- **Appium and Maestro:**
  - Android per-tap latency for Appium;
  - absolute tokens per screen for appium-mcp or Maestro `inspect_screen` on
    a typical app;
  - a Maestro "export MCP session to flow" feature;
  - any official cap on simulators per Mac.
- **Vision agents:** location, permission or biometrics commands in
  Midscene, Mobilerun or mobile-use; token or latency data for them.
- **Commercial:**
  - MobileBoost price list;
  - testRigor, Drizz, Quash and Sauce AI prices;
  - a local-device option for Revyl;
  - what Autosana sends to its cloud during local runs;
  - whether Momentic or Kane CLI charge for local runs (Kane's sources
    conflict);
  - an AWS Device Farm agent or MCP;
  - Waldo's 2026 status.
- **Named but not found:** "QuickTap"; an open-source GPT Driver SDK; an
  official "Detox MCP".

---

## Sources

Read on 2026-12-10.

**Local (maintainer's Mac, read-only):**
- Xcode 27.2 built-in skill `device-interaction`, exported with `xcrun
  agent skills export`.
- `xcrun mcp-server` subcommands and `status` output; `xcrun mcpbridge`
  help.
- mobilecli 1.0.27 runs on iOS 27 and Android 16.
- `devicectl` biometrics and `adb emu finger` checks.
- mobilecli source at commit `51b36e2` (cloned): `internal/commands/agent.go`,
  `internal/rpc/rpc.go`, `internal/cli/auth.go`, `internal/devices/*`.
- mobilewright source (cloned): `README.md`, `CHANGELOG.md`, `ROADMAP.md`,
  `docs/src/**`.

**mobile-next**
- https://github.com/mobile-next/mobilecli (README, LICENSE, releases
  1.0.13–1.0.27, issues 447, 454, 507, 557, 568, 601, 621, 629)
- https://github.com/mobile-next/mobile-mcp (README, release 1.0.21, issues 438, 573)
- https://github.com/mobile-next/mobilewright
- https://github.com/mobile-next/devicekit-ios

**Apple**
- https://developer.apple.com/documentation/xcode-release-notes/xcode-27-release-notes
- Xcode 27.1, 27.2 and 27.3 RC release notes (`developer.apple.com/tutorials/data/documentation/xcode-release-notes/*.json`)
- https://developer.apple.com/documentation/xcode-release-notes/xcode-26_3-release-notes
- https://developer.apple.com/documentation/xcode/giving-external-agents-access-to-xcode
- WWDC26 sessions https://developer.apple.com/videos/play/wwdc2026/122/, /258/, /259/, /260/, /8005/
- https://github.com/artemnovichkov/xcode-tools-docs (tool captures for 27.2 and 27.3)
- https://github.com/artemnovichkov/xcode-skills, https://github.com/superagents-lab/xcode27-skills
- https://blakecrosley.com/blog/xcode-headless-mcp-server-permissions
- https://mehmetbaykar.com/posts/how-to-run-xcode-27-mcp-server-headless-with-claude-code/
- https://github.com/alumnium-hq/alumnium

**iOS drivers**
- https://github.com/cameroncooke/AXe (README, v2.2.0 release, issues 71, 76, 100, 106, 110)
- https://github.com/getsentry/MobileBuildMCP (releases v2.7.0 and v2.7.1, issues 537, 569, 570, 573, 575)
- https://github.com/software-mansion/argent (README, supported-platforms, tools and telemetry docs, issues 1176, 2123, 2396)
- https://github.com/joshuayoes/ios-simulator-mcp
- https://github.com/lycorp-jp/sim-use

**Google / Android**
- https://developer.android.com/tools/agents/android-cli
- https://developer.android.com/tools/agents/android-cli/release-notes
- https://developer.android.com/tools/agents/android-cli/commands/layout
- https://developer.android.com/tools/agents/android-cli/commands/input
- https://developer.android.com/tools/agents/android-cli/commands/screen
- https://developer.android.com/tools/agents/android-cli/commands/emulator
- https://developer.android.com/tools/agents/android-cli/journeys
- https://developer.android.com/studio/gemini/journeys
- https://developer.android.com/studio/gemini/add-mcp-server
- https://developer.android.com/studio/releases
- https://developer.android.com/studio/releases/emulator
- https://developer.android.com/studio/run/emulator-console
- https://developer.android.com/studio/run/emulator-commandline
- https://developer.android.com/tools/adb
- https://developer.android.com/reference/android/app/UiAutomation
- https://developer.android.com/jetpack/androidx/releases/test-uiautomator
- https://android.googlesource.com/platform/frameworks/base/+/refs/heads/main/services/accessibility/java/com/android/server/accessibility/UiAutomationManager.java
- https://android.googlesource.com/platform/frameworks/base/+/refs/heads/main/services/core/java/com/android/server/UiModeManagerService.java
- https://github.com/android/skills, https://github.com/android/android-cli-plugin
- https://android-developers.googleblog.com/2026/05/17-things-android-developers-google-io.html
- https://developer.android.com/blog/posts/android-cli-now-stable-1-accelerate-developing-for-android-using-any-agent
- https://developer.android.com/blog/posts/android-dev-summit-26-developer-tools-performance
- https://developer.android.com/blog/posts/ai-agents-android-studio-integration
- https://firebase.google.com/docs/app-distribution/android/app-testing-agent
- https://firebase.google.com/support/release-notes/cli
- https://aistudio.google.com/docs/computer-use

**Cross-platform drivers and agents**
- https://github.com/callstack/agent-device (README; docs commands.md, installation.md, sessions.md, replay-e2e.md, known-limitations.md; snapshot-bridge and snapshot-helper READMEs; performance evidence files; issues 4570, 4646, 5240, 5444, 5504)
- https://www.callstack.com/blog/how-we-optimized-agent-device-for-mobile-app-automation
- Appium:
  - releases: https://github.com/appium/appium/releases/tag/appium%404.0.0, https://github.com/appium/appium/releases/tag/appium%404.1.0, https://github.com/appium/appium-xcuitest-driver/releases/tag/v13.9.1, https://github.com/appium/appium-ios/releases/tag/appium-webdriveragent%4017.2.3
  - issues: https://github.com/appium/appium/issues/22368, https://github.com/appium/appium-ios/issues/174, https://github.com/appium/appium-ios/issues/229, https://github.com/appium/appium-xcuitest-driver/issues/3184
  - guides: https://appium.github.io/appium-xcuitest-driver/latest/guides/parallel-tests/, https://appium.github.io/appium-uiautomator2-driver/latest/guides/parallel-tests/
  - execute-methods docs for both drivers
- https://github.com/appium/appium-mcp (README, v3.0.0, issues 290, 571)
- https://github.com/mobile-dev-inc/maestro (release cli-2.13.0, CHANGELOG, issues 3280, 3611, 3631, 3684, 3694, 3701, 3757, 3797, source files McpMaestroSessionManager.kt and Analytics.kt); https://docs.maestro.dev/getting-started/maestro-mcp; https://docs.maestro.dev/reference/commands-available; https://docs.maestro.dev/api-reference/configuration/ai-configuration
- https://github.com/takahirom/arbigent, https://github.com/appclawhq/AppClaw
- https://github.com/web-infra-dev/midscene, https://www.midscenejs.com/platforms/ios, https://midscenejs.com/mcp
- https://github.com/droidrun/mobilerun, https://github.com/droidrun/mobilerun-portal, https://github.com/droidrun/ios-portal
- https://github.com/minitap-ai/mobile-use, https://minitap.ai/benchmark
- https://github.com/askui/python-sdk, https://agent-browser.dev/ios
- https://github.com/pierridotite/mobile-agent-testers

**Commercial systems**
- Revyl: https://docs.revyl.com, https://docs.revyl.com/agents/proof.md, https://docs.revyl.com/verify/own-model.md, https://revyl.com/pricing, https://github.com/RevylAI/revyl-cli
- Autosana: https://docs.autosana.ai/local-testing.md, https://docs.autosana.ai/mcp-setup.md, https://autosana.ai/pricing
- Momentic: https://momentic.ai/docs/platforms/ios/simulators.md, https://momentic.ai/docs/account/ai-data-use.md, https://momentic.ai/docs/reliability/step-cache.md, https://momentic.ai/pricing
- Maestro: https://www.maestro.dev/pricing, https://maestro.dev/blog/mobile-ui-testing-with-coding-agents
- MobileBoost: https://www.mobileboost.io/pr-testing, https://docs.mobileboost.io/api/mcp.md
- TestMu: https://www.testmuai.com/docs/kane-cli-mobile.md, https://www.testmuai.com/pricing/
- QA Wolf: https://www.qawolf.com/pricing
- BrowserStack: https://www.browserstack.com/docs/browserstack-mcp-server/tools/ai-agents
- Sauce Labs: https://docs.saucelabs.com/sauce-ai/ai-authoring/
- Kobiton: https://docs.kobiton.com/ai/mcp/
- AWS Device Farm: https://docs.aws.amazon.com/devicefarm/latest/developerguide/history.md
- Expo: https://expo.dev/blog/introducing-expo-simulators-cloud-simulators-built-for-agents.md, https://docs.expo.dev/preview/eas-simulator/introduction.md
