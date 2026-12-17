package scaffold

import (
	"archive/tar"
	"context"
	"errors"
	"io"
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

const testInstance = "building-site-scaffold-amd64"

// fakeVm records calls as short strings and models the instance status.
type fakeVm struct {
	calls  []string
	status string
	// fail makes the call whose record starts with the key fail.
	fail map[string]error
	// startErrButRunning makes Create and Start fail while the VM runs.
	startErrButRunning bool
	// stopsAfterPolls is how many Status polls the reset takes to power off.
	stopsAfterPolls int
	resetStarted    bool
	contextFiles    []string
	disk            string
	createCtx       context.Context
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
	if f.resetStarted && f.status == limactl.StatusRunning {
		if f.stopsAfterPolls == 0 {
			f.status = limactl.StatusStopped
		} else {
			f.stopsAfterPolls--
		}
	}
	return f.status, nil
}

func (f *fakeVm) Create(ctx context.Context, name string, profile fs.FS, profileName string, ov limactl.Overrides) error {
	f.createCtx = ctx
	if _, err := fs.Stat(profile, profileName); err != nil {
		return err
	}
	if err := f.record("create " + name + " " + ov.Arch); err != nil {
		return err
	}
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
	c := "shell " + shellLabel(args)
	if err := f.record(c); err != nil {
		return err
	}
	if c == "shell reset" {
		f.resetStarted = true
	}
	return nil
}

func (f *fakeVm) ShellInput(_ context.Context, name string, in io.Reader, args ...string) error {
	tr := tar.NewReader(in)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		f.contextFiles = append(f.contextFiles, h.Name)
	}
	return f.record("shell-input " + args[len(args)-1])
}

func (f *fakeVm) ForgetHostKeys(_ context.Context, name string) error {
	return f.record("forget-host-keys")
}

func (f *fakeVm) DiskPath(_ context.Context, name string) (string, error) {
	return f.disk, f.record("disk-path")
}

// shellLabel names a guest command by the script or tool it runs.
func shellLabel(args []string) string {
	switch {
	case slices.Contains(args, installScript):
		return "install"
	case slices.Contains(args, cleanupScript):
		return "cleanup"
	case slices.Contains(args, resetScript):
		return "reset"
	case slices.Contains(args, "podman"):
		return "podman-build"
	default:
		return strings.Join(args, " ")
	}
}

type fakeImg struct {
	calls []string
	err   error
}

func (f *fakeImg) ConvertQcow2(_ context.Context, src, dst string) error {
	f.calls = append(f.calls, src+" -> "+filepath.Base(dst))
	if f.err != nil {
		return f.err
	}
	return os.WriteFile(dst, []byte("qcow2 of "+src), 0o644)
}

func newTestScaffolder(vm *fakeVm, img *fakeImg) *Scaffolder {
	s := New(vm, img, 2, func() (string, error) { return "1024MiB", nil }, nil)
	s.pollInterval = time.Millisecond
	s.powerOffTimeout = time.Second
	return s
}

func machineFs() fstest.MapFS {
	return fstest.MapFS{resourcedir.MachineLimaYaml: &fstest.MapFile{Data: []byte("base: template:x\n")}}
}

func builderFs() fstest.MapFS {
	return fstest.MapFS{
		resourcedir.BuilderContainerfile: &fstest.MapFile{Data: []byte("FROM x\n")},
		"files/extra.txt":                &fstest.MapFile{Data: []byte("extra")},
	}
}

var wantPhases = []string{
	"create " + testInstance + " x86_64",
	"shell-input " + guestContextDir,
	"shell podman-build",
	"shell install",
	// The installed system has new host keys: stop, forget, start.
	"stop",
	"forget-host-keys",
	"start",
	"shell cleanup",
	"stop",
	"start",
	"shell reset",
	"disk-path",
	// The reset powered the VM off, so cleanup deletes without stopping.
	"delete",
}

