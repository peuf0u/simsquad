// Package ios orchestrates iOS-side build and provisioning. It owns the
// xcodebuild invocation, Info.plist parsing for CFBundleIdentifier, and the
// simctl calls that create, boot, install onto, wipe and show simulators.
//
// Nothing in this package writes to stdout — the JSON contract is owned by
// internal/cli. Progress events go through internal/progress.
package ios
