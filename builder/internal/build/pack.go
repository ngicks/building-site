package build

import (
	"archive/tar"
	"bufio"
	"fmt"
	"os"
	"path/filepath"

	seekable "github.com/SaveTheRbtz/zstd-seekable-format-go/pkg"
	"github.com/klauspost/compress/zstd"

	"github.com/ngicks/building-site/builder/internal/resourcedir/configjson"
)

// frameSize batches tar's small writes before each becomes one seekable zstd
// frame. Without batching every 512-byte header and 32 KiB copy chunk would be
// its own frame, wrecking the ratio and bloating the seek table.
const frameSize = 1 << 20

// pack writes srcDir to outPath in format.
func pack(format, srcDir, outPath string) error {
	switch format {
	case configjson.PackTarZstSeek:
		return writeTarZstSeekable(srcDir, outPath)
	default:
		return fmt.Errorf("pack.format %q is not supported", format)
	}
}

// writeTarZstSeekable packs srcDir into a seekable zstd tar at outPath.
//
// The archive is written to a temporary file in the same directory and renamed
// into place, so an interrupted build never leaves a truncated artifact under
// the final name.
func writeTarZstSeekable(srcDir, outPath string) (err error) {
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(outPath), "."+filepath.Base(outPath)+".*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()

	if err := packTarZst(srcDir, tmp); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// CreateTemp makes the file 0600; an artifact is not secret.
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), outPath)
}

// packTarZst layers tar.Writer over a seekable-zstd writer. tar.Writer.AddFS
// preserves symlinks via os.DirFS's fs.ReadLinkFS since Go 1.25. The seekable
// writer's Close writes the seek table.
func packTarZst(srcDir string, out *os.File) (err error) {
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBestCompression))
	if err != nil {
		return err
	}
	defer func() { _ = enc.Close() }()

	sw, err := seekable.NewWriter(out, enc)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := sw.Close(); err == nil {
			err = cerr
		}
	}()

	bw := bufio.NewWriterSize(sw, frameSize)
	tw := tar.NewWriter(bw)
	if err := tw.AddFS(os.DirFS(srcDir)); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return bw.Flush()
}
