package cron

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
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
	Digest           string // stable 16-hex activation digest; see reviewDigest
	Job              CronJob
	Prompt           string // dispatched prompt with secrets redacted
	AllowedTools     []string
	DeniedTools      []string
	MCPServers       []string
	MCPConfigHash    string
	MCPTools         map[string][]string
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

// preparedApprovalReview is the shared preparation of Begin and ReviewDigest:
// the stored hashes the token binds, plus the presentation data.
type preparedApprovalReview struct {
	job            CronJob
	request        bridge.Request
	definitionHash string
	requestHash    string
	revision       int64
}

// prepare re-reads the job and its effective request and verifies that
// nothing changed underneath. It has no side effects.
func (r *ApprovalReviews) prepare(ctx context.Context, jobID, owner string) (*preparedApprovalReview, error) {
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
	return &preparedApprovalReview{job: *job, request: request,
		definitionHash: definitionHash, requestHash: requestHash, revision: revision}, nil
}

func approvalReviewPresentation(p *preparedApprovalReview, token, digest string, expires time.Time) *ApprovalReview {
	job, request := p.job, p.request
	return &ApprovalReview{Token: token, Digest: digest, Job: job, Prompt: request.Prompt,
		AllowedTools: request.Options.AllowedTools, DeniedTools: request.Options.DisallowedTools,
		MCPServers: request.Options.Security.AllowedMCPServers, MCPConfigHash: request.Options.Security.MCPConfigHash,
		MCPTools:         request.Options.Security.AllowedMCPTools,
		AllowMemoryAdmin: job.AllowMemoryAdmin && request.Options.Security.Profile == string(security.ProfilePrivileged),
		Model:            request.Options.Model, Provider: request.Options.Provider,
		Security: *request.Options.Security, ExpiresAt: expires}
}

// reviewDigest derives the stable 16-hex activation digest from the same
// definition and request hashes Begin stores for its token. Unchanged job
// and policy produce the same digest; any change produces a different one,
// which is what makes a stale card require a second tap.
func reviewDigest(definitionHash, requestHash string) string {
	sum := sha256.Sum256([]byte(definitionHash + "|" + requestHash))
	return hex.EncodeToString(sum[:])[:16]
}

// Begin prepares a review, but never constitutes human approval. The Digest
// it returns is bound to the stored definition and request hashes: an
// activation card carries it, and the tap compares it with a fresh Begin's
// digest before confirming.
func (r *ApprovalReviews) Begin(ctx context.Context, jobID, owner string) (*ApprovalReview, error) {
	prepared, err := r.prepare(ctx, jobID, owner)
	if err != nil {
		return nil, err
	}
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return nil, fmt.Errorf("create cron review token: %w", err)
	}
	token := hex.EncodeToString(bytes[:])
	now := r.clock.Now()
	expires := now.Add(approvalReviewLifetime)
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, pending := range r.pending {
		if !now.Before(pending.expiresAt) {
			delete(r.pending, key)
		}
	}
	if len(r.pending) >= maxApprovalReviews {
		return nil, fmt.Errorf("too many pending cron reviews")
	}
	r.pending[token] = pendingApprovalReview{jobID: jobID, owner: owner, definitionHash: prepared.definitionHash,
		requestHash: prepared.requestHash, revision: prepared.revision, expiresAt: expires}
	return approvalReviewPresentation(prepared, token, reviewDigest(prepared.definitionHash, prepared.requestHash), expires), nil
}

// ReviewDigest prepares the same presentation data Begin would, for card
// rendering only. It is side-effect-free: no token is allocated, no pending
// state is touched, and ExpiresAt stays zero. The Ativar tap must compare
// with the digest a fresh Begin returns, never with this value.
func (r *ApprovalReviews) ReviewDigest(ctx context.Context, jobID, owner string) (*ApprovalReview, error) {
	prepared, err := r.prepare(ctx, jobID, owner)
	if err != nil {
		return nil, err
	}
	return approvalReviewPresentation(prepared, "", reviewDigest(prepared.definitionHash, prepared.requestHash), time.Time{}), nil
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
	// The injected clock supplies the approval instant: the store rejects an
	// expired one-shot inside the approval transaction.
	return r.store.saveApprovalAtRevision(ctx, job.ID, owner, pending.definitionHash, requestHash, pending.revision, r.clock.Now())
}
