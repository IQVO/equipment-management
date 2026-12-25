# Model-based, property-based, fuzz and mutation tests

> Fleet rule: `.claude/rules/fleet/property-and-fuzz-testing.md`. Run: `make prop`, `make fuzz-smoke`, `make mutation`.

## Model-based coverage

| Package | Class (A-E) | Test | Model | Illegal commands | Coverage assertion |
|---|---|---|---|---|---|
| `internal/domain/equipment` (Unit) | A aggregate | `TestPropUnitAgainstATransitionTable` | the design's transition table as data (status -> command -> status), the version, whether a pass is held, and the expected events (name, status after, version) | every command from every status the table does not list (`ErrIllegalTransition`), reasons a person may not name, a unit started in each of the five statuses | `TestPropUnitModelCoverage`: every command ran accepted and refused, every status was observed |
| `internal/domain/session` | A aggregate | `TestPropSessionAgainstAReferenceModel` | plain values: the unit's status and version, who is signed on, the last pass, the policy switches, each associate's licence, the clock, and the events each step must raise; the sign-on is judged by the design's refusal table written again as data | sign-on in every refusal state, sign-off of an ended session, sign-off for `UNIT_OUT_OF_SERVICE`, out of service with a bad reason and while already out of service, a defect report outside a session, every unit command from every status | `TestPropSessionModelCoverage`: every kind of step ran, accepted and refused |
| `internal/domain/session` (sign-on order) | A aggregate | `TestPropSignOnRefusalOrder`, `TestEveryWorldIsDecidedByTheFirstRowThatHolds` | the refusal table as data: the first row that holds decides; the second test enumerates all 2280 consistent combinations of the conditions | every combination, including those where several rows hold at once | the enumeration asserts every row decided at least one world, a sign-on was reached and several rows held at once |
| `internal/domain/policy` | A aggregate | `TestPropPolicyAgainstAModel` | the settings and the version; invalid first, the feed guard second, equal settings no change, otherwise replace and add one | invalid hours, the licence check on without a live feed, the same settings again | `TestPropPolicyModelCoverage`: each branch was reached |
| `internal/domain/licence` | A aggregate (order-insensitive copy) | `TestPropAnyOrderOfGrantsAndRevokesConverges`, `TestPropOutcomeFollowsTheVersion`, `TestPropDecideAgainstTheRule` | the standing is what the event of the highest version says; the verdict is the plain rule | any permutation of the events of one key, every event delivered twice, an instant before, inside and after the window | `TestPropLicenceGeneratorsReachEveryVerdict`: every verdict and every outcome occurred |
| `internal/domain/equipment` (Type) | A aggregate | `TestPropTypeAgainstAModel` | a pool of labelled definitions (same meaning, other meaning, invalid) and the version | invalid definitions, a changed code, a changed class while units exist, an unchanged definition | `TestPropTypeModelCoverage`: invalid, has-units, no-change and changed were all reached |
| `internal/domain/inspection` (Evaluate) | A pure decision function | `TestPropEvaluateAgainstAReference` | a reference written from the rules: it classifies each answer once, finds the first offender of each kind of mistake and picks the first applicable refusal in the documented order | every kind of mistake, alone and together; answers that are not codes, unknown keys (including the empty one), N/A where not allowed, a required item with no answer | `TestPropEvaluateModelCoverage`: PASS, FAIL, advisory, several failed items and each of the four refusals were reached (up to five rounds, since a rare kind can miss one) |
| `internal/domain/inspection` (Fresh) | A pure decision function | `TestPropFreshAgainstIntegerArithmetic` | a reference in integer nanoseconds with the window 1..24 | hours outside 1..24, `now` within two nanoseconds of the limit | the generator draws near-the-limit instants on purpose |
| `internal/application/usecases` | A application service | `TestPropServiceAgainstAReferenceModel` | plain values written from the design: types by code with a variant and a version, units by site and code with status, version, pass and out-of-service reason, the published checklist versions, each site's policy (gate, window, licence check, cap, version), the sessions in the order they were made, the licence copy by key, whether the feed delivered, the clock, and the events and the slug each command must give; the order of sign-on refusals is the design's table written again as code | every command from every state: a type defined twice, redefined with a stale version, with units, unchanged or pinning an unpublished checklist; a unit registered for a missing type or twice; a unit taken out of service while in use (the session ends); an inspection of a unit that is out of service, in use or charging; a gap in the checklist versions; a sign-on to every kind of unit by every kind of associate with and without a licence and a pass; a sign-off or forced end with each reason, of an active and of an ended session; a defect; a policy change with a stale version, bad hours and the licence check before the feed delivered; a grant or revoke of any version, window and order, aimed at a session in progress; a sweep with several limits | `TestPropServiceModelCoverage`: every command ran accepted and refused, each refusal the design names was reached, and each way a session ends (up to twelve rounds, since a rare refusal can miss one) |
| `internal/domain/shared` | B value objects | `TestPropCodeParsersAgreeWithTheirRegexp`, `TestPropOpaqueTokensAreTrimmedAndBounded`, `TestPropIDsAgreeWithTheUUIDv7Regexp` | a regexp or a naive oracle per parser | inputs drawn from an alphabet of near misses | the generators draw accepted and refused inputs |

