# Driver spike: mobilecli against agent-device, Apple's Xcode tools, Maestro and Android CLI

Spike date: 2026-12-10. This runs "Next spikes" 1, 4 and 5 from the desk
research, [2026-12-agent-device-tooling.md](2026-12-agent-device-tooling.md),
on the maintainer's Mac. The question: does any driver beat mobilecli for
simsquad's workers?

**How to read this.** **Measured** marks numbers and behaviour from this
spike's own runs. **Inferred** marks our reasoning. Tables hold only
measured values. Token counts are estimates: bytes ÷ 4. No tokenizer was
used. Raw data (JSON lines per action, every screen read, screenshots) was
kept in the session scratchpad, not in the repo.

---

## TL;DR

**Recommendation: keep mobilecli. Don't switch drivers, and never use two
drivers on one Android device at the same time.**

- mobilecli passed every run on both platforms: 5/5 alone, 10/10 with two
  devices at once. Reads always showed the right device.
- On Android it was the fastest driver: 3.4 s of driver time per task.
  agent-device took 4.5 s and Maestro 21.5 s.
- On iOS it came second: 10.4 s per task. agent-device took 8.8 s, Apple
  11.7 s and Maestro 16.7 s.
- Its screen reads are mid-sized. One iOS task read about 3,800 tokens
  (est.), and one Android task about 7,400.

**agent-device 0.22.0 is still the runner-up.**
- Measured upsides: fastest iOS driver, and 3× smaller reads than mobilecli
  on iOS (5× on Android). It passed 5/5 alone and 10/10 in parallel.
- Measured gap: its compact Android snapshot drops a preference row's
  value. The About screen showed "Android version" without "16". Reading
  the value took a 39 KB raw snapshot, about 9,800 tokens (est.).
- It also costs a Node daemon, files in `~/.agent-device`, and a switched
  Android keyboard.
- Not a switch on this evidence. Re-test it on a real app with real
  workers.

**The other three are not candidates for workers yet.**
- **Apple's Xcode 27.2 tools work, and are parallel-safe.** But reads are
  7× mobilecli's size (about 28,000 tokens per task, est.). They tap by
  coordinates only and are iOS-only. Each agent binary needs sudo approval,
  and a session outlives its client and locks the simulator.
