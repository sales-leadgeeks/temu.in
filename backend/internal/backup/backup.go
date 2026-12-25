// Package backup makes encrypted copies of the database and restores them.
//
// A copy is encrypted to a public key while it is written, so neither the server
// nor the storage can read old copies. Only the private key, which is kept
// somewhere else, can.
package backup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"filippo.io/age"
)

const (
	prefix = "temu-"
	suffix = ".dump.age"
	layout = "20060102T150405Z"
	// keepAlways copies stay whatever their age, in case nobody notices for a long
	// time that no new ones are made.
	keepAlways = 3
)

// Store keeps finished copies by name.
type Store interface {
	Name() string
	Put(ctx context.Context, name string, file *os.File) error
	List(ctx context.Context) ([]string, error)
	Open(ctx context.Context, name string) (io.ReadCloser, error)
	Delete(ctx context.Context, name string) error
}

type Config struct {
	DatabaseURL string
	Recipient   age.Recipient
	// Dir is where a copy is written before it goes to the stores.
	Dir       string
	Stores    []Store
	Retention time.Duration
	Now       func() time.Time
}

// Result describes a finished copy.
type Result struct {
	Name string
	Size int64
}

// Run makes one copy, puts it into every store and removes old ones. A store that
// fails does not keep the others from getting the copy.
func Run(ctx context.Context, cfg Config) (*Result, error) {
	now := cfg.Now().UTC()
	name := prefix + now.Format(layout) + suffix
	if err := os.MkdirAll(cfg.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("create %s: %w", cfg.Dir, err)
	}
	file, err := os.CreateTemp(cfg.Dir, ".unfinished-*")
	if err != nil {
		return nil, fmt.Errorf("create the copy: %w", err)
	}
	defer func() {
		file.Close()
		os.Remove(file.Name())
	}()
	if err := dump(ctx, cfg, file); err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	var errs error
	for _, store := range cfg.Stores {
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		if err := store.Put(ctx, name, file); err != nil {
			errs = errors.Join(errs, fmt.Errorf("store in %s: %w", store.Name(), err))
			continue // old copies stay when no new one arrived
		}
		if err := prune(ctx, store, now.Add(-cfg.Retention)); err != nil {
			// The new copy is safe, which is what counts. A key that may only write
			// always ends here, and the storage then removes old copies by itself.
			slog.WarnContext(ctx, "old copies stay", "store", store.Name(), "error", err)
		}
	}
	return &Result{Name: name, Size: info.Size()}, errs
}

func dump(ctx context.Context, cfg Config, to io.Writer) error {
	encrypted, err := age.Encrypt(to, cfg.Recipient)
	if err != nil {
		return fmt.Errorf("start encryption: %w", err)
	}
	var problems bytes.Buffer
	cmd := exec.CommandContext(ctx, "pg_dump", "--format=custom", "--no-owner", "--no-privileges")
	if cmd.Env, err = connection(cfg.DatabaseURL); err != nil {
		return err
	}
	cmd.Stdout, cmd.Stderr = encrypted, &problems
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("pg_dump: %w: %s", err, firstLines(problems.String()))
	}
	if err := encrypted.Close(); err != nil {
		return fmt.Errorf("finish encryption: %w", err)
	}
	return nil
}

// connection passes a database address to the tools of PostgreSQL in the
// environment. Arguments can be read by every process on the machine.
func connection(databaseURL string) ([]string, error) {
	u, err := url.Parse(databaseURL)
	if err != nil || u.Host == "" || strings.Trim(u.Path, "/") == "" {
		return nil, errors.New("the database address must look like postgres://user:password@host:5432/name")
	}
	password, _ := u.User.Password()
	env := append(os.Environ(), "PGHOST="+u.Hostname(), "PGUSER="+u.User.Username(), "PGPASSWORD="+password, "PGDATABASE="+strings.Trim(u.Path, "/"))
	if port := u.Port(); port != "" {
		env = append(env, "PGPORT="+port)
	}
	if mode := u.Query().Get("sslmode"); mode != "" {
		env = append(env, "PGSSLMODE="+mode)
	}
	return env, nil
}

func firstLines(text string) string {
	lines := strings.SplitN(strings.TrimSpace(text), "\n", 6)
	return strings.Join(lines[:min(len(lines), 5)], " | ")
}

// madeAt reads the time from the name of a copy.
func madeAt(name string) (time.Time, bool) {
	raw, ok := strings.CutPrefix(name, prefix)
	raw, ok2 := strings.CutSuffix(raw, suffix)
	t, err := time.Parse(layout, raw)
	return t, ok && ok2 && err == nil
}

