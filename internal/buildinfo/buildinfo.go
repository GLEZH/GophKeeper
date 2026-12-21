// Package buildinfo prints the version, the build date and the commit of a binary
package buildinfo

import (
	"fmt"
	"io"
)

// notAvailable replaces the fields that were not set at build time
const notAvailable = "N/A"

// Info describes a binary, the values are set with -ldflags at build time
type Info struct {
	Version string
	Date    string
	Commit  string
}

// Print writes one field per line, an empty field is printed as N/A
func (i Info) Print(w io.Writer) {
	fmt.Fprintf(w, "Build version: %s\n", value(i.Version))
	fmt.Fprintf(w, "Build date: %s\n", value(i.Date))
	fmt.Fprintf(w, "Build commit: %s\n", value(i.Commit))
}

func value(field string) string {
	if field == "" {
		return notAvailable
	}
	return field
}
