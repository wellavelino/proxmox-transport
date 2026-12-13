// Package cli wires the proxmox-transport commands to cobra.
package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/wellavelino/proxmox-transport/internal/config"
	"github.com/wellavelino/proxmox-transport/internal/errs"
	"github.com/wellavelino/proxmox-transport/internal/hostops"
	"github.com/wellavelino/proxmox-transport/internal/move"
	"github.com/wellavelino/proxmox-transport/internal/proxmox"
	"github.com/wellavelino/proxmox-transport/internal/run"
	"github.com/wellavelino/proxmox-transport/internal/secrets"
	"github.com/wellavelino/proxmox-transport/internal/sshx"
)

// Main runs proxmox-transport and returns the process exit code.
func Main(args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return execute(ctx, args, stdout, stderr, nil)
}

// execute is Main with the Mover factory injectable: nil builds the real one
// from the config, tests pass one backed by fakes.
func execute(ctx context.Context, args []string, stdout, stderr io.Writer, newMover func(*app) (*move.Mover, error)) int {
	red := secrets.FromEnvValues(os.Getenv)
	errw := red.Writer(stderr)
	defer errw.Flush()
	a := &app{red: red, stdout: stdout, stderr: errw, json: wantsJSON(args), newMover: newMover}
	if a.newMover == nil {
		a.newMover = (*app).realMover
	}
	root := a.rootCmd()
	root.SetArgs(args)
	err := root.ExecuteContext(ctx)
	if err != nil && !a.started {
		err = &errs.Error{Kind: errs.Refused, Err: err}
	}
	if err != nil {
		if a.json {
			_ = json.NewEncoder(stdout).Encode(map[string]any{"error": red.Scrub(err.Error()), "code": errs.KindOf(err)})
		} else {
			fmt.Fprintln(errw, "proxmox-transport:", err)
		}
	}
	return errs.ExitCode(err)
}

// wantsJSON pre-scans args so that flag parsing errors are reported as JSON too.
func wantsJSON(args []string) bool {
	for _, s := range args {
		if s == "--" {
			return false
		}
		if s == "--json" || s == "--json=true" {
			return true
		}
	}
	return false
}

type app struct {
	red        *secrets.Redactor
	stdout     io.Writer
	stderr     io.Writer
	json       bool
	configPath string
	started    bool // a command's RunE was reached; errors before it are usage errors
	newMover   func(*app) (*move.Mover, error)
}

type redactedOut struct{ a *app }

func (r redactedOut) Write(p []byte) (int, error) {
	if _, err := io.WriteString(r.a.stdout, r.a.red.Scrub(string(p))); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (a *app) action(fn func(cmd *cobra.Command, args []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		a.started = true
		return fn(cmd, args)
	}
}

func (a *app) rootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "proxmox-transport",
		Short:         "Move and prune LXC containers and VMs between standalone Proxmox VE hosts",
		Version:       version(),
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(*cobra.Command, []string) error {
			if a.configPath == "" {
				a.configPath = os.Getenv("PROXMOX_TRANSPORT_CONFIG")
			}
			return nil
		},
	}
	root.SetOut(redactedOut{a})
	root.SetErr(a.stderr)
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().BoolVar(&a.json, "json", a.json, "print JSON output on stdout")
	root.PersistentFlags().StringVar(&a.configPath, "config", "", "config YAML path (default $PROXMOX_TRANSPORT_CONFIG)")
	root.AddCommand(a.moveCmd(), a.pruneCmd())
	return root
}

func (a *app) mover() (*move.Mover, error) { return a.newMover(a) }

