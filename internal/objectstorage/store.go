package objectstorage

import (
	"context"
	"fmt"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type Store struct{ Directory string }

func (s Store) client(ctx context.Context) (*s3.Client, string, error) {
	bucket := os.Getenv("GB_S3_BUCKET")
	if bucket == "" {
		return nil, "", fmt.Errorf("GB_S3_BUCKET is required")
	}
	region := os.Getenv("GB_S3_REGION")
	if region == "" {
		region = "us-east-1"
	}
	options := []func(*config.LoadOptions) error{config.WithRegion(region)}
	access, secret := os.Getenv("GB_S3_ACCESS_KEY"), os.Getenv("GB_S3_SECRET_KEY")
	if access != "" || secret != "" {
		if access == "" || secret == "" {
			return nil, "", fmt.Errorf("both S3 credentials required")
		}
		options = append(options, config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(access, secret, os.Getenv("GB_S3_SESSION_TOKEN"))))
	}
	cfg, err := config.LoadDefaultConfig(ctx, options...)
	if err != nil {
		return nil, "", err
	}
	endpoint := os.Getenv("GB_S3_ENDPOINT")
	if endpoint != "" {
		u, err := url.Parse(endpoint)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" && (u.Scheme != "http" || os.Getenv("GB_S3_ALLOW_INSECURE") != "true") {
			return nil, "", fmt.Errorf("S3 endpoint requires HTTPS; insecure local testing must be explicitly enabled")
		}
	}
	return s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.UsePathStyle = os.Getenv("GB_S3_PATH_STYLE") != "false"
		if endpoint != "" {
			o.BaseEndpoint = aws.String(strings.TrimRight(endpoint, "/"))
		}
	}), bucket, nil
}
func (s Store) Ready(ctx context.Context, provider string) error {
	if provider == "local" {
		return os.MkdirAll(s.Directory, 0700)
	}
	if provider != "s3" {
		return fmt.Errorf("invalid provider")
	}
	_, _, err := s.client(ctx)
	return err
}
func validKey(key string) bool {
	if len(key) != 32 {
		return false
	}
	for _, c := range key {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
func (s Store) Put(ctx context.Context, provider, key, mime string, size int64, body io.ReadSeeker) error {
	if !validKey(key) {
		return fmt.Errorf("invalid object key")
	}
	if provider == "local" {
		if err := s.Ready(ctx, provider); err != nil {
			return err
		}
		f, err := os.OpenFile(filepath.Join(s.Directory, key), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, io.LimitReader(body, size))
		if err == nil {
			err = f.Sync()
		}
		closed := f.Close()
		if err == nil {
			err = closed
		}
		if err != nil {
			_ = os.Remove(filepath.Join(s.Directory, key))
		}
		return err
	}
	client, bucket, err := s.client(ctx)
	if err != nil {
		return err
	}
	_, err = client.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String("cyan/" + key), Body: body, ContentType: aws.String(mime), ContentLength: aws.Int64(size)})
	return err
}
func (s Store) Get(ctx context.Context, provider, key string) (io.ReadCloser, error) {
	if !validKey(key) {
		return nil, fmt.Errorf("invalid object key")
	}
	if provider == "local" {
		return os.Open(filepath.Join(s.Directory, key))
	}
	client, bucket, err := s.client(ctx)
	if err != nil {
		return nil, err
	}
	result, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String("cyan/" + key)})
	if err != nil {
		return nil, err
	}
	return result.Body, nil
}
func (s Store) Delete(ctx context.Context, provider, key string) error {
	if !validKey(key) {
		return fmt.Errorf("invalid object key")
	}
	if provider == "local" {
		err := os.Remove(filepath.Join(s.Directory, key))
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	client, bucket, err := s.client(ctx)
	if err != nil {
		return err
	}
	_, err = client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String("cyan/" + key)})
	return err
}
