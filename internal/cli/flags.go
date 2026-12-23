package cli

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// argument is a positional argument of a command.
type argument struct {
	name     string
	help     string
	optional bool
	many     bool // takes all further arguments too. Only the last one
}

const repoHelp = "Name of a file in config/repos, or a path to a YAML file."

func repoArgument() argument { return argument{name: "repo", help: repoHelp} }

func (p argument) String() string {
	switch {
	case p.optional:
		return "[" + p.name + "]"
	case p.many:
		return "<" + p.name + ">..."
	}
	return "<" + p.name + ">"
}

// newCommand returns a command that checks its arguments before it runs. An *round.InputError or a *quicktext.InputError
// of run is a usage error.
func newCommand(name, about string, arguments []argument, run func(ctx context.Context, args []string) error) *cobra.Command {
	use, list := name+" [OPTIONS]", ""
	for _, p := range arguments {
		use += " " + p.String()
		list += helpLine(p.name, p.help)
	}
	cmd := &cobra.Command{
		Use:   use,
		Short: about,
		Args:  func(_ *cobra.Command, args []string) error { return checkArguments(arguments, args) },
		RunE: func(cmd *cobra.Command, args []string) error {
			return asUsage(run(cmd.Context(), args))
		},
		DisableFlagsInUseLine: true,
	}
	if list != "" {
		cmd.Long = "Arguments:\n" + list
	}
	cmd.Flags().SortFlags = false
	addHelpFlag(cmd)
	return cmd
}

func checkArguments(arguments []argument, args []string) error {
	for i, p := range arguments {
		if i >= len(args) && !p.optional {
			return usagef("Missing argument '%s'.", p.name)
		}
		if p.many {
			return nil
		}
	}
	if extra := args[min(len(arguments), len(args)):]; len(extra) > 0 {
		return usagef("Got unexpected extra argument(s) (%s)", strings.Join(extra, " "))
	}
	return nil
}

// required makes a command refuse to run without these options.
func required(cmd *cobra.Command, names ...string) {
	check := cmd.Args
	cmd.Args = func(cmd *cobra.Command, args []string) error {
		if err := check(cmd, args); err != nil {
			return err
		}
		for _, name := range names {
			if !cmd.Flags().Changed(name) {
				return usagef("Missing option '--%s'.", name)
			}
		}
		return nil
	}
}

// options are what several commands have in common.
type options struct {
	models  string
	board   string
	results string
	export  bool
	json    bool
}

func (o *options) modelsFlag(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.models, "llm", "", "off | fake | live. Default: live when a key is set, else off.")
}

func (o *options) boardFlag(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.board, "board", "", "Board file. Default: <data dir>/boards/<repo>.sqlite")
}

func (o *options) resultsFlag(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.results, "results", "", "Folder for the export. Default: ./results")
}

func (o *options) exportFlag(cmd *cobra.Command, help string) {
	o.export = true
	addPair(cmd, &o.export, "export", help)
}

func (o *options) jsonFlag(cmd *cobra.Command, help string) { addSwitch(cmd, &o.json, "json", help) }

// noValue is what the parser hands over for a switch without "=...".
const noValue = "\x00"

// switchValue is an option without a value: --json, and --no-export, which switches off what --export switches on.
type switchValue struct {
	target *bool
	to     bool
}

func (v *switchValue) Set(text string) error {
	if text != noValue {
		return errors.New("it does not take a value")
	}
	*v.target = v.to
	return nil
}

func (v *switchValue) String() string {
	return strconv.FormatBool(v.target != nil && *v.target == v.to)
}

// Type is "bool", so the parser and the help know that no value follows.
func (*switchValue) Type() string { return "bool" }

func addSwitch(cmd *cobra.Command, target *bool, name, help string) {
	addTo(cmd, target, true, name, help)
}

// addPair adds --name and --no-name. The last one wins.
func addPair(cmd *cobra.Command, target *bool, name, help string) {
	addTo(cmd, target, true, name, help)
	addTo(cmd, target, false, "no-"+name, "")
}

func addTo(cmd *cobra.Command, target *bool, to bool, name, help string) {
	cmd.Flags().VarPF(&switchValue{target: target, to: to}, name, "", help).NoOptDefVal = noValue
}

// addHelpFlag adds --help without the short form cobra gives it.
func addHelpFlag(cmd *cobra.Command) {
	addSwitch(cmd, new(bool), "help", "Show this message and exit.")
}

// numberValue is a whole number with a smallest value.
type numberValue struct {
	target  *int
	minimum *int // nil: none
}

func (v *numberValue) Set(text string) error {
	number, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil {
		return errors.New("it must be a whole number")
	}
	if v.minimum != nil && number < *v.minimum {
		return fmt.Errorf("it must be at least %d", *v.minimum)
	}
	*v.target = number
	return nil
}

func (v *numberValue) String() string {
	if v.target == nil {
		return "0"
	}
	return strconv.Itoa(*v.target)
}

func (*numberValue) Type() string { return "int" }

func addNumber(cmd *cobra.Command, target *int, name string, fallback int, minimum *int, help string) {
	*target = fallback
	cmd.Flags().Var(&numberValue{target: target, minimum: minimum}, name, fmt.Sprintf("%s Default: %d", help, fallback))
}

// help prints what a command does, its arguments, its options and its commands.
func (a *app) help(cmd *cobra.Command) {
	text := cmd.Short + "\n\nUsage: " + cmd.UseLine() + "\n"
	if cmd.Long != "" {
		text += "\n" + cmd.Long
	}
	text += "\nOptions:\n"
	cmd.Flags().VisitAll(func(flag *pflag.Flag) {
		if flag.Name == "help" { // it comes last
			return
		}
		name := "--" + flag.Name
		if positive, found := strings.CutPrefix(flag.Name, "no-"); found && cmd.Flags().Lookup(positive) != nil {
			return
		}
		if cmd.Flags().Lookup("no-"+flag.Name) != nil {
			name += ", --no-" + flag.Name
		}
		if kind := flag.Value.Type(); kind != "bool" {
			name += " <" + kind + ">"
		}
		text += helpLine(name, flag.Usage)
	})
	text += helpLine("--help", cmd.Flags().Lookup("help").Usage)
	if cmd.HasAvailableSubCommands() {
		text += "\nCommands:\n"
		for _, sub := range cmd.Commands() {
			if sub.IsAvailableCommand() {
				first, _, _ := strings.Cut(sub.Short, ". ")
				text += helpLine(sub.Name(), strings.TrimSuffix(first, ".")+".")
			}
		}
	}
	_, _ = a.out.Write([]byte(text)) // the exit code says when it cannot be written
}

func helpLine(name, about string) string {
	return strings.TrimRight(fmt.Sprintf("  %-26s %s", name, about), " ") + "\n"
}
