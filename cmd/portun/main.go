// Command portun is the all-in-one Portun binary: "serve" runs the platform,
// "migrate" applies the database migrations and "version" prints the build
// information. It only wires: everything lives in internal/app/portun
// (ADR-0016), where the commands and every environment variable are
// documented.
package main

import (
	"os"

	"github.com/antonyrejith/portun/internal/app/portun"
)

func main() {
	os.Exit(portun.Main(os.Args[1:]))
}
