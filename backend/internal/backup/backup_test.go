package backup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/minio/minio-go/v7"
	"gorm.io/gorm"

	"temu.in/backend/internal/storage/fakes3"
	"temu.in/backend/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

// broken is a store that is away.
type broken struct{ Directory }

func (broken) Put(context.Context, string, *os.File) error { return errors.New("no route to host") }

func contents(t *testing.T, db *gorm.DB) string {
	t.Helper()
	var out string
	if err := db.Raw(`SELECT STRING_AGG(CONCAT_WS('|', p.business_name, u.email, (SELECT COUNT(*) FROM bookings b WHERE b.provider_id = p.id), p.address), E'\n' ORDER BY p.id)
		FROM service_providers p JOIN users u ON u.id = p.user_id`).Scan(&out).Error; err != nil {
		t.Fatal(err)
	}
	return out
}

func TestBackupAndRestore(t *testing.T) {
	db := testutil.DB(t)
	owner, customer := testutil.CreateUser(t, db, "user"), testutil.CreateUser(t, db, "user")
	p := testutil.CreateProvider(t, db, owner.ID)
	db.Model(p).Update("address", "Jl. Kécapi 'No' 1; DROP TABLE users")
	testutil.CreateBooking(t, db, customer.ID, p.ID, nil, "2030-01-08", "09:00", "10:00", "confirmed")
	before := contents(t, db)

	identity, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	bucket, err := NewBucket(BucketConfig{Endpoint: fakes3.New(t), Name: "copies", Folder: "/a/b/", AccessKey: "k", SecretKey: "s"})
	if err != nil {
		t.Fatal(err)
	}
	if err := bucket.client.MakeBucket(t.Context(), "copies", minio.MakeBucketOptions{}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	now := time.Date(2030, 1, 7, 19, 30, 0, 0, time.UTC)
	cfg := Config{DatabaseURL: testutil.URL(t), Recipient: identity.Recipient(), Dir: dir, Stores: []Store{Directory(dir), bucket}, Retention: 48 * time.Hour, Now: func() time.Time { return now }}
	result, err := Run(t.Context(), cfg)
	if err != nil || result.Name != "temu-20300107T193000Z.dump.age" || result.Size < 1000 {
		t.Fatalf("backup = %+v %v", result, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, result.Name))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(raw, []byte("age-encryption.org/v1")) || bytes.Contains(raw, []byte(owner.Email)) || bytes.Contains(raw, []byte("PGDMP")) {
		t.Error("the copy is not encrypted")
	}

	if names, err := Copies(t.Context(), bucket); err != nil || !slices.Equal(names, []string{result.Name}) {
		t.Errorf("copies in the bucket = %v %v", names, err)
	}

	// Into a database that is in use, with a wrong key, damaged: nothing happens.
	open := func(store Store) io.Reader {
		t.Helper()
		f, err := store.Open(t.Context(), result.Name)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	if err := Restore(t.Context(), open(cfg.Stores[0]), identity, cfg.DatabaseURL); !errors.Is(err, ErrNotEmpty) {
		t.Errorf("restore over live data: %v", err)
	}
	fresh := testutil.EmptyDB(t)
	var name string
	fresh.Raw("SELECT current_database()").Scan(&name)
	target := strings.Replace(cfg.DatabaseURL, filepath.Base(strings.Split(cfg.DatabaseURL, "?")[0]), name, 1)
	other, _ := age.GenerateX25519Identity()
	if err := Restore(t.Context(), open(cfg.Stores[0]), other, target); err == nil {
		t.Error("a wrong key opens the copy")
	}
	damaged := bytes.Clone(raw)
	damaged[len(damaged)-20] ^= 1
	for what, copied := range map[string][]byte{"damaged": damaged, "cut off": raw[:len(raw)-40000], "empty": nil} {
		if err := Restore(t.Context(), bytes.NewReader(copied), identity, target); err == nil {
			t.Errorf("a copy that is %s was restored", what)
		} else if what != "empty" && !strings.Contains(err.Error(), "damaged or incomplete") {
			t.Errorf("%s: %v", what, err)
		}
	}
	var tables int64
	fresh.Raw("SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = 'public'").Scan(&tables)
	if tables != 0 {
		t.Errorf("a failed restore left %d tables", tables)
	}
	if err := Restore(t.Context(), open(bucket), identity, target); err != nil {
		t.Fatalf("restore from the bucket: %v", err)
	}
	if after := contents(t, fresh.DB); after != before {
		t.Errorf("restored\n%s\nwant\n%s", after, before)
	}
	if err := fresh.CheckSchema(); err != nil {
		t.Errorf("the API would not start on the restored database: %v", err)
	}
}

func TestOldCopiesAreRemoved(t *testing.T) {
	testutil.DB(t)
	identity, _ := age.GenerateX25519Identity()
	dir, away := t.TempDir(), t.TempDir()
	now := time.Date(2030, 1, 1, 19, 30, 0, 0, time.UTC)
	cfg := Config{DatabaseURL: testutil.URL(t), Recipient: identity.Recipient(), Dir: dir, Stores: []Store{Directory(dir)}, Retention: 72 * time.Hour, Now: func() time.Time { return now }}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	days := func(store Store) (out []string) {
		t.Helper()
		names, err := Copies(t.Context(), store)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range names {
			out = append(out, n[len(prefix)+6:len(prefix)+8])
		}
		return out
	}
	for range 6 {
		if _, err := Run(t.Context(), cfg); err != nil {
			t.Fatal(err)
		}
		now = now.Add(24 * time.Hour)
	}
	if got := days(cfg.Stores[0]); !slices.Equal(got, []string{"06", "05", "04", "03"}) {
		t.Errorf("copies of days %v", got)
	}
	// After a long pause the last ones are still there.
	now = now.AddDate(0, 0, 20)
	cfg.Stores = append(cfg.Stores, broken{Directory(away)})
	result, err := Run(t.Context(), cfg)
	if err == nil || !strings.Contains(err.Error(), "no route to host") || result == nil {
		t.Errorf("a store that is away: %+v %v", result, err)
	}
	if got := days(cfg.Stores[0]); !slices.Equal(got, []string{"27", "06", "05"}) {
		t.Errorf("copies of days %v", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 4 {
		t.Errorf("%d files, want three copies and the notes", len(entries))
	}
	cfg.DatabaseURL = strings.Replace(cfg.DatabaseURL, "/temu", "/nothing", 1)
	if _, err := Run(t.Context(), cfg); err == nil || !strings.Contains(err.Error(), "pg_dump") {
		t.Errorf("without a database: %v", err)
	}
	if got := days(cfg.Stores[0]); len(got) != 3 {
		t.Errorf("a failed backup left something behind: %v", got)
	}
}

// writeOnly is a bucket with a key that may add copies and nothing else, so that
// an intruder on the server cannot delete the old ones.
type writeOnly struct{ Directory }

func (writeOnly) List(context.Context) ([]string, error) { return nil, errors.New("access denied") }
func (writeOnly) Delete(context.Context, string) error   { return errors.New("access denied") }

func TestWriteOnlyKey(t *testing.T) {
	testutil.DB(t)
	identity, _ := age.GenerateX25519Identity()
	dir, away := t.TempDir(), t.TempDir()
	result, err := Run(t.Context(), Config{DatabaseURL: testutil.URL(t), Recipient: identity.Recipient(), Dir: dir, Stores: []Store{Directory(dir), writeOnly{Directory(away)}}, Retention: time.Hour, Now: time.Now})
	if err != nil {
		t.Fatalf("a copy that arrived counts, whatever happens to the old ones: %v", err)
	}
	if _, err := os.Stat(filepath.Join(away, result.Name)); err != nil {
		t.Error(err)
	}
}

func TestSchedule(t *testing.T) {
	at := 19*time.Hour + 30*time.Minute
	for now, want := range map[string]string{"2030-01-07T10:00:00Z": "2030-01-07T19:30:00Z", "2030-01-07T19:30:00Z": "2030-01-08T19:30:00Z", "2030-01-07T23:00:00Z": "2030-01-08T19:30:00Z"} {
		n, _ := time.Parse(time.RFC3339, now)
		if got := next(n, at).Format(time.RFC3339); got != want {
			t.Errorf("after %s: %s, want %s", now, got, want)
		}
	}
	runs := func(latest time.Duration) (n int) {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		now := time.Now()
		Schedule(ctx, now.UTC().Sub(now.UTC().Truncate(24*time.Hour))-time.Hour, now.Add(-latest), time.Now, func(context.Context) { n++ })
		return n
	}
	if runs(time.Hour) != 0 || runs(30*time.Hour) != 1 {
		t.Error("a missed backup is not made up for, or a fresh one repeated")
	}
	if latest, err := Latest(t.Context(), Directory(t.TempDir())); err != nil || !latest.IsZero() {
		t.Errorf("latest of nothing = %v %v", latest, err)
	}
}

// pg_dump has to have the major version of the server: a newer one writes
// commands the server does not know.
func TestSamePostgresEverywhere(t *testing.T) {
	version := func(path, pattern string) string {
		t.Helper()
		raw, err := os.ReadFile("../../../" + path)
		if err != nil {
			t.Fatal(err)
		}
		m := regexp.MustCompile(pattern).FindSubmatch(raw)
		if m == nil {
			t.Fatalf("%s does not name a version", path)
		}
		return string(m[1])
	}
	image, server := version("backend/Dockerfile", `FROM postgres:([\d.]+)`), version("deploy/compose.yaml", `image: postgres:([\d.]+)`)
	if image != server {
		t.Errorf("the backup image has the tools of %s, the server runs %s", image, server)
	}
}
