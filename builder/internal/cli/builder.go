package cli

import (
	"fmt"
	"io"

	"github.com/ngicks/building-site/builder/internal/buildervm"
)

// PrintBuilderVms writes one line per builder VM: its Lima instance name, and
// what the command did to it or found it in.
func PrintBuilderVms(w io.Writer, results []buildervm.Result) error {
	for _, r := range results {
		if _, err := fmt.Fprintf(w, "%s\t%s\n", r.Instance, r.State); err != nil {
			return err
		}
	}
	return nil
}
