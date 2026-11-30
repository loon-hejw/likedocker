package snapshot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/hejw/likedocker/sandbox/internal/wire"
)

type Profile struct {
	Directory string `json:"directory,omitempty"`
	Endpoint  string `json:"endpoint,omitempty"`
	Bucket    string `json:"bucket,omitempty"`
	Region    string `json:"region,omitempty"`
	Prefix    string `json:"prefix,omitempty"`
}

func (p Profile) Validate() error {
	if p.Directory != "" {
		if !filepath.IsAbs(p.Directory) || p.Bucket != "" || p.Endpoint != "" || p.Region != "" || p.Prefix != "" {
			return errors.New("directory profile requires an absolute directory only")
		}
		return nil
	}
	if p.Bucket == "" || p.Region == "" {
		return errors.New("S3 profile requires a bucket and region")
	}
	if p.Endpoint != "" {
		u, err := url.Parse(p.Endpoint)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return errors.New("invalid S3 endpoint")
		}
		if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1")) {
			return errors.New("S3 endpoint requires HTTPS or loopback HTTP")
		}
	}
	return nil
}

func (p Profile) client() *s3.Client {
	creds := aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		c := aws.Credentials{AccessKeyID: os.Getenv("AWS_ACCESS_KEY_ID"), SecretAccessKey: os.Getenv("AWS_SECRET_ACCESS_KEY"), SessionToken: os.Getenv("AWS_SESSION_TOKEN")}
		if !c.HasKeys() {
			return c, errors.New("set AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY in the manager environment")
		}
		return c, nil
	})
	cfg := aws.Config{Region: p.Region, Credentials: creds, RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired}
	return s3.NewFromConfig(cfg, func(o *s3.Options) {
		if p.Endpoint != "" {
			o.BaseEndpoint = aws.String(p.Endpoint)
			o.UsePathStyle = true
		}
	})
}

func (p Profile) Upload(ctx context.Context, id string, f *os.File) error {
	if !wire.ValidID(id) {
		return errors.New("invalid task ID")
	}
	name := id + ".tar.gz"
	if p.Directory == "" {
		_, err := p.client().PutObject(ctx, &s3.PutObjectInput{Bucket: &p.Bucket, Key: aws.String(path.Join(p.Prefix, name)), Body: f})
		return err
	}
	tmp, err := os.CreateTemp(p.Directory, ".snapshot-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = io.Copy(tmp, f); err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), filepath.Join(p.Directory, name)); err != nil {
		return err
	}
	d, err := os.Open(p.Directory)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func (p Profile) Download(ctx context.Context, id string) (io.ReadCloser, error) {
	if !wire.ValidID(id) {
		return nil, errors.New("invalid task ID")
	}
	name := id + ".tar.gz"
	if p.Directory != "" {
		return os.Open(filepath.Join(p.Directory, name))
	}
	out, err := p.client().GetObject(ctx, &s3.GetObjectInput{Bucket: &p.Bucket, Key: aws.String(path.Join(p.Prefix, name))})
	if err != nil {
		return nil, fmt.Errorf("download S3 snapshot: %w", err)
	}
	return out.Body, nil
}
