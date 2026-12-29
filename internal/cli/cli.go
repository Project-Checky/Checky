// Package cli is the command line of Checky. Every command has a file of its own that reads the arguments, calls the
// package that does the work and prints what came out.
//
// The dashboard starts most of the commands. It reads their output, their exit codes and the JSON lines behind --json,
// so these are a contract:
//
//	0    done
//	1    something failed, or a rule is broken
//	2    wrong arguments, no model can be called, or doctor finds no board
//	3    the board holds no completed analysis
//	143  stopped by SIGTERM, 130 by an interrupt
package cli

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/Project-Checky/Checky/internal/catalog"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/config/logfile"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/live"
	"github.com/Project-Checky/Checky/internal/plugin"
	"github.com/Project-Checky/Checky/internal/round"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// Main runs the command that args name, without the name of the program, and returns the exit code of the process. It
// handles the signals of the process.
func Main(args []string, stdout, stderr io.Writer) int {
	ctx, stop := withSignals(context.Background())
	defer stop()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	a := &app{
		args: args,
		out:  &printer{to: stdout, broke: cancel},
		err:  &printer{to: stderr, broke: cancel},
		log:  slog.New(slog.DiscardHandler),
	}
	defer a.close()
	command, err := a.root().ExecuteContextC(ctx)
	return a.exitCode(ctx, command, err)
}

// app is what the commands share. dirs and log are set once the arguments of a command are read.
type app struct {
	args     []string
	out, err *printer

	dirs    config.Dirs
	warned  map[string]bool // see warnOnce
	plugins plugin.Options
	loaded  func(off []string) ([]thinker.Registered, []plugin.Broken, error) // the built-in thinkers and those of the plugins
	log     *slog.Logger
	logFile io.Closer
}

func (a *app) root() *cobra.Command {
	root := &cobra.Command{
		Use:   "checky [OPTIONS] COMMAND [ARGS]...",
		Short: "Checky: visualise and judge a codebase.",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usagef("No such command '%s'.", args[0])
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			a.help(cmd)
			return exitError(codeUsage)
		},
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if !cmd.HasParent() { // it only prints the help
				return nil
			}
			return a.prepare()
		},
		SilenceErrors:     true,
		SilenceUsage:      true,
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},

		DisableFlagsInUseLine: true,
	}
	root.SetArgs(a.args)
	root.SetHelpFunc(func(cmd *cobra.Command, _ []string) { a.help(cmd) })
	root.SetHelpCommand(&cobra.Command{Hidden: true}) // --help is the only way to the help
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		if errors.Is(err, pflag.ErrHelp) { // what the parser makes of -h
			return usagef("No such option: -h")
		}
		return usagef("%v", err)
	})
	addHelpFlag(root)
	root.AddCommand(
		a.applyReviewsCommand(), a.askCommand(), a.catalogCommand(), a.chatCommand(), a.demoResetCommand(), a.demoStepCommand(),
		a.doctorCommand(), a.explainCommand(), a.exportCommand(), a.fetchCommand(), a.rebuildCommand(), a.restoreCommand(),
		a.reviewCommand(), a.runCommand(), a.statusCommand(), a.usageCommand(), a.watchCommand(),
	)
	return root
}

// prepare reads the .env file and the folders, and opens the log.
func (a *app) prepare() (err error) {
	ignored, err := config.LoadEnvFile()
	if err != nil {
		return err
	}
	if ignored != "" {
		a.err.say(ignored + " is not read, because this program lies outside of that checkout. Name the file in CHECKY_ENV_FILE to use it.")
	}
	if a.dirs, err = config.DirsFromEnv(); err != nil {
		return err
	}
	a.plugins = plugin.Options{
		List: a.dirs.Plugins, Named: a.dirs.PluginsNamed, Foreign: a.dirs.PluginsForeign, State: filepath.Join(a.dirs.Data, "plugins"), Warn: a.err.say,
	}
	for _, f := range catalog.Features() {
		a.plugins.Reserved = append(a.plugins.Reserved, f.ID)
	}
	a.loaded = plugin.Catalogue(catalog.All, a.plugins)
	// two words tell the command and mostly the repository. The rest can be a question somebody asked
	command := strings.Join(append([]string{"checky"}, a.args[:min(len(a.args), 2)]...), " ")
	a.log, a.logFile, err = logfile.Setup(a.dirs.LogFile, os.Getenv("CHECKY_LOG_LEVEL"), command, a.err)
	return err
}

func (a *app) close() {
	if a.logFile != nil {
		_ = a.logFile.Close() // the command has ended, and there is no log left to say it in
	}
}

// setup returns what the packages behind the commands work with. Empty options keep the defaults.
func (a *app) setup(o options) round.Setup {
	dirs := a.dirs
	if o.results != "" {
		dirs.Results = o.results
	}
	return round.Setup{
		Dirs:        dirs,
		Thinkers:    a.thinkers,
		SwitchedOff: a.switchedOff, BrokenPlugins: a.brokenPlugins, SkipEndpoints: a.skippedEndpoints,
		Models: func(env llm.Env) (llm.Gateway, error) {
			return live.Open(o.models, live.Source{Env: env, ConfigDir: dirs.Config, DataDir: dirs.Data})
		},
		Say:  a.out.say,
		Warn: a.err.say,
		Log:  a.log,
	}.WithDefaults()
}

// board returns the board file of a repository, or the one the option names.
func (a *app) board(repo *config.Repo, o options) string {
	if o.board != "" {
		return o.board
	}
	return a.dirs.Board(repo.Name)
}