The use case model checks, after every command, that every type, unit and inspection count the service reports is the
model's (status, version, pass and the instant it stops covering a sign-on, out-of-service reason, the list of types and
the list of units of each site), and that the inspection a command returned says the right result and, only on a pass,
the right end of its window. `TestAFailingStoreFailsTheCommandWholeAtEveryStep` is its companion: it fails the first,
second, third port call of every use case and checks that the command answered the store's error, appended nothing and
could run again from the same state; `TestAFailingStoreFailsASessionCommandWholeAtEveryStep` does the same for the
sessions, the policy, the licence copy and the sweep, and `TestTheSweepCountsWhatItCouldNotEnd` for a pass that loses a
candidate. The model test also checks every session after every step (status, version, reason, instants), that a
session is active exactly while its unit is in use, the lists, each site's policy, the licence copy and whether the feed
delivered. The repository contract suite (`internal/testing/repocontract`) is the property
list of every adapter of a port.

The unit model test also checks, after every command, that `Restore(Snapshot(unit))` equals the unit and that
`out_of_service` is present exactly while the unit is out of service. Its table holds the sign-on, sign-off,
defect-report, inspection pass and inspection fail rows (sign-on from `AWAITING_INSPECTION` only while the gate is off;
a pass on an `AVAILABLE` unit moves the version and raises no event) and taking a unit out of service from `IN_USE`; a unit in `IN_USE` is reached by a sign-on or by restoring a snapshot.

The session model checks after every step that the unit and the model agree, that at most one session is active and
exactly while the unit is `IN_USE`, that the pending events of every session and of the unit are exactly those the model
expects, and that an ended session round-trips and does not change however it is ended again. The licence test builds
every event set with distinct versions, as the producer's counter guarantees; two different events with the same version
for one key are not a case the producer can send.

## Fuzz targets (Go native fuzzing)

| Target | Package | Input | Contract |
|---|---|---|---|
| `FuzzNewSiteCode`, `FuzzNewAssociateID`, `FuzzNewQualificationName` | `internal/domain/shared` | an opaque token | never panics; an accepted value is `Valid` and parsing it again returns it |
| `FuzzNewUnitCode`, `FuzzNewTypeCode`, `FuzzNewTemplateID`, `FuzzNewCapability` | `internal/domain/shared` | a code | never panics; an accepted value is returned unchanged and `Valid` |
| `FuzzNewIDs` | `internal/domain/shared` | a UUID string | the three id parsers agree; an accepted id is returned unchanged |
| `FuzzNewItemCode`, `FuzzParseAnswer` | `internal/domain/inspection` | an item code, an answer | never panics; an accepted value is returned unchanged and `Valid` |
| `FuzzEvaluate` | `internal/domain/inspection` | three code and answer pairs for a fixed checklist | never panics; an error leaves no result; a result is PASS or FAIL, the failed items are sorted required items answered DEFECT and FAIL exactly when there are some |
| `FuzzRestoreInspection` | `internal/domain/inspection` | a stored inspection | never panics; an accepted snapshot restores to itself |
| `FuzzNewStationID` | `internal/domain/shared` | an opaque token | never panics; an accepted value is `Valid` and parsing it again returns it |
| `FuzzRestorePolicy` | `internal/domain/policy` | a stored policy | never panics; an accepted snapshot restores to itself with hours inside their range |
| `FuzzRestoreStanding` | `internal/domain/licence` | a stored licence copy | never panics; an accepted snapshot restores to itself |
| `FuzzRestoreSession` | `internal/domain/session` | a stored session | never panics; an accepted snapshot restores to itself and an ended one ended at or after its start |
| `FuzzSignOnInputs` | `internal/domain/session` | an associate, a station and a session id | never panics; a success is an active session of a valid associate that puts the unit in use and restores from its own snapshot; a refusal changes nothing |
| `FuzzDecode` | `internal/application/paging` | a cursor token and a part count | never panics; an accepted token has exactly that many parts and encodes back to itself |
| `FuzzDefineType` | `internal/domain/equipment` | the free-form fields of a type definition | never panics; an accepted type keeps its invariants and restores from its own snapshot |
| `FuzzRestoreUnit` | `internal/domain/equipment` | a stored unit | never panics; an accepted snapshot restores to itself |

