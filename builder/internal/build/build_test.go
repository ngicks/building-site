package build

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ngicks/building-site/builder/internal/artifact"
	"github.com/ngicks/building-site/builder/internal/commwrap/limactl"
)

func outPath(base, version, arch string) string {
	return filepath.Join(base, "out", "podman-static-"+version+"-linux-"+arch+".tar.zst")
}

func TestBuild_freshBothArchs(t *testing.T) {
	base := t.TempDir()
	vm := newFakeVm()
	var checkouts []checkoutCall
	var prompts []string

	outputs, err := newTestBuilder(vm, &checkouts).Build(t.Context(), Option{
		Def:     testDef(t, artifactFS(testConfig)),
		BaseDir: base,
		Confirm: func(p string) (bool, error) {
			prompts = append(prompts, p)
			return true, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	wantOutputs := []string{outPath(base, "v9.9.9", "amd64"), outPath(base, "v9.9.9", "arm64")}
	if !slices.Equal(outputs, wantOutputs) {
		t.Errorf("outputs = %v, want %v", outputs, wantOutputs)
	}

	wantCalls := []string{
		"create building-site-podman-static-v1-amd64",
		"shell building-site-podman-static-v1-amd64",
		"stop building-site-podman-static-v1-amd64",
		"create building-site-podman-static-v1-arm64",
		"shell building-site-podman-static-v1-arm64",
		"stop building-site-podman-static-v1-arm64",
	}
	if !slices.Equal(vm.calls, wantCalls) {
		t.Errorf("calls = %v, want %v", vm.calls, wantCalls)
	}
	if len(prompts) != 2 {
		t.Errorf("prompts = %v, want one per created VM", prompts)
	}

	for arch, limaArch := range map[artifact.Arch]string{artifact.Amd64: "x86_64", artifact.Arm64: "aarch64"} {
		name := InstanceName(testRef.String(), arch)
		ov := vm.created[name]
		wantMounts := []limactl.Mount{{
			Location:   filepath.Join(base, "work", string(arch)),
			MountPoint: guestWorkDir,
			Writable:   true,
		}}
		if ov.Arch != limaArch || ov.Cpus != 3 || ov.Memory != "2048MiB" || !slices.Equal(ov.Mounts, wantMounts) {
			t.Errorf("%s overrides = %+v", arch, ov)
		}
		wantArgs := []string{
			"bash", "-c", "#!/bin/bash\necho build\n", "build.sh",
			guestWorkDir + "/podman-static", "linux/" + string(arch),
		}
		if args := vm.shellArgs[name]; !slices.Equal(args, wantArgs) {
			t.Errorf("%s shell args = %q, want %q", arch, args, wantArgs)
		}
	}

	wantCheckouts := []checkoutCall{
		{filepath.Join(base, "work", "amd64", "podman-static"), "https://example.com/podman-static", "tags/v9.9.9"},
		{filepath.Join(base, "work", "arm64", "podman-static"), "https://example.com/podman-static", "tags/v9.9.9"},
	}
	if !slices.Equal(checkouts, wantCheckouts) {
		t.Errorf("checkouts = %v, want %v", checkouts, wantCheckouts)
	}

	got := readArtifact(t, wantOutputs[1])
	want := map[string]string{
		"usr/local/bin/podman":             "podman-arm64",
		"etc/containers/storage.conf":      "our storage",
		"etc/containers/policy.json":       "upstream policy",
		"etc/environment.d/50-podman.conf": "PATH=...",
		"tag":                              "v9.9.9\n",
		"usr/local/lib/systemd/user-generators/podman-user-generator": "-> ../../../libexec/podman/quadlet",
	}
	for name, content := range want {
		if got[name] != content {
			t.Errorf("artifact %s = %q, want %q", name, got[name], content)
		}
	}
	for name := range got {
		if strings.Contains(name, ".conf.d/") {
			t.Errorf("artifact contains pruned drop-in %s", name)
		}
	}
}

func TestBuild_versionOverrideAndSingleArch(t *testing.T) {
	base := t.TempDir()
	vm := newFakeVm()
	var checkouts []checkoutCall

	outputs, err := newTestBuilder(vm, &checkouts).Build(t.Context(), Option{
		Def:     testDef(t, artifactFS(testConfig)),
		BaseDir: base,
		Archs:   []string{"aarch64"},
		Version: "v1.0.0",
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{outPath(base, "v1.0.0", "arm64")}; !slices.Equal(outputs, want) {
		t.Errorf("outputs = %v, want %v", outputs, want)
	}
	if len(checkouts) != 1 || checkouts[0].ref != "tags/v1.0.0" {
		t.Errorf("checkouts = %v, want one at tags/v1.0.0", checkouts)
	}
	if got := readArtifact(t, outputs[0])["tag"]; got != "v1.0.0\n" {
		t.Errorf("stamped version = %q", got)
	}
}

func TestBuild_variantInstance(t *testing.T) {
	if got := InstanceName("podman-static/v6.1.2", artifact.Arm64); got != "building-site-podman-static-v6.1.2-arm64" {
		t.Errorf("InstanceName() = %q", got)
	}
}

func TestBuild_reusesStoppedInstanceWithoutPrompt(t *testing.T) {
	base := t.TempDir()
	vm := newFakeVm()
	vm.instances[InstanceName(testRef.String(), artifact.Amd64)] = &fakeInstance{
		status: "Stopped",
		mount:  filepath.Join(base, "work", "amd64"),
	}
	var checkouts []checkoutCall

	_, err := newTestBuilder(vm, &checkouts).Build(t.Context(), Option{
		Def:     testDef(t, artifactFS(testConfig)),
		BaseDir: base,
		Archs:   []string{"amd64"},
		Confirm: func(p string) (bool, error) {
			t.Errorf("unexpected prompt: %s", p)
			return false, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"start building-site-podman-static-v1-amd64",
		"shell building-site-podman-static-v1-amd64",
		"stop building-site-podman-static-v1-amd64",
	}
	if !slices.Equal(vm.calls, want) {
		t.Errorf("calls = %v, want %v", vm.calls, want)
	}
}

func TestBuild_recreatesOnMountMismatch(t *testing.T) {
	vm := newFakeVm()
	vm.instances[InstanceName(testRef.String(), artifact.Amd64)] = &fakeInstance{status: "Running", mount: "/somewhere/else"}
	var checkouts []checkoutCall
	var prompts []string

	_, err := newTestBuilder(vm, &checkouts).Build(t.Context(), Option{
		Def:     testDef(t, artifactFS(testConfig)),
		BaseDir: t.TempDir(),
		Archs:   []string{"amd64"},
		Confirm: func(p string) (bool, error) {
			prompts = append(prompts, p)
			return true, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(prompts) != 1 || !strings.Contains(prompts[0], "recreated") {
		t.Errorf("prompts = %v, want one recreate prompt", prompts)
	}
	want := []string{
		"delete building-site-podman-static-v1-amd64",
		"create building-site-podman-static-v1-amd64",
		"shell building-site-podman-static-v1-amd64",
		"stop building-site-podman-static-v1-amd64",
	}
	if !slices.Equal(vm.calls, want) {
		t.Errorf("calls = %v, want %v", vm.calls, want)
	}
}

func TestBuild_recreateFlag(t *testing.T) {
	base := t.TempDir()
	vm := newFakeVm()
	vm.instances[InstanceName(testRef.String(), artifact.Amd64)] = &fakeInstance{
		status: "Running",
		mount:  filepath.Join(base, "work", "amd64"),
	}
	var checkouts []checkoutCall

	_, err := newTestBuilder(vm, &checkouts).Build(t.Context(), Option{
		Def:      testDef(t, artifactFS(testConfig)),
		BaseDir:  base,
		Archs:    []string{"amd64"},
		Recreate: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if vm.calls[0] != "delete building-site-podman-static-v1-amd64" ||
		vm.calls[1] != "create building-site-podman-static-v1-amd64" {
		t.Errorf("calls = %v, want delete then create", vm.calls)
	}
}

func TestBuild_declinedPromptAborts(t *testing.T) {
	vm := newFakeVm()
	var checkouts []checkoutCall

	_, err := newTestBuilder(vm, &checkouts).Build(t.Context(), Option{
		Def:     testDef(t, artifactFS(testConfig)),
		BaseDir: t.TempDir(),
		Confirm: func(string) (bool, error) { return false, nil },
	})
	if err == nil {
		t.Fatal("want error after declined prompt")
	}
	if len(vm.calls) != 0 || len(checkouts) != 0 {
		t.Errorf("calls = %v, checkouts = %v; want nothing after decline", vm.calls, checkouts)
	}
}

func TestBuild_shellFailureLeavesNoArtifact(t *testing.T) {
	base := t.TempDir()
	vm := newFakeVm()
	vm.failShell = true
	var checkouts []checkoutCall

	outputs, err := newTestBuilder(vm, &checkouts).Build(t.Context(), Option{
		Def:     testDef(t, artifactFS(testConfig)),
		BaseDir: base,
	})
	if err == nil {
		t.Fatal("want error")
	}
	if len(outputs) != 0 {
		t.Errorf("outputs = %v, want none", outputs)
	}
	if _, err := os.Stat(outPath(base, "v9.9.9", "amd64")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("artifact exists after failure: %v", err)
	}
	for _, c := range vm.calls {
		if strings.Contains(c, "arm64") {
			t.Errorf("unexpected call after failure: %s", c)
		}
	}
}

func TestBuild_renderErrorsFailTheArch(t *testing.T) {
	cases := map[string]string{
		"missing key in args":    strings.Replace(testConfig, "{{ .Platform }}", "{{ .Nope }}", 1),
		"escaping from":          strings.Replace(testConfig, `"from": "build/asset/podman-linux-{{ .Arch }}"`, `"from": "../{{ .Arch }}"`, 1),
		"pack name with a slash": strings.Replace(testConfig, `"name": "podman-static-`, `"name": "{{ .Arch }}/podman-static-`, 1),
	}
	for name, config := range cases {
		t.Run(name, func(t *testing.T) {
			def, err := loadDef(artifactFS(config))
			if err != nil {
				// Some cases are caught at load time already.
				return
			}
			vm := newFakeVm()
			var checkouts []checkoutCall
			if _, err := newTestBuilder(vm, &checkouts).Build(t.Context(), Option{
				Def: def, BaseDir: t.TempDir(), Archs: []string{"amd64"},
			}); err == nil {
				t.Error("want error")
			}
		})
	}
}

func TestBuild_needsLimactl(t *testing.T) {
	b := NewBuilder(nil)
	_, err := b.Build(t.Context(), Option{Def: testDef(t, artifactFS(testConfig)), BaseDir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "limactl") {
		t.Errorf("err = %v, want a limactl error", err)
	}
}
