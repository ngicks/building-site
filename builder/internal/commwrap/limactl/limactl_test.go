package limactl

import (
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v4"
)

func TestWrapperYaml(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "profile", "lima.yaml")
	body, err := wrapperYaml(profile, Overrides{
		Arch:   "aarch64",
		Cpus:   4,
		Memory: "4096MiB",
		Mounts: []Mount{{Location: "/host/work", MountPoint: "/mnt/work", Writable: true}},
		Images: []Image{{Location: "/cache/base.qcow2", Arch: "aarch64"}},
		AdditionalDisks: []AdditionalDisk{
			{Name: "data", Format: true, FsType: "ext4", MountPoint: "/var/lib/containers"},
			{Name: "plain"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	var got map[string]any
	if err := yaml.Unmarshal(body, &got); err != nil {
		t.Fatalf("wrapper is not valid YAML: %v\n%s", err, body)
	}
	want := map[string]any{
		"base":   []any{profile},
		"arch":   "aarch64",
		"cpus":   4,
		"memory": "4096MiB",
		"mounts": []any{map[string]any{
			"location":   "/host/work",
			"mountPoint": "/mnt/work",
			"writable":   true,
		}},
		"images": []any{map[string]any{
			"location": "/cache/base.qcow2",
			"arch":     "aarch64",
		}},
		"additionalDisks": []any{
			map[string]any{
				"name":       "data",
				"format":     true,
				"fsType":     "ext4",
				"mountPoint": "/var/lib/containers",
			},
			map[string]any{"name": "plain", "format": false},
		},
	}
	gotYaml, _ := yaml.Marshal(got)
	wantYaml, _ := yaml.Marshal(want)
	if string(gotYaml) != string(wantYaml) {
		t.Errorf("wrapper =\n%s\nwant\n%s", gotYaml, wantYaml)
	}
}

func TestWrapperYaml_omitsUnsetOverrides(t *testing.T) {
	body, err := wrapperYaml("/p/lima.yaml", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := yaml.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["base"] == nil {
		t.Errorf("wrapper = %v, want only base", got)
	}
}

func TestFindInstance(t *testing.T) {
	out := []byte(`{"name":"a","status":"Running","dir":"/l/a"}

{"name":"b","status":"Stopped","dir":"/l/b"}
`)
	rec, ok, err := findInstance(out, "b")
	if err != nil || !ok {
		t.Fatalf("findInstance(b) = %v, %v, %v", rec, ok, err)
	}
	if rec.Status != "Stopped" || rec.Dir != "/l/b" {
		t.Errorf("record = %+v", rec)
	}

	if _, ok, err := findInstance(out, "c"); err != nil || ok {
		t.Errorf("findInstance(c) = %v, %v; want not found", ok, err)
	}

	if _, _, err := findInstance([]byte("not json\n"), "a"); err == nil {
		t.Error("want parse error")
	}
}

func TestFindDisk(t *testing.T) {
	out := []byte(`{"name":"d1","size":1073741824,"format":"qcow2","dir":"/l/_disks/d1","instance":""}
{"name":"d2","size":1073741824,"format":"qcow2","dir":"/l/_disks/d2","instance":"i"}
`)
	if ok, err := findDisk(out, "d2"); err != nil || !ok {
		t.Errorf("findDisk(d2) = %v, %v", ok, err)
	}
	if ok, err := findDisk(out, "d3"); err != nil || ok {
		t.Errorf("findDisk(d3) = %v, %v; want not found", ok, err)
	}
	if ok, err := findDisk(nil, "d1"); err != nil || ok {
		t.Errorf("findDisk on no disks = %v, %v; want not found", ok, err)
	}
}
