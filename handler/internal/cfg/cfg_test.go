package cfg

import (
	"path/filepath"
	"testing"
)

func TestResolve(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		want    Dirs
		wantErr bool
	}{
		{
			name: "defaults from HOME",
			env:  map[string]string{"HOME": "/h"},
			want: Dirs{
				Home:     "/h",
				DataHome: filepath.FromSlash("/h/.local/share"),
				CacheDir: filepath.FromSlash("/h/.cache/ngicks/building-site"),
				DataDir:  filepath.FromSlash("/h/.local/share/ngicks/building-site"),
			},
		},
		{
			name: "XDG values win",
			env:  map[string]string{"HOME": "/h", "XDG_DATA_HOME": "/d", "XDG_CACHE_HOME": "/c"},
			want: Dirs{
				Home:     "/h",
				DataHome: "/d",
				CacheDir: filepath.FromSlash("/c/ngicks/building-site"),
				DataDir:  filepath.FromSlash("/d/ngicks/building-site"),
			},
		},
		{
			name: "relative XDG values are ignored",
			env:  map[string]string{"HOME": "/h", "XDG_DATA_HOME": "d", "XDG_CACHE_HOME": "c"},
			want: Dirs{
				Home:     "/h",
				DataHome: filepath.FromSlash("/h/.local/share"),
				CacheDir: filepath.FromSlash("/h/.cache/ngicks/building-site"),
				DataDir:  filepath.FromSlash("/h/.local/share/ngicks/building-site"),
			},
		},
		{name: "no HOME", env: map[string]string{"XDG_DATA_HOME": "/d"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Resolve(func(k string) string { return tc.env[k] })
			if tc.wantErr {
				if err == nil {
					t.Fatalf("want error, got %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("Resolve() = %+v, want %+v", got, tc.want)
			}
		})
	}
}
