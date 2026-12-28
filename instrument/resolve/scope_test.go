package resolve

import "testing"

func TestPkgRecorderHasRefs(t *testing.T) {
	var nilRec *PkgRecorder
	if nilRec.HasRefs() {
		t.Errorf("nil PkgRecorder must not have refs")
	}
	cases := []struct {
		name string
		rec  *PkgRecorder
		want bool
	}{
		{"empty", &PkgRecorder{}, false},
		{"numVars", &PkgRecorder{NumVars: 1}, true},
		{"mockRef", &PkgRecorder{Names: map[string]*NameRecorder{"F": {HasMockRef: true}}}, true},
		{"varTrap", &PkgRecorder{Names: map[string]*NameRecorder{"V": {HasVarTrap: true}}}, true},
		{"namesHavingMock", &PkgRecorder{Names: map[string]*NameRecorder{"F": {NamesHavingMock: map[string]bool{"X": true}}}}, true},
		{"emptyNames", &PkgRecorder{Names: map[string]*NameRecorder{"F": {}}}, false},
		{"nilNameRecorder", &PkgRecorder{Names: map[string]*NameRecorder{"F": nil}}, false},
	}
	for _, tc := range cases {
		if got := tc.rec.HasRefs(); got != tc.want {
			t.Errorf("%s: HasRefs() = %v, want %v", tc.name, got, tc.want)
		}
	}
}
