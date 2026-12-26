package resourcedir

import (
	"errors"
	"io"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ngicks/go-fsys-helper/vroot"

	"github.com/ngicks/building-site/builder/internal/resourcedir/configjson"
)

const passwordUnitConfig = `{"type":"ansible-role","vars":[
  {"name":"user","required":true},
  {"name":"shell"},
  {"name":"password","required":true,"secret":true},
  {"name":"salt","secret":true}
]}`

func openAutomation(t *testing.T, r *ResourceDir, ref Ref) (AutomationProfile, error) {
	t.Helper()
	d, err := r.AutomationProfile()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, d)
	return d.Open(ref)
}

func openAutomationUnit(t *testing.T, r *ResourceDir, ref Ref) (AutomationUnit, error) {
	t.Helper()
	d, err := r.AutomationUnit()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, d)
	return d.Open(ref)
}

func TestAutomationUnitInheritsLikeAProfile(t *testing.T) {
	r := newResourceDir(
		vroot.FromIoFs(fstest.MapFS{
			"automation/unit/password/base/config.json":    file(passwordUnitConfig),
			"automation/unit/password/base/tasks/main.yml": file("base"),
		}, "low"),
		vroot.FromIoFs(fstest.MapFS{
			"automation/unit/password/child/from":           file("password/base"),
			"automation/unit/password/child/tasks/main.yml": file("child"),
		}, "high"),
	)

	u, err := openAutomationUnit(t, r, Ref{"password", "child"})
	if err != nil {
		t.Fatal(err)
	}
	assertFiles(t, u.Fs(), map[string]string{
		"config.json":    passwordUnitConfig,
		"from":           "password/base",
		"tasks/main.yml": "child",
	})
	if from, ok := u.From(); !ok || from != (Ref{"password", "base"}) {
		t.Errorf("From = %v, %v; want password/base", from, ok)
	}
	if u.Ref() != (Ref{"password", "child"}) || u.Layer() != "high" {
		t.Errorf("Ref = %v, Layer = %q; want password/child, high", u.Ref(), u.Layer())
	}
	cfg, err := u.ConfigJson()
	if err != nil {
		t.Fatal(err)
	}
	if role, ok := cfg.Value().(configjson.AnsibleRoleUnit); !ok || len(role.Vars) != 4 {
		t.Errorf("config.json = %+v, want the parent's ansible role", cfg.Value())
	}
}

func TestAutomationUnitWithoutConfigShadows(t *testing.T) {
	r := newResourceDir(
		vroot.FromIoFs(fstest.MapFS{"automation/unit/u/v/config.json": file(passwordUnitConfig)}, "low"),
		vroot.FromIoFs(fstest.MapFS{"automation/unit/u/v/tasks/main.yml": file("")}, "high"),
	)

	_, err := openAutomationUnit(t, r, Ref{"u", "v"})
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "in layer high") {
		t.Errorf("err = %v, want fs.ErrNotExist naming the shadowing layer high", err)
	}
}

