package tmpl

import "testing"

func TestRender(t *testing.T) {
	d := Data{
		Values: map[string]any{"Home": "/h", "Version": "v1"},
		Getenv: func(k string) string { return map[string]string{"FOO": "bar"}[k] },
	}
	got, err := Render("t", `{{ .Home }}/{{ .Version }}/{{ env "FOO" }}/{{ env "UNSET" }}`, d)
	if err != nil {
		t.Fatal(err)
	}
	if got != "/h/v1/bar/" {
		t.Errorf("Render() = %q", got)
	}
}

func TestRender_missingKeyIsError(t *testing.T) {
	if _, err := Render("t", "{{ .Nope }}", Data{Values: map[string]any{}}); err == nil {
		t.Error("want error for a missing key")
	}
}

func TestRender_parseError(t *testing.T) {
	if _, err := Render("t", "{{ .Home ", Data{}); err == nil {
		t.Error("want parse error")
	}
}

func TestRender_envWithoutGetenv(t *testing.T) {
	got, err := Render("t", `{{ env "HOME" }}`, Data{})
	if err != nil || got != "" {
		t.Errorf("Render() = %q, %v; want empty", got, err)
	}
}

func TestWith_doesNotMutate(t *testing.T) {
	d := Data{Values: map[string]any{"A": 1}}
	d2 := d.With("B", 2)
	if _, ok := d.Values["B"]; ok {
		t.Error("With mutated the receiver")
	}
	if d2.Values["A"] != 1 || d2.Values["B"] != 2 {
		t.Errorf("With() values = %v", d2.Values)
	}
}
