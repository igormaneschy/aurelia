// Command handling for the Telegram surface is split by domain:
//
//   - commands_match.go    — command types, rules, matching and dispatch
//   - commands_session.go  — session reset, cancellation and cleanup
//   - commands_cron.go     — cron create/list/cancel and parsing
//   - commands_status.go   — status, usage, runlog summary and redaction
//   - commands_memory.go   — memory, continuity and checkpoint
//   - commands_models.go   — model listing, selection and agents
//   - commands_profiles.go — mode, profiles and timezone
//   - commands_debug.go    — users, forget-me, owner debug and run formatting
//
// The entry points MatchCommand and (*BotController).handleCommand live in
// commands_match.go; the observable behavior contracts are pinned in
// commands_boundaries_test.go.
package telegram
