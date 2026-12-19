package goinfo

import "testing"

func TestParseGoVersionNumberPrerelease(t *testing.T) {
	tests := []struct {
		input      string
		wantMajor  int
		wantMinor  int
		wantPatch  int
		wantPreRel bool
	}{
		{"1.26.0", 1, 26, 0, false},
		{"1.26.3", 1, 26, 3, false},
		{"1.27rc2", 1, 27, 0, true},
		{"1.27beta1", 1, 27, 0, true},
		{"1.27alpha1", 1, 27, 0, true},
	}
	for _, tt := range tests {
		v, err := ParseGoVersionNumber(tt.input)
		if err != nil {
			t.Fatalf("ParseGoVersionNumber(%q) error: %v", tt.input, err)
		}
		if v.Major != tt.wantMajor || v.Minor != tt.wantMinor || v.Patch != tt.wantPatch || v.Prerelease != tt.wantPreRel {
			t.Errorf("ParseGoVersionNumber(%q) = %+v, want Major=%d Minor=%d Patch=%d Prerelease=%v",
				tt.input, v, tt.wantMajor, tt.wantMinor, tt.wantPatch, tt.wantPreRel)
		}
	}
}
