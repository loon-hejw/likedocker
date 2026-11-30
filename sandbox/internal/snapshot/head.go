package snapshot

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/hejw/likedocker/sandbox/internal/wire"
	"golang.org/x/sys/unix"
)

// Under returns a namespace within the same provisioned storage profile.
func (p Profile) Under(relative string) (Profile, error) {
	if !filepath.IsLocal(relative) || relative == "." {
		return p, errors.New("invalid storage namespace")
	}
	if p.Directory != "" {
		if _, err := os.Stat(p.Directory); err != nil {
			return p, err
		}
		p.Directory = filepath.Join(p.Directory, relative)
		return p, os.MkdirAll(p.Directory, 0700)
	}
	p.Prefix = path.Join(p.Prefix, relative)
	return p, nil
}

type Head struct {
	Revision string
	etag     string
}

// DiscardRevision is used only after a definitive lost CAS for a fresh upload.
func (p Profile) DiscardRevision(ctx context.Context, id string) error {
	if !wire.ValidID(id) {
		return errors.New("invalid workspace revision")
	}
	name := id + ".tar.gz"
	if p.Directory != "" {
		return os.Remove(filepath.Join(p.Directory, name))
	}
	_, err := p.client().DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &p.Bucket, Key: aws.String(path.Join(p.Prefix, name))})
	return err
}

func httpStatus(err error) int {
	var response interface{ HTTPStatusCode() int }
	if errors.As(err, &response) {
		return response.HTTPStatusCode()
	}
	return 0
}

func (p Profile) Head(ctx context.Context) (Head, error) {
	var head Head
	var data []byte
	var err error
	if p.Directory != "" {
		data, err = os.ReadFile(filepath.Join(p.Directory, "HEAD"))
		if errors.Is(err, os.ErrNotExist) {
			return head, nil
		}
	} else {
		obj, e := p.client().GetObject(ctx, &s3.GetObjectInput{Bucket: &p.Bucket, Key: aws.String(path.Join(p.Prefix, "HEAD"))})
		if httpStatus(e) == http.StatusNotFound {
			return head, nil
		}
		if e != nil {
			return head, e
		}
		defer obj.Body.Close()
		head.etag = aws.ToString(obj.ETag)
		if head.etag == "" {
			return head, errors.New("S3 workspace HEAD lacks an ETag")
		}
		data, err = wire.ReadLimited(obj.Body, 64)
	}
	if err != nil {
		return head, err
	}
	head.Revision = string(data)
	if !wire.ValidID(head.Revision) {
		return Head{}, errors.New("invalid workspace HEAD")
	}
	return head, nil
}

// Advance serializes only the pointer change. The immutable revision is durable first.
func (p Profile) Advance(ctx context.Context, before Head, revision string) (bool, error) {
	if !wire.ValidID(revision) {
		return false, errors.New("invalid workspace revision")
	}
	if p.Directory == "" {
		in := &s3.PutObjectInput{Bucket: &p.Bucket, Key: aws.String(path.Join(p.Prefix, "HEAD")), Body: strings.NewReader(revision)}
		if before.Revision == "" {
			in.IfNoneMatch = aws.String("*")
		} else {
			in.IfMatch = &before.etag
		}
		// A retry after losing the success response could see 412 for our own
		// commit. Only one attempt can definitively identify a losing candidate.
		_, err := p.client().PutObject(ctx, in, func(o *s3.Options) { o.Retryer = aws.NopRetryer{} })
		if httpStatus(err) == http.StatusPreconditionFailed || httpStatus(err) == http.StatusConflict {
			return false, nil
		}
		return err == nil, err
	}
	lock, err := os.OpenFile(filepath.Join(p.Directory, "HEAD.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return false, err
	}
	defer lock.Close()
	for {
		err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, unix.EWOULDBLOCK) {
			return false, fmt.Errorf("lock workspace HEAD: %w", err)
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
	current, err := p.Head(ctx)
	if err != nil || current.Revision != before.Revision {
		return false, err
	}
	root, err := os.OpenRoot(p.Directory)
	if err != nil {
		return false, err
	}
	defer root.Close()
	err = wire.WriteFile(root, "HEAD", []byte(revision))
	return err == nil, err
}

// Some S3-compatible endpoints accept but ignore conditional headers. Exercise
// both comparisons against a dedicated object before attaching a writable session.
func (p Profile) CheckConditions(ctx context.Context) error {
	if p.Directory != "" || p.Endpoint == "" {
		return nil
	}
	client := p.client()
	key := aws.String(path.Join(p.Prefix, "conditional-write-check"))
	put := func(match, absent *string) error {
		_, err := client.PutObject(ctx, &s3.PutObjectInput{Bucket: &p.Bucket, Key: key, Body: strings.NewReader("probe-v1"), IfMatch: match, IfNoneMatch: absent})
		return err
	}
	if err := put(nil, nil); err != nil {
		return err
	}
	for _, test := range []struct{ match, absent *string }{{aws.String("\"invalid-workspace-etag\""), nil}, {nil, aws.String("*")}} {
		err := put(test.match, test.absent)
		if httpStatus(err) != http.StatusPreconditionFailed {
			if err != nil {
				return fmt.Errorf("S3 workspace requires conditional writes: %w", err)
			}
			return errors.New("S3 endpoint ignored a conditional write; shared workspaces require If-Match and If-None-Match")
		}
	}
	return nil
}
