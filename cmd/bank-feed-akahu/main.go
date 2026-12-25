package main

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/magntre/bank-feed-akahu/internal/akahu"
	"github.com/magntre/bank-feed-akahu/internal/config"
)

const (
	usage = `usage: bank-feed-akahu <command> <configuration file>

commands:
  accounts  list the accounts of each connection, sending nothing
  check     read each configured account and show what was found, sending nothing
  run       read each configured account and send it to accounting, now and then each interval`
	runTimeout     = 10 * time.Minute
	accountTimeout = 3 * time.Minute

	exitFailed = 1
	exitUsage  = 2
)

type fileReader func(path string) ([]byte, error)

type timer struct{}

func (timer) Wait(ctx context.Context, duration time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(duration):
		return nil
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	connect := func(roots *x509.CertPool) bankSource {
		return akahu.NewClient(akahu.NewHTTPClient(roots), timer{})
	}
	code := run(ctx, os.Args[1:], commands{
		connect: connect, read: os.ReadFile, now: time.Now, out: os.Stdout, errors: os.Stderr,
		platform: connectPlatform(os.ReadFile), wait: timer{}.Wait,
	})
	stop()
	os.Exit(code)
}

func run(ctx context.Context, arguments []string, program commands) int {
	known := map[string]func(commands, context.Context, config.Config) int{
		"accounts": commands.accounts,
		"check":    commands.check,
		"run":      commands.daily,
	}
	if len(arguments) != 2 || known[arguments[0]] == nil {
		fmt.Fprintln(program.errors, usage)
		return exitUsage
	}
	settings, err := readConfig(program.read, arguments[1])
	if err != nil {
		fmt.Fprintln(program.errors, err)
		return exitUsage
	}
	if arguments[0] == "run" {
		if err := settings.Sending(); err != nil {
			fmt.Fprintln(program.errors, err)
			return exitUsage
		}
	}
	roots, err := readRoots(program.read)
	if err != nil {
		fmt.Fprintln(program.errors, err)
		return exitUsage
	}
	if arguments[0] == "run" {
		return program.daily(ctx, settings)
	}
	program.client = program.connect(roots)
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	return known[arguments[0]](program, ctx, settings)
}

func readConfig(read fileReader, path string) (config.Config, error) {
	data, err := read(path)
	if err != nil {
		return config.Config{}, err
	}
	return config.Parse(data, filepath.Dir(path))
}

func readTokens(read fileReader, connection config.Connection) (akahu.Tokens, error) {
	app, err := readTokenFile(read, "app", connection.AppTokenFile)
	if err != nil {
		return akahu.Tokens{}, err
	}
	user, err := readTokenFile(read, "user", connection.UserTokenFile)
	if err != nil {
		return akahu.Tokens{}, err
	}
	return akahu.NewTokens(app, user)
}

func readTokenFile(read fileReader, kind, path string) (string, error) {
	data, err := read(path)
	if err != nil {
		var pathError *fs.PathError
		if errors.As(err, &pathError) {
			err = pathError.Err
		}
		return "", fmt.Errorf("the %s token file cannot be read: %w", kind, err)
	}
	return strings.TrimSpace(string(data)), nil
}