// Copies lists what a store holds, the latest first.
func Copies(ctx context.Context, store Store) ([]string, error) {
	names, err := store.List(ctx)
	if err != nil {
		return nil, err
	}
	names = slices.DeleteFunc(names, func(n string) bool { _, ok := madeAt(n); return !ok })
	slices.Sort(names)
	slices.Reverse(names)
	return names, nil
}

func prune(ctx context.Context, store Store, before time.Time) error {
	names, err := Copies(ctx, store)
	if err != nil {
		return err
	}
	var errs error
	for i, name := range names {
		if made, _ := madeAt(name); i >= keepAlways && made.Before(before) {
			errs = errors.Join(errs, store.Delete(ctx, name))
		}
	}
	return errs
}

// ErrNotEmpty protects a database that is in use.
var ErrNotEmpty = errors.New("the target database is not empty; restore into a new one")

// Restore writes a copy into an empty database. Either all of it arrives or
// nothing.
func Restore(ctx context.Context, from io.Reader, identity age.Identity, databaseURL string) error {
	env, err := connection(databaseURL)
	if err != nil {
		return err
	}
	look := exec.CommandContext(ctx, "psql", "--no-psqlrc", "--tuples-only", "--no-align", "--command",
		"SELECT COUNT(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'public' AND c.relkind = 'r'")
	look.Env = env
	out, err := look.CombinedOutput()
	if err != nil {
		return fmt.Errorf("look into the target database: %w: %s", err, firstLines(string(out)))
	}
	if strings.TrimSpace(string(out)) != "0" {
		return ErrNotEmpty
	}
	decrypted, err := age.Decrypt(from, identity)
	if err != nil {
		return fmt.Errorf("decrypt: %w", err)
	}
	plain := &watched{Reader: decrypted}
	var problems bytes.Buffer
	// pg_restore writes to a database only when it is named.
	cmd := exec.CommandContext(ctx, "pg_restore", "--no-owner", "--no-privileges", "--exit-on-error", "--single-transaction", "--dbname", target(env))
	cmd.Env, cmd.Stdin, cmd.Stderr = env, plain, &problems
	err = cmd.Run()
	if plain.err != nil {
		// pg_restore only sees that its input ends too early.
		return fmt.Errorf("the copy is damaged or incomplete: %w", plain.err)
	}
	if err != nil {
		return fmt.Errorf("pg_restore: %w: %s", err, firstLines(problems.String()))
	}
	return nil
}

// watched remembers why reading stopped.
type watched struct {
	io.Reader
	err error
}

func (w *watched) Read(p []byte) (int, error) {
	n, err := w.Reader.Read(p)
	if err != nil && err != io.EOF {
		w.err = err
	}
	return n, err
}

func target(env []string) string {
	for _, v := range slices.Backward(env) {
		if name, ok := strings.CutPrefix(v, "PGDATABASE="); ok {
			return name
		}
	}
	return ""
}

// Directory keeps copies in a folder.
type Directory string

func (d Directory) Name() string { return string(d) }

func (d Directory) Put(_ context.Context, name string, file *os.File) error {
	if err := os.MkdirAll(string(d), 0o700); err != nil {
		return err
	}
	out, err := os.CreateTemp(string(d), ".unfinished-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	_, err = io.Copy(out, file)
	if err = errors.Join(err, out.Sync(), out.Close()); err != nil {
		return err
	}
	return os.Rename(out.Name(), filepath.Join(string(d), name)) // appears complete or not at all
}

func (d Directory) List(context.Context) ([]string, error) {
	entries, err := os.ReadDir(string(d))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out, nil
}

func (d Directory) Open(_ context.Context, name string) (io.ReadCloser, error) {
	return os.Open(filepath.Join(string(d), filepath.Base(name)))
}

func (d Directory) Delete(_ context.Context, name string) error {
	return os.Remove(filepath.Join(string(d), filepath.Base(name)))
}

// Schedule runs f every day at a time in UTC, and at once when the latest copy is
// older than a day: a server that was off at that time catches up.
func Schedule(ctx context.Context, at time.Duration, latest time.Time, now func() time.Time, f func(context.Context)) {
	if now().Sub(latest) > 24*time.Hour {
		f(ctx)
	}
	for {
		wait := next(now().UTC(), at).Sub(now())
		slog.InfoContext(ctx, "next backup", "in", wait.Round(time.Minute).String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
			f(ctx)
		}
	}
}

func next(now time.Time, at time.Duration) time.Time {
	run := now.Truncate(24 * time.Hour).Add(at)
	if !run.After(now) {
		run = run.Add(24 * time.Hour)
	}
	return run
}

// Latest is when the newest copy of a store was made, or the zero time.
func Latest(ctx context.Context, store Store) (time.Time, error) {
	names, err := Copies(ctx, store)
	if err != nil || len(names) == 0 {
		return time.Time{}, err
	}
	t, _ := madeAt(names[0])
	return t, nil
}
