package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDirsFollowTheEnvironment(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"CHECKY_CONFIG", "CHECKY_REPOS", "CHECKY_RESULTS_DIR", "CHECKY_LOG_FILE", "CHECKY_PLUGINS", "CHECKY_FEATURES"} {
		t.Setenv(name, "")
	}
	t.Setenv("CHECKY_ROOT", root)
	t.Setenv("CHECKY_DATA", "~/data")
	t.Setenv("CHECKY_BOARDS", "/boards")
	t.Setenv("HOME", "/home/ann")
	got, err := DirsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	want := Dirs{
		Root: root, Data: "/home/ann/data", Config: filepath.Join(root, "config"), Repos: "/home/ann/data/repos",
		Boards: "/boards", Results: filepath.Join(root, "results"), LogFile: "/home/ann/data/logs/checky.log",
		Plugins: filepath.Join(root, "config", "plugins.yaml"), Features: filepath.Join(root, "config", "features.yaml"),
	}
	if got != want {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if board := got.Board("shop"); board != "/boards/shop.sqlite" {
		t.Errorf("board %s", board)
	}
}

func TestRootIsTheCheckoutAroundTheWorkingFolder(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	below := filepath.Join(root, "dashboard", "src")
	for _, folder := range []string{filepath.Join(root, "config", "repos"), below} {
		if err := os.MkdirAll(folder, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CHECKY_ROOT", "")
	t.Chdir(below)
	if got, trusted, err := projectRoot(); err != nil || got != root || trusted {
		t.Errorf("got %s, %t, %v, want %s", got, trusted, err, root)
	}
	t.Setenv("CHECKY_ROOT", root)
	if got, trusted, err := projectRoot(); err != nil || got != root || !trusted {
		t.Errorf("got %s, %t, %v, want %s", got, trusted, err, root)
	}
}

func TestThePluginsOfAForeignCheckoutAreMarked(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "config", "repos"), 0o750); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	for _, c := range []struct {
		name    string // of the variable that is set
		foreign bool
	}{{"", true}, {"CHECKY_ROOT", false}, {"CHECKY_CONFIG", false}, {"CHECKY_PLUGINS", false}} {
		for _, name := range []string{"CHECKY_ROOT", "CHECKY_CONFIG", "CHECKY_PLUGINS"} {
			t.Setenv(name, "")
		}
		if c.name != "" {
			t.Setenv(c.name, root)
		}
		if got, err := DirsFromEnv(); err != nil || got.PluginsForeign != c.foreign || got.PluginsNamed != (c.name == "CHECKY_PLUGINS") {
			t.Errorf("with %q: foreign %t, %v", c.name, got.PluginsForeign, err)
		}
	}
}

func TestTheEnvFileOfAForeignCheckoutIsLeftAlone(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "config", "repos"), 0o750); err != nil {
		t.Fatal(err)
	}
	const name = "CHECKY_T_ADDRESS"
	t.Setenv(name, "") // restores the variable after the test
	if err := os.Unsetenv(name); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHECKY_ENV_FILE", "")
	t.Setenv("CHECKY_ROOT", "")
	t.Chdir(root)
	if ignored, err := LoadEnvFile(); err != nil || ignored != "" {
		t.Errorf("without a file: %q, %v", ignored, err)
	}
	path := filepath.Join(root, ".env")
	if err := os.WriteFile(path, []byte(name+"=http://127.0.0.1:1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ignored, err := LoadEnvFile(); err != nil || ignored != path || os.Getenv(name) != "" {
		t.Errorf("got %q, %v, the variable is %q", ignored, err, os.Getenv(name))
	}
	t.Setenv("CHECKY_ROOT", root) // now the user names it
	if ignored, err := LoadEnvFile(); err != nil || ignored != "" || os.Getenv(name) == "" {
		t.Errorf("with CHECKY_ROOT: %q, %v, the variable is %q", ignored, err, os.Getenv(name))
	}
}

func TestLoadEnvFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys.env")
	text := "# comment\n\nCHECKY_T_PLAIN = a=b \nCHECKY_T_QUOTED=\"x y\"\r\nCHECKY_T_SET=file\nCHECKY_T_EMPTY=file\nno value\n#CHECKY_T_OFF=1\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHECKY_ENV_FILE", path)
	t.Setenv("CHECKY_T_SET", "outside")
	t.Setenv("CHECKY_T_EMPTY", "")
	for _, name := range []string{"CHECKY_T_PLAIN", "CHECKY_T_QUOTED"} {
		t.Setenv(name, "") // restores the variable after the test
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := LoadEnvFile(); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"CHECKY_T_PLAIN": "a=b", "CHECKY_T_QUOTED": "x y", "CHECKY_T_SET": "outside", "CHECKY_T_EMPTY": "", "CHECKY_T_OFF": "",
	} {
		if got := os.Getenv(name); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
	t.Setenv("CHECKY_ENV_FILE", path+".missing")
	if _, err := LoadEnvFile(); err != nil {
		t.Errorf("a missing file: %v", err)
	}
}

func TestHashFiles(t *testing.T) {
	folder := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(folder, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	hash := func(paths ...string) string {
		sum, err := HashFiles(paths...)
		if err != nil {
			t.Fatal(err)
		}
		return sum
	}
	a, b := write("a.jsonl", "1"), write("b.jsonl", "2")
	first := hash(a, b)
	if first != "5020c86457354bdc5d976270b5c23d50" {
		t.Errorf("hash %s", first)
	}
	if hash(b, a, filepath.Join(folder, "missing")) != first {
		t.Error("the order of the paths or a missing file counts")
	}
	write("b.jsonl", "3")
	if hash(a, b) == first {
		t.Error("the content does not count")
	}
}