func (a *app) realMover() (*move.Mover, error) {
	cfg, err := config.Load(a.configPath)
	if err != nil {
		return nil, &errs.Error{Kind: errs.Refused, Err: err}
	}
	for _, h := range cfg.Hosts {
		a.red.AddToken(os.Getenv(h.TokenEnv))
	}
	local := run.Local{}
	return &move.Mover{
		Cfg: cfg,
		Client: func(h config.Host) (proxmox.Client, error) {
			t, err := secrets.Token(os.Getenv, h.TokenEnv, h.Name)
			if err != nil {
				return nil, &errs.Error{Kind: errs.Refused, Err: err}
			}
			return proxmox.New(h.Endpoint, h.Insecure, t), nil
		},
		Host: func(h config.Host) hostops.Host {
			return &hostops.SSHHost{Runner: local, Target: sshx.Target{Dest: h.SSH, Sudo: h.Sudo}, Log: a.stderr}
		},
		Runner: local,
		Now:    time.Now,
		Log:    a.stderr,
	}, nil
}

func (a *app) moveCmd() *cobra.Command {
	var o move.Opts
	cmd := &cobra.Command{
		Use:   "move <vmid> --from <host> --to <host> --yes",
		Short: "Move a container or VM to another Proxmox host (stop, dump, verify, restore)",
		Args:  cobra.ExactArgs(1),
		RunE: a.action(func(cmd *cobra.Command, args []string) error {
			vmid, err := strconv.Atoi(args[0])
			if err != nil || vmid <= 0 {
				return errs.Refusedf("vmid must be a positive number, got %q", args[0])
			}
			o.VMID = vmid
			m, err := a.mover()
			if err != nil {
				return err
			}
			res, err := m.Move(cmd.Context(), o)
			if err != nil {
				return err
			}
			if a.json {
				return json.NewEncoder(a.stdout).Encode(res)
			}
			fmt.Fprintf(a.stdout, "Moved %s %d from %s to %s as %d (storage %s); target is %s.\nSource on %s: %s\n",
				res.Type, res.VMID, res.From, res.To, res.TargetVMID, res.Storage, res.Target, res.From, res.Source)
			return nil
		}),
	}
	fl := cmd.Flags()
	fl.StringVar(&o.From, "from", "", "source host name (required)")
	fl.StringVar(&o.To, "to", "", "target host name (required)")
	fl.IntVar(&o.ToVMID, "to-vmid", 0, "restore under this VMID on the target")
	fl.StringVar(&o.Storage, "storage", "", "target storage (default: source primary storage)")
	fl.BoolVar(&o.Start, "start", false, "start the guest on the target after source is set onboot=0")
	fl.BoolVar(&o.Yes, "yes", false, "confirm the move")
	return cmd
}

func (a *app) pruneCmd() *cobra.Command {
	var o move.PruneOpts
	cmd := &cobra.Command{
		Use:   "prune <vmid> --host <host> --yes",
		Short: "Delete the stopped copy a move left behind (pct|qm destroy --purge)",
		Args:  cobra.ExactArgs(1),
		RunE: a.action(func(cmd *cobra.Command, args []string) error {
			vmid, err := strconv.Atoi(args[0])
			if err != nil || vmid <= 0 {
				return errs.Refusedf("vmid must be a positive number, got %q", args[0])
			}
			o.VMID = vmid
			m, err := a.mover()
			if err != nil {
				return err
			}
			res, err := m.Prune(cmd.Context(), o)
			if err != nil {
				return err
			}
			if a.json {
				return json.NewEncoder(a.stdout).Encode(res)
			}
			fmt.Fprintf(a.stdout, "Destroyed %s %d (%s) on %s", res.Type, res.VMID, res.Name, res.Host)
			if len(res.CopiesOn) > 0 {
				fmt.Fprintf(a.stdout, "; copy remains on %s", strings.Join(res.CopiesOn, ", "))
			}
			fmt.Fprintln(a.stdout)
			return nil
		}),
	}
	fl := cmd.Flags()
	fl.StringVar(&o.Host, "host", "", "host holding the copy to delete (required)")
	fl.BoolVar(&o.Force, "force", false, "delete even if no guest of the same name exists on another host")
	fl.BoolVar(&o.Yes, "yes", false, "confirm the deletion")
	return cmd
}
