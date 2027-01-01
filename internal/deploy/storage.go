package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// Storage is an S3-compatible bucket that keeps copies of backups away from this server.
// It is stored encrypted in the settings.
type Storage struct {
	Endpoint  string `json:"endpoint"`
	Region    string `json:"region"`
	Bucket    string `json:"bucket"`
	AccessKey string `json:"accessKey"`
	SecretKey string `json:"secretKey"`
	Prefix    string `json:"prefix"`
}

func (s Storage) client() (*minio.Client, error) {
	u, err := url.Parse(s.Endpoint)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || strings.Trim(u.Path, "/") != "" {
		return nil, errors.New("the endpoint must look like https://s3.example.com, without a bucket or path")
	}
	region := s.Region
	if region == "" {
		region = "us-east-1"
	}
	return minio.New(u.Host, &minio.Options{
		Creds:  credentials.NewStaticV4(s.AccessKey, s.SecretKey, ""),
		Secure: u.Scheme == "https",
		Region: region,
	})
}

// Key is where a backup file lives in the bucket.
func (s Storage) Key(folder, file string) string {
	return path.Join(strings.Trim(s.Prefix, "/"), folder, file)
}

func (s Storage) Upload(ctx context.Context, key, file string) error {
	client, err := s.client()
	if err != nil {
		return err
	}
	_, err = client.FPutObject(ctx, s.Bucket, key, file, minio.PutObjectOptions{})
	return err
}

func (s Storage) Download(ctx context.Context, key, file string) error {
	client, err := s.client()
	if err != nil {
		return err
	}
	return client.FGetObject(ctx, s.Bucket, key, file, minio.GetObjectOptions{})
}

func (s Storage) Remove(ctx context.Context, key string) error {
	client, err := s.client()
	if err != nil {
		return err
	}
	return client.RemoveObject(ctx, s.Bucket, key, minio.RemoveObjectOptions{})
}

// Check proves the settings work by writing a small file and removing it again.
func (s Storage) Check(ctx context.Context) error {
	client, err := s.client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	key := s.Key("", "deplo-connection-test")
	if _, err := client.PutObject(ctx, s.Bucket, key, strings.NewReader("ok"), 2, minio.PutObjectOptions{}); err != nil {
		return err
	}
	return client.RemoveObject(ctx, s.Bucket, key, minio.RemoveObjectOptions{})
}

// Storage returns the configured off-server storage, if any.
func (e *Engine) Storage(ctx context.Context) (Storage, bool) {
	var sealed string
	var s Storage
	if e.DB.QueryRow(ctx, `SELECT value FROM settings WHERE key='storage'`).Scan(&sealed) != nil {
		return s, false
	}
	plain, err := e.Box.Open(sealed)
	return s, err == nil && json.Unmarshal([]byte(plain), &s) == nil
}
