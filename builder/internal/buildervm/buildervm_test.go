package buildervm

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ngicks/building-site/builder/internal/artifact"
	"github.com/ngicks/building-site/builder/internal/commwrap/limactl"
	"github.com/ngicks/building-site/builder/internal/resourcedir"
)

const (
	testInstance = "building-site-builder-amd64"
	testDisk     = "building-site-builder-amd64-data"
	testHash     = "sha256:new"
)

// fakeVm records calls as short strings and models one instance and the
// Lima disks.
type fakeVm struct {
	calls   []string
	status  string
	disks   []string
	created limactl.Overrides
	profile string
	// fail makes the call whose record starts with the key fail.
	fail map[string]error
	// startErrButRunning makes Create and Start fail while the VM runs.
	startErrButRunning bool
}

func (f *fakeVm) record(c string) error {
	f.calls = append(f.calls, c)
	for prefix, err := range f.fail {
		if strings.HasPrefix(c, prefix) {
			return err
		}
	}
	return nil
}

func (f *fakeVm) Status(_ context.Context, name string) (string, error) {
	return f.status, nil
}

func (f *fakeVm) Create(_ context.Context, name string, profile fs.FS, profileName string, ov limactl.Overrides) error {
	if _, err := fs.Stat(profile, profileName); err != nil {
		return err
	}
	if err := f.record("create " + name); err != nil {
		return err
	}
	f.created = ov
	f.profile = profileName
	f.status = limactl.StatusRunning
	if f.startErrButRunning {
		return errors.New("failed to unmarshal as events.Event")
	}
	return nil
}

func (f *fakeVm) Start(_ context.Context, name string) error {
	if err := f.record("start"); err != nil {
		return err
	}
	f.status = limactl.StatusRunning
	if f.startErrButRunning {
		return errors.New("failed to unmarshal as events.Event")
	}
	return nil
}

func (f *fakeVm) Stop(_ context.Context, name string) error {
	if err := f.record("stop"); err != nil {
		return err
	}
	f.status = limactl.StatusStopped
	return nil
}

func (f *fakeVm) Delete(_ context.Context, name string) error {
	if err := f.record("delete"); err != nil {
		return err
	}
	f.status = ""
	return nil
}

func (f *fakeVm) Shell(_ context.Context, name string, args ...string) error {
	return f.record("shell " + strings.Join(args, " "))
}

func (f *fakeVm) DiskExists(_ context.Context, name string) (bool, error) {
	return slices.Contains(f.disks, name), nil
}

func (f *fakeVm) DiskCreate(_ context.Context, name, size string) error {
	if err := f.record("disk-create " + name); err != nil {
		return err
	}
	f.disks = append(f.disks, name)
	return nil
}

const mountCheck = "shell mountpoint -q " + dataMountPoint

func newTestMachine(vm *fakeVm) *Machine {
	return New(vm, 2, func() (string, error) { return "1024MiB", nil }, nil)
}

func upOpt(t *testing.T, dir string) UpOption {
	t.Helper()
	unit := "machine/profile/" + MachineRef().String() + "/"
	rd, err := resourcedir.Open(fstest.MapFS{
		unit + resourcedir.ConfigJson: &fstest.MapFile{Data: []byte(`{"type":"bootc","profile":"vm.yaml","units":["u/v"]}`)},
		unit + "vm.yaml":              &fstest.MapFile{Data: []byte("vmType: qemu\n")},
		unit + "rootfs/etc/x":         &fstest.MapFile{},
		"machine/unit/u/v/etc/y":      &fstest.MapFile{},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rd.Close() })
	machines, err := rd.MachineProfile()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = machines.Close() })
	machine, err := machines.Open(MachineRef())
	if err != nil {
		t.Fatal(err)
	}
	return UpOption{
		Arch:     artifact.Amd64,
		Machine:  machine,
		Base:     "/cache/base.qcow2",
		BaseHash: testHash,
		Dir:      dir,
	}
}

func writeTestRecord(t *testing.T, dir string, r record) {
	t.Helper()
	if err := writeRecord(dir, r); err != nil {
		t.Fatal(err)
	}
}

