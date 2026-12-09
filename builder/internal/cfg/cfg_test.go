package cfg

import (
	"path/filepath"
	"testing"
)

func TestBase(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		want    string
		wantErr bool
	}{
		{
			name: "XDG_CACHE_HOME wins",
			env:  map[string]string{"XDG_CACHE_HOME": "/xdg", "HOME": "/home/u"},
			want: filepath.FromSlash("/xdg/ngicks/building-site"),
		},
		{
			name: "HOME fallback",
			env:  map[string]string{"HOME": "/home/u"},
			want: filepath.FromSlash("/home/u/.cache/ngicks/building-site"),
		},
		{
			name: "relative XDG_CACHE_HOME is ignored",
			env:  map[string]string{"XDG_CACHE_HOME": "rel", "HOME": "/home/u"},
			want: filepath.FromSlash("/home/u/.cache/ngicks/building-site"),
		},
		{
			name:    "nothing set",
			env:     map[string]string{},
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := cacheDir(func(k string) string { return tc.env[k] })
			if tc.wantErr {
				if err == nil {
					t.Fatalf("want error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("cacheDir() = %q, want %q", got, tc.want)
			}
		})
	}
}
