// Package cfg resolves the per-user directories the handler reads and
// writes.
//
// The paths are resolved literally from the XDG variables. os.UserCacheDir is
// not used because it returns ~/Library/Caches on macOS, which would not match
// where the builder writes artifacts.
package cfg

import (
	"errors"
	"path/filepath"
)

// Dirs holds the resolved directories.
type Dirs struct {
	Home     string
	DataHome string // ${XDG_DATA_HOME:-$HOME/.local/share}
	CacheDir string // ${XDG_CACHE_HOME:-$HOME/.cache}/ngicks/building-site
	DataDir  string // <DataHome>/ngicks/building-site
}

// Resolve reads HOME, XDG_DATA_HOME and XDG_CACHE_HOME through getenv.
func Resolve(getenv func(string) string) (Dirs, error) {
	home := getenv("HOME")
	if home == "" {
		return Dirs{}, errors.New("resolving base dirs: $HOME is not set")
	}
	dataHome := xdg(getenv("XDG_DATA_HOME"), filepath.Join(home, ".local", "share"))
	cacheHome := xdg(getenv("XDG_CACHE_HOME"), filepath.Join(home, ".cache"))
	return Dirs{
		Home:     home,
		DataHome: dataHome,
		CacheDir: filepath.Join(cacheHome, "ngicks", "building-site"),
		DataDir:  filepath.Join(dataHome, "ngicks", "building-site"),
	}, nil
}

// xdg ignores a relative value, as the XDG base directory spec requires.
func xdg(value, fallback string) string {
	if filepath.IsAbs(value) {
		return value
	}
	return fallback
}