func readTestRecord(t *testing.T, dir string) record {
	t.Helper()
	r, err := readRecord(dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestUpCreatesInstanceAndDataDisk(t *testing.T) {
	dir := t.TempDir()
	vm := &fakeVm{}

	res, err := newTestMachine(vm).Up(t.Context(), upOpt(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	if want := (Result{Arch: artifact.Amd64, Instance: testInstance, State: StateCreated}); res != want {
		t.Errorf("result = %+v, want %+v", res, want)
	}
	// The image of a bootc machine holds its units and rootfs, so no call
	// copies them.
	want := []string{"disk-create " + testDisk, "create " + testInstance, mountCheck}
	if !slices.Equal(vm.calls, want) {
		t.Errorf("calls = %v, want %v", vm.calls, want)
	}
	wantImages := []limactl.Image{{Location: "/cache/base.qcow2", Arch: "x86_64"}}
	if !slices.Equal(vm.created.Images, wantImages) {
		t.Errorf("images = %+v, want %+v", vm.created.Images, wantImages)
	}
	wantDisks := []limactl.AdditionalDisk{{Name: testDisk, Format: true, FsType: "ext4", MountPoint: dataMountPoint}}
	if !slices.Equal(vm.created.AdditionalDisks, wantDisks) {
		t.Errorf("additional disks = %+v, want %+v", vm.created.AdditionalDisks, wantDisks)
	}
	if vm.profile != "vm.yaml" {
		t.Errorf("profile = %q, want the one config.json names", vm.profile)
	}
	if vm.created.Arch != "x86_64" || vm.created.Cpus != 2 || vm.created.Memory != "1024MiB" {
		t.Errorf("overrides = %+v", vm.created)
	}
	if r := readTestRecord(t, dir); r.Arch != artifact.Amd64 || r.BaseInputHash != testHash || r.CreatedAt.IsZero() {
		t.Errorf("record = %+v", r)
	}
}

func TestUpKeepsCurrentInstance(t *testing.T) {
	for _, tc := range []struct {
		status    string
		wantState State
		wantCalls []string
	}{
		{limactl.StatusRunning, StateRunning, []string{mountCheck}},
		{limactl.StatusStopped, StateStarted, []string{"start", mountCheck}},
	} {
		t.Run(tc.status, func(t *testing.T) {
			dir := t.TempDir()
			rec := record{Arch: artifact.Amd64, BaseInputHash: testHash, CreatedAt: time.Unix(1, 0).UTC()}
			writeTestRecord(t, dir, rec)
			vm := &fakeVm{status: tc.status, disks: []string{testDisk}}

			res, err := newTestMachine(vm).Up(t.Context(), upOpt(t, dir))
			if err != nil {
				t.Fatal(err)
			}
			if res.State != tc.wantState {
				t.Errorf("state = %s, want %s", res.State, tc.wantState)
			}
			if !slices.Equal(vm.calls, tc.wantCalls) {
				t.Errorf("calls = %v, want %v", vm.calls, tc.wantCalls)
			}
			if got := readTestRecord(t, dir); !got.CreatedAt.Equal(rec.CreatedAt) {
				t.Errorf("record rewritten: %+v", got)
			}
		})
	}
}

func TestUpRecreatesStaleInstance(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status string
		// record is the recordFile content; nil means no file.
		record    []byte
		wantCalls []string
	}{
		{
			name:      "changed base",
			status:    limactl.StatusRunning,
			record:    []byte(`{"arch":"amd64","baseInputHash":"sha256:old"}`),
			wantCalls: []string{"stop", "delete", "create " + testInstance, mountCheck},
		},
		{
			name:      "no record",
			status:    limactl.StatusStopped,
			wantCalls: []string{"delete", "create " + testInstance, mountCheck},
		},
		{
			name:      "unreadable record",
			status:    limactl.StatusStopped,
			record:    []byte("{"),
			wantCalls: []string{"delete", "create " + testInstance, mountCheck},
		},
		{
			name:      "other arch",
			status:    limactl.StatusStopped,
			record:    []byte(`{"arch":"arm64","baseInputHash":"` + testHash + `"}`),
			wantCalls: []string{"delete", "create " + testInstance, mountCheck},
		},
		{
			name:      "broken",
			status:    "Broken",
			record:    []byte(`{"arch":"amd64","baseInputHash":"` + testHash + `"}`),
			wantCalls: []string{"delete", "create " + testInstance, mountCheck},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.record != nil {
				if err := os.WriteFile(filepath.Join(dir, recordFile), tc.record, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			vm := &fakeVm{status: tc.status, disks: []string{testDisk}}

			res, err := newTestMachine(vm).Up(t.Context(), upOpt(t, dir))
			if err != nil {
				t.Fatal(err)
			}
			if res.State != StateCreated {
				t.Errorf("state = %s, want %s", res.State, StateCreated)
			}
			if !slices.Equal(vm.calls, tc.wantCalls) {
				t.Errorf("calls = %v, want %v", vm.calls, tc.wantCalls)
			}
			if r := readTestRecord(t, dir); r.BaseInputHash != testHash {
				t.Errorf("record = %+v", r)
			}
		})
	}
}

func TestUpFailedCreateLeavesNoRecord(t *testing.T) {
	dir := t.TempDir()
	// A record left behind by an instance deleted outside building-site.
	writeTestRecord(t, dir, record{Arch: artifact.Amd64, BaseInputHash: testHash})
	createErr := errors.New("create failed")
	vm := &fakeVm{fail: map[string]error{"create": createErr}}

	_, err := newTestMachine(vm).Up(t.Context(), upOpt(t, dir))
	if !errors.Is(err, createErr) {
		t.Fatalf("err = %v, want %v", err, createErr)
	}
	if _, err := os.Stat(filepath.Join(dir, recordFile)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("record survived a failed create: %v", err)
	}
}

func TestUpFailedDeleteKeepsInstanceStale(t *testing.T) {
	dir := t.TempDir()
	writeTestRecord(t, dir, record{Arch: artifact.Amd64, BaseInputHash: "sha256:old"})
	vm := &fakeVm{status: limactl.StatusStopped, fail: map[string]error{"delete": errors.New("delete failed")}}

	if _, err := newTestMachine(vm).Up(t.Context(), upOpt(t, dir)); err == nil {
		t.Fatal("Up succeeded")
	}
	if _, err := os.Stat(filepath.Join(dir, recordFile)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("record of the stale instance survived: %v", err)
	}
}

func TestUpAcceptsFailedStartOfRunningVm(t *testing.T) {
	vm := &fakeVm{startErrButRunning: true}

	if _, err := newTestMachine(vm).Up(t.Context(), upOpt(t, t.TempDir())); err != nil {
		t.Fatal(err)
	}
	want := []string{"disk-create " + testDisk, "create " + testInstance, "shell true", mountCheck}
	if !slices.Equal(vm.calls, want) {
		t.Errorf("calls = %v, want %v", vm.calls, want)
	}
}

func TestUpFailsWithoutDataDiskMount(t *testing.T) {
	mountErr := errors.New("exit status 32")
	vm := &fakeVm{fail: map[string]error{mountCheck: mountErr}}

	_, err := newTestMachine(vm).Up(t.Context(), upOpt(t, t.TempDir()))
	if !errors.Is(err, mountErr) {
		t.Fatalf("err = %v, want %v", err, mountErr)
	}
}

func TestDown(t *testing.T) {
	for _, tc := range []struct {
		status    string
		wantState State
		wantCalls []string
	}{
		{limactl.StatusRunning, StateStopped, []string{"stop"}},
		{limactl.StatusStopped, StateStopped, nil},
		{"", StateAbsent, nil},
	} {
		t.Run(tc.status, func(t *testing.T) {
			vm := &fakeVm{status: tc.status}

			res, err := newTestMachine(vm).Down(t.Context(), artifact.Amd64)
			if err != nil {
				t.Fatal(err)
			}
			if want := (Result{Arch: artifact.Amd64, Instance: testInstance, State: tc.wantState}); res != want {
				t.Errorf("result = %+v, want %+v", res, want)
			}
			if !slices.Equal(vm.calls, tc.wantCalls) {
				t.Errorf("calls = %v, want %v", vm.calls, tc.wantCalls)
			}
		})
	}
}

func TestRecordKeepsUnknownFields(t *testing.T) {
	var r record
	if err := json.Unmarshal([]byte(`{"arch":"amd64","baseInputHash":"h","future":1}`), &r); err != nil {
		t.Fatal(err)
	}
	if r.Arch != artifact.Amd64 || r.BaseInputHash != "h" || r.Unknown["future"] == nil {
		t.Errorf("record = %+v", r)
	}
	if err := r.Validate(); err != nil {
		t.Errorf("Validate: %v", err)
	}
}
