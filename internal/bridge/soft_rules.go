package bridge

// SetSoftRulesEnforced selects the policy stage for soft rules for every request
// this bridge sends. Call it once, after configuration is loaded and before any
// request. The value travels as a request option, never in SecurityContext.
func (b *Bridge) SetSoftRulesEnforced(enforced bool) {
	b.softRulesEnforced = enforced
}

// withSoftRules returns req with the policy stage set. execute is the only caller,
// so every request path (chat, cron, sync) carries the same stage.
func withSoftRules(req Request, enforced bool) Request {
	req.Options.SoftRulesEnforced = enforced
	return req
}

// SoftRulesEnforced reports the policy stage this bridge sends with each request.
func (b *Bridge) SoftRulesEnforced() bool {
	return b.softRulesEnforced
}
