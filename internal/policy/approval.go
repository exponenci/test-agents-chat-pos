package policy

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/sigaziev/agents-chat-pos/internal/id"
)

type Approval struct {
	ID, WorkspaceID, RunID, StepID, ActorID, ToolName, ArgsHash string
	RiskLevel                                                   uint8
	TokenHash                                                   string
	Status                                                      string
	ExpiresAt, CreatedAt, ApprovedAt                            time.Time
}
type ApprovalStore struct {
	mu        sync.Mutex
	approvals map[string]*Approval
	byToken   map[string]string
	now       func() time.Time
}

func NewApprovalStore() *ApprovalStore {
	return &ApprovalStore{approvals: make(map[string]*Approval), byToken: make(map[string]string), now: time.Now}
}
func (s *ApprovalStore) Request(workspaceID, runID, stepID, actorID, toolName, argsHash string, risk uint8, ttl time.Duration) (Approval, string, error) {
	if workspaceID == "" || runID == "" || stepID == "" || actorID == "" || toolName == "" || argsHash == "" || risk > 4 {
		return Approval{}, "", errors.New("invalid approval request")
	}
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	token := id.New() + id.New()
	digest := sha256.Sum256([]byte(token))
	tokenHash := hex.EncodeToString(digest[:])
	now := s.now().UTC()
	approval := &Approval{ID: id.New(), WorkspaceID: workspaceID, RunID: runID, StepID: stepID, ActorID: actorID, ToolName: toolName, ArgsHash: argsHash, RiskLevel: risk, TokenHash: tokenHash, Status: "pending", ExpiresAt: now.Add(ttl), CreatedAt: now}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.approvals[approval.ID] = approval
	s.byToken[tokenHash] = approval.ID
	return *approval, token, nil
}
func (s *ApprovalStore) Issue(workspaceID, runID, stepID, actorID, toolName, argsHash string, risk uint8) (string, error) {
	_, token, err := s.Request(workspaceID, runID, stepID, actorID, toolName, argsHash, risk, 15*time.Minute)
	return token, err
}
func (s *ApprovalStore) Consume(token, actorID, toolName, argsHash string, risk uint8) error {
	digest := sha256.Sum256([]byte(token))
	candidate := hex.EncodeToString(digest[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	approvalID, ok := s.byToken[candidate]
	if !ok {
		return errors.New("approval token invalid")
	}
	approval := s.approvals[approvalID]
	if subtle.ConstantTimeCompare([]byte(candidate), []byte(approval.TokenHash)) != 1 {
		return errors.New("approval token invalid")
	}
	if approval.Status != "pending" {
		return errors.New("approval token already used")
	}
	if !s.now().Before(approval.ExpiresAt) {
		approval.Status = "expired"
		return errors.New("approval token expired")
	}
	if approval.ActorID != actorID || approval.ToolName != toolName || approval.ArgsHash != argsHash || approval.RiskLevel != risk {
		return errors.New("approval does not match immutable action digest")
	}
	approval.Status = "approved"
	approval.ApprovedAt = s.now().UTC()
	return nil
}
