package kind

// ModuleMap says how files map to modules, languages and roles. It is written by hand per repository, see
// config/repos.
type ModuleMap struct {
	Patterns     []ModulePattern `json:"patterns" kind:"required,free"`
	SourceRoots  []SourceRoot    `json:"source_roots" kind:"free"`
	Languages    []string        `json:"languages" kind:"extra"`
	Exclude      []string        `json:"exclude" kind:"extra"`
	Generated    []string        `json:"generated" kind:"extra"`
	TestPatterns []string        `json:"test_patterns" kind:"extra"`
	TypeScript   TypeScript      `json:"typescript" kind:"extra"`
}

// ModulePattern names the module of the files a path pattern matches.
type ModulePattern struct {
	Pattern string `json:"pattern"`
	Name    string `json:"name"`
	Group   string `json:"group"`
}

// SourceRoot is a folder pattern with the language and the role of its files.
type SourceRoot struct {
	Path     string `json:"path"`
	Language string `json:"language"`
	Role     string `json:"role"`
}

// TypeScript says how the imports of TypeScript files resolve.
type TypeScript struct {
	TSConfig string            `json:"tsconfig,omitzero"`
	Aliases  map[string]string `json:"aliases,omitzero"`
	Extra    Extra             `json:",embed"`
}

// Rule is an architecture rule the repository states itself. The repo file writes it as it is, so it may carry
// fields of its own.
type Rule struct {
	RuleID        string     `json:"rule_id" kind:"required"`
	Title         string     `json:"title" kind:"required"`
	Type          string     `json:"type" kind:"required"` // RuleAllowedAccess | RuleForbiddenDependency
	Description   string     `json:"description"`
	Origin        string     `json:"origin"`        // documented | architecture_test
	SourcePath    *string    `json:"source_path"`   // file in the repo that states the rule
	Approximation string     `json:"approximation"` // how the check differs from the original rule
	Params        RuleParams `json:"params" kind:"free"`
	ADR           *string    `json:"adr,omitzero" kind:"extra"` // the id of the decision behind the rule
	Extra         Extra      `json:",embed"`
}

func (p *Rule) setDefaults() { p.Origin = "documented" }

// The types of a Rule.
const (
	RuleAllowedAccess       = "allowed_access"       // other modules may use a module only through the allowed sub-packages
	RuleForbiddenDependency = "forbidden_dependency" // the module From must not depend on the module To
)

// RuleParams are the parameters of a rule. Each type of rule uses its own part.
type RuleParams struct {
	ModulesUnder       string              `json:"modules_under,omitzero"` // allowed_access: the path the modules are folders of
	AllowedSubpackages []string            `json:"allowed_subpackages,omitzero"`
	ExemptModules      []string            `json:"exempt_modules,omitzero"`
	Ignored            map[string][]string `json:"ignored,omitzero"` // module -> classes that are not checked
	From               string              `json:"from,omitzero"`    // forbidden_dependency
	To                 string              `json:"to,omitzero"`
	Extra              Extra               `json:",embed"`
}

// Persona is a reader role with its profile (docs/roles.md, docs/adr/0333). The briefing of the day is written
// from the profile, and a persona stated without one has none of its fields.
type Persona struct {
	PersonaID        string   `json:"persona_id" kind:"required"` // cto | engineer
	Title            string   `json:"title" kind:"required"`
	ImplicitQuestion string   `json:"implicit_question" kind:"required"`
	Levels           []int    `json:"levels"`
	TopN             int      `json:"top_n"`
	StartView        []string `json:"start_view"`
	ReadsFor         string   `json:"reads_for,omitzero" kind:"extra"`  // what the reader decides after reading
	Level            string   `json:"level,omitzero" kind:"extra"`      // the unit the reader thinks in
	OpensWith        string   `json:"opens_with,omitzero" kind:"extra"` // what the headline states
	Wants            []string `json:"wants,omitzero" kind:"extra"`
	Skips            []string `json:"skips,omitzero" kind:"extra"`
	Extra            Extra    `json:",embed"`
}

func (p *Persona) setDefaults() { p.TopN = 5 }

// Question is a question a reader asked or saved.
type Question struct {
	Text    *string `json:"text"` // nil: the implicit question of the persona
	Persona string  `json:"persona"`
	Scope   string  `json:"scope"` // for example "repo:artemis" or "module:exam"
	AsOf    *string `json:"as_of"`
	Intent  string  `json:"intent"`
	Saved   bool    `json:"saved"`                         // saved questions are answered again on every run
	Owner   string  `json:"owner,omitzero" kind:"extra"`   // the login of the public dashboard that asked it (docs/adr/0228)
	Context string  `json:"context,omitzero" kind:"extra"` // what the reader looked at when asking
	Extra   Extra   `json:",embed"`
}

func (p *Question) setDefaults() {
	p.Persona = "cto"
	p.Intent = "question"
}

func configSpecs() []*Spec {
	return []*Spec{
		define[ModuleMap](Spec{
			Kind: "module.map", Audience: Public, Levels: []int{0}, TimeModel: Decision, Stage: 1,
			Description: "Mapping from files to modules.",
		}),
		define[Rule](Spec{
			Kind: "rule", Audience: Public, Levels: []int{0}, TimeModel: Decision, Stage: 1,
			Description: "An architecture rule the repo states itself.",
		}),
		define[Persona](Spec{
			Kind: "persona", Audience: Private, Levels: []int{0}, TimeModel: Decision, Stage: 1,
			Description: "A reader role with its implicit question.",
		}),
		define[Question](Spec{
			Kind: "question", Audience: Private, Levels: []int{0}, TimeModel: Event, Stage: 4,
			Description: "A question a reader asked or saved.", HalfLifeDays: 90,
		}),
	}
}
