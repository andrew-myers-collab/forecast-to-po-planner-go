package planner

import "testing"

func TestDecimalParseAndString(t *testing.T) {
	cases := []struct{ in, out string }{
		{"4.89", "4.89"},
		{"14", "14"},
		{".5", "0.5"},
		{"4.", "4"},
		{"+0.10", "0.10"},
		{"-3.5", "-3.5"},
		{"007", "7"},
		{"0.0000001", "1E-7"},
		{"0.000001", "0.000001"},
	}
	for _, c := range cases {
		d, err := ParseDecimal(c.in)
		if err != nil || d.String() != c.out {
			t.Errorf("ParseDecimal(%q) = %s, %v; want %s", c.in, d, err, c.out)
		}
	}
}

func TestDecimalRejects(t *testing.T) {
	for _, in := range []string{"", "abc", "1e3", "NaN", "Infinity", "1.2.3", "-", ".", "1,000"} {
		if _, err := ParseDecimal(in); err == nil {
			t.Errorf("ParseDecimal(%q) should fail", in)
		}
	}
}

func TestDecimalArithmeticKeepsScale(t *testing.T) {
	cases := []struct {
		name string
		got  Decimal
		want string
	}{
		{"mul keeps scale", MustDecimal("2.50").MulInt(432), "1080.00"},
		{"mul short scale", MustDecimal("18.8").MulInt(273), "5132.4"},
		{"sub widens scale", MustDecimal("40376").Sub(MustDecimal("0.59")), "40375.41"},
		{"zero minus zero", Decimal{}.Sub(Decimal{}), "0"},
		{"zero at scale 2", MustDecimal("250.00").Sub(MustDecimal("250.00")), "0.00"},
		{"add", MustDecimal("0.1").Add(MustDecimal("0.20")), "0.30"},
	}
	for _, c := range cases {
		if c.got.String() != c.want {
			t.Errorf("%s: got %s, want %s", c.name, c.got, c.want)
		}
	}
	if MustDecimal("849.99").Cmp(MustDecimal("850.00")) != -1 || MustDecimal("850").Cmp(MustDecimal("850.00")) != 0 {
		t.Error("Cmp")
	}
	if q := MustDecimal("800").Quo(MustDecimal("2.50")); q != 320 {
		t.Errorf("Quo = %d", q)
	}
	if q := MustDecimal("849.99").Quo(MustDecimal("2.50")); q != 339 {
		t.Errorf("Quo truncates: %d", q)
	}
}

func TestDay(t *testing.T) {
	d := MustDay("2026-03-30")
	if d.Weekday() != 0 || d.String() != "2026-03-30" {
		t.Fatalf("weekday %d string %s", d.Weekday(), d)
	}
	if (d + 6).Weekday() != 6 {
		t.Fatalf("Sunday weekday %d", (d + 6).Weekday())
	}
	if WindowEnd(MustDay("2026-04-05")) != d || WindowEnd(d) != d {
		t.Fatal("WindowEnd")
	}
	if _, err := ParseDay("2026-02-30"); err == nil {
		t.Fatal("bad date accepted")
	}
}
