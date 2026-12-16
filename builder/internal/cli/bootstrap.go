package cli

import (
	"fmt"
	"io"

	"github.com/ngicks/building-site/builder/internal/scaffold"
)

// PrintBaseDisks writes one line per base disk: its path, and whether it was
// already current.
func PrintBaseDisks(w io.Writer, results []scaffold.Result) error {
	for _, r := range results {
		state := "created"
		if r.Skipped {
			state = "current"
		}
		if _, err := fmt.Fprintf(w, "%s\t%s\n", r.Path, state); err != nil {
			return err
		}
	}
	return nil
}
