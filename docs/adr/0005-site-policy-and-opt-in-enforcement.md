# ADR 0005: Site policy and opt-in enforcement

## Status

Accepted (2026-12-22).

## Context

ADR 0001 decision 6 makes enforcement a per-site switch, off by default, so that a site that sets nothing sees no
new refusal. The checks are the associate's licence (read from a local copy of what another context owns) and the
unit's pre-use inspection. Two facts shape the design. The licence copy is not fed yet: the context that owns the
licences has not published them, so a site that turned the licence check on today would find an empty copy and every
powered truck would refuse every associate. And a site needs two numbers that are not switches: how long a pass keeps
a unit fresh, and how long a session may last. This decision defines the policy, its defaults, its guard and how it
is read.

## Decision

1. **One policy per site.** A `Policy` holds the site, `licence_check`, `pre_use_gate`, `inspection_validity_hours`,
   `session_max_hours` and a version. It is not shared between sites and is not a property of a type.
2. **No row means the defaults, and the defaults change nothing.** `licence_check` and `pre_use_gate` are false,
   `inspection_validity_hours` is 8 and `session_max_hours` is 12. A site that never stored a policy has the default
   policy at version 0 and behaves as it did before the policy existed: a sign-on is refused only for the unit's own
   state (out of service, in use, charging) and for an associate already signed on elsewhere. A test fixes this:
   with the default policy a sign-on needs no licence copy and no inspection, and raises exactly the sign-on and the
   unit's change to in use.
3. **What each switch does.** `licence_check` on: a sign-on to a type that names a licence needs the associate's
   copy to say the licence is valid now (ADR 0004, row 6). `pre_use_gate` on: a unit of a type that requires a check
   needs a fresh pass to be signed on to (row 7), a unit awaiting its first pass cannot be signed on to (row 4), and
   a unit registered or returned to service starts awaiting inspection (ADR 0002 decision 13). A type that names no
   licence, or does not require a check, is never held to either. A failed inspection takes the unit out of service
   whatever the policy says (ADR 0001 decision 6).
4. **The hour settings are 1 to 24.** `inspection_validity_hours` is how long a pass keeps a unit fresh, judged at
   sign-on only; `session_max_hours` is the cap after which the sweep ends a session. Both are whole hours, so the
   settings have no zero and the zero value of the settings is invalid.
5. **The guard `licence-feed-not-live`.** Turning `licence_check` on is refused while the licence feed has never
   delivered an event. The domain rule takes a boolean that the application supplies (whether the feed has ever
   applied an event); the domain does not know what a feed is. Invalid settings are reported before the guard, so a
   request that is wrong in two ways is told it is invalid. The guard applies to turning the check on: a policy that
   already has it on may change its other settings, and turning it off needs no feed. The refusal is retryable, the
   feed may start. Without the guard a site would lock every powered truck by configuration, because an empty copy
   fails closed.
6. **A write that changes nothing changes nothing.** Settings equal to the current ones are not a change: the version
   stays and nothing is stored, so a repeated write, or one under a new idempotency key, is harmless. Any other
   write adds one to the version. The version is the optimistic-concurrency counter of the policy; the first stored
   policy is version 1.
7. **The policy is not published.** No consumer needs it; the first need adds an event and an ADR.
8. **Changing the policy rewrites nothing.** It changes no unit status (`AWAITING_INSPECTION` is for counts, ADR 0002
   decision 12) and ends no session. A session in progress when a site turns a check on ends the way it would have:
   by sign-off, the cap, or, with the licence check on, a licence that is revoked or runs out. The policy applies to
   the next sign-on.
9. **Each command reads the policy once, plain.** A sign-on reads the site's policy without a lock; the policy is
   not part of the lock order of ADR 0004, and a sign-on that races a policy change is decided by one or the other
   consistently.
10. **No timer in the policy.** It does not expire and nothing reverts it. A site that turns a check on and finds the
    feed stalled is told by the feed's age gauge, not by a fact.

## Consequences

- Turning enforcement on is a decision of one site and takes effect at its next sign-on; no migration of units or
  sessions is needed, and turning it off is as cheap.
- Until the licence feed is live the guard refuses `licence_check`; `pre_use_gate` can be turned on at any time.
- The guard needs the application to know whether the feed has ever delivered; that fact and its storage belong to
  the application and persistence work.
- A policy with `session_max_hours` below the shift length ends sessions mid-shift; the associate signs on again
  and needs a fresh pass if the cap outlasts the validity. This is the site's choice.
- Both settings are per site, so two sites with the same type can hold different rules; the type itself carries no
  policy.

## Alternatives rejected

- Put the switches on the type: a type is global (ADR 0001 decision 1), and one site's rollout should not change
  another's.
- Default the licence check on and let an empty copy refuse everyone: it fails closed on the day the feature ships.
- Treat a missing policy as an error: every site would need a row before its first sign-on.
- Publish the policy as an event now: nothing would consume it.

## Related

- [ADR 0001](./0001-equipment-management-bounded-context.md): decision 6, enforcement per site.
- [ADR 0002](./0002-equipment-model-and-status-machine.md): `AWAITING_INSPECTION` and registration under the gate.
- [ADR 0004](./0004-equipment-sessions-refusals-lock-order-and-timers.md): the rows of the sign-on decision the
  switches select.
