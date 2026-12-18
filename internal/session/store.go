package session

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// SessionKey uniquely identifies a session within a chat thread and user.
// For private chats and non-forum groups, ThreadID is 0.
// During transition, UserID is 0 for all existing call sites.
type SessionKey struct {
	ChatID   int64
	ThreadID int // 0 for non-forum chats
	UserID   int64
}

func (k SessionKey) String() string {
	return fmt.Sprintf("%d:%d:%d", k.ChatID, k.ThreadID, k.UserID)
}

// ConversationKey identifies a conversation (chat + thread) without user scope.
type ConversationKey struct {
	ChatID   int64
	ThreadID int
}

func (k ConversationKey) String() string {
	return fmt.Sprintf("%d:%d", k.ChatID, k.ThreadID)
}

// Store manages session IDs and working directories per chat thread.
type Store struct {
	mu          sync.RWMutex
	sessions    map[SessionKey]*entry
	cwds        map[ConversationKey]string
	cwdSeen     map[ConversationKey]time.Time
	persistPath string

	// persistMu serialises snapshot writes so that when persistLocked releases
	// s.mu during disk I/O, the final rename cannot regress to an older snapshot.
	// persistGen is incremented before each serialise under s.mu; the atomic read
	// under persistMu is race-free.
	persistMu  sync.Mutex
	persistGen atomic.Int64

	// Touch persistence (AUR-007): reads update lastSeen/cwdSeen and are
	// persisted with a leading-edge write plus a bounded coalescing interval,
	// so a restart does not lose them without amplifying write volume.
	touchPersistInterval time.Duration
	lastTouchPersist     time.Time
	touchDirty           bool
}

// defaultTouchPersistInterval bounds how often a read-triggered touch update
// reaches disk. The first touch persists immediately (leading edge); later
// touches within the window are coalesced and flushed by Flush or the next
// touch after the window.
const defaultTouchPersistInterval = time.Second

type entry struct {
	sessionFile         string
	active              bool
	lastSeen            time.Time
	lastFailure         string
	lastFailureAt       time.Time
	suspectCount        int
	emptyResults        int
	processDeaths       int
	lastLifecycleAction string
	// longSessionNudged marks that the one-shot long-session nudge was already
	// shown for this session file. Reset when the session file changes (new
	// session, /new, rotate) so a fresh conversation can be nudged again.
	longSessionNudged bool
	// nudgeClaim identifies the current one-shot nudge claim. A failed send
	// releases only the claim it made, never a newer claim for a new session.
	nudgeClaim uint64
}

// Info is a read-only view of a stored PI session.
type Info struct {
	ChatID              int64
	ThreadID            int
	UserID              int64
	SessionFile         string
	Active              bool
	LastSeen            time.Time
	LastFailure         string
	LastFailureAt       time.Time
	SuspectCount        int
	EmptyResults        int
	ProcessDeaths       int
	LastLifecycleAction string
}

// NewStore creates a new session store.
func NewStore() *Store {
	return &Store{
		sessions: make(map[SessionKey]*entry),
		cwds:     make(map[ConversationKey]string),
		cwdSeen:  make(map[ConversationKey]time.Time),
	}
}

// SessionKeyFor returns a SessionKey from chatID, threadID, and userID.
// During transition, pass 0 for userID.
func SessionKeyFor(chatID int64, threadID int, userID int64) SessionKey {
	return SessionKey{ChatID: chatID, ThreadID: threadID, UserID: userID}
}

func (s *Store) Get(chatID int64, threadID int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := SessionKeyFor(chatID, threadID, 0)
	e := s.sessions[key]
	if e == nil {
		return ""
	}
	e.lastSeen = time.Now()
	file := e.sessionFile
	s.maybePersistTouchLocked()
	return file
}

func (s *Store) GetWithState(chatID int64, threadID int) (sessionID string, active bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := SessionKeyFor(chatID, threadID, 0)
	e := s.sessions[key]
	if e == nil {
		return "", false
	}
	e.lastSeen = time.Now()
	file, isActive := e.sessionFile, e.active
	s.maybePersistTouchLocked()
	return file, isActive
}

func (s *Store) Set(chatID int64, threadID int, sessionFile string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := SessionKeyFor(chatID, threadID, 0)
	if e, ok := s.sessions[key]; ok {
		e.sessionFile = sessionFile
		e.active = true
		e.lastSeen = time.Now()
	} else {
		s.sessions[key] = &entry{sessionFile: sessionFile, active: true, lastSeen: time.Now()}
	}
	s.persistBestEffortLocked()
}

