package artifact

import "testing"

func TestParseArch(t *testing.T) {
	for in, want := range map[string]Arch{"amd64": Amd64, "x86_64": Amd64, "arm64": Arm64, "aarch64": Arm64} {
		got, err := ParseArch(in)
		if err != nil || got != want {
			t.Errorf("ParseArch(%q) = %q, %v; want %q", in, got, err, want)
		}
		if got.Platform() != "linux/"+string(want) {
			t.Errorf("Platform() = %q", got.Platform())
		}
	}
	if Amd64.LimaArch() != "x86_64" || Arm64.LimaArch() != "aarch64" {
		t.Error("LimaArch mismatch")
	}
}
