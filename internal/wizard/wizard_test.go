package wizard

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/peuf0u/simsquad/internal/config"
	"github.com/peuf0u/simsquad/internal/contract"
	"github.com/peuf0u/simsquad/internal/discover"
)

func TestRenderProjectTOMLGolden(t *testing.T) {
	t.Parallel()

	state := wizardState{
		iosScheme:  "MyApp",
		gradleTask: ":app:assembleDevDebug",
		testContext: map[string]string{
			"user": "alice",
			"api":  "staging",
		},
		iosSpecs: []contract.IosSpec{
			{Device: "iPhone 17", Runtime: "iOS 26.4", Count: 2},
			{Device: "iPhone 16 Pro", Runtime: "iOS 26.1", Count: 1},
		},
		androidSpec: []contract.AndroidSpec{
			{
				Device: "pixel_7",
				Image:  "system-images;android-34;google_apis;arm64-v8a",
				Count:  1,
				Target: contract.TargetEmulator,
			},
			{Device: "physical", Image: "physical", Count: 1, Target: contract.TargetPhysical},
		},
	}

	// Context keys are emitted in alphabetised order so this golden stays stable.
	want := `[project]
ios_scheme = "MyApp"
android_gradle_task = ":app:assembleDevDebug"

[context]
api = "staging"
user = "alice"

[[ios.sims]]
device = "iPhone 17"
runtime = "iOS 26.4"
count = 2

[[ios.sims]]
device = "iPhone 16 Pro"
runtime = "iOS 26.1"
count = 1

[[android.sims]]
device = "pixel_7"
image = "system-images;android-34;google_apis;arm64-v8a"
count = 1
target = "emulator"

[[android.sims]]
device = "physical"
image = "physical"
count = 1
target = "physical"
`
	got, err := renderProjectTOML(state)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("renderProjectTOML() =\n%s\nwant:\n%s", got, want)
	}
}

// TestWriteStateFailsOnUnencodableAgentTable: an [agent] table that can't
// be encoded fails equip instead of being silently dropped from the file.
func TestWriteStateFailsOnUnencodableAgentTable(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	state := wizardState{projectKept: keptSettings{agent: map[string]any{"bad": func() {}}}}
	if _, err := writeState(dir, state, true); err == nil || !strings.Contains(err.Error(), "[agent]") {
		t.Fatalf("writeState err = %v, want an [agent] encode error", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "simsquad.toml")); err == nil {
		t.Error("simsquad.toml written without its [agent] table")
	}
}

func TestRunEquipWizardShowLoadsExistingConfig(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "simsquad.toml"), `[project]
ios_scheme = "MyApp"
android_gradle_task = ":app:assembleDebug"

[[ios.sims]]
device = "iPhone 17"
runtime = "iOS 26.4"
count = 1
`)
	writeFile(t, filepath.Join(dir, "simsquad.local.toml"), `[project]
ios_repo = "../myapp-ios"
android_repo = "../myapp-android"
`)

	res, err := RunEquipWizard(Options{CWD: dir, Show: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Wrote {
		t.Fatal("RunEquipWizard(show) wrote files")
	}
	if res.Summary.ConfigDir != dir {
		t.Fatalf("ConfigDir = %q, want %q", res.Summary.ConfigDir, dir)
	}
	if got := res.Summary.Project["ios_scheme"]; got != "MyApp" {
		t.Fatalf("ios_scheme = %q", got)
	}
	wantIOS := []contract.IosSpec{{Device: "iPhone 17", Runtime: "iOS 26.4", Count: 1}}
	if !reflect.DeepEqual(res.Summary.IOS, wantIOS) {
		t.Fatalf("IOS = %+v, want %+v", res.Summary.IOS, wantIOS)
	}
}

// A pre-0.5.0 [env] section still loads, as context.
func TestRunEquipWizardLoadsLegacyEnvSection(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "simsquad.toml"), `[project]
ios_scheme = "App"
android_gradle_task = ":app:assembleDebug"

[env]
user = "alice"
api = "staging"
`)
	res, err := RunEquipWizard(Options{CWD: dir, Show: true})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"user": "alice", "api": "staging"}
	if !reflect.DeepEqual(res.Summary.Context, want) {
		t.Fatalf("Summary.Context = %+v, want %+v", res.Summary.Context, want)
	}
}