// Clear removes session and cwd for a specific chat thread.
func (s *Store) Clear(chatID int64, threadID int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk := SessionKeyFor(chatID, threadID, 0)
	ck := ConversationKey{ChatID: chatID, ThreadID: threadID}
	delete(s.sessions, sk)
	delete(s.cwds, ck)
	delete(s.cwdSeen, ck)
	s.persistBestEffortLocked()
}

// ClearSession removes only the session ID for a specific chat thread.
func (s *Store) ClearSession(chatID int64, threadID int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := SessionKeyFor(chatID, threadID, 0)
	delete(s.sessions, key)
	s.persistBestEffortLocked()
}

// ClearAll removes all sessions and cwds for a chat (all threads, all users).
// During transition (UserID=0) this matches existing behavior. When user isolation
// is active, this clears ALL users' sessions for the given chat.
func (s *Store) ClearAll(chatID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key := range s.sessions {
		if key.ChatID == chatID {
			delete(s.sessions, key)
		}
	}
	for key := range s.cwds {
		if key.ChatID == chatID {
			delete(s.cwds, key)
			delete(s.cwdSeen, key)
		}
	}
	s.persistBestEffortLocked()
}

// DeactivateAll marks all sessions as inactive (cold). Used when the bridge
// process dies — sessions keep their IDs for resume, but Continue must not be
// used since the process that held them is gone.
func (s *Store) DeactivateAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.sessions {
		e.active = false
	}
	s.persistBestEffortLocked()
}

// Deactivate marks a single session as inactive (cold). Used when a run times
// out — the session ID is kept for cold resume, but Continue must not be used
// since the session state may be inconsistent.
func (s *Store) Deactivate(chatID int64, threadID int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := SessionKeyFor(chatID, threadID, 0)
	if e, ok := s.sessions[key]; ok {
		e.active = false
		s.persistBestEffortLocked()
	}
}

// GC removes sessions and cwds that have not been seen since maxAge ago.
func (s *Store) GC(maxAge time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := time.Now().Add(-maxAge)
	for key, e := range s.sessions {
		if e.lastSeen.Before(cutoff) {
			ck := ConversationKey{ChatID: key.ChatID, ThreadID: key.ThreadID}
			delete(s.sessions, key)
			delete(s.cwds, ck)
			delete(s.cwdSeen, ck)
		}
	}
	for key, seen := range s.cwdSeen {
		if seen.Before(cutoff) {
			delete(s.cwds, key)
			delete(s.cwdSeen, key)
		}
	}
	for key := range s.cwds {
		if _, ok := s.cwdSeen[key]; !ok {
			delete(s.cwds, key)
		}
	}
	s.persistBestEffortLocked()
}

func (s *Store) GetCwd(chatID int64, threadID int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Try thread-specific cwd first
	key := ConversationKey{ChatID: chatID, ThreadID: threadID}
	if cwd, ok := s.cwds[key]; ok {
		s.cwdSeen[key] = time.Now()
		s.maybePersistTouchLocked()
		return cwd
	}
	// Fall back to general topic (thread=0) cwd
	if threadID != 0 {
		generalKey := ConversationKey{ChatID: chatID, ThreadID: 0}
		if cwd, ok := s.cwds[generalKey]; ok {
			s.cwdSeen[generalKey] = time.Now()
			s.maybePersistTouchLocked()
			return cwd
		}
	}
	return ""
}

func (s *Store) SetCwd(chatID int64, threadID int, cwd string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := ConversationKey{ChatID: chatID, ThreadID: threadID}
	s.cwds[key] = cwd
	s.cwdSeen[key] = time.Now()
	s.persistBestEffortLocked()
}

func (s *Store) ClearCwd(chatID int64, threadID int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := ConversationKey{ChatID: chatID, ThreadID: threadID}
	delete(s.cwds, key)
	delete(s.cwdSeen, key)
	s.persistBestEffortLocked()
}

// GetSession returns the session ID for a specific chat, thread, and user.
func (s *Store) GetSession(chatID int64, threadID int, userID int64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := SessionKey{ChatID: chatID, ThreadID: threadID, UserID: userID}
	e := s.sessions[key]
	if e == nil {
		return ""
	}
	e.lastSeen = time.Now()
	file := e.sessionFile
	s.maybePersistTouchLocked()
	return file
}