func TestRunPhaseOrder(t *testing.T) {
	vm := &fakeVm{disk: "/lima/inst/disk", stopsAfterPolls: 2}
	img := &fakeImg{}
	out := filepath.Join(t.TempDir(), "out.qcow2")

	if err := newTestScaffolder(vm, img).Run(t.Context(), artifact.Amd64, machineFs(), builderFs(), out); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(vm.calls, wantPhases) {
		t.Errorf("calls =\n%s\nwant\n%s", strings.Join(vm.calls, "\n"), strings.Join(wantPhases, "\n"))
	}
	if want := []string{"/lima/inst/disk -> out.qcow2"}; !slices.Equal(img.calls, want) {
		t.Errorf("convert calls = %v, want %v", img.calls, want)
	}
	slices.Sort(vm.contextFiles)
	if want := []string{resourcedir.BuilderContainerfile, "files/", "files/extra.txt"}; !slices.Equal(vm.contextFiles, want) {
		t.Errorf("build context = %v, want %v", vm.contextFiles, want)
	}
}

func TestRunDeletesLeftoverVmFirst(t *testing.T) {
	vm := &fakeVm{status: limactl.StatusRunning, disk: "/d"}

	if err := newTestScaffolder(vm, &fakeImg{}).Run(t.Context(), artifact.Amd64, machineFs(), builderFs(),
		filepath.Join(t.TempDir(), "out")); err != nil {
		t.Fatal(err)
	}
	if want := []string{"stop", "delete", "create " + testInstance + " x86_64"}; !slices.Equal(vm.calls[:3], want) {
		t.Errorf("first calls = %v, want %v", vm.calls[:3], want)
	}
}

func TestRunAcceptsFailedStartOfRunningVm(t *testing.T) {
	vm := &fakeVm{disk: "/d", startErrButRunning: true}

	if err := newTestScaffolder(vm, &fakeImg{}).Run(t.Context(), artifact.Amd64, machineFs(), builderFs(),
		filepath.Join(t.TempDir(), "out")); err != nil {
		t.Fatal(err)
	}
	// Each failed start is followed by an ssh probe.
	want := []string{
		"create " + testInstance + " x86_64", "shell true",
		"shell-input " + guestContextDir,
	}
	if !slices.Equal(vm.calls[:3], want) {
		t.Errorf("first calls = %v, want %v", vm.calls[:3], want)
	}
	if i := slices.Index(vm.calls, "start"); i < 0 || vm.calls[i+1] != "shell true" {
		t.Errorf("no ssh probe after the failed start: %v", vm.calls)
	}
}

func TestRunFailsOnFailedStartOfStoppedVm(t *testing.T) {
	startErr := errors.New("start failed")
	vm := &fakeVm{disk: "/d", fail: map[string]error{"start": startErr}}

	err := newTestScaffolder(vm, &fakeImg{}).Run(t.Context(), artifact.Amd64, machineFs(), builderFs(),
		filepath.Join(t.TempDir(), "out"))
	if !errors.Is(err, startErr) {
		t.Fatalf("err = %v, want %v", err, startErr)
	}
	if last := vm.calls[len(vm.calls)-1]; last != "delete" {
		t.Errorf("last call = %q, want delete", last)
	}
	if slices.Contains(vm.calls, "shell true") {
		t.Errorf("probed ssh of a stopped VM: %v", vm.calls)
	}
}

func TestRunCleansUpOnFailure(t *testing.T) {
	installErr := errors.New("install failed")
	vm := &fakeVm{disk: "/d", fail: map[string]error{"shell install": installErr}}
	img := &fakeImg{}

	err := newTestScaffolder(vm, img).Run(t.Context(), artifact.Amd64, machineFs(), builderFs(),
		filepath.Join(t.TempDir(), "out"))
	if !errors.Is(err, installErr) {
		t.Fatalf("err = %v, want %v", err, installErr)
	}
	want := []string{"shell install", "stop", "delete"}
	if got := vm.calls[len(vm.calls)-3:]; !slices.Equal(got, want) {
		t.Errorf("last calls = %v, want %v", got, want)
	}
	if len(img.calls) != 0 {
		t.Errorf("converted after a failure: %v", img.calls)
	}
}

