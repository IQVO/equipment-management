# Model-based, property-based, fuzz and mutation tests

> Fleet rule: `.claude/rules/fleet/property-and-fuzz-testing.md`. Run: `make prop`, `make fuzz-smoke`, `make mutation`.

## Model-based coverage

| Package | Class (A-E) | Test | Model | Illegal commands | Coverage assertion |
|---|---|---|---|---|---|
| `internal/domain/equipment` (Unit) | A aggregate | `TestPropUnitAgainstATransitionTable` | the design's transition table as data (status -> command -> status), the version, whether a pass is held, and the expected events (name, status after, version) | every command from every status the table does not list (`ErrIllegalTransition`), reasons a person may not name, a unit started in each of the five statuses | `TestPropUnitModelCoverage`: every command ran accepted and refused, every status was observed |
| `internal/domain/equipment` (Type) | A aggregate | `TestPropTypeAgainstAModel` | a pool of labelled definitions (same meaning, other meaning, invalid) and the version | invalid definitions, a changed code, a changed class while units exist, an unchanged definition | `TestPropTypeModelCoverage`: invalid, has-units, no-change and changed were all reached |
| `internal/domain/inspection` (Evaluate) | A pure decision function | `TestPropEvaluateAgainstAReference` | a reference written from the rules: it classifies each answer once, finds the first offender of each kind of mistake and picks the first applicable refusal in the documented order | every kind of mistake, alone and together; answers that are not codes, unknown keys (including the empty one), N/A where not allowed, a required item with no answer | `TestPropEvaluateModelCoverage`: PASS, FAIL, advisory, several failed items and each of the four refusals were reached (up to five rounds, since a rare kind can miss one) |
| `internal/domain/inspection` (Fresh) | A pure decision function | `TestPropFreshAgainstIntegerArithmetic` | a reference in integer nanoseconds with the window 1..24 | hours outside 1..24, `now` within two nanoseconds of the limit | the generator draws near-the-limit instants on purpose |
| `internal/domain/shared` | B value objects | `TestPropCodeParsersAgreeWithTheirRegexp`, `TestPropOpaqueTokensAreTrimmedAndBounded`, `TestPropIDsAgreeWithTheUUIDv7Regexp` | a regexp or a naive oracle per parser | inputs drawn from an alphabet of near misses | the generators draw accepted and refused inputs |

The unit model test also checks, after every command, that `Restore(Snapshot(unit))` equals the unit and that
`out_of_service` is present exactly while the unit is out of service. A unit in `IN_USE` is reached by restoring a
snapshot: its sign-on and sign-off commands belong to a later aggregate.

## Fuzz targets (Go native fuzzing)

| Target | Package | Input | Contract |
|---|---|---|---|
| `FuzzNewSiteCode`, `FuzzNewAssociateID`, `FuzzNewQualificationName` | `internal/domain/shared` | an opaque token | never panics; an accepted value is `Valid` and parsing it again returns it |
| `FuzzNewUnitCode`, `FuzzNewTypeCode`, `FuzzNewTemplateID`, `FuzzNewCapability` | `internal/domain/shared` | a code | never panics; an accepted value is returned unchanged and `Valid` |
| `FuzzNewIDs` | `internal/domain/shared` | a UUID string | the three id parsers agree; an accepted id is returned unchanged |
| `FuzzNewItemCode`, `FuzzParseAnswer` | `internal/domain/inspection` | an item code, an answer | never panics; an accepted value is returned unchanged and `Valid` |
| `FuzzEvaluate` | `internal/domain/inspection` | three code and answer pairs for a fixed checklist | never panics; an error leaves no result; a result is PASS or FAIL, the failed items are sorted required items answered DEFECT and FAIL exactly when there are some |
| `FuzzRestoreInspection` | `internal/domain/inspection` | a stored inspection | never panics; an accepted snapshot restores to itself |
| `FuzzDefineType` | `internal/domain/equipment` | the free-form fields of a type definition | never panics; an accepted type keeps its invariants and restores from its own snapshot |
| `FuzzRestoreUnit` | `internal/domain/equipment` | a stored unit | never panics; an accepted snapshot restores to itself |

## Properties (pgregory.net/rapid)

| Test | Package | Property |
|---|---|---|
| `TestPropDefineTypeNeverLosesTheEquipCapability` | `internal/domain/equipment` | an accepted type grants `equip:<code>`, its grants are sorted, unique and valid, and there are at most nine |
| `TestPropUnitCodesGeneratedFromTheRuleAreAccepted` | `internal/domain/shared` | every code the unit code rule describes is accepted unchanged |
| `TestPropCapabilitiesGeneratedFromTheRuleAreAccepted` | `internal/domain/shared` | every capability the rule describes is accepted and splits into its namespace and name |
| `TestPropVersionNextIsStrictlyIncreasing` | `internal/domain/shared` | `Next` adds exactly one |
| `TestPropItemCodeParserAgreesWithItsRegexp`, `TestPropItemCodesGeneratedFromTheRuleAreAccepted` | `internal/domain/inspection` | the item code parser accepts exactly what the rule describes, unchanged |
| `TestPropAnswerParserAcceptsExactlyTheThreeCodes` | `internal/domain/inspection` | only `OK`, `DEFECT` and `NOT_APPLICABLE`, exactly, are answers |
| `TestPropEvaluateIsIndependentOfMapOrder` | `internal/domain/inspection` | the same answers give the same outcome and the same error on every evaluation |
| `TestPropFreshIsMonotoneInNowAndInHours`, `TestPropFreshAgreesWithValidUntil` | `internal/domain/inspection` | fresh at a later instant implies fresh at an earlier one; a longer window never turns fresh into stale; `Fresh` is `now < ValidUntil` |

## Not covered, and why

- The equipment session and the use cases do not exist yet; each gets its own model test with its package. The
  inspection has no state machine: it is a record with no command, so its tests are the decision functions above,
  the snapshot round trip and the immutability tests.

## Findings

- None yet.
