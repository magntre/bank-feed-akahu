package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func holding(t *testing.T, files ...string) string {
	t.Helper()
	directory := t.TempDir()
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(directory, name), []byte("invented "+name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return directory
}

func listed(t *testing.T, modules ...*module) *strings.Reader {
	t.Helper()
	var list strings.Builder
	for _, one := range modules {
		if err := json.NewEncoder(&list).Encode(map[string]*module{"Module": one}); err != nil {
			t.Fatal(err)
		}
	}
	return strings.NewReader(list.String())
}

func TestEveryLinkedModulesNoticesAreCopied(t *testing.T) {
	linked := &module{Path: "example.test/linked", Version: "v1.2.3",
		Dir: holding(t, "LICENSE.md", "NOTICE.txt", "PATENTS", "licence-of-a-part", "main.go")}
	into := t.TempDir()

	err := gather(listed(t, nil, &module{Main: true}, linked, linked), holding(t, "LICENSE"), into)

	if err != nil {
		t.Fatal(err)
	}
	var copied []string
	_ = filepath.WalkDir(into, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			relative, _ := filepath.Rel(into, path)
			copied = append(copied, relative)
		}
		return err
	})
	want := "example.test/linked@v1.2.3/LICENSE.md example.test/linked@v1.2.3/NOTICE.txt " +
		"example.test/linked@v1.2.3/PATENTS example.test/linked@v1.2.3/licence-of-a-part go/LICENSE"
	if got := strings.Join(copied, " "); got != want {
		t.Errorf("copied %s", got)
	}
}

func TestAListWithoutTheProgramFails(t *testing.T) {
	err := gather(listed(t), holding(t, "LICENSE"), t.TempDir())

	if err == nil || err.Error() != "the list of packages does not hold the program" {
		t.Error(err)
	}
}

func TestSomethingLinkedWithoutALicenceFails(t *testing.T) {
	goRoot := holding(t, "LICENSE")
	empty := &module{Path: "example.test/empty", Version: "v1.0.0", Dir: t.TempDir()}
	if err := os.WriteFile(filepath.Join(empty.Dir, "LICENSE"), []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bare := &module{Path: "example.test/bare", Version: "v1.0.0", Dir: holding(t, "NOTICE", "license.go")}
	absent := &module{Path: "example.test/absent", Version: "v1.0.0"}
	for name, one := range map[string]struct {
		goRoot string
		linked *module
		want   string
	}{
		"a module with a notice only": {goRoot, bare, "example.test/bare@v1.0.0: no licence file"},
		"an empty licence":            {goRoot, empty, "example.test/empty@v1.0.0: no licence file"},
		"a module without files":      {goRoot, absent, "example.test/absent@v1.0.0: its files are not here"},
		"Go itself":                   {holding(t), nil, "go: no licence file"},
	} {
		err := gather(listed(t, &module{Main: true}, one.linked), one.goRoot, t.TempDir())

		if err == nil || err.Error() != one.want {
			t.Errorf("%s: %v", name, err)
		}
	}
}
