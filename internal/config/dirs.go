// Package config reads the configuration: one YAML file per repository, the ranking and the reader roles they
// share, and the folders Checky works in.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Project-Checky/Checky/internal/textutil"
)

// Dirs are the folders Checky reads and writes. Each has a variable of its own, and an empty variable counts as
// not set.
type Dirs struct {
	Root    string // CHECKY_ROOT: the checkout, or the folder of the installation
	Data    string // CHECKY_DATA: boards, clones and caches, outside the repository because they are large
	Config  string // CHECKY_CONFIG: ranking.yaml, personas.yaml, models.yaml and repos/
	Repos   string // CHECKY_REPOS: the clones
	Boards  string // CHECKY_BOARDS
	Results string // CHECKY_RESULTS_DIR: the exports
	LogFile string // CHECKY_LOG_FILE

	// Plugins is the list of the plugins, CHECKY_PLUGINS or plugins.yaml in Config. It names programs that Checky starts.
	Plugins      string
	PluginsNamed bool // CHECKY_PLUGINS is set
	// PluginsForeign says that only the working folder names that list. It could be that of an analysed repository, so its
	// programs must not run. See LoadEnvFile, which leaves a .env file alone for the same reason.
	PluginsForeign bool

	Features string // CHECKY_FEATURES: the list of features to switch off, by default features.yaml in Config. Optional
}

// DirsFromEnv reads the folders from the environment. Call LoadEnvFile first, the .env file may name them.
func DirsFromEnv() (Dirs, error) {
	root, trusted, err := projectRoot()
	if err != nil {
		return Dirs{}, err
	}
	config := pathFromEnv("CHECKY_CONFIG", filepath.Join(root, "config"))
	data := pathFromEnv("CHECKY_DATA", filepath.Join(root, ".checky"))
	return Dirs{
		Root:    root,
		Data:    data,
		Config:  config,
		Repos:   pathFromEnv("CHECKY_REPOS", filepath.Join(data, "repos")),
		Boards:  pathFromEnv("CHECKY_BOARDS", filepath.Join(data, "boards")),
		Results: pathFromEnv("CHECKY_RESULTS_DIR", filepath.Join(root, "results")),
		LogFile: pathFromEnv("CHECKY_LOG_FILE", filepath.Join(data, "logs", "checky.log")),

		Plugins:        pathFromEnv("CHECKY_PLUGINS", filepath.Join(config, "plugins.yaml")),
		Features:       pathFromEnv("CHECKY_FEATURES", filepath.Join(config, "features.yaml")),
		PluginsNamed:   os.Getenv("CHECKY_PLUGINS") != "",
		PluginsForeign: !trusted && os.Getenv("CHECKY_CONFIG") == "" && os.Getenv("CHECKY_PLUGINS") == "",
	}, nil
}

// Board returns the board file of a repository.
func (d Dirs) Board(repo string) string {
	return filepath.Join(d.Boards, repo+".sqlite")
}

func pathFromEnv(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return ExpandHome(value)
	}
	return fallback
}

// ExpandHome puts the home folder of the user in place of a leading "~".
func ExpandHome(path string) string {
	rest, found := strings.CutPrefix(path, "~")
	if !found || (rest != "" && rest[0] != '/') {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	return filepath.Join(home, rest)
}

// projectRoot is CHECKY_ROOT, else the checkout around the working folder, else the one around the program. The
// dashboard starts the program in a checkout and states no root. trusted is false when only the working folder says so:
// it can be the checkout of somebody else.
func projectRoot() (root string, trusted bool, err error) {
	if root := os.Getenv("CHECKY_ROOT"); root != "" {
		return ExpandHome(root), true, nil
	}
	working, err := os.Getwd()
	if err != nil {
		return "", false, fmt.Errorf("find the project root: %w", err)
	}
	own, installed := programCheckout()
	if root, found := checkoutAround(working); found {
		return root, installed && sameFolder(root, own), nil
	}
	if installed {
		return own, true, nil
	}
	return working, false, nil
}

// programCheckout returns the checkout the program lies in, as bin/checky does.
func programCheckout() (root string, found bool) {
	program, err := os.Executable()
	if err == nil {
		program, err = filepath.EvalSymlinks(program)
	}
	if err != nil {
		return "", false
	}
	return checkoutAround(filepath.Dir(program))
}

func sameFolder(a, b string) bool {
	first, err := os.Stat(a)
	if err != nil {
		return false
	}
	second, err := os.Stat(b)
	return err == nil && os.SameFile(first, second)
}

func checkoutAround(folder string) (root string, found bool) {
	for {
		if info, err := os.Stat(filepath.Join(folder, "config", "repos")); err == nil && info.IsDir() {
			return folder, true
		}
		parent := filepath.Dir(folder)
		if parent == folder {
			return "", false
		}
		folder = parent
	}
}

// LoadEnvFile reads the KEY=VALUE lines of CHECKY_ENV_FILE, or of .env in the project root, into the environment.
// A variable that is set already wins, also an empty one. A missing file is no error, and no value is ever printed.
//
// The .env file of a checkout that only the working folder names is left alone, and its path returned. It could be that
// of an analysed repository, and one line in it would send the keys of the user to another address.
func LoadEnvFile() (ignored string, err error) {
	path := os.Getenv("CHECKY_ENV_FILE")
	if path == "" {
		root, trusted, err := projectRoot()
		if err != nil {
			return "", err
		}
		path = filepath.Join(root, ".env")
		if !trusted {
			if _, err := os.Stat(path); err != nil {
				return "", nil // there is nothing to leave alone
			}
			return path, nil
		}
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the environment file: %w", err)
	}
	return "", setVariables(path, string(data))
}

func setVariables(path, text string) error {
	for line := range strings.Lines(text) {
		line = textutil.TrimSpace(line)
		key, value, found := strings.Cut(line, "=")
		if !found || strings.HasPrefix(line, "#") {
			continue
		}
		key = textutil.TrimSpace(key)
		if _, set := os.LookupEnv(key); set {
			continue
		}
		value = strings.Trim(strings.Trim(textutil.TrimSpace(value), `"`), "'")
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("environment file %s: variable %q: %w", path, key, err)
		}
	}
	return nil
}

var variable = regexp.MustCompile(`\$\{(\w+)\}`)

// expand resolves ${VARIABLE} and "~" in a path of a repo file. The folders of Checky have their defaults, any other
// variable that is not set is empty.
func (d Dirs) expand(path string) string {
	return ExpandHome(variable.ReplaceAllStringFunc(path, func(match string) string {
		switch name := match[2 : len(match)-1]; name {
		case "CHECKY_REPOS":
			return d.Repos
		case "CHECKY_ROOT":
			return d.Root
		case "CHECKY_DATA":
			return d.Data
		default:
			return os.Getenv(name)
		}
	}))
}
