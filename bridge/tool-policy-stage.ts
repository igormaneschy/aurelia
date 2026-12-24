// Decision shape shared by the evaluator and the hook, and the rule that decides
// whether a soft rule is recorded or enforced. Hard rules never consult the stage.

export interface PolicyDecision {
  decision: "allow" | "block" | "would_block";
  reason?: string;
  rule?: string;
}

export function hardDecision(rule: string, reason: string): PolicyDecision {
  return { decision: "block", rule, reason };
}

// softDecision is recorded as would_block (allowed) in the record stage, and
// blocked in the enforce stage. The reason never carries command text.
export function softDecision(rule: string, reason: string, enforced: boolean): PolicyDecision {
  return { decision: enforced ? "block" : "would_block", rule, reason };
}

// softEnforced is true only when the stage flag is on and the config mode is
// block. A warn-mode config never enforces soft rules.
export function softEnforced(mode: string | undefined, flag: boolean): boolean {
  return flag && (mode || "block") === "block";
}
