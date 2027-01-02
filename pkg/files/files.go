// Package files keeps uploaded pictures in a private S3 bucket. A new upload
// and its cleaned copy are kept apart, and only the cleaned copy is ever shown.
package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/google/uuid"
)

const (
	maxUploadBytes = 10 << 20
	uploadTime     = 10 * time.Minute
)

// Ticket lets a browser send one file straight to S3.
type Ticket struct {
	URL       string
	Fields    map[string]string
	ExpiresAt time.Time
}

// Store is one bucket.
type Store struct {
	Client *s3.Client
	// Public signs links. Its address may differ from Client's, because the
	// browser may reach S3 in another way than the service does.
	Public *s3.Client
	Bucket string
	Folder string // of the cleaned copies, such as "photos"
}

// NewClient connects to S3. endpoint is empty, except in local development.
func NewClient(cloud aws.Config, endpoint string) *s3.Client {
	return s3.NewFromConfig(cloud, func(o *s3.Options) {
		if endpoint != "" {
			o.BaseEndpoint = &endpoint
		}
		// A custom address, such as LocalStack, has no host name per bucket.
		o.UsePathStyle = o.BaseEndpoint != nil
	})
}

func uploadKey(id uuid.UUID) string           { return "uploads/" + id.String() }
func (s *Store) readyKey(id uuid.UUID) string { return s.Folder + "/" + id.String() + ".jpg" }

// Upload creates a ticket for exactly this size and type.
func (s *Store) Upload(ctx context.Context, id uuid.UUID, contentType string, size int) (Ticket, error) {
	expires := time.Now().Add(uploadTime)
	post, err := s3.NewPresignClient(s.Public).PresignPostObject(ctx,
		&s3.PutObjectInput{Bucket: &s.Bucket, Key: aws.String(uploadKey(id))},
		func(o *s3.PresignPostOptions) {
			o.Expires = uploadTime
			o.Conditions = []any{
				[]any{"content-length-range", size, size},
				[]any{"eq", "$Content-Type", contentType},
			}
		})
	if err != nil {
		return Ticket{}, fmt.Errorf("files: sign upload: %w", err)
	}
	post.Values["Content-Type"] = contentType
	return Ticket{URL: post.URL, Fields: post.Values, ExpiresAt: expires}, nil
}

// Uploaded reports whether the file arrived.
func (s *Store) Uploaded(ctx context.Context, id uuid.UUID) (bool, error) {
	_, err := s.Client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: &s.Bucket, Key: aws.String(uploadKey(id))})
	var missing *types.NotFound
	if errors.As(err, &missing) {
		return false, nil
	}
	return err == nil, err
}

// ViewURL is a link to the cleaned copy that stops working after valid. The
// browser does not keep the picture.
func (s *Store) ViewURL(ctx context.Context, id uuid.UUID, valid time.Duration) (string, error) {
	req, err := s3.NewPresignClient(s.Public).PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: &s.Bucket, Key: aws.String(s.readyKey(id)), ResponseCacheControl: aws.String("private, no-store"),
	}, s3.WithPresignExpires(valid))
	if err != nil {
		return "", fmt.Errorf("files: sign view: %w", err)
	}
	return req.URL, nil
}

// Download reads the upload.
func (s *Store) Download(ctx context.Context, id uuid.UUID) ([]byte, error) {
	out, err := s.Client.GetObject(ctx, &s3.GetObjectInput{Bucket: &s.Bucket, Key: aws.String(uploadKey(id))})
	if err != nil {
		return nil, err
	}
	defer func() { _ = out.Body.Close() }()
	return io.ReadAll(io.LimitReader(out.Body, maxUploadBytes))
}

// SaveReady keeps the cleaned copy.
func (s *Store) SaveReady(ctx context.Context, id uuid.UUID, jpeg []byte) error {
	_, err := s.Client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: &s.Bucket, Key: aws.String(s.readyKey(id)),
		Body: bytes.NewReader(jpeg), ContentType: aws.String("image/jpeg"),
	})
	return err
}

// RemoveUpload deletes the upload and keeps the cleaned copy.
func (s *Store) RemoveUpload(ctx context.Context, id uuid.UUID) error {
	return s.remove(ctx, uploadKey(id))
}

// Remove deletes both. Files that do not exist are fine.
func (s *Store) Remove(ctx context.Context, id uuid.UUID) error {
	if err := s.remove(ctx, uploadKey(id)); err != nil {
		return err
	}
	return s.remove(ctx, s.readyKey(id))
}

func (s *Store) remove(ctx context.Context, key string) error {
	_, err := s.Client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &s.Bucket, Key: &key})
	return err
}
