package artifact

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/sigaziev/agents-chat-pos/internal/id"
)

type S3Config struct {
	Endpoint, Region, Bucket, AccessKey, SecretKey string
	UseTLS                                         bool
}
type S3Store struct {
	client *minio.Client
	pool   *pgxpool.Pool
	bucket string
}

func NewS3Store(ctx context.Context, pool *pgxpool.Pool, config S3Config) (*S3Store, error) {
	if pool == nil || config.Endpoint == "" || config.Bucket == "" {
		return nil, errors.New("pool, S3 endpoint and bucket are required")
	}
	endpoint := config.Endpoint
	if parsed, err := url.Parse(config.Endpoint); err == nil && parsed.Host != "" {
		endpoint = parsed.Host
		if parsed.Scheme == "https" {
			config.UseTLS = true
		}
	}
	client, err := minio.New(endpoint, &minio.Options{Creds: credentials.NewStaticV4(config.AccessKey, config.SecretKey, ""), Secure: config.UseTLS, Region: config.Region})
	if err != nil {
		return nil, err
	}
	var exists bool
	for attempt := 0; attempt < 30; attempt++ {
		exists, err = client.BucketExists(ctx, config.Bucket)
		if err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	if err != nil {
		return nil, fmt.Errorf("wait for S3 endpoint: %w", err)
	}
	if !exists {
		if err := client.MakeBucket(ctx, config.Bucket, minio.MakeBucketOptions{Region: config.Region}); err != nil {
			return nil, err
		}
	}
	return &S3Store{client: client, pool: pool, bucket: config.Bucket}, nil
}
func (s *S3Store) Put(workspaceID, runID, stepID, actorID, kind, mediaType string, content []byte) (Artifact, error) {
	if workspaceID == "" || kind == "" || mediaType == "" {
		return Artifact{}, errors.New("invalid artifact metadata")
	}
	digest := sha256.Sum256(content)
	hash := hex.EncodeToString(digest[:])
	objectKey := workspaceID + "/sha256/" + hash
	ctx := context.Background()
	_, err := s.client.PutObject(ctx, s.bucket, objectKey, bytes.NewReader(content), int64(len(content)), minio.PutObjectOptions{ContentType: mediaType, UserMetadata: map[string]string{"sha256": hash}})
	if err != nil {
		return Artifact{}, err
	}
	record := Artifact{ID: id.New(), WorkspaceID: workspaceID, RunID: runID, StepID: stepID, Kind: kind, MediaType: mediaType, StorageURI: fmt.Sprintf("s3://%s/%s", s.bucket, objectKey), SHA256: hash, SizeBytes: uint64(len(content)), CreatedByActorID: actorID, Metadata: map[string]string{}, CreatedAt: time.Now().UTC()}
	command, err := s.pool.Exec(ctx, `INSERT INTO artifacts(id,workspace_id,run_id,step_id,kind,media_type,storage_uri,sha256,size_bytes,created_by_actor_id,metadata,created_at) VALUES($1,$2,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid,$5,$6,$7,$8,$9,$10,$11,$12) ON CONFLICT(workspace_id,sha256) DO NOTHING`, record.ID, workspaceID, runID, stepID, kind, mediaType, record.StorageURI, hash, record.SizeBytes, actorID, record.Metadata, record.CreatedAt)
	if err != nil {
		return Artifact{}, err
	}
	if command.RowsAffected() == 0 {
		return s.getMetadata(ctx, workspaceID, "", hash)
	}
	return record, nil
}
func (s *S3Store) Get(workspaceID, artifactID string) (Artifact, []byte, error) {
	ctx := context.Background()
	record, err := s.getMetadata(ctx, workspaceID, artifactID, "")
	if err != nil {
		return Artifact{}, nil, err
	}
	parsed, err := url.Parse(record.StorageURI)
	if err != nil {
		return Artifact{}, nil, err
	}
	object, err := s.client.GetObject(ctx, s.bucket, parsed.Path[1:], minio.GetObjectOptions{})
	if err != nil {
		return Artifact{}, nil, err
	}
	defer object.Close()
	content, err := io.ReadAll(object)
	if err != nil {
		return Artifact{}, nil, err
	}
	digest := sha256.Sum256(content)
	if hex.EncodeToString(digest[:]) != record.SHA256 {
		return Artifact{}, nil, errors.New("artifact digest mismatch")
	}
	return record, content, nil
}
func (s *S3Store) getMetadata(ctx context.Context, workspaceID, artifactID, hash string) (Artifact, error) {
	if workspaceID == "" || (artifactID == "" && hash == "") {
		return Artifact{}, errors.New("workspace and artifact ID or hash are required")
	}
	record := Artifact{WorkspaceID: workspaceID}
	query, lookup := artifactMetadataQuery(artifactID, hash)
	err := s.pool.QueryRow(ctx, query, workspaceID, lookup).Scan(&record.ID, &record.RunID, &record.StepID, &record.Kind, &record.MediaType, &record.StorageURI, &record.SHA256, &record.SizeBytes, &record.CreatedByActorID, &record.Metadata, &record.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Artifact{}, errors.New("artifact not found")
	}
	return record, err
}

func artifactMetadataQuery(artifactID, hash string) (string, string) {
	const selectMetadata = `SELECT id::text,COALESCE(run_id::text,''),COALESCE(step_id::text,''),kind,media_type,storage_uri,sha256,size_bytes,created_by_actor_id,metadata,created_at FROM artifacts WHERE workspace_id=$1::uuid AND `
	if artifactID != "" {
		return selectMetadata + `id=$2::uuid`, artifactID
	}
	return selectMetadata + `sha256=$2`, hash
}