func TestRunCleanupFailureDoesNotMaskError(t *testing.T) {
	installErr := errors.New("install failed")
	vm := &fakeVm{disk: "/d", fail: map[string]error{
		"shell install": installErr,
		"delete":        errors.New("delete failed"),
	}}

	err := newTestScaffolder(vm, &fakeImg{}).Run(t.Context(), artifact.Amd64, machineFs(), builderFs(),
		filepath.Join(t.TempDir(), "out"))
	if !errors.Is(err, installErr) {
		t.Fatalf("err = %v, want %v", err, installErr)
	}
}

func TestRunCleansUpOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	vm := &fakeVm{disk: "/d"}
	s := newTestScaffolder(vm, &fakeImg{})
	// The build is where a user typically interrupts.
	wrapped := &cancelOnVm{fakeVm: vm, at: "shell podman-build", cancel: cancel}
	s.vm = wrapped

	err := s.Run(ctx, artifact.Amd64, machineFs(), builderFs(), filepath.Join(t.TempDir(), "out"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	want := []string{"shell podman-build", "stop", "delete"}
	if got := vm.calls[len(vm.calls)-3:]; !slices.Equal(got, want) {
		t.Errorf("last calls = %v, want %v", got, want)
	}
	if wrapped.cleanupCtxErr != nil {
		t.Errorf("cleanup ran with a done context: %v", wrapped.cleanupCtxErr)
	}
}

// cancelOnVm cancels the run's context when the call at runs, and records
// whether later calls still got a live context.
type cancelOnVm struct {
	*fakeVm
	at            string
	cancel        context.CancelFunc
	canceled      bool
	cleanupCtxErr error
}

func (c *cancelOnVm) Shell(ctx context.Context, name string, args ...string) error {
	if "shell "+shellLabel(args) == c.at {
		c.calls = append(c.calls, c.at)
		c.cancel()
		c.canceled = true
		return context.Canceled
	}
	return c.fakeVm.Shell(ctx, name, args...)
}

func (c *cancelOnVm) Delete(ctx context.Context, name string) error {
	if c.canceled {
		c.cleanupCtxErr = ctx.Err()
	}
	return c.fakeVm.Delete(ctx, name)
}

func TestRunAcceptsResetSessionDropWhenVmPowersOff(t *testing.T) {
	vm := &fakeVm{disk: "/d"}
	s := newTestScaffolder(vm, &fakeImg{})
	s.vm = &resetDropsSession{fakeVm: vm}

	if err := s.Run(t.Context(), artifact.Amd64, machineFs(), builderFs(), filepath.Join(t.TempDir(), "out")); err != nil {
		t.Fatal(err)
	}
}

type resetDropsSession struct{ *fakeVm }

func (r *resetDropsSession) Shell(ctx context.Context, name string, args ...string) error {
	err := r.fakeVm.Shell(ctx, name, args...)
	if shellLabel(args) == "reset" {
		return errors.New("ssh: exit status 255")
	}
	return err
}

func TestRunFailsWhenVmNeverPowersOff(t *testing.T) {
	vm := &fakeVm{disk: "/d", stopsAfterPolls: 1 << 30}
	img := &fakeImg{}
	s := newTestScaffolder(vm, img)
	s.powerOffTimeout = 20 * time.Millisecond

	err := s.Run(t.Context(), artifact.Amd64, machineFs(), builderFs(),
		filepath.Join(t.TempDir(), "out"))
	if err == nil {
		t.Fatal("Run succeeded although the VM kept running")
	}
	if len(img.calls) != 0 {
		t.Errorf("converted a running VM's disk: %v", img.calls)
	}
	want := []string{"stop", "delete"}
	if got := vm.calls[len(vm.calls)-2:]; !slices.Equal(got, want) {
		t.Errorf("last calls = %v, want %v", got, want)
	}
}