- **Maestro MCP reads the wrong simulator in parallel on iOS.** All 10
  pairs failed on 2.5.1 and on 2.13.0 (issue #3611). It is also the
  slowest driver.
- **Google's Android CLI failed 4 of 5 runs** with default flags. Its
  layout command waits for an idle screen, and the About screen never goes
  idle. It also holds the device's UiAutomation connection for minutes
  after its last command.

**Maestro for the QA team:** yes, agent runs can produce Maestro YAML,
because every Maestro MCP action already is a Maestro command. But the
flows from the agent's calls failed when replayed. They passed only after
a human-style hardening pass. Treat them as drafts.

**Found on the way.** mobilecli runs one daemon per user, and a client of
a different version replaces it. That stops every emulator's device
server. On this Mac, Homebrew's mobilecli is 1.0.13, below simsquad's
minimum of 1.0.27. A live simsquad run used it during the spike, and it
replaced the spike's 1.0.27 daemon (see "mobilecli").

---

## Setup

| Item | Value |
|---|---|
| Mac | macOS 27.2.1 (26B131), Apple Silicon, 14 cores, 48 GB |
| Xcode | 27.2 at `/Applications/Xcode-27.2.0.app` |
| iOS devices | 2 × iPhone 17, runtime `com.apple.CoreSimulator.SimRuntime.iOS-27-2`, named `spike-ios-1`, `spike-ios-2` |
| Android devices | 2 × AVD `pixel_9`, `system-images;android-36.1;google_apis_playstore;arm64-v8a` (Android 16), named `spike-and-1`, `spike-and-2`, booted with simsquad's flags (`-no-snapshot-save -no-window -no-boot-anim -gpu swiftshader_indirect`) on ports 5610 and 5612 |
| mobilecli | 1.0.27, release binary (not Homebrew's 1.0.13, which hangs on iOS 27) |
| agent-device | 0.22.0 from npm, installed into the scratchpad, Node 24.13.0, `AGENT_DEVICE_STATE_DIR` in the scratchpad |
| Apple | `xcrun mcpbridge` from Xcode 27.2, server "xcode-tools" 25464, 54 tools, driven by a small stdlib Python MCP client |
| Maestro | 2.5.1 (Homebrew, untouched) and 2.13.0 (release zip, SHA-256 checked, own `user.home`), `MAESTRO_CLI_NO_ANALYTICS=1` on every run |
| Android CLI | 1.1.17123800 (`android`, from the `android-commandlinetools` cask), `--no-metrics` on every call but the first (see "Housekeeping") |

The host was busy. Android Studio's Gradle and another simsquad run were
working throughout. The load average was between 86 and over 800 during
the parallel runs. Parallel timings are noisy for that reason.

## Method

The task ran on Settings: `com.apple.Preferences` on iOS and
`com.android.settings` on Android. Each run had six steps:

1. Launch Settings.
2. Read the screen.
3. Open General → About (on Android, About emulated device) and read the OS
   version.
4. Go back.
5. Type `wifi` into the Settings search field.
6. Take a screenshot.

A run passed only if all three checks held:
- the version read was 27.2 or 16;
- the search field's value read back as `wifi`;
- the screenshot file existed.

One Python harness drove all drivers the same way, the way an agent would:
read, find the target in the read, act, read again.
- It waited 2 s after each action to stand in for the agent's thinking
  time.
- It accepted the Settings root screen only after two identical reads.
- It force-stopped Settings (and Android's settings search app) before
  each run.

The 2 s wait and the double read were added after mobilecli mis-tapped on
iOS (see "Failures").

"Driver time" is the sum of the driver's own call times in a run. It
leaves out the 2 s waits. That makes it the fairest speed number here.
Wall time per run was 25 to 41 s, mostly waiting.

Each driver did 5 runs on device 1. The parallel check had two phases,
each with 5 simultaneous read pairs:
- device A on the home screen and device B in Settings;
- A on the Settings root and B on a subpage.

A pair counted as correct only if each read showed its own device's
screen. Then the full task ran 5 times on both devices at once.

---

## iOS results

5 runs each on `spike-ios-1`. Medians, with p90 in brackets where it
matters. All values **measured**.

| Driver | Task | Driver time / run | Read time | Bytes per read | Reads per task, est. tokens | Tap | Back | Type | Launch | Screenshot | Targets |
|---|---|---|---|---|---|---|---|---|---|---|---|
| mobilecli 1.0.27 | 5/5 | 10.4 s | 0.34 s (0.48) | 2,383 (1,187–3,715) | 15.3 KB ≈ 3,800 | 0.68 s | 0.67 s | 1.42 s | 0.18 s | 0.28 s, 182 KB, 1206×2622 | `@eN` refs, positional |
| agent-device 0.22.0 | 5/5 | 8.8 s | 0.15 s (0.23) | 694 (590–1,156) | 5.0 KB ≈ 1,260 | 0.19 s | 0.71 s | 2.11 s (`fill`) | 2.03 s | 0.61 s, 36 KB, 402×874 | `@eN` refs per snapshot |
| Apple, Xcode 27.2 | 5/5 | 11.7 s | 0.19 s (0.24) | 16,239 (10,529–29,842) | 112 KB ≈ 28,000 | 0.97 s | 0.79 s | 0.56 s | 4.12 s | 0.15 s, 62 KB, 402×874 | x,y points (`hitPoint`) |
| Maestro 2.5.1 MCP | 5/5 | 16.7 s | 0.46 s (0.58) | 7,407 (4,397–13,237) | 51.6 KB ≈ 12,900 | 1.16 s | 1.79 s | 1.49 s | 0.89 s (6.44) | 0.49 s, 123 KB, 919×2000 | text/id selectors or points |
| Maestro 2.13.0 MCP | 5/5 | 19.1 s | 0.18 s (0.48) | 7,407 (4,397–13,237) | 51.6 KB ≈ 12,900 | 2.71 s | 2.61 s | 2.12 s | 2.28 s | 0.22 s, 115 KB | text/id selectors or points |

"Reads per task" adds one read per screen state, seven in all: root,
General, About, General again, root again, search, and search after
typing. Harness retries are left out.

Per screen (bytes, run 2):

| Screen | mobilecli | agent-device | Apple | Maestro |
|---|---|---|---|---|
| Settings root | 2,405 | 694 | 16,239 | 7,407 |
| General | 1,689 | 643 | 12,154 | 5,660 |
| About | 2,238 | 612 | 14,799 | 6,918 |
| Search, focused | 3,715 | 1,156 | 29,842 | 13,237 |
| Search, typed | 1,187 | 590 | 10,529 | 5,309 |

Apple's read is a 705 B JSON reply with file paths, plus the hierarchy text
file the agent must then open. Both are counted. Each Apple action also
returns a fresh capture. **Inferred:** an agent can skip separate reads
after actions, which saves calls but not bytes.

## Android results

5 runs each on `spike-and-1` (Android CLI on `spike-and-2`). Medians. All
values **measured**.

| Driver | Task | Driver time / run | Read time | Bytes per read | Reads per task, est. tokens | Tap | Back | Type | Launch | Swipe/scroll | Screenshot | Targets |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| mobilecli 1.0.27 | 5/5 | 3.4 s | 0.20 s (0.60) | 5,914 (2,369–6,473) | 29.6 KB ≈ 7,400 | 0.16 s | 0.04 s | 0.04 s | 0.14 s | 1.03 s | 0.10 s, 169 KB, 1080×2424 | `@eN` refs, positional |
| agent-device 0.22.0 | 5/5 | 4.5 s | 0.15 s (0.40) | 1,036 (471–1,348) | 6.0 KB ≈ 1,500, plus a 39 KB raw read ≈ 9,800 for the version | 0.27 s | 0.25 s | 0.18 s | 1.21 s | 0.54 s | 0.18 s, 167 KB, 1080×2424 | `@eN` refs per snapshot |
| Maestro 2.5.1 MCP | 5/5 | 21.5 s | 0.45 s (0.87) | 11,868 (8,785–29,652) | 99.9 KB ≈ 25,000 | 3.70 s | 1.60 s | 2.56 s | 3.78 s | 1.83 s | 0.61 s, 139 KB, 891×2000 | text/id selectors or points |
| Android CLI 1.1 | 1/5 (defaults) | n/a | 0.8–1.5 s | ~6,400; search screens 19.5–23.8 KB | n/a | 1.1–2.2 s | 2.1–6.0 s | 1.6–3.3 s | none (used adb) | 2.9 s (`scroll --until`) | 1.3–2.3 s, ~191 KB, 1080×2424 | selectors (`text=`, `resource-id`) |

Android CLI ran from a shell script, not the harness, so its numbers are
ranges. The 4 failures: `layout` on About errored after 4–6 s with
`Could not obtain idle state … com.android.settings:id/content_parent …
Re-run layout with '--no-idle'`. The ticking Uptime row keeps the screen
busy. `layout --full` failed the same way. With `--no-idle`, the About read
took 0.71 s, came to 5.8 KB, and showed the version in 3 of 3 tries. The
typed text read back as `wifi` in all 5 runs.

## Parallel use

Two devices per platform at once. All values **measured**.

| Driver | iOS reads (10 pairs) | iOS full task, both devices | Android reads (10 pairs) | Android full task, both devices |
|---|---|---|---|---|
| mobilecli 1.0.27 | 10/10 | 10/10 | 10/10 | 10/10 (9/10 on the first try; see "Failures") |
| agent-device 0.22.0 | 10/10 | 10/10 | 10/10 | 10/10 |
| Apple, one `mcpbridge` per device | 10/10 | 10/10 | n/a | n/a |
| Maestro 2.5.1, one MCP process per device | **0/10**: A got B's screen | not run | **0/10**: A got `Failed to inspect screen: UNAVAILABLE` | not run |
| Maestro 2.13.0 | **0/10**: A got B's screen | not run | 10/10 | 10/10 |
| Android CLI | n/a | n/a | not tested | not tested |

Driver time per run, alone and then in parallel (medians). The parallel
runs coincided with the heaviest host load, so treat the slowdowns as an
upper bound:

| Driver | iOS | Android |
|---|---|---|
| mobilecli | 10.4 → 11.2 s | 3.4 → 6.3 s |
| agent-device | 8.8 → 9.1 s | 4.5 → 15.8 s; `open` 1.2 → 7.4 s, worst run 51 s |
| Apple | 11.7 → 18.7 s | n/a |
| Maestro 2.13.0 | not run | 18.6 s |

**Maestro on iOS (measured).** Device A's reads came back byte-identical to
B's (7,407 / 10,154 bytes). That is upstream issue #3611: one driver port,
22087, shared by all simulators. It is still open, and 2.13.0 still
behaves this way. 2.6.0's changelog promised parallel iOS simulators.

**Maestro on Android (measured).** 2.5.1 uses fixed port 7001, so the
second device's MCP fails. 2.13.0 picks a random port and passes.

**Apple, one bridge holding two sessions (measured).** Both sessions
started (0.01–0.05 s). The home-screen session read the home screen 3 of
3 times. The other session read Settings. I checked one file by hand,
because the automatic check looked for the wrong marker.

---

## First-use cost

All values **measured**.

| Driver | Install | iOS first use | Android first use |
|---|---|---|---|
| mobilecli 1.0.27 | One binary | Without its agent, the first dump fails after 33 s: "agent is not installed". `agent install` takes 11.5 s per simulator, then the first dump 7.3 s and later dumps 0.3–0.9 s. simsquad's `deploy` now does the install. | No install. First dump 3.5–4.4 s, later 0.2–0.5 s. |
| agent-device 0.22.0 | npm: 18 s, 1 package, 7 MB; needs Node | First `open` 18.4 s, including a one-time "Building Apple runner" (cached in `~/.agent-device`) | First `open` 13.6 s: installs two helper APKs (IME and snapshot) and switches the keyboard to its own IME |
| Apple, Xcode 27.2 | Ships with Xcode. Needs `sudo xcrun mcp-server enable`, then a sudo approval per agent | `initialize` 0.37 s, `tools/list` 2.65 s, `StartSession` 2.46 s, once approved | n/a |
| Maestro | 2.5.1 from Homebrew; the 2.13.0 zip is 350 MB; needs Java | First `inspect_screen` 8.45 s (driver start); a new MCP process takes about 6 s | Not timed separately |
| Android CLI 1.1 | Homebrew cask; the first run unpacks 63 MB to `~/.android/bin/android-cli` | n/a | First `layout` 5.98 s ("Installing layout instrumentation server"), later 1.1–1.25 s |

## The Android UiAutomation clash

An Android device has one UiAutomation connection. Every driver here
needs it, and whoever takes it first wins. All values **measured** on one
emulator.

| Holds it first | Then tries | Result | How the holder lets go |
|---|---|---|---|
| mobilecli (its `DeviceServer`) | agent-device `snapshot` | Fails after ~10.7 s: "Android snapshot helper output could not be parsed"; the instrumentation "Process crashed" | `adb -s <serial> shell pkill -f com.mobilenext.mobilecli.DeviceServer`; or 30 min idle; or `mobilecli daemon stop`, which hits every device |
| agent-device 0.22 (open session) | mobilecli `dump ui` | Fails after 10.7 s: "no XML content found in uiautomator dump" | `agent-device close --session <name>`, which also restores Gboard; its IME helper process stays |
| mobilecli | Maestro `inspect_screen` | Fails at once: "Failed to inspect screen: UNAVAILABLE" | as above |
| Maestro (MCP process exited) | mobilecli | Works; the device server restarts in 3.2 s. Maestro leaves no process or package behind | Maestro lets go when its process exits |
| Android CLI (its `InstrumentationServer`, still alive 5+ min after the last command) | mobilecli | Fails after ~11 s | `adb -s <serial> shell am force-stop com.android.cli.interact.instrumentation` |
| mobilecli | Android CLI `layout` | Fails in 0.9 s: "Error communicating with instrumentation server: Error reading response from server". mobilecli keeps working | as above |

**On iOS there was no clash (measured).** agent-device ran its 5/5 on a
simulator where mobilecli's agent was still running. Apple's tools later
ran 5/5 there with both other runners still alive. I didn't test two
drivers sending commands to one simulator at the same moment.

mobilecli also leaves `adb forward` entries
(`tcp:… localabstract:mobilecli-server`), about 5 per emulator. They go
away with the emulator.

---

## Failures and errors

Every failure seen, including ad-hoc tries outside the counted runs. All
**measured**.

**mobilecli**
- **Wrong taps on iOS before the harness waited for stable screens.**
  - A dump taken right after a tap was mid-animation, so `@e18` "About"
    opened Dictionary.
  - A tap on "General" opened "Optimizing Search and Siri". On a fresh
    iOS 27 simulator, Settings adds that row about 3 s after launch, which
    pushes General down.
  - Refs are positional and resolved against a fresh dump at tap time. The
    source says "there is no staleness tracking", so a ref taken from an
    older read lands on whatever now sits in that slot.
- **Android typos.** Once, ad hoc, `io text` typed "wiffi" for "wifi" in
  4.5 s through Gboard. The screenshot confirmed it. It didn't recur in the
  counted runs.
- **One failed dump after a swipe**, ad hoc: "no XML content found in
  uiautomator dump". The daemon log also shows "device server did not start
  within 5s … falling back to uiautomator" three times, during the clash
  tests.
- **Device names.** Android devices go by AVD name (`spike-and-1`), not by
  serial. `emulator-5610` gave "device not found".
- **The 9/10 parallel Android run was the harness's fault.** A settings
  search screen (from `com.google.android.settings.intelligence`) survived
  the force-stop of Settings. After the harness also force-stopped that
  app, the rerun passed 10/10.

**agent-device**
- On Android, the compact `snapshot -i` and the full `snapshot` show
  "Android version" without its value "16". `get text` returns "", and
  `snapshot -s` shows only the title. Only `snapshot --raw` (39 KB) has
  the value.
- On iOS, a snapshot needs an app session. Reading the home screen took
  `open com.apple.springboard`.
- It writes `~/.agent-device` (10 MB: the Apple runner build, logs, device
  claims) even with `AGENT_DEVICE_STATE_DIR` set elsewhere.
- **No failures in the counted runs.**

**Apple**
- Until approval, every tool, even `XcodeListTemplates`, returned "This
  agent isn't approved to use Xcode's tools yet. Call XcodeOpenWorkspace or
  XcodeNewProject first…". `XcodeNewProject` blocked until my 60 s
  timeout. Both raised pending approvals for the agent and the folder.
- Reusing a session name after `EndSession` is refused: "This session
  identifier is currently in use or was recently used. To recover, try a
  different one."
- **A session outlives its client.** A script that exited without
  `EndSession` left both simulators locked: "The target device is already
  in use by a different session with key '…'. If that session is no longer
  needed, stop it first and retry." A new bridge process ended them by key.
  Any client can end any session if it knows the key.
- Every action writes a hierarchy file, a screenshot, a thumbnail and a
  log to `$TMPDIR/ActionArtifacts`. That came to 1,264 files and 40 MB
  for about 316 calls. Nothing cleans them up.
- **No failures in the counted runs.**

**Maestro**
- Parallel iOS reads go to the wrong device (2.5.1 and 2.13.0).
- 2.5.1's parallel Android reads failed with "UNAVAILABLE".
- 2.5.1's `list_devices` returned 8.5 KB. It included the attached
  physical phone, and listed each spike simulator twice, as "simulator"
  and as "real".
- Flows built from the agent's calls failed on replay (see the Maestro
  section).

**Android CLI**
- `layout` fails on screens that never go idle, unless `--no-idle` is set:
  4 of 5 runs.
- There is no launch command; I launched with `adb`.

---

## Driver notes

### mobilecli 1.0.27

- **Measured:** the most reliable and the fastest on Android. One binary,
  no runtime.
- **The daemon is shared, and swaps itself on a version mismatch
  (measured).** The daemon lives at `~/.mobilecli/daemon.sock`, one per
  user. A client of another version shuts it down and starts its own
  (`internal/daemon/ensure.go:51`: "Restarting daemon … version
  mismatch"). Shutdown runs a hook that stops the Android device server
  on every emulator.
  - At 21:43:47 a simsquad worker run on this Mac called Homebrew's
    mobilecli 1.0.13. That replaced the spike's 1.0.27 daemon and stopped
    the device servers on both spike emulators.
  - Earlier today, before the spike started at about 20:30, the log shows
    the two versions trading places five times.
  - **Inferred:** two mobilecli versions on one machine will interrupt each
    other's workers. That covers concurrent users (scenario 4) and an old
    Homebrew copy next to a new one.
  - `mobilecli daemon stop` also stops the daemon for everyone. simsquad
    doesn't call it today.
- The iOS agent is also tied to the client's version. Per
  `internal/commands/agent.go:117`, a different version uninstalls and
  reinstalls it. **Inferred:** a simulator shared by two versions would
  reinstall the agent back and forth. Not tested.

### agent-device 0.22.0

- **Measured:**
  - the smallest reads: 3× smaller than mobilecli on iOS, about 5× on
    Android when no raw read is needed;
  - the fastest iOS reads and presses;
  - fully parallel-correct.
- `press … --settle` returns a diff of what changed. In one measured try,
  About with `--settle` took 1.61 s and returned 1,068 B that already held
  "iOS Version, 27.2". That saves a read per action. Its press time without
  `--settle` was 0.19 s, against the 0.77 s the desk research quoted from
  its docs.
- Refs carry a snapshot generation (`-sN`). Its docs describe that as the
  guard against stale refs, the gap mobilecli has. **Not tested here.**
- **Costs:**
  - the Android value gap (above);
  - a Node daemon per state folder;
  - home-folder writes;
  - a keyboard switch on Android (restored on `close`);
  - a 7.4 s median `open` under parallel load on Android.

### Apple's Xcode 27.2 DeviceInteraction tools

- **The setup gate (measured).** Headless mode was already enabled. The
  first session call raised two pending approvals:
  - agent `<pending-agent-id>` "simsquad-spike — signed BMM5U3QVKW
    org.python.python";
  - folder `<pending-folder-id>`.

  The maintainer approved them during the spike, and they now show as
  permitted agent `<agent-id>` and folder
  `<folder-id>`. After that, workspace-less
  sessions worked ("Open workspaces: none").
  - **Inferred:** approval is tied to the calling binary's signature, so
    `claude` and `codex` would each need their own sudo approval.
    Unattended CI would need `--unsafe-always-allow-all-agents`.
- **The real tool names differ from Apple's skill (measured).** The action
  tool is `DeviceInteractionSynthesize`, not the skill's
  `DeviceEventSynthesize`. `StartSession` returns `interactionSessionKey`,
  but `Synthesize` takes `interactSessionKey`.
  - Commands are strings: `t x y` to tap, and `sender keyboard kbd <text>`
    to type, which must come last in a chain.
  - `activationBundleId` launches an app: 4.1 s median.
- **The tool tells the agent to spawn subagents (measured).** The
  `StartSession` reply says: "To interact with the session, you MUST spawn
  a SUBAGENT using the device-interaction skill … All interaction events
  MUST be performed by a subagent."
  - **Inferred:** a simsquad worker is already that subagent. A `claude -p`
    worker may obey and spawn another, which costs tokens.
- **Parallel works (measured):**
  - 10/10 read pairs and 10/10 tasks with one bridge per worker;
  - one bridge holding two sessions also kept them apart.
- **Reads (measured):**
  - a deep accessibility tree, 10–30 KB per screen;
  - coordinates, identifiers and labels, but no refs;
  - an action response carries only file paths, so the agent must open the
    files.
- **Verdict (inferred):** viable for one-off iOS debugging inside Xcode
  projects. For simsquad's workers it costs about 7× mobilecli's tokens,
  covers one platform, and adds sudo steps per agent.

### Maestro MCP (2.5.1 and 2.13.0)

- Tools, 2.5.1: `list_devices`, `take_screenshot`, `run` (inline YAML,
  files or a folder), `inspect_screen` (compact JSON), `cheat_sheet`
  (needs a cloud login), and three cloud tools. 2.13.0 adds
  `open_maestro_viewer` and `describe_cloud_run`.
- **Measured:** every action is a `run` of YAML commands. Taps by text
  need regex escaping (`About\ emulated\ device`). The slowest driver on
  both platforms. Reads 3–4× mobilecli's. Wrong-device reads on parallel
  iOS.
- Without an explicit home, 2.5.1's MCP touched `~/.maestro/sessions` (an
  empty file). It didn't touch `~/.maestro/tests`.

### Android CLI 1.1

- `layout` returns JSON with bounds, centres, text and resource ids, and it
  waits for the screen to go idle. `input tap|text|scroll|key` take
  selectors such as `text=Search Settings`. There are no refs.
- **Measured:** slower than mobilecli on every action. It fails on
  always-changing screens unless `--no-idle` is set. Its instrumentation
  server stays alive for 5+ minutes, and in that time it blocks mobilecli
  on that device.
- `--no-metrics` works, although `android -h` doesn't list it.
- **Inferred:** fine for a developer at a terminal; wrong as a fallback
  inside a squad.

---

## Maestro for a QA team that writes Maestro flows

The question: when agents test the app, can their runs leave Maestro YAML
that the QA team keeps?

**What the agent produces (measured).** Through Maestro MCP, each action an
agent takes is already a Maestro command sent to `run`. Appending the calls
in order gives a flow. I built one flow per platform from the harness's
calls, verbatim, and ran both with `maestro test` (Homebrew 2.5.1,
separate home folder, analytics off).

| Flow | Result | Why |
|---|---|---|
| Android, as the agent ran it | **Failed** | `scroll` right after launch did nothing (the screenshot shows the list at the top), then `About\ emulated\ device` wasn't found |
| iOS, as the agent ran it | **Failed** | `tapOn: "General"` hit the late "Optimizing Search and Siri" row (screenshot), then About wasn't found |
| Android, hardened | **Passed**, 20.7 s | |
| iOS, hardened | First try failed at About; **passed 2 of 2** (27.7 s, 27.9 s) after one more fix | |

The hardening was the same work a QA engineer does on a recorded flow:
- `launchApp: stopApp: true` for a clean start;
- `scrollUntilVisible` instead of blind scrolls;
- ids instead of labels on iOS (`com.apple.settings.general`,
  `com.apple.settings.general.about`, `BackButton`);
- `assertVisible` where the agent had only looked;
- an optional wait for the transient row
  (`extendedWaitUntil … id: com.apple.settings.spotlightIndexingProgress,
  optional: true`).

One point tap stayed: the iOS search field at `50%,94%`. A layout change
would break it.

**What this means (inferred).**
- **Agent output is a draft, not a regression test.** The agent recovers
  from timing and layout surprises by reading again. The replayed flow
  can't. It also replays the agent's detours and mistakes.
- **To make flows the team can keep,** a hardening step and a gate are
  needed. Have the worker write the flow at the end of a passing run, with
  ids, `scrollUntilVisible` and asserts. Then run `maestro test` on a fresh
  device of the same squad. Keep only flows that pass twice. That fits
  simsquad's run folder and report as one more artifact. It doesn't need
  Maestro as the worker's driver.
- **Don't make Maestro MCP the worker driver.** It reads the wrong
  simulator in parallel on iOS, it is the slowest, and its reads are large.
  The QA team's Homebrew 2.5.1 also can't drive two Android devices at
  once through MCP (fixed port 7001).
- **Other routes, not tested:**
  - agent-device can record runs and export Maestro YAML, but only with
    the extra plugins `@agent-device/maestro` and `@agent-device/replay`;
  - Mobilewright (desk research) records Playwright-style code, not
    Maestro.

---

## Recommendation

**Keep mobilecli as the only driver for both platforms.** On this evidence
nothing beats it overall.
- It never failed a counted run, and it stayed correct in parallel.
- It is the fastest on Android and close to the fastest on iOS.
- Its reads sit in the middle.

The desk research's rule was to switch only if a driver wins on tokens
*and* reliability. agent-device wins on tokens and ties on reliability,
but it hides Android preference values, which a QA worker needs to read.

**Don't combine drivers on a device.** On Android the second driver fails
until the first lets go.
- **Inferred:** using agent-device for iOS and mobilecli for Android would
  save about 2,500 tokens per iOS task here. It would cost two driver
  sections in `worker.md`, two install paths and Node. Not worth it until a
  real-app run shows a bigger gap.

**Small changes for simsquad (inferred from the measurements):**
1. **`worker.md`: re-read after the screen changes, before using a ref.**
   Refs are positional. iOS Settings showed late rows that move targets
   after the first read.
2. **One mobilecli version per machine.**
   - The shared daemon swaps on a version mismatch and stops every
     emulator's device server.
   - Homebrew's mobilecli here is 1.0.13, below simsquad's minimum
     (`mobilecliMinimum = "1.0.27"` in `internal/cli/skill_status.go`).
   - A live simsquad run used it during the spike.
   - Upgrade the Homebrew copy (the maintainer's call). Consider having
     `deploy` or the run refuse a PATH mobilecli below the minimum, not
     only `skill status`.
3. **Never stop the mobilecli daemon from simsquad.** It hits every squad.
   To free one Android device, use
   `adb -s <serial> shell pkill -f com.mobilenext.mobilecli.DeviceServer`.
4. **If a worker ever falls back to another Android driver,** it must first
   free UiAutomation with the release commands in the clash table.

**Watch:**
- **agent-device.** Re-run spike 1's second half: real app, Gherkin
  feature, real workers, `worker.log` token counts. Check first whether
  0.23+ shows Android preference values in `snapshot -i`.
- **Apple's tools.** Revisit if Apple adds refs, a compact hierarchy or
  per-session approval without sudo.
- **Maestro #3611** (iOS parallel) for the QA team's own parallel runs.

---

## Not tested

- Apple's tools on a real app inside an Xcode workspace
  (`StartWorkspaceSession`, `InstallAndRun`), and the folder approval's
  purpose.
- The agent-device Maestro export and replay plugins.
- mobilecli on Flutter screens (#629). Settings is native.
- Android CLI in parallel, and its Journeys.
- Real LLM workers. The harness stands in for an agent, so token numbers
  are read sizes, not worker usage.
- Two drivers acting on one iOS simulator at the same moment.

## Housekeeping

- **Devices.**
  - Created: `spike-ios-1` (3CDA5FC3-…), `spike-ios-2` (F6085C5C-…),
    `spike-and-1`, `spike-and-2`.
  - All four were shut down and deleted. `simctl list devices` shows no
    `spike` device, and `emulator -list-avds` no `spike` AVD.
  - Nobody else's simulator, emulator or AVD was touched, and Device Hub
    stayed open.
- **Processes stopped:**
  - the agent-device daemon ("Daemon stopped (graceful)");
  - the mobilecli daemon;
  - `xcrun mcp-server stop`, which left it "not running";
  - every Maestro and `mcpbridge` process;
  - both emulators, via `adb -s emulator-5610|5612 emu kill`.
- **The daemon stop hit another session.** That `mobilecli daemon stop`
  reached the shared daemon, which by then was the other session's 1.0.13
  (see "mobilecli"). Its next command restarted it within a second
  (21:57:02 in `~/.mobilecli/daemon.log`).
- **Removed:** `~/.agent-device` (created by the spike) and the spike's
  1,264 files in `$TMPDIR/ActionArtifacts`.
- **Left on the machine:**
  - `~/.android/bin/android-cli` (63 MB) and `~/.android/cli`. The first
    `android --version` ran without `--no-metrics`, so it may have sent one
    usage event. That broke the "metrics off" instruction once. The spool
    was empty afterwards.
  - `~/.maestro/sessions`, touched by Maestro 2.5.1.
  - **Xcode MCP permissions granted for the spike.**
    - The permitted agent is the Python interpreter's signature.
      **Inferred:** any Python process presenting it may now use Xcode's
      tools without a prompt.
    - The permitted folder is a scratchpad path.
    - To revoke both (the ids are in `sudo xcrun mcp-server status`):
      ```sh
      sudo xcrun mcp-server deny <agent-id>
      sudo xcrun mcp-server deny <folder-id>
      ```
