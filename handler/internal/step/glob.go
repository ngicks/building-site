package step

import (
	"path"
	"strings"
)

// matchGlob matches a slash-separated name against pattern. Each pattern
// element follows path.Match, and a `**` element matches zero or more
// elements. path.Match alone has no recursive wildcard.
func matchGlob(pattern, name string) (bool, error) {
	return matchElems(strings.Split(pattern, "/"), strings.Split(name, "/"))
}

func matchElems(pat, name []string) (bool, error) {
	for len(pat) > 0 {
		if pat[0] == "**" {
			for i := 0; i <= len(name); i++ {
				ok, err := matchElems(pat[1:], name[i:])
				if err != nil || ok {
					return ok, err
				}
			}
			return false, nil
		}
		if len(name) == 0 {
			return false, nil
		}
		ok, err := path.Match(pat[0], name[0])
		if err != nil || !ok {
			return false, err
		}
		pat, name = pat[1:], name[1:]
	}
	return len(name) == 0, nil
}
