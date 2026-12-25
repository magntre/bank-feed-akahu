package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/magntre/bank-feed-akahu/internal/akahu"
	"github.com/magntre/bank-feed-akahu/internal/config"
)

const (
	usage = `usage: bank-feed-akahu <command> <configuration file>

commands:
  accounts  list the accounts of each connection, sending nothing`
	runTimeout = 10 * time.Minute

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
	client := akahu.NewClient(akahu.NewHTTPClient(), timer{})
	code := run(ctx, os.Args[1:], lister{client: client, read: os.ReadFile, out: os.Stdout, errors: os.Stderr})
	stop()
	os.Exit(code)
}

func run(ctx context.Context, arguments []string, accounts lister) int {
	if len(arguments) != 2 || arguments[0] != "accounts" {
		fmt.Fprintln(accounts.errors, usage)
		return exitUsage
	}
	settings, err := readConfig(accounts.read, arguments[1])
	if err != nil {
		fmt.Fprintln(accounts.errors, err)
		return exitUsage
	}
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	return accounts.list(ctx, settings)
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
