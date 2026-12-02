package decimal

import "testing"

func TestParseAddNegString(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"0", "0"},
		{"-0.00", "0"},
		{"50.00", "50"},
		{"1200.20", "1200.2"},
		{"-300.10", "-300.1"},
		{"1300.05", "1300.05"},
		{"1e3", "1000"},
		{"1.5e-2", "0.015"},
		{".50", "0.5"},
		{"+42.100", "42.1"},
	}
	for _, tc := range cases {
		got, err := Parse(tc.in)
		if err != nil {
			t.Fatalf("Parse(%q) unexpected error: %v", tc.in, err)
		}
		if got.String() != tc.want {
			t.Errorf("Parse(%q).String() = %q, want %q", tc.in, got.String(), tc.want)
		}
	}

	for _, bad := range []string{"", " ", "not-a-number", "12xyz", "1.2.3", "NaN", "Infinity", "-", ".", "1e"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("Parse(%q) succeeded, want error", bad)
		}
	}

	a, _ := Parse("1200.20")
	b, _ := Parse("1300.05")
	c, _ := Parse("-300.10")
	assets := a.Add(b)
	if assets.String() != "2500.25" {
		t.Fatalf("assets = %q, want 2500.25", assets.String())
	}
	net := assets.Add(c)
	if net.String() != "2200.15" {
		t.Fatalf("net = %q, want 2200.15", net.String())
	}
	if !c.IsNegative() || c.Neg().IsNegative() {
		t.Fatalf("negation sign check failed")
	}
	if Zero().Neg().String() != "0" {
		t.Fatalf("Zero().Neg() = %q, want 0", Zero().Neg().String())
	}
}