// GetSessionWithState returns the session ID and active state for a specific chat, thread, and user.
func (s *Store) GetSessionWithState(chatID int64, threadID int, userID int64) (sessionID string, active bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := SessionKey{ChatID: chatID, ThreadID: threadID, UserID: userID}
	e := s.sessions[key]
	if e == nil {
		return "", false
	}
	e.lastSeen = time.Now()
	file, isActive := e.sessionFile, e.active
	s.maybePersistTouchLocked()
	return file, isActive
}

// SessionState returns the stored session file and active flag without
// refreshing lastSeen. Read-only lookups (e.g. listing sessions) must not
// extend the cold-session window.
func (s *Store) SessionState(chatID int64, threadID int, userID int64) (sessionFile string, active bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e := s.sessions[SessionKey{ChatID: chatID, ThreadID: threadID, UserID: userID}]
	if e == nil {
		return "", false
	}
	return e.sessionFile, e.active
}

// RecentColdSessions returns inactive sessions seen within maxAge.
func (s *Store) RecentColdSessions(maxAge time.Duration) []Info {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cutoff := time.Now().Add(-maxAge)
	infos := make([]Info, 0)
	for key, e := range s.sessions {
		if e == nil || e.active || e.sessionFile == "" || e.lastSeen.Before(cutoff) {
			continue
		}
		infos = append(infos, Info{
			ChatID:      key.ChatID,
			ThreadID:    key.ThreadID,
			UserID:      key.UserID,
			SessionFile: e.sessionFile,
			Active:      e.active,
			LastSeen:    e.lastSeen,
		})
	}
	return infos
}

// AllSessions returns a read-only view of every stored session (active or
// cold) that still has a session file. Used by the startup nudge evaluation
// after a cold restart, when restored sessions are intentionally inactive.
func (s *Store) AllSessions() []Info {
	s.mu.RLock()
	defer s.mu.RUnlock()
	infos := make([]Info, 0, len(s.sessions))
	for key, e := range s.sessions {
		if e == nil || e.sessionFile == "" {
			continue
		}
		infos = append(infos, Info{
			ChatID:      key.ChatID,
			ThreadID:    key.ThreadID,
			UserID:      key.UserID,
			SessionFile: e.sessionFile,
			Active:      e.active,
			LastSeen:    e.lastSeen,
		})
	}
	return infos
}

// SetSession creates or updates a session for a specific chat, thread, and user.
// If a session already exists, only sessionFile, active, and lastSeen are updated;
// all failure/suspect counters are preserved.
func (s *Store) SetSession(chatID int64, threadID int, userID int64, sessionFile string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := SessionKey{ChatID: chatID, ThreadID: threadID, UserID: userID}
	if e, ok := s.sessions[key]; ok {
		if e.sessionFile != sessionFile {
			// A different session file means a new conversation: re-arm the
			// one-shot long-session nudge.
			e.longSessionNudged = false
		}
		e.sessionFile = sessionFile
		e.active = true
		e.lastSeen = time.Now()
	} else {
		s.sessions[key] = &entry{sessionFile: sessionFile, active: true, lastSeen: time.Now()}
	}
	s.persistBestEffortLocked()
}

// MarkLongSessionNudged claims the one-shot long-session nudge for a session.
// Returns true when this call claimed it (the nudge was not shown yet) and
// false when it was already sent — exactly-once under concurrent runs. A
// conversation the store does not know fails closed (no nudge).
func (s *Store) MarkLongSessionNudged(chatID int64, threadID int, userID int64) bool {
	_, claimed := s.ClaimLongSessionNudge(chatID, threadID, userID)
	return claimed
}

// ClaimLongSessionNudge is MarkLongSessionNudged with a claim token. The token
// lets a failed delivery release exactly its own claim (AUR-010).
func (s *Store) ClaimLongSessionNudge(chatID int64, threadID int, userID int64) (uint64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := SessionKey{ChatID: chatID, ThreadID: threadID, UserID: userID}
	e, ok := s.sessions[key]
	if !ok || e == nil {
		return 0, false
	}
	if e.longSessionNudged {
		return 0, false
	}
	e.longSessionNudged = true
	e.nudgeClaim++
	token := e.nudgeClaim
	s.persistBestEffortLocked()
	return token, true
}

