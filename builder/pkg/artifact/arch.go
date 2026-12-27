// Package artifact holds the target architectures of builds.
package artifact

import "fmt"

// Arch is a target architecture in GOARCH spelling.
type Arch string

const (
	Amd64 Arch = "amd64"
	Arm64 Arch = "arm64"
)

// ParseArch parses a GOARCH-style name. It also accepts the Lima/uname
// spellings x86_64 and aarch64.
func ParseArch(s string) (Arch, error) {
	switch s {
	case "amd64", "x86_64":
		return Amd64, nil
	case "arm64", "aarch64":
		return Arm64, nil
	default:
		return "", fmt.Errorf("unsupported arch %q: want amd64 or arm64", s)
	}
}

func (a Arch) String() string {
	return string(a)
}

// LimaArch returns the arch name Lima's `arch` field expects.
func (a Arch) LimaArch() string {
	switch a {
	case Amd64:
		return "x86_64"
	case Arm64:
		return "aarch64"
	default:
		return string(a)
	}
}

// Platform returns the buildx platform, e.g. linux/amd64.
func (a Arch) Platform() string {
	return "linux/" + string(a)
}
