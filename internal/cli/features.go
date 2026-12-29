package cli

import (
	"cmp"
	"errors"
	"slices"

	"github.com/Project-Checky/Checky/internal/catalog"
	"github.com/Project-Checky/Checky/internal/export"
	"github.com/Project-Checky/Checky/internal/plugin"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// warnOnce writes a warning to stderr the first time. checky watch would repeat it in every round.
func (a *app) warnOnce(text string) {
	if !a.warned[text] {
		a.err.say(text)
	}
	if a.warned == nil {
		a.warned = make(map[string]bool)
	}
	a.warned[text] = true
}

// off returns the names in features.yaml. It reads the file every time, so checky watch follows a change in the next
// round.
func (a *app) off() (off, plugins []string, err error) {
	plugins, complete, err := plugin.Names(a.plugins)
	if err != nil {
		return nil, nil, err
	}
	off, err = catalog.ReadOff(a.dirs.Features, plugins)
	if unknown, ok := errors.AsType[*catalog.UnknownError](err); ok && !complete { // it may be a plugin from the list we could not use
		a.warnOnce(unknown.Error())
		err = nil
	}
	return off, plugins, err
}

// thinkers returns the thinkers that are switched on, built-in and from plugins. Every round gets new ones.
func (a *app) thinkers() ([]thinker.Registered, error) {
	off, _, err := a.off()
	if err != nil {
		return nil, err
	}
	all, _, err := a.loaded(off)
	if err != nil {
		return nil, err
	}
	kept, _, lost := catalog.SwitchOff(all, off)
	for _, one := range lost {
		a.warnOnce(one.Thinker + " of the plugin " + one.Plugin + " does not run: it " + one.Reason + ", which is switched off.")
	}
	return kept, nil
}

// skippedEndpoints returns what is not fetched. Plugins never need an endpoint, so it does not start them.
func (a *app) skippedEndpoints() ([]string, error) {
	off, _, err := a.off()
	if err != nil {
		return nil, err
	}
	all, err := catalog.All()
	if err != nil {
		return nil, err
	}
	_, states, _ := catalog.SwitchOff(all, off)
	return catalog.SkippedEndpoints(states), nil
}

// features returns the state of all features and plugins.
func (a *app) features() ([]catalog.State, error) {
	off, plugins, err := a.off()
	if err != nil {
		return nil, err
	}
	all, broken, err := a.loaded(off)
	if err != nil {
		return nil, err
	}
	_, states, lost := catalog.SwitchOff(all, off)
	for _, name := range plugins {
		s := catalog.State{Feature: catalog.Feature{ID: name, Label: "Plugin " + name}, On: !slices.Contains(off, name)}
		if !s.On {
			s.Reason = "switched off"
		}
		for _, one := range broken {
			if one.Name == name {
				s.Reason = "does not work: " + textutil.FirstLine(one.Reason)
			}
		}
		states = append(states, s)
	}
	for _, one := range lost {
		states = append(states, catalog.State{Feature: catalog.Feature{ID: one.Thinker, Label: one.Thinker + " of the plugin " + one.Plugin}, Reason: one.Reason})
	}
	return states, nil
}

func (a *app) brokenPlugins() ([]export.BrokenPlugin, error) {
	off, _, err := a.off()
	if err != nil {
		return nil, err
	}
	_, broken, err := a.loaded(off)
	var out []export.BrokenPlugin
	for _, one := range broken {
		out = append(out, export.BrokenPlugin{Name: one.Name, Reason: textutil.Truncate(textutil.FirstLine(one.Reason), 300)})
	}
	return out, err
}

func (a *app) switchedOff() ([]export.SwitchedOff, error) {
	states, err := a.features()
	var out []export.SwitchedOff
	for _, s := range states {
		if !s.On {
			out = append(out, export.SwitchedOff{ID: s.ID, Label: s.Label, Reason: s.Reason})
		}
	}
	return out, err
}

// printFeatures prints what can be switched off.
func (a *app) printFeatures() error {
	states, err := a.features()
	if err != nil {
		return err
	}
	for _, s := range states {
		state, models := "on", ""
		if !s.On {
			state = "off"
		}
		if s.Models {
			models = "calls models"
		}
		if err := a.out.linef("%-10s %-4s %-28s %-13s %s", s.ID, state, s.Label, models, cmp.Or(s.Reason, s.About)); err != nil {
			return err
		}
	}
	return a.out.linef("To switch something off, name it in %s, for example \"off: [team]\"", a.dirs.Features)
}
