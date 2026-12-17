package buildervm

import (
	"encoding/json/v2"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/ngicks/building-site/builder/internal/artifact"
)

// recordFile records which base disk the instance was created from. It lives
// outside Lima's instance dir, so it survives as long as the base disk's dir.
const recordFile = "instance.json"

// record is the content of recordFile.
type record struct {
	Arch artifact.Arch `json:"arch"`
	// BaseInputHash is the input hash of the base disk the instance was
	// created from.
	BaseInputHash string    `json:"baseInputHash"`
	CreatedAt     time.Time `json:"createdAt"`

	Unknown map[string]any `json:",embed"`
}

func (r record) Validate() error {
	if len(r.Unknown) > 0 {
		slog.Warn("buildervm: unknown fields in "+recordFile, slog.Any("keys", slices.Sorted(maps.Keys(r.Unknown))))
	}
	return nil
}

func readRecord(dir string) (record, error) {
	b, err := os.ReadFile(filepath.Join(dir, recordFile))
	if err != nil {
		return record{}, err
	}
	var r record
	if err := json.Unmarshal(b, &r); err != nil {
		return record{}, err
	}
	return r, r.Validate()
}

func writeRecord(dir string, r record) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	p := filepath.Join(dir, recordFile)
	if err := os.WriteFile(p+".tmp", append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}