// ReleaseLongSessionNudge undoes a one-shot long-session nudge claim when
// delivery failed, so the nudge can be retried later instead of being
// silently consumed (AUR-010). A stale token cannot clear a newer claim.
func (s *Store) ReleaseLongSessionNudge(chatID int64, threadID int, userID int64, token uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := SessionKey{ChatID: chatID, ThreadID: threadID, UserID: userID}
	e, ok := s.sessions[key]
	if !ok || e == nil || !e.longSessionNudged || e.nudgeClaim != token {
		return
	}
	e.longSessionNudged = false
	s.persistBestEffortLocked()
}

// ClearSessionForUser removes the session for a specific chat, thread, and user.
func (s *Store) ClearSessionForUser(chatID int64, threadID int, userID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := SessionKey{ChatID: chatID, ThreadID: threadID, UserID: userID}
	delete(s.sessions, key)
	s.persistBestEffortLocked()
}

// MarkFailure records a failure event for a session and deactivates it.
// The failure reason is stored as suspect metadata for lifecycle evaluation.
// Returns true if the session was found and updated.
func (s *Store) MarkFailure(chatID int64, threadID int, userID int64, reason string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := SessionKey{ChatID: chatID, ThreadID: threadID, UserID: userID}
	e, ok := s.sessions[key]
	if !ok || e == nil {
		return false
	}
	e.active = false
	e.lastFailure = reason
	e.lastFailureAt = time.Now()
	e.suspectCount++
	s.persistBestEffortLocked()
	return true
}

// MarkProcessDeath increments the process death counter for a session.
func (s *Store) MarkProcessDeath(chatID int64, threadID int, userID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := SessionKey{ChatID: chatID, ThreadID: threadID, UserID: userID}
	e, ok := s.sessions[key]
	if !ok || e == nil {
		return
	}
	e.processDeaths++
	e.active = false
	e.lastFailure = "process death"
	e.lastFailureAt = time.Now()
	e.suspectCount++
	s.persistBestEffortLocked()
}

// MarkEmptyResult increments the empty result counter for a session.
func (s *Store) MarkEmptyResult(chatID int64, threadID int, userID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := SessionKey{ChatID: chatID, ThreadID: threadID, UserID: userID}
	e, ok := s.sessions[key]
	if !ok || e == nil {
		return
	}
	e.emptyResults++
	e.active = false
	e.lastFailure = "empty result after work"
	e.lastFailureAt = time.Now()
	e.suspectCount++
	s.persistBestEffortLocked()
}

// ClearFailureState resets failure/suspect metadata for a session.
// Called after a successful run to clear stale suspect state.
func (s *Store) ClearFailureState(chatID int64, threadID int, userID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := SessionKey{ChatID: chatID, ThreadID: threadID, UserID: userID}
	e, ok := s.sessions[key]
	if !ok || e == nil {
		return
	}
	e.lastFailure = ""
	e.lastFailureAt = time.Time{}
	e.suspectCount = 0
	e.emptyResults = 0
	e.processDeaths = 0
	e.lastLifecycleAction = ""
	s.persistBestEffortLocked()
}

// GetHealthSignals returns the health signals for a session for lifecycle evaluation.
func (s *Store) GetHealthSignals(chatID int64, threadID int, userID int64) HealthSignals {
	s.mu.RLock()
	defer s.mu.RUnlock()
	key := SessionKey{ChatID: chatID, ThreadID: threadID, UserID: userID}
	e, ok := s.sessions[key]
	if !ok || e == nil {
		return HealthSignals{}
	}
	return HealthSignals{
		Active:              e.active,
		RecentEmptyResults:  e.emptyResults,
		RecentProcessDeaths: e.processDeaths,
		LastSeen:            e.lastSeen,
		LastError:           e.lastFailure,
	}
}

// GetSuspectCount returns the suspect counter for a session.
func (s *Store) GetSuspectCount(chatID int64, threadID int, userID int64) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	key := SessionKey{ChatID: chatID, ThreadID: threadID, UserID: userID}
	e, ok := s.sessions[key]
	if !ok || e == nil {
		return 0
	}
	return e.suspectCount
}

// DeactivateSession marks a session as inactive for a specific chat, thread, and user.
func (s *Store) DeactivateSession(chatID int64, threadID int, userID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := SessionKey{ChatID: chatID, ThreadID: threadID, UserID: userID}
	if e, ok := s.sessions[key]; ok {
		e.active = false
		s.persistBestEffortLocked()
	}
}
