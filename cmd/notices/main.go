package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

var (
	noticeName  = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice|patents)([.-].*)?$`)
	licenceName = regexp.MustCompile(`(?i)^(licen[cs]e|copying)([.-].*)?$`)
)

type module struct {
	Path, Version, Dir string
	Main               bool
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: go list -deps -json=Module <program> | notices <GOROOT> <directory>")
		os.Exit(2)
	}
	if err := gather(os.Stdin, os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "notices:", err)
		os.Exit(1)
	}
}

func gather(listed io.Reader, goRoot, into string) error {
	if err := copyNotices(goRoot, filepath.Join(into, "go")); err != nil {
		return fmt.Errorf("go: %w", err)
	}
	packages := json.NewDecoder(listed)
	program := false
	for {
		var linked struct{ Module *module }
		if err := packages.Decode(&linked); errors.Is(err, io.EOF) {
			if !program {
				return errors.New("the list of packages does not hold the program")
			}
			return nil
		} else if err != nil {
			return fmt.Errorf("the list of packages: %w", err)
		}
		found := linked.Module
		program = program || found != nil && found.Main
		if found == nil || found.Main {
			continue
		}
		name := found.Path + "@" + found.Version
		if found.Dir == "" {
			return fmt.Errorf("%s: its files are not here", name)
		}
		if err := copyNotices(found.Dir, filepath.Join(into, filepath.FromSlash(name))); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
}

func copyNotices(from, into string) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(into, 0o755); err != nil {
		return err
	}
	licensed := false
	for _, entry := range entries {
		if entry.IsDir() || !noticeName.MatchString(entry.Name()) || filepath.Ext(entry.Name()) == ".go" {
			continue
		}
		text, err := os.ReadFile(filepath.Join(from, entry.Name()))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(into, entry.Name()), text, 0o644); err != nil {
			return err
		}
		licensed = licensed || (licenceName.MatchString(entry.Name()) && len(bytes.TrimSpace(text)) > 0)
	}
	if !licensed {
		return errors.New("no licence file")
	}
	return nil
}
