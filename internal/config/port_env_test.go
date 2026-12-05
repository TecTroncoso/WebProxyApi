package config

import "testing"

func TestApplyPortEnvOverride(t *testing.T) {
	cases := []struct {
		name    string
		set     bool
		envVal  string
		initial int
		want    int
	}{
		{name: "unset leaves unchanged", set: false, initial: 8317, want: 8317},
		{name: "spaces only leaves unchanged", set: true, envVal: "   ", initial: 8317, want: 8317},
		{name: "valid overrides", set: true, envVal: "10000", initial: 8317, want: 10000},
		{name: "trims whitespace", set: true, envVal: "  9000  ", initial: 8317, want: 9000},
		{name: "min port", set: true, envVal: "1", initial: 8317, want: 1},
		{name: "max port", set: true, envVal: "65535", initial: 8317, want: 65535},
		{name: "zero invalid", set: true, envVal: "0", initial: 8317, want: 8317},
		{name: "negative invalid", set: true, envVal: "-1", initial: 8317, want: 8317},
		{name: "too high invalid", set: true, envVal: "65536", initial: 8317, want: 8317},
		{name: "non-numeric invalid", set: true, envVal: "abc", initial: 8317, want: 8317},
		{name: "render style", set: true, envVal: "10000", initial: 0, want: 10000},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.set {
				t.Setenv(PortEnvKey, tc.envVal)
			} else {
				t.Setenv(PortEnvKey, "")
			}
			cfg := &Config{Port: tc.initial}
			ApplyPortEnvOverride(cfg)
			if cfg.Port != tc.want {
				t.Fatalf("got %d want %d", cfg.Port, tc.want)
			}
		})
	}
}

func TestApplyPortEnvOverrideNilSafe(t *testing.T) {
	t.Setenv(PortEnvKey, "1234")
	ApplyPortEnvOverride(nil) // must not panic
}

func TestEffectivePort(t *testing.T) {
	t.Setenv(PortEnvKey, "10000")
	if got := EffectivePort(8317, 8317); got != 10000 {
		t.Fatalf("env not applied: got %d", got)
	}
	t.Setenv(PortEnvKey, "")
	if got := EffectivePort(9000, 8317); got != 9000 {
		t.Fatalf("cfg fallback not applied: got %d", got)
	}
	if got := EffectivePort(0, 8317); got != 8317 {
		t.Fatalf("fallback not applied: got %d", got)
	}
	t.Setenv(PortEnvKey, "not-a-port")
	if got := EffectivePort(9000, 8317); got != 9000 {
		t.Fatalf("invalid env should be ignored: got %d", got)
	}
}
