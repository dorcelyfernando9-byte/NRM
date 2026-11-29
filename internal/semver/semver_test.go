package semver

import "testing"

func TestResolveBest(t *testing.T) {
	avail := []string{"1.22.0", "1.22.5", "1.24.1", "1.27.3", "2.0.0", "2.1.0-rc1"}

	cases := []struct {
		constraint string
		want       string
	}{
		{"latest", "2.0.0"},
		{"^1.22.0", "1.27.3"},
		{"~1.22.0", "1.22.5"},
		{"1.22", "1.22.5"},
		{"1.24.1", "1.24.1"},
	}

	for _, tc := range cases {
		got, err := ResolveBest(tc.constraint, avail)
		if err != nil {
			t.Fatalf("ResolveBest(%q): %v", tc.constraint, err)
		}
		if got != tc.want {
			t.Fatalf("ResolveBest(%q) = %q, want %q", tc.constraint, got, tc.want)
		}
	}

	if _, err := ResolveBest("^9.0.0", avail); err == nil {
		t.Fatalf("expected error for unmatched constraint")
	}
}
