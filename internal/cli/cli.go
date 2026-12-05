// Package cli parses ng's command line.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
)

// AutoServer is the Server value of "ng --server" given without an
// address: attach to the Neovim that ng left behind.
const AutoServer = "\x00auto"

// Config is the parsed command line.
type Config struct {
	Nvim       string
	Server     string // "", an address, or AutoServer
	Listen     string // address for the Neovim ng starts, or "" for a new socket
	Cols, Rows int
	// ServerSize: attach to the --server with its own 'columns' and
	// 'lines' (no --geometry given), so that ng comes back at the size
	// the server had.
	ServerSize bool
	Version    bool
	Trace      string // file for --trace, or ""
	NoFork     bool   // -f, --nofork: stay in the foreground
	NvimArgs   []string
}

// ErrHelp is returned for -h/--help after the usage has been printed.
var ErrHelp = flag.ErrHelp

// Parse parses args (without the program name). Usage and errors are
// written to out.
func Parse(args []string, out io.Writer) (*Config, error) {
	c := &Config{}
	fs := flag.NewFlagSet("ng", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.StringVar(&c.Nvim, "nvim", "nvim", "Neovim executable to start")
	fs.StringVar(&c.Server, "server", "",
		"attach to a running Neovim server (socket path or host:port);\n"+
			"without an address, attach to the one a crashed ng left behind")
	fs.StringVar(&c.Listen, "listen", "",
		"start Neovim listening on `ADDRESS` (socket path or host:port) instead of a\n"+
			"new socket, so that scripts can reach it (nvim --server ADDRESS --remote ...)")
	geometry := fs.String("geometry", "80x24", "initial grid size as COLSxROWS\n"+
		"(with --server, the server's 'columns' and 'lines' by default)")
	fs.BoolVar(&c.Version, "version", false, "print the version and exit")
	fs.BoolVar(&c.NoFork, "f", false, "stay in the foreground instead of giving the terminal back (like gvim -f);\n"+
		"use it when a program waits for the editor, such as git's core.editor")
	fs.BoolVar(&c.NoFork, "nofork", false, "same as -f")
	fs.StringVar(&c.Trace, "trace", "", "write received redraw events and frame timing to `FILE` (for bug reports)")
	fs.Usage = func() {
		fmt.Fprintf(out, "usage: ng [-f] [options] [--listen ADDRESS] [--] [nvim arguments...]\n       ng [-f] --server [ADDRESS]\n\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(allowBareServer(args)); err != nil {
		return nil, err
	}
	if _, err := fmt.Sscanf(*geometry, "%dx%d", &c.Cols, &c.Rows); err != nil || c.Cols < 1 || c.Rows < 1 {
		return nil, fmt.Errorf("invalid --geometry %q (want COLSxROWS)", *geometry)
	}
	c.ServerSize = c.Server != ""
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "geometry" {
			c.ServerSize = false
		}
	})
	c.NvimArgs = fs.Args()
	if c.Server != "" && len(c.NvimArgs) > 0 {
		return nil, errors.New("nvim arguments cannot be used with --server")
	}
	if c.Server != "" && c.Listen != "" {
		return nil, errors.New("--listen starts a new Neovim and --server attaches to a running one; use only one")
	}
	return c, nil
}

// allowBareServer turns a "--server" that has no address after it into
// "--server=<AutoServer>", since package flag requires a value.
func allowBareServer(args []string) []string {
	out := make([]string, 0, len(args))
	for i := range args {
		a := args[i]
		if a == "--" {
			return append(out, args[i:]...)
		}
		if a == "--server" || a == "-server" {
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				out = append(out, "--server="+AutoServer)
				continue
			}
		}
		out = append(out, a)
	}
	return out
}
