package tmpl

import "testing"

func TestRender(t *testing.T) {
	got, err := Render("t", "{{ .Name }}-{{ .Version }}", Data{"Name": "a", "Version": "v1"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "a-v1" {
		t.Errorf("Render() = %q", got)
	}
}

func TestRender_errors(t *testing.T) {
	if _, err := Render("t", "{{ .Nope }}", Data{}); err == nil {
		t.Error("want error for a missing key")
	}
	if _, err := Render("t", "{{ .Name ", Data{}); err == nil {
		t.Error("want parse error")
	}
}

func TestWith_doesNotMutate(t *testing.T) {
	d := Data{"A": 1}
	d2 := d.With("B", 2)
	if _, ok := d["B"]; ok {
		t.Error("With mutated the receiver")
	}
	if d2["A"] != 1 || d2["B"] != 2 {
		t.Errorf("With() = %v", d2)
	}
	if got := Data(nil).With("A", 1); got["A"] != 1 {
		t.Errorf("With on nil = %v", got)
	}
}
