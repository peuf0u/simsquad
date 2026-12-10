package ios

import "testing"

func TestEnrolledState(t *testing.T) {
	cases := map[string]bool{
		"com.apple.BiometricKit.enrollmentChanged 1\n": true,
		"com.apple.BiometricKit.enrollmentChanged 0\n": false, // a fresh boot
		"": false,
		"com.apple.BiometricKit.enrollmentChanged 10\n": false,
	}
	for in, want := range cases {
		if got := enrolledState(in); got != want {
			t.Errorf("enrolledState(%q) = %v, want %v", in, got, want)
		}
	}
}
