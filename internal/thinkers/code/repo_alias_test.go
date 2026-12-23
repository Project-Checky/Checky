package code

import (
	"testing"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/recordedtest"
)

// The root tsconfig of Artemis has no alias test/*, so its repo file states it by hand. Without it the helpers that the
// spec files import would count as external.
func TestTheAliasOfTheArtemisRepoFileFindsTheTestHelpers(t *testing.T) {
	t.Parallel()
	const (
		spec   = "src/main/webapp/app/account/activate/activate.component.spec.ts"
		helper = "src/test/javascript/spec/helpers/mocks/activated-route/mock-activated-route.ts"
		name   = "test/helpers/mocks/activated-route/mock-activated-route"
	)
	folder := recordedtest.Root()
	repo, err := config.Dirs{Root: folder, Config: folder + "/config", Data: folder, Repos: folder}.Repo("artemis")
	if err != nil {
		t.Fatal(err)
	}
	src := newSources(map[string]kind.FileSymbols{spec: {Language: "typescript"}, helper: {Language: "typescript"}}, repo.Layout)
	tree := map[string]bool{spec: true, helper: true}
	options := compilerOptions{paths: []pathMapping{
		{"app/*", []string{"./src/main/webapp/app/*"}}, {"src/*", []string{"./src/*"}},
	}}
	settings := repo.Layout.ModuleMap().TypeScript
	if got, want := newTypeScriptResolver(src, tree, settings, options).lookup(spec, name), (target{heuristic, helper}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	settings.Aliases = nil
	if got := newTypeScriptResolver(src, tree, settings, options).lookup(spec, name); got != (target{what: external}) {
		t.Errorf("without the alias: got %+v", got)
	}
}
