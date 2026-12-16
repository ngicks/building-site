package service

import (
	"runtime"
	"slices"
	"testing"

	"github.com/ngicks/building-site/builder/internal/artifact"
)

func TestBootstrapArchs(t *testing.T) {
	host, err := artifact.ParseArch(runtime.GOARCH)
	if err != nil {
		t.Skipf("host arch %s is not a target arch", runtime.GOARCH)
	}
	for _, tc := range []struct {
		in   []string
		want []artifact.Arch
	}{
		{nil, []artifact.Arch{host}},
		{[]string{"x86_64", "arm64", "amd64"}, []artifact.Arch{artifact.Amd64, artifact.Arm64}},
	} {
		got, err := bootstrapArchs(tc.in)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("bootstrapArchs(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
	if _, err := bootstrapArchs([]string{"riscv64"}); err == nil {
		t.Error("accepted riscv64")
	}
}