func TestRunEquipWizardAppendFlagsRewriteConfig(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "simsquad.toml"), `[project]
ios_scheme = "MyApp"
android_gradle_task = ":app:assembleDebug"
`)

	res, err := RunEquipWizard(Options{
		CWD: dir,
		AddIOS: []contract.IosSpec{
			{Device: "iPhone 16 Pro", Runtime: "iOS 26.1", Count: 2},
		},
		AddAndroid: []contract.AndroidSpec{
			{
				Device: "pixel_7",
				Image:  "system-images;android-34;google_apis;arm64-v8a",
				Count:  1,
				Target: contract.TargetEmulator,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Wrote {
		t.Fatal("RunEquipWizard(add flags) did not write files")
	}
	data, err := os.ReadFile(filepath.Join(dir, "simsquad.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`device = "iPhone 16 Pro"`,
		`runtime = "iOS 26.1"`,
		`image = "system-images;android-34;google_apis;arm64-v8a"`,
	} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("simsquad.toml missing %q:\n%s", want, string(data))
		}
	}
}

func TestPreferredAndroidImagesPutsDottedAPILast(t *testing.T) {
	t.Parallel()

	got := preferredAndroidImages([]discover.AndroidImage{
		{Identifier: "system-images;android-36.1;google_apis_playstore;arm64-v8a"},
		{Identifier: "system-images;android-34;google_apis;arm64-v8a"},
	})
	if got[0].Identifier != "system-images;android-34;google_apis;arm64-v8a" {
		t.Fatalf("first image = %q", got[0].Identifier)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureGitignoreEntryIsIdempotent(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), ".gitignore")
	if err := os.WriteFile(path, []byte("bin/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ensureGitignoreEntry(path, "simsquad.local.toml"); err != nil {
		t.Fatal(err)
	}
	if err := ensureGitignoreEntry(path, "simsquad.local.toml"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "bin/\nsimsquad.local.toml\n"
	if string(data) != want {
		t.Fatalf(".gitignore = %q, want %q", string(data), want)
	}
}

func TestRunEquipWizardPreservesAgentTables(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "simsquad.toml"), `[project]
ios_scheme = "MyApp"

[agent]
worker_model = "team-model"
test_squad = "qa-shared"
`)
	writeFile(t, filepath.Join(dir, "simsquad.local.toml"), `[project]
ios_repo = "."

[agent]
worker_model = "my-model"
`)

	if _, err := RunEquipWizard(Options{
		CWD:    dir,
		AddIOS: []contract.IosSpec{{Device: "iPhone 17", Runtime: "iOS 26.4", Count: 1}},
	}); err != nil {
		t.Fatal(err)
	}

	project := readTestFile(t, filepath.Join(dir, "simsquad.toml"))
	for _, want := range []string{"[agent]", `worker_model = "team-model"`, `test_squad = "qa-shared"`, `device = "iPhone 17"`} {
		if !strings.Contains(project, want) {
			t.Fatalf("simsquad.toml missing %q:\n%s", want, project)
		}
	}
	if strings.Contains(project, "my-model") {
		t.Fatalf("local [agent] leaked into simsquad.toml:\n%s", project)
	}
	local := readTestFile(t, filepath.Join(dir, "simsquad.local.toml"))
	if !strings.Contains(local, `worker_model = "my-model"`) || strings.Contains(local, "team-model") {
		t.Fatalf("simsquad.local.toml [agent] not preserved as-is:\n%s", local)
	}
}

// TestRunEquipWizardPreservesBiometrics: equip has no field for
// [project].biometrics but rewrites both files, so it must carry the key,
// true or false, back into the file that set it. A local false overriding
// a committed true must survive, or the save turns biometrics back on.
func TestRunEquipWizardPreservesBiometrics(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name          string
		project       string
		local         string
		want          bool
		wantInProject string
		wantInLocal   string
	}{
		{"project true", "biometrics = true\n", "", true, "biometrics = true", ""},
		{"local true", "", "biometrics = true\n", true, "", "biometrics = true"},
		{"local false over project true", "biometrics = true\n", "biometrics = false\n", false,
			"biometrics = true", "biometrics = false"},
		{"unset", "", "", false, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "simsquad.toml"), "[project]\nios_scheme = \"MyApp\"\n"+c.project)
			writeFile(t, filepath.Join(dir, "simsquad.local.toml"), "[project]\nios_repo = \".\"\n"+c.local)

			if _, err := RunEquipWizard(Options{
				CWD:    dir,
				AddIOS: []contract.IosSpec{{Device: "iPhone 17", Runtime: "iOS 26.4", Count: 1}},
			}); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Biometrics() != c.want {
				t.Errorf("Biometrics() = %v after save, want %v", cfg.Biometrics(), c.want)
			}
			for file, want := range map[string]string{"simsquad.toml": c.wantInProject, "simsquad.local.toml": c.wantInLocal} {
				got := readTestFile(t, filepath.Join(dir, file))
				if want == "" && strings.Contains(got, "biometrics") || want != "" && !strings.Contains(got, want) {
					t.Errorf("%s = %q, want biometrics line %q", file, got, want)
				}
			}
		})
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// equip --show masks a context key whose name marks it a secret.
func TestRunEquipWizardShowMasksSecretNamedContext(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "simsquad.toml"), `[project]
ios_scheme = "App"
android_gradle_task = ":app:assembleDebug"

[context]
user = "alice"
Password = "hunter2"
`)
	res, err := RunEquipWizard(Options{CWD: dir, Show: true})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"user": "alice", "Password": contract.SecretMask}
	if !reflect.DeepEqual(res.Summary.Context, want) {
		t.Fatalf("Summary.Context = %+v, want %+v", res.Summary.Context, want)
	}
}

// Every key and string equip writes is TOML: a dotted or spaced context key
// stays one key, and control characters in values and project paths survive
// the next load (strconv.Quote's \a and \v aren't TOML escapes).
func TestEquipSaveRoundTripsKeysAndValuesAsTOML(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	state := wizardState{
		iosRepo:     "ios\vrepo",
		androidRepo: "android \"repo\"",
		iosScheme:   "My\aApp",
		gradleTask:  ":app:assemble\x7fDebug",
		testContext: map[string]string{"api.url": "https://staging\a", "test user": "al\vice"},
	}
	if _, err := writeState(dir, state, true); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatalf("load after save: %v", err)
	}
	for key, want := range map[string]string{
		"project.ios_repo":            state.iosRepo,
		"project.android_repo":        state.androidRepo,
		"project.ios_scheme":          state.iosScheme,
		"project.android_gradle_task": state.gradleTask,
	} {
		if got := cfg.GetString(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if ctx, _ := cfg.Context(); !reflect.DeepEqual(ctx, state.testContext) {
		t.Errorf("Context() = %q, want %q", ctx, state.testContext)
	}
}
