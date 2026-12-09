// Package cfg resolves the directories building-site reads and writes. Each artifact
// kind nests its own subdirectory under Base.
package cfg

import (
	"errors"
	"os"
	"path/filepath"
)

// CacheDir returns ${XDG_CACHE_HOME:-$HOME/.cache}/ngicks/building-site.
//
// It does not use os.UserCacheDir. That function returns ~/Library/Caches on
// macOS, and the cache would then live in a different place on each host OS
// that shares this layout.
func CacheDir() (string, error) {
	return cacheDir(os.Getenv)
}

func cacheDir(getenv func(string) string) (string, error) {
	// The XDG base directory spec says to ignore relative paths.
	cache := getenv("XDG_CACHE_HOME")
	if !filepath.IsAbs(cache) {
		home := getenv("HOME")
		if home == "" {
			return "", errors.New("resolving cache dir: neither $XDG_CACHE_HOME nor $HOME is set")
		}
		cache = filepath.Join(home, ".cache")
	}
	return filepath.Join(cache, "ngicks", "building-site"), nil
}
