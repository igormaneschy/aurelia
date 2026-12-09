package cron

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/security"
)

const approvalReviewLifetime = 5 * time.Minute
const maxApprovalReviews = 128

type ApprovalReview struct {
	Token            string
	Job              CronJob
	Prompt           string // dispatched prompt with secrets redacted
	AllowedTools     []string
	DeniedTools      []string
	MCPServers       []string
	MCPConfigHash    string
	AllowMemoryAdmin bool
	Model            string
	Provider         string
	Security         bridge.SecurityContext
	ExpiresAt        time.Time
}

type pendingApprovalReview struct {
	jobID, owner, definitionHash, requestHash string
	revision                                  int64
	expiresAt                                 time.Time
}

type ApprovalReviews struct {
	store   *SQLiteCronStore
	runtime *BridgeCronRuntime
	clock   Clock
	mu      sync.Mutex
	pending map[string]pendingApprovalReview
}

func NewApprovalReviews(store *SQLiteCronStore, runtime *BridgeCronRuntime, clock Clock) *ApprovalReviews {
	if clock == nil {
		clock = realClock{}
	}
	return &ApprovalReviews{store: store, runtime: runtime, clock: clock, pending: make(map[string]pendingApprovalReview)}
}

// Begin prepares a review, but never constitutes human approval.
func (r *ApprovalReviews) Begin(ctx context.Context, jobID, owner string) (*ApprovalReview, error) {
	if r.store == nil || r.runtime == nil || owner == "" {
		return nil, fmt.Errorf("cron review unavailable for job %q", jobID)
	}
	revision, err := r.store.reviewRevision(ctx, jobID, owner)
	if err != nil {
		return nil, fmt.Errorf("cron job %q unavailable for review", jobID)
	}
	job, err := r.store.GetJobByOwnerAndID(ctx, owner, jobID)
	if err != nil || job == nil {
		return nil, fmt.Errorf("cron job %q unavailable for review", jobID)
	}
	request, err := r.runtime.prepareJobRequest(ctx, *job)
	if err != nil {
		return nil, err
	}
	definitionHash, err := approvalFingerprint(*job)
	if err != nil {
		return nil, err
	}
	requestHash, err := approvalRequestFingerprint(request)
	if err != nil {
		return nil, err
	}
	currentRevision, err := r.store.reviewRevision(ctx, jobID, owner)
	if err != nil || currentRevision != revision {
		return nil, fmt.Errorf("cron review changed during preparation")
	}
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return nil, fmt.Errorf("create cron review token: %w", err)
	}
	token := hex.EncodeToString(bytes[:])
	expires := r.clock.Now().Add(approvalReviewLifetime)
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, pending := range r.pending {
		if !r.clock.Now().Before(pending.expiresAt) {
			delete(r.pending, key)
		}
	}
	if len(r.pending) >= maxApprovalReviews {
		return nil, fmt.Errorf("too many pending cron reviews")
	}
	r.pending[token] = pendingApprovalReview{jobID: jobID, owner: owner, definitionHash: definitionHash,
		requestHash: requestHash, revision: revision, expiresAt: expires}
	return &ApprovalReview{Token: token, Job: *job, Prompt: request.Prompt,
		AllowedTools: request.Options.AllowedTools, DeniedTools: request.Options.DisallowedTools,
		MCPServers: request.Options.Security.AllowedMCPServers, MCPConfigHash: request.Options.Security.MCPConfigHash,
		AllowMemoryAdmin: job.AllowMemoryAdmin && request.Options.Security.Profile == string(security.ProfilePrivileged),
		Model:            request.Options.Model, Provider: request.Options.Provider,
		Security: *request.Options.Security, ExpiresAt: expires}, nil
}

// Revoke must only be called from a surface that authenticated the human.
func (r *ApprovalReviews) Revoke(ctx context.Context, jobID, owner string) error {
	if r.store == nil || owner == "" {
		return fmt.Errorf("cron approval unavailable")
	}
	return r.store.revokeApproval(ctx, jobID, owner)
}

// Confirm must only be called from a surface that authenticated the human.
func (r *ApprovalReviews) Confirm(ctx context.Context, token, owner string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	pending, ok := r.pending[token]
	if !ok || owner == "" || pending.owner != owner {
		return fmt.Errorf("cron review unavailable")
	}
	delete(r.pending, token)
	if !r.clock.Now().Before(pending.expiresAt) {
		return fmt.Errorf("cron review expired")
	}
	job, err := r.store.GetJobByOwnerAndID(ctx, owner, pending.jobID)
	if err != nil || job == nil {
		return fmt.Errorf("cron job unavailable for confirmation")
	}
	request, err := r.runtime.prepareJobRequest(ctx, *job)
	if err != nil {
		return err
	}
	requestHash, err := approvalRequestFingerprint(request)
	if err != nil {
		return err
	}
	if requestHash != pending.requestHash {
		return fmt.Errorf("cron review is stale; review the job again")
	}
	return r.store.saveApprovalAtRevision(ctx, job.ID, owner, pending.definitionHash, requestHash, pending.revision)
}
