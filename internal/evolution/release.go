package evolution

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sigaziev/agents-chat-pos/internal/id"
)

type ReleaseState string

const (
	ReleaseProposed   ReleaseState = "proposed"
	ReleaseBuilding   ReleaseState = "building"
	ReleaseTested     ReleaseState = "tested"
	ReleaseApproved   ReleaseState = "approved"
	ReleaseDeploying  ReleaseState = "deploying"
	ReleaseActive     ReleaseState = "active"
	ReleaseFailed     ReleaseState = "failed"
	ReleaseRolledBack ReleaseState = "rolled_back"
)

type Release struct {
	ID, WorkspaceID, CapabilityID, Version string
	SourceArtifactID, PreviousVersion      string
	State                                  ReleaseState
	LastError                              string
}

type ReleaseStore interface {
	Create(context.Context, Release) (Release, error)
	Get(context.Context, string, string) (Release, error)
	SetState(context.Context, string, string, ReleaseState, string) error
}

type PostgresReleaseStore struct{ pool *pgxpool.Pool }

func NewPostgresReleaseStore(pool *pgxpool.Pool) *PostgresReleaseStore {
	return &PostgresReleaseStore{pool: pool}
}

func (s *PostgresReleaseStore) Create(ctx context.Context, release Release) (Release, error) {
	if release.WorkspaceID == "" || release.CapabilityID == "" || release.Version == "" {
		return Release{}, errors.New("workspace, capability and version are required")
	}
	if release.ID == "" {
		release.ID = id.New()
	}
	release.State = ReleaseProposed
	err := s.pool.QueryRow(ctx, `INSERT INTO capability_releases(id,workspace_id,capability_id,version,source_artifact_id,state,previous_version) VALUES($1,$2,$3,$4,NULLIF($5,'')::uuid,$6,NULLIF($7,'')) ON CONFLICT(workspace_id,capability_id,version) DO UPDATE SET updated_at=now() RETURNING id::text`, release.ID, release.WorkspaceID, release.CapabilityID, release.Version, release.SourceArtifactID, release.State, release.PreviousVersion).Scan(&release.ID)
	return release, err
}

func (s *PostgresReleaseStore) Get(ctx context.Context, workspaceID, releaseID string) (Release, error) {
	var release Release
	err := s.pool.QueryRow(ctx, `SELECT id::text,workspace_id::text,capability_id,version,COALESCE(source_artifact_id::text,''),COALESCE(previous_version,''),state,COALESCE(last_error,'') FROM capability_releases WHERE workspace_id=$1 AND id=$2`, workspaceID, releaseID).Scan(&release.ID, &release.WorkspaceID, &release.CapabilityID, &release.Version, &release.SourceArtifactID, &release.PreviousVersion, &release.State, &release.LastError)
	return release, err
}

func (s *PostgresReleaseStore) SetState(ctx context.Context, workspaceID, releaseID string, state ReleaseState, lastError string) error {
	command, err := s.pool.Exec(ctx, `UPDATE capability_releases SET state=$3,last_error=NULLIF($4,''),updated_at=now() WHERE workspace_id=$1 AND id=$2`, workspaceID, releaseID, state, lastError)
	if err == nil && command.RowsAffected() != 1 {
		return errors.New("capability release not found")
	}
	return err
}

type Sandbox interface {
	Verify(context.Context, string) error
}

type ApprovalGate interface {
	Approved(context.Context, Release) (bool, error)
}

type Deployer interface {
	Deploy(context.Context, Release, string) error
	Healthy(context.Context, Release) error
	Rollback(context.Context, Release) error
}

type ReleaseController struct {
	Store    ReleaseStore
	Sandbox  Sandbox
	Approval ApprovalGate
	Deployer Deployer
	Timeout  time.Duration
}

// Resume is idempotent at phase boundaries. A caller may safely invoke it
// again after a crash; terminal releases are returned unchanged.
func (c ReleaseController) Resume(ctx context.Context, workspaceID, releaseID, sourceDir string) (Release, error) {
	if c.Store == nil || c.Sandbox == nil || c.Approval == nil || c.Deployer == nil {
		return Release{}, errors.New("release controller is not configured")
	}
	release, err := c.Store.Get(ctx, workspaceID, releaseID)
	if err != nil {
		return Release{}, err
	}
	if c.Timeout <= 0 {
		c.Timeout = 15 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	if release.State == ReleaseProposed || release.State == ReleaseBuilding || release.State == ReleaseFailed {
		_ = c.Store.SetState(ctx, workspaceID, releaseID, ReleaseBuilding, "")
		if err := c.Sandbox.Verify(ctx, sourceDir); err != nil {
			_ = c.Store.SetState(context.WithoutCancel(ctx), workspaceID, releaseID, ReleaseFailed, err.Error())
			return release, fmt.Errorf("sandbox verification: %w", err)
		}
		if err := c.Store.SetState(ctx, workspaceID, releaseID, ReleaseTested, ""); err != nil {
			return release, err
		}
		release.State = ReleaseTested
	}
	if release.State == ReleaseTested {
		approved, err := c.Approval.Approved(ctx, release)
		if err != nil {
			return release, err
		}
		if !approved {
			return release, errors.New("capability release awaits approval")
		}
		if err := c.Store.SetState(ctx, workspaceID, releaseID, ReleaseApproved, ""); err != nil {
			return release, err
		}
		release.State = ReleaseApproved
	}
	if release.State == ReleaseApproved || release.State == ReleaseDeploying {
		_ = c.Store.SetState(ctx, workspaceID, releaseID, ReleaseDeploying, "")
		if err := c.Deployer.Deploy(ctx, release, sourceDir); err != nil {
			return c.rollback(ctx, release, err)
		}
		if err := c.Deployer.Healthy(ctx, release); err != nil {
			return c.rollback(ctx, release, err)
		}
		if err := c.Store.SetState(ctx, workspaceID, releaseID, ReleaseActive, ""); err != nil {
			return release, err
		}
		release.State = ReleaseActive
	}
	return release, nil
}

func (c ReleaseController) rollback(ctx context.Context, release Release, cause error) (Release, error) {
	_ = c.Store.SetState(context.WithoutCancel(ctx), release.WorkspaceID, release.ID, ReleaseFailed, cause.Error())
	if err := c.Deployer.Rollback(context.WithoutCancel(ctx), release); err != nil {
		return release, fmt.Errorf("deployment failed: %v; rollback failed: %w", cause, err)
	}
	_ = c.Store.SetState(context.WithoutCancel(ctx), release.WorkspaceID, release.ID, ReleaseRolledBack, cause.Error())
	release.State, release.LastError = ReleaseRolledBack, cause.Error()
	return release, cause
}
