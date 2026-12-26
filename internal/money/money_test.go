package money

import (
	"errors"
	"testing"
)

func TestParse(t *testing.T) {
	good := map[string]Money{
		"0": 0, "12": 1200, "12.5": 1250, "12.50": 1250, "1,250.75": 125075,
		".5": 50, " 7 ": 700, "0.01": 1,
	}
	for in, want := range good {
		got, err := Parse(in)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	bad := []string{"", "abc", "-5", "1.234", "1.2.3", "Rs 5", "99999999999999999999"}
	for _, in := range bad {
		if _, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) should fail", in)
		}
	}
}

func TestString(t *testing.T) {
	cases := map[Money]string{0: "0.00", 5: "0.05", 1250: "12.50", 123456789: "1,234,567.89", -1050: "-10.50"}
	for in, want := range cases {
		if got := in.String(); got != want {
			t.Errorf("Money(%d).String() = %q, want %q", in, got, want)
		}
	}
	if got := Money(1250).Display("Rs"); got != "Rs 12.50" {
		t.Errorf("Display = %q", got)
	}
}

func TestMulAndOverflow(t *testing.T) {
	got, err := Money(1050).Mul(3)
	if err != nil || got != 3150 {
		t.Fatalf("Mul = %v, %v", got, err)
	}
	if _, err := Max.Mul(1000); !errors.Is(err, ErrOverflow) {
		t.Fatalf("expected overflow, got %v", err)
	}
	if _, err := Money(-1).Mul(2); err == nil {
		t.Fatal("negative multiplication should fail")
	}
}

func TestBasisPointsRoundsHalfUp(t *testing.T) {
	if got := Money(10050).BasisPoints(1700); got != 1709 { // 1708.5 -> 1709
		t.Fatalf("17%% of 100.50 = %d, want 1709", got)
	}
	if got := Money(1000).BasisPoints(0); got != 0 {
		t.Fatalf("0%% = %d", got)
	}
}

func TestNoFloatDrift(t *testing.T) {
	// 0.1 + 0.2 must be exactly 0.3 when stored as paisa.
	a, _ := Parse("0.10")
	b, _ := Parse("0.20")
	sum, _ := a.Add(b)
	if sum != 30 {
		t.Fatalf("0.10+0.20 = %d paisa, want 30", sum)
	}
}

func TestProRate(t *testing.T) {
	if got := Money(10000).ProRate(1, 3); got != 3333 {
		t.Fatalf("ProRate = %d, want 3333 (rounded down)", got)
	}
	if got := Money(10000).ProRate(3, 3); got != 10000 {
		t.Fatalf("ProRate full = %d", got)
	}
}

func TestParseSigned(t *testing.T) {
	cases := map[string]Money{
		"0": 0, "12.50": 1250, "+12.50": 1250, "-12.50": -1250, " -5 ": -500, "-1,200.25": -120025,
	}
	for in, want := range cases {
		got, err := ParseSigned(in)
		if err != nil || got != want {
			t.Errorf("ParseSigned(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "-", "+", "--5", "abc", "-1.234"} {
		if _, err := ParseSigned(bad); err == nil {
			t.Errorf("ParseSigned(%q) should fail", bad)
		}
	}
}