## Properties (pgregory.net/rapid)

| Test | Package | Property |
|---|---|---|
| `TestPropDefineTypeNeverLosesTheEquipCapability` | `internal/domain/equipment` | an accepted type grants `equip:<code>`, its grants are sorted, unique and valid, and there are at most nine |
| `TestPropUnitCodesGeneratedFromTheRuleAreAccepted` | `internal/domain/shared` | every code the unit code rule describes is accepted unchanged |
| `TestPropCapabilitiesGeneratedFromTheRuleAreAccepted` | `internal/domain/shared` | every capability the rule describes (upper-case access class, lower-case `hu:` and `equip:`) is accepted and splits into its namespace and name |
| `TestPropCapabilityAgreesWithItsGrammarOnNearMisses`, `TestPropAccessNamesAreUpperCaseAndTheOthersLowerCase`, `TestPropNamespaceAndNameRoundTrip` | `internal/domain/shared` | the parser agrees with the per-namespace grammar on near misses; changing the case of an access class or of a `hu:`/`equip:` name makes it refused |
| `TestPropVersionNextIsStrictlyIncreasing` | `internal/domain/shared` | `Next` adds exactly one |
| `TestPropItemCodeParserAgreesWithItsRegexp`, `TestPropItemCodesGeneratedFromTheRuleAreAccepted` | `internal/domain/inspection` | the item code parser accepts exactly what the rule describes, unchanged |
| `TestPropAnswerParserAcceptsExactlyTheThreeCodes` | `internal/domain/inspection` | only `OK`, `DEFECT` and `NOT_APPLICABLE`, exactly, are answers |
| `TestPropEvaluateIsIndependentOfMapOrder` | `internal/domain/inspection` | the same answers give the same outcome and the same error on every evaluation |
| `TestPropFreshIsMonotoneInNowAndInHours`, `TestPropFreshAgreesWithValidUntil` | `internal/domain/inspection` | fresh at a later instant implies fresh at an earlier one; a longer window never turns fresh into stale; `Fresh` is `now < ValidUntil` |

| `TestPropEncodeDecodeRoundTrips`, `TestPropTrimAgainstSlicing` | `internal/application/paging` | any parts a cursor can carry come back unchanged, and a token of n parts is refused as a token of another count; a page is cut to the limit and says whether there was more |
| `TestPropValidIdempotencyKeyIsOneToHundredTwentyEightPrintableBytes`, `TestPropQueryLimitHandsOnIntegersAndRefusesTheRest`, `TestPropUnknownParamIsTheSmallestNameOutsideTheAllowedSet`, `TestPropPathParamDecodesEverySpellingOfAnEscapeToOneValue` | `internal/adapters/inbound/http` | the key, limit, query-name and path-escape parsers accept exactly what the rule says, whatever the spelling of an escape |
| `TestPropTemplateVersionIsTheCanonicalDecimalFromOneToTheInt4Maximum`, `TestPropAssociateFilterIsTheCanonicalIdOrARefusal` | `internal/adapters/inbound/http` | a checklist version in a path is exactly the canonical decimal from 1 to 2147483647 (no sign, no leading zero, no space, no other base, nothing beyond int4); an associate filter is a valid id in its canonical spelling or a refusal |

## Not covered, and why

- The inspection has no state machine of its own: it is a record with no command, so its tests are the decision
  functions above, the snapshot round trip and the immutability tests.
- The service model checks, after every step, every session, the lists, the policy of each site, the licence copy, the
  feed, and that every unit of work took its locks in the order of ADR 0004 (licence copy, unit, session), as the twin
  records them. A real database can still deadlock where the twin cannot (it holds the whole store for a unit of work);
  that is the persistence change's integration test, over the same order.
- The session model of the use cases fails each port call in turn only in the example fault test, not inside the model:
  a fault in the model run would leave the reference unable to follow.
- `session.SignOn` returns the error of the unit's own `SignOn` if it ever refused after the decision allowed the
  sign-on; the decision guarantees it cannot, so that one statement is not reached by any test.

## Findings

- None yet.
