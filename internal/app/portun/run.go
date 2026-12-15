package portun

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/antonyrejith/portun/internal/platform/config"
	plog "github.com/antonyrejith/portun/internal/platform/log"
	"github.com/antonyrejith/portun/internal/platform/version"
)

// Exit statuses.
const (
	ExitOK      = 0
	ExitFailure = 1
	ExitUsage   = 2
)

const usage = `usage: portun <command>

commands:
  serve                                  run the server until SIGINT or SIGTERM
  migrate [--bootstrap-roles] [--reconciler-publication]
                                         apply the database migrations
  version                                print the build information as JSON

Configuration comes from PORTUN_* environment variables.
`

// Main runs the command line args (without the program name) with the process
// environment, standard streams and signal handling, and returns the exit
// status. It is the only function cmd/portun calls.
func Main(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return Run(ctx, args, os.LookupEnv, os.Stdout, os.Stderr)
}

// Run dispatches a command. Logs and command output go to stdout, usage and
// startup problems to stderr.
func Run(ctx context.Context, args []string, env config.LookupFunc, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return ExitUsage
	}
	switch args[0] {
	case "serve":
		return serveCmd(ctx, args[1:], env, stdout, stderr)
	case "migrate":
		return migrateCmd(ctx, args[1:], env, stdout, stderr)
	case "version":
		return versionCmd(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		_, _ = fmt.Fprint(stdout, usage)
		return ExitOK
	default:
		_, _ = fmt.Fprintf(stderr, "portun: unknown command %q\n\n%s", args[0], usage)
		return ExitUsage
	}
}

func newFlags(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet("portun "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func serveCmd(ctx context.Context, args []string, env config.LookupFunc, stdout, stderr io.Writer) int {
	fs := newFlags("serve", stderr)
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return ExitUsage
	}
	cfg, err := LoadServeConfig(env)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "portun: serve:", err)
		return ExitFailure
	}
	if err := Serve(ctx, cfg, Options{LogOutput: stdout}); err != nil {
		_, _ = fmt.Fprintln(stderr, "portun: serve:", err)
		return ExitFailure
	}
	return ExitOK
}

func migrateCmd(ctx context.Context, args []string, env config.LookupFunc, stdout, stderr io.Writer) int {
	fs := newFlags("migrate", stderr)
	var opts MigrateOptions
	fs.BoolVar(&opts.BootstrapRoles, "bootstrap-roles", false, "create the portun_app and portun_platform roles (development only)")
	fs.BoolVar(&opts.ReconcilerPublication, "reconciler-publication", false, "create the logical-replication publication of the audit reconciler")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return ExitUsage
	}
	cfg, err := LoadMigrateConfig(env)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "portun: migrate:", err)
		return ExitFailure
	}
	level, err := plog.ParseLevel(cfg.LogLevel)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "portun: migrate:", err)
		return ExitFailure
	}
	if err := Migrate(ctx, cfg, opts, plog.New(stdout, level)); err != nil {
		_, _ = fmt.Fprintln(stderr, "portun: migrate:", err)
		return ExitFailure
	}
	return ExitOK
}

func versionCmd(args []string, stdout, stderr io.Writer) int {
	fs := newFlags("version", stderr)
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return ExitUsage
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(version.Get()); err != nil {
		_, _ = fmt.Fprintln(stderr, "portun: version:", err)
		return ExitFailure
	}
	return ExitOK
}
