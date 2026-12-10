// Package android builds Android apps and provisions emulators: the
// Gradle/aapt2 invocation, APK selection, SDK binary discovery (anything
// that needs to know where avdmanager/sdkmanager/adb/aapt2/emulator live on
// the host), emulator boot and install, and the faked fingerprint sensor.
//
// Nothing in this package writes to stdout — the JSON contract is owned by
// internal/cli. Progress events go through internal/progress.
package android
