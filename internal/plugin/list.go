// Package plugin runs thinkers that live in separate programs, built with the module sdk. See docs/plugins.md.
//
// It starts the program, talks to it over the protocol in sdk/pluginv1 and checks what it reports. The runner sees an
// ordinary thinker.Thinker. Plugins are trusted: the checks catch mistakes, not attacks.
package plugin

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/detectors"
)

// list is plugins.yaml.
type list struct {
	Plugins []entry `json:"plugins"`

	Unknown jsontext.Value `json:",embed"`
}

// entry is one plugin in plugins.yaml.
type entry struct {
	Name    string         `json:"name"`
	Command []string       `json:"command"` // the program and its arguments. A relative path counts from the folder of the list
	SHA256  string         `json:"sha256"`  // when set, only a program with this hash is started
	Env     []string       `json:"env"`     // the variables it sees besides PATH, HOME, TMPDIR and LANG
	Config  jsontext.Value `json:"config"`  // passed to the plugin unchanged

	Unknown jsontext.Value `json:",embed"`
}

// Options say where the plugins are.
type Options struct {
	List     string       // path of plugins.yaml. No plugins without the file
	Named    bool         // the user set the path, so a missing file is a mistake
	Foreign  bool         // ignore the list and warn, see config.Dirs.PluginsForeign
	Reserved []string     // more names that plugins cannot use
	State    string       // folder for the records of plugins that did not start
	Warn     func(string) // gets each problem once
}

// Broken is a plugin in the list that does not work.
type Broken struct {
	Name   string
	Reason string
}

// failedEarlier says why a program did not start. It is not tried again until retryAfter has passed.
type failedEarlier struct{ reason string }

func (e *failedEarlier) Error() string {
	return fmt.Sprintf("%s (tried again after %.0f minutes, or when the program or its entry changes)", e.reason, retryAfter.Minutes())
}

// Catalogue returns a function that adds the plugins to the built-in thinkers. A plugin that does not work is
// skipped with a warning and returned as broken. A list that cannot be read is an error.
//
// Plugins named in off are not started.
func Catalogue(builtin func() ([]thinker.Registered, error), o Options) func(off []string) ([]thinker.Registered, []Broken, error) {
	l := &loader{Options: o, known: make(map[string]*described), warned: make(map[string]bool)}
	return func(off []string) (all []thinker.Registered, broken []Broken, err error) {
		if all, err = builtin(); err != nil {
			return nil, nil, err
		}
		entries, err := l.read()
		if err != nil {
			return nil, nil, err
		}
		reserved := reservedNames(all)
		for _, name := range o.Reserved {
			reserved[name] = true
		}
		for _, e := range entries {
			if slices.Contains(off, e.Name) && !reserved[e.Name] {
				continue
			}
			next, err := l.add(all, e, reserved)
			if err != nil {
				one := Broken{Name: cmp.Or(e.Name, "without a name"), Reason: err.Error()}
				if earlier, ok := errors.AsType[*failedEarlier](err); ok {
					one.Reason = earlier.reason // without the note about the next attempt, so the export does not change
				}
				l.warnFor(one, err.Error())
				broken = append(broken, one)
				continue
			}
			all = next
		}
		slices.SortFunc(all, func(a, b thinker.Registered) int { return cmp.Compare(a.Manifest.ID, b.Manifest.ID) })
		return all, broken, nil
	}
}

// Names returns the names in the list, including plugins that do not work. complete is false if the list is missing or
// ignored although there should be one, see Options.Foreign and Options.Named.
func Names(o Options) (names []string, complete bool, err error) {
	complete = true
	o.Warn = func(string) { complete = false } // Catalogue tells the user
	entries, err := (&loader{Options: o, warned: make(map[string]bool)}).read()
	names = make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name
	}
	return names, complete, err
}

// loader remembers the plugins between calls, because checky watch asks for the catalogue in every round.
type loader struct {
	Options

	mu     sync.Mutex
	known  map[string]*described // by the key of the program and its configuration
	warned map[string]bool
}

func (l *loader) warn(text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.warned[text] && l.Warn != nil {
		l.Warn(text)
	}
	l.warned[text] = true
}

