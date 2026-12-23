# Model-based, property-based, fuzz and mutation tests

> Fleet rule: `.claude/rules/fleet/property-and-fuzz-testing.md`. Run: `make prop`, `make fuzz-smoke`, `make mutation`.

## Model-based coverage

| Package | Class (A-E) | Test | Model | Illegal commands | Coverage assertion |
|---|---|---|---|---|---|
| `internal/domain/equipment` (Unit) | A aggregate | `TestPropUnitAgainstATransitionTable` | the design's transition table as data (status -> command -> status), the version, whether a pass is held, and the expected events (name, status after, version) | every command from every status the table does not list (`ErrIllegalTransition`), reasons a person may not name, a unit started in each of the five statuses | `TestPropUnitModelCoverage`: every command ran accepted and refused, every status was observed |
| `internal/domain/equipment` (Type) | A aggregate | `TestPropTypeAgainstAModel` | a pool of labelled definitions (same meaning, other meaning, invalid) and the version | invalid definitions, a changed code, a changed class while units exist, an unchanged definition | `TestPropTypeModelCoverage`: invalid, has-units, no-change and changed were all reached |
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
| `FuzzDefineType` | `internal/domain/equipment` | the free-form fields of a type definition | never panics; an accepted type keeps its invariants and restores from its own snapshot |
| `FuzzRestoreUnit` | `internal/domain/equipment` | a stored unit | never panics; an accepted snapshot restores to itself |

## Properties (pgregory.net/rapid)

| Test | Package | Property |
|---|---|---|
| `TestPropDefineTypeNeverLosesTheEquipCapability` | `internal/domain/equipment` | an accepted type grants `equip:<code>`, its grants are sorted, unique and valid, and there are at most nine |
| `TestPropUnitCodesGeneratedFromTheRuleAreAccepted` | `internal/domain/shared` | every code the unit code rule describes is accepted unchanged |
| `TestPropCapabilitiesGeneratedFromTheRuleAreAccepted` | `internal/domain/shared` | every capability the rule describes is accepted and splits into its namespace and name |
| `TestPropVersionNextIsStrictlyIncreasing` | `internal/domain/shared` | `Next` adds exactly one |

## Not covered, and why

- `internal/domain/inspection`, the equipment session and the use cases do not exist yet; each gets its own model test
  with its package.

## Findings

- None yet.
