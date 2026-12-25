package backup

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// Bucket keeps copies in S3-compatible storage, away from the server.
type Bucket struct {
	client *minio.Client
	name   string
	folder string
}

type BucketConfig struct{ Endpoint, Region, Name, Folder, AccessKey, SecretKey string }

func NewBucket(cfg BucketConfig) (*Bucket, error) {
	u, err := url.Parse(cfg.Endpoint)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, fmt.Errorf("BACKUP_S3_ENDPOINT must be an http(s) address")
	}
	client, err := minio.New(u.Host, &minio.Options{Creds: credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""), Secure: u.Scheme == "https", Region: cfg.Region})
	if err != nil {
		return nil, fmt.Errorf("create the S3 client: %w", err)
	}
	folder := strings.Trim(cfg.Folder, "/")
	if folder != "" {
		folder += "/"
	}
	return &Bucket{client: client, name: cfg.Name, folder: folder}, nil
}

func (b *Bucket) Name() string { return "s3:" + b.name + "/" + b.folder }

func (b *Bucket) Put(ctx context.Context, name string, file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	_, err = b.client.PutObject(ctx, b.name, b.folder+name, file, info.Size(), minio.PutObjectOptions{ContentType: "application/octet-stream"})
	return err
}

func (b *Bucket) List(ctx context.Context) ([]string, error) {
	var out []string
	for o := range b.client.ListObjects(ctx, b.name, minio.ListObjectsOptions{Prefix: b.folder, Recursive: true}) {
		if o.Err != nil {
			return nil, o.Err
		}
		out = append(out, strings.TrimPrefix(o.Key, b.folder))
	}
	return out, nil
}

func (b *Bucket) Open(ctx context.Context, name string) (io.ReadCloser, error) {
	return b.client.GetObject(ctx, b.name, b.folder+name, minio.GetObjectOptions{})
}

func (b *Bucket) Delete(ctx context.Context, name string) error {
	return b.client.RemoveObject(ctx, b.name, b.folder+name, minio.RemoveObjectOptions{})
}
