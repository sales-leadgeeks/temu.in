package storage

import (
	"context"
	"errors"
	"io"
	"os"
	"testing"

	"temu.in/backend/internal/storage/fakes3"
)

// Set the TEST_S3_* variables to run this against a real, existing bucket.
func TestS3(t *testing.T) {
	cfg := S3Config{
		Endpoint: os.Getenv("TEST_S3_ENDPOINT"), Region: os.Getenv("TEST_S3_REGION"), Bucket: os.Getenv("TEST_S3_BUCKET"),
		AccessKey: os.Getenv("TEST_S3_ACCESS_KEY"), SecretKey: os.Getenv("TEST_S3_SECRET_KEY"),
	}
	if cfg.Endpoint == "" {
		cfg = S3Config{Endpoint: fakes3.New(t), Region: "us-east-1", Bucket: "temu-test", AccessKey: "local-access", SecretKey: "local-secret-value", CreateBucket: true}
	}
	s, err := NewS3(cfg)
	if err != nil {
		t.Fatal(err)
	}
	exercise(t, s)
}

func TestMemory(t *testing.T) { exercise(t, NewMemory()) }

func exercise(t *testing.T, s Store) {
	t.Helper()
	ctx := context.Background()
	const key, body = "photos/one/320.jpg", "a small picture"
	if err := s.Put(ctx, key, "image/jpeg", []byte(body)); err != nil {
		t.Fatal(err)
	}
	r, size, err := s.Get(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(r)
	r.Close()
	if err != nil || string(got) != body || size != int64(len(body)) {
		t.Fatalf("got %q (%d), %v", got, size, err)
	}
	for range 2 { // deleting twice is fine
		if err := s.Delete(ctx, key); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.Get(ctx, key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted object: %v", err)
	}
}

func TestNewS3RejectsBadEndpoints(t *testing.T) {
	for _, endpoint := range []string{"", "s3.example.com", "ftp://s3.example.com"} {
		if _, err := NewS3(S3Config{Endpoint: endpoint, Bucket: "b"}); err == nil {
			t.Errorf("%q was accepted", endpoint)
		}
	}
}
