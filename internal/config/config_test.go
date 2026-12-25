package config

import "testing"

func TestUpdatesCheckEnabled(t *testing.T) {
	on, off := true, false
	cases := []struct {
		name       string
		setting    *bool
		hasDesktop bool
		want       bool
	}{
		{"desktop default", nil, true, true},
		{"server default", nil, false, false},
		{"desktop opted out", &off, true, false},
		{"server opted in", &on, false, true},
	}
	for _, tc := range cases {
		if got := (Config{CheckForUpdates: tc.setting}).UpdatesCheckEnabled(tc.hasDesktop); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCloneConfigDoesNotShareCheckForUpdates(t *testing.T) {
	on := true
	src := Config{CheckForUpdates: &on}
	out := cloneConfig(src)
	*out.CheckForUpdates = false
	if !*src.CheckForUpdates {
		t.Fatal("clone aliases CheckForUpdates")
	}
}