// warnFor warns that a plugin is left out, once per reason. text is the reason, possibly with a note.
func (l *loader) warnFor(one Broken, text string) {
	l.mu.Lock()
	key := one.Name + "\x00" + one.Reason
	said := l.warned[key]
	l.warned[key] = true
	l.mu.Unlock()
	if !said {
		l.warn(fmt.Sprintf("The plugin %s is left out: %s", one.Name, text))
	}
}

func (l *loader) read() ([]entry, error) {
	read, err := config.ReadYAML(l.List, list{})
	if errors.Is(err, fs.ErrNotExist) {
		if l.Named {
			l.warn("CHECKY_PLUGINS names " + l.List + ", which does not exist. Checky runs without plugins.")
		}
		return nil, nil
	}
	if l.Foreign {
		l.warn(l.List + " is not read, because this program lies outside of that checkout. Name the file in CHECKY_PLUGINS to use it.")
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := unknown(read.Unknown); err != nil {
		return nil, fmt.Errorf("%s: %w", l.List, err)
	}
	return read.Plugins, nil
}

// unknown refuses misspelt fields. A typo in sha256 would otherwise switch the check off silently.
func unknown(fields jsontext.Value) error {
	var names map[string]jsontext.Value
	if len(fields) == 0 {
		return nil
	}
	if err := json.Unmarshal(fields, &names); err != nil {
		return err
	}
	for name := range names {
		return fmt.Errorf("unknown field %q", name)
	}
	return nil
}

// add returns the thinkers with those of one plugin, or an error when they do not fit together.
func (l *loader) add(all []thinker.Registered, e entry, reserved map[string]bool) ([]thinker.Registered, error) {
	if err := unknown(e.Unknown); err != nil {
		return nil, err
	}
	if reserved[e.Name] {
		return nil, errors.New("the name is taken: checky or another plugin uses it")
	}
	reserved[e.Name] = true // for a second entry with the same name
	p, err := l.open(e)
	if err != nil {
		return nil, err
	}
	next := slices.Clone(all)
	round := &shared{described: p} // new for every catalogue, because a round ends the process it has started
	for _, m := range p.thinkers {
		for _, in := range m.GetConsumes() {
			spec, known := kind.Lookup(in.GetKind())
			if !known {
				return nil, fmt.Errorf("%s reads the kind %q, which this version of Checky does not have", m.GetId(), in.GetKind())
			}
			if spec.Audience != kind.Public { // it could end up in an exported finding
				return nil, fmt.Errorf("%s reads the kind %s, which plugins may not see", m.GetId(), in.GetKind())
			}
		}
		registered := thinker.Register(newRemote(round, m), p.code)
		registered.Plugin = e.Name
		next = append(next, registered)
	}
	kept, _ := thinker.DropStarved(next)
	for _, t := range next {
		starved := !slices.ContainsFunc(kept, func(k thinker.Registered) bool { return k.Manifest.ID == t.Manifest.ID })
		if starved && strings.HasPrefix(t.Manifest.ID, e.Name+".") {
			return nil, fmt.Errorf("%s needs a kind of note that nothing writes", t.Manifest.ID)
		}
	}
	// checked after each plugin, so only the one that closes a cycle is skipped
	if _, err := thinker.Order(kept); err != nil {
		return nil, err
	}
	return next, nil
}

// reservedNames are the first parts of the names Checky uses. A plugin "cycle" could state the detector "cycle.module".
func reservedNames(builtin []thinker.Registered) map[string]bool {
	names := map[string]bool{"checky": true, "module": true, "repo": true, "file": true} // the last three are prefixes of metrics
	reserve := func(name string) {
		first, _, _ := strings.Cut(name, ".")
		names[first] = true
	}
	for _, t := range builtin {
		reserve(t.Manifest.ID)
	}
	for _, w := range thinker.ExternalWriters() {
		reserve(w.ID)
	}
	for _, w := range detectors.Writers() {
		for _, name := range w.Detectors {
			reserve(name)
		}
	}
	for _, spec := range kind.All() {
		reserve(spec.Kind)
	}
	return names
}

func (l *loader) program(e entry) (string, error) {
	if len(e.Command) == 0 || e.Command[0] == "" {
		return "", errors.New("it has no command")
	}
	path := config.ExpandHome(e.Command[0])
	if !filepath.IsAbs(path) {
		path = filepath.Join(filepath.Dir(l.List), path)
	}
	return filepath.Abs(path)
}
