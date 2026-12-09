package limactl

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

const (
	miB            = 1 << 20
	memoryCapBytes = 8 << 30
)

// HostSizedMemory returns a Lima memory string for a build VM: the lesser of
// 8GiB and half the host's physical RAM. The build's footprint is stable, so
// the cap is plenty on a large host. Halving keeps a small host responsive
// instead of overcommitting a fixed 8GiB it may not have.
func HostSizedMemory() (string, error) {
	host, err := hostMemoryBytes()
	if err != nil {
		return "", fmt.Errorf("detecting host memory: %w", err)
	}
	return capMemory(host), nil
}

func capMemory(hostBytes uint64) string {
	return fmt.Sprintf("%dMiB", min(memoryCapBytes, hostBytes/2)/miB)
}

// hostMemoryBytes shells out instead of using cgo so the binary stays
// CGO-free.
func hostMemoryBytes() (uint64, error) {
	switch runtime.GOOS {
	case "linux":
		return linuxMemTotalBytes()
	case "darwin":
		return darwinMemSizeBytes()
	default:
		return 0, fmt.Errorf("host memory detection unsupported on %s", runtime.GOOS)
	}
}

func linuxMemTotalBytes() (uint64, error) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, err
	}
	return parseMemTotal(b)
}

// parseMemTotal reads MemTotal, which /proc/meminfo reports in kB.
func parseMemTotal(meminfo []byte) (uint64, error) {
	for line := range bytes.Lines(meminfo) {
		rest, ok := bytes.CutPrefix(line, []byte("MemTotal:"))
		if !ok {
			continue
		}
		fields := bytes.Fields(rest)
		if len(fields) == 0 {
			return 0, fmt.Errorf("malformed MemTotal line: %q", line)
		}
		kb, err := strconv.ParseUint(string(fields[0]), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("parsing MemTotal: %w", err)
		}
		return kb * 1024, nil
	}
	return 0, errors.New("MemTotal not found in /proc/meminfo")
}

func darwinMemSizeBytes() (uint64, error) {
	out, err := exec.Command("sysctl", "-n", "hw.memsize").Output()
	if err != nil {
		return 0, fmt.Errorf("sysctl hw.memsize: %w", err)
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parsing hw.memsize %q: %w", out, err)
	}
	return v, nil
}