func TestAutomationProfileUnits(t *testing.T) {
	const config = `{"type":"ansible","units":[
	  {"unit":"password/v","vars":{"user":"root"}},
	  {"unit":"hostid/v","vars":{"hostid":"00bab10c"}},
	  {"unit":"password/v","vars":{"user":"me","shell":"/bin/zsh"}}
	]}`
	r := newResourceDir(
		vroot.FromIoFs(fstest.MapFS{
			"automation/profile/p/base/config.json":  file(config),
			"automation/unit/password/v/config.json": file(passwordUnitConfig),
			"automation/unit/hostid/v/config.json":   file(`{"type":"ansible-role"}`),
		}, "low"),
		vroot.FromIoFs(fstest.MapFS{
			"automation/profile/p/v/from":          file("p/base"),
			"automation/unit/hostid/v/config.json": file(`{"type":"ansible-role","vars":[{"name":"hostid","required":true}]}`),
		}, "high"),
	)
	p, err := openAutomation(t, r, Ref{"p", "v"})
	if err != nil {
		t.Fatal(err)
	}
	if from, ok := p.From(); !ok || from != (Ref{"p", "base"}) || p.Ref() != (Ref{"p", "v"}) || p.Layer() != "high" {
		t.Errorf("Ref = %v, From = %v, %v, Layer = %q", p.Ref(), from, ok, p.Layer())
	}
	f, err := p.ConfigJsonRaw()
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, f)
	if b, err := io.ReadAll(f); err != nil || string(b) != config {
		t.Errorf("ConfigJsonRaw = %q, %v", b, err)
	}

	steps, err := p.Units()
	if err != nil {
		t.Fatal(err)
	}
	type step struct {
		unit, layer string
		vars        map[string]any
		runtime     []string
	}
	var got []step
	for _, s := range steps {
		var runtime []string
		for _, d := range s.RuntimeVars {
			runtime = append(runtime, d.Name)
		}
		got = append(got, step{s.Unit.Ref().String(), s.Unit.Layer(), s.Vars, runtime})
	}
	// The unset optional var "shell" is no run-time var.
	secrets := []string{"password", "salt"}
	want := []step{
		{"password/v", "low", map[string]any{"user": "root"}, secrets},
		{"hostid/v", "high", map[string]any{"hostid": "00bab10c"}, nil},
		{"password/v", "low", map[string]any{"user": "me", "shell": "/bin/zsh"}, secrets},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Units = %+v, want %+v", got, want)
	}
}

func TestAutomationProfileUnitsErrorsNameTheConfig(t *testing.T) {
	for name, tc := range map[string]struct {
		use string
		// want are substrings of the error.
		want     []string
		notExist bool
	}{
		"missing unit":   {`{"unit":"none/v"}`, []string{"none/v"}, true},
		"malformed unit": {`{"unit":"password"}`, []string{`"password"`}, false},
		"no unit":        {`{}`, []string{`""`}, false},
		"broken unit":    {`{"unit":"broken/v"}`, []string{"automation unit broken/v: config.json in layer unit"}, false},
		"undeclared var": {
			`{"unit":"password/v","vars":{"user":"root","home":"/x"}}`,
			[]string{"password/v", `"home" is not declared`},
			false,
		},
		"secret var": {
			`{"unit":"password/v","vars":{"user":"root","password":"hunter2"}}`,
			[]string{"password/v", `"password" is secret`},
			false,
		},
		"unset required var": {`{"unit":"password/v"}`, []string{"password/v", `"user" is required`}, false},
	} {
		t.Run(name, func(t *testing.T) {
			// The child inherits config.json, so the error names the parent's
			// layer.
			r := newResourceDir(
				vroot.FromIoFs(fstest.MapFS{
					"automation/profile/p/base/config.json": file(`{"type":"ansible","units":[` + tc.use + `]}`),
				}, "low"),
				vroot.FromIoFs(fstest.MapFS{
					"automation/unit/password/v/config.json": file(passwordUnitConfig),
					"automation/unit/broken/v/config.json":   file("{"),
				}, "unit"),
				vroot.FromIoFs(fstest.MapFS{"automation/profile/p/v/from": file("p/base")}, "high"),
			)
			p, err := openAutomation(t, r, Ref{"p", "v"})
			if err != nil {
				t.Fatal(err)
			}

			_, err = p.Units()
			if err == nil {
				t.Fatal("Units succeeded")
			}
			for _, w := range append(tc.want, "automation profile p/v: config.json in layer low") {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("err = %v, want it to contain %q", err, w)
				}
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Errorf("err = %v leaks the value of a secret var", err)
			}
			if errors.Is(err, fs.ErrNotExist) != tc.notExist {
				t.Errorf("errors.Is(%v, fs.ErrNotExist) = %v", err, !tc.notExist)
			}
		})
	}
}
