package feeds

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// feedConfig writes what the repo file states by hand. The module map, the architecture rules, the personas and the
// saved questions become notes, so every later statement can point to them.
//
// All of these notes hold always: their start is the fixed date, not a commit date.
type feedConfig struct{}

func (feedConfig) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "feed.config", Version: "1.0.0", Type: thinker.Feeder, Level: 0, Stage: 1, Frame: note.RepoFrame,
		Sources:  []string{"repo config file"},
		Produces: []string{"module.map", "rule", "persona", "question"},
	}
}

func (feedConfig) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	return []any{rc.Repo.Layout.ModuleMap(), rc.Repo.Rules, rc.Repo.Personas, rc.Repo.Questions}, nil
}

func (feedConfig) Run(_ context.Context, rc *thinker.Run) error {
	about := note.About("repo", rc.Repo.Name)
	layout := rc.Repo.Layout.ModuleMap()
	drafts := []note.Draft{{
		Kind: "module.map", Payload: layout, Subjects: []note.Subject{about},
		Summary: fmt.Sprintf("Module map of %s: %d patterns over %d source roots, languages %s", rc.Repo.Name,
			len(layout.Patterns), len(layout.SourceRoots), strings.Join(layout.Languages, ", ")),
	}}
	for _, rule := range rc.Repo.Rules {
		drafts = append(drafts, ruleNote(rule))
	}
	for _, persona := range rc.Repo.Personas {
		drafts = append(drafts, personaNote(persona))
	}
	for _, question := range rc.Repo.Questions {
		draft, ok, err := savedQuestion(question, rc.Repo.Name)
		if err != nil {
			refuse(rc, "question", err.Error())
		}
		if ok {
			draft.Subjects = append(draft.Subjects, about)
			drafts = append(drafts, draft)
		}
	}
	for _, draft := range drafts {
		draft.ValidFrom = note.Always
		if _, err := rc.Emit(draft); err != nil {
			return err
		}
	}
	return nil
}

// The payload of a rule and of a persona is the text of the file as it is: the gate refuses one that does not match its
// kind, and the others still become notes. So a problem in reading the names below is left to the gate.

func ruleNote(text jsontext.Value) note.Draft {
	var rule struct {
		ID    string `json:"rule_id"`
		Title string `json:"title"`
	}
	_ = json.Unmarshal(text, &rule) //nolint:errcheck // see above
	return note.Draft{
		Kind: "rule", Payload: text, Summary: fmt.Sprintf("Rule %s: %s", rule.ID, rule.Title),
		Subjects: []note.Subject{note.About("rule", orUnknown(rule.ID))},
	}
}

func personaNote(text jsontext.Value) note.Draft {
	var persona struct {
		ID       string `json:"persona_id"`
		Question string `json:"implicit_question"`
	}
	_ = json.Unmarshal(text, &persona) //nolint:errcheck // see above
	return note.Draft{
		Kind: "persona", Payload: text, Summary: fmt.Sprintf("Persona %s: %s", persona.ID, persona.Question),
		Subjects: []note.Subject{note.About("persona", orUnknown(persona.ID))},
	}
}

func orUnknown(id string) string {
	if id == "" {
		return "?"
	}
	return id
}

// savedQuestion returns the note of a question that is saved. ok is false for any other one.
func savedQuestion(text jsontext.Value, repo string) (draft note.Draft, ok bool, err error) {
	question := kind.New[kind.Question]()
	question.Scope = "repo:" + repo
	if err := json.Unmarshal(text, &question); err != nil {
		return note.Draft{}, false, err
	}
	if !question.Saved || question.Text == nil || *question.Text == "" {
		return note.Draft{}, false, nil
	}
	return note.Draft{
		Kind: "question", Payload: question,
		Summary:  fmt.Sprintf("Saved question of persona %s: %s", question.Persona, *question.Text),
		Subjects: []note.Subject{note.About("persona", question.Persona)},
	}, true, nil
}
