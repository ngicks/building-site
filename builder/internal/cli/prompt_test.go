package cli

import (
	"strings"
	"testing"
)

func TestConfirm(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"y\n", true},
		{"Y\n", true},
		{"yes\n", true},
		{"yes", true},
		{"n\n", false},
		{"\n", false},
		{"", false},
		{"nope\n", false},
	}
	for _, tt := range tests {
		var out strings.Builder
		got, err := NewPrompter(strings.NewReader(tt.in), &out).Confirm("Proceed?")
		if err != nil {
			t.Fatalf("in=%q: %v", tt.in, err)
		}
		if got != tt.want {
			t.Errorf("Confirm(%q) = %v, want %v", tt.in, got, tt.want)
		}
		if out.String() != "Proceed? [y/N]: " {
			t.Errorf("prompt = %q", out.String())
		}
	}
}

func TestConfirm_consecutiveAnswers(t *testing.T) {
	var out strings.Builder
	p := NewPrompter(strings.NewReader("y\nn\nyes\n"), &out)
	var got []bool
	for range 3 {
		ok, err := p.Confirm("Proceed?")
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, ok)
	}
	if got[0] != true || got[1] != false || got[2] != true {
		t.Errorf("answers = %v, want [true false true]", got)
	}
}
