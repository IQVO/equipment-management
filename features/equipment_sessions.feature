Feature: Sessions, the site policy and the licence copy
  An associate signs on to a unit, in a fixed order of refusals, and a session lasts exactly while its unit is in use.
  A site that set nothing signs a truck on with no licence copy and no inspection. A licence that is revoked or runs
  out, a unit that leaves service and the cap of the site each end a session by themselves, and every end raises the
  sign-off and then the unit's change in the transaction that ended it.

  Background:
    Given the checklist "pre-use" version 1 is published
    And a powered truck type "reach-truck" pinning the checklist "pre-use" version 1 is defined
    And the unit "RT-01" is registered at "WH1"
    And the unit "RT-02" is registered at "WH1"
    And the use cases' events so far are forgotten

  Scenario: A site with no policy signs a truck on with no licence copy and no inspection
    When "A-1" signs on to "RT-01" at "WH1"
    Then the sign-on made a new session
    And the newest session of "A-1" at "WH1" is "ACTIVE"
    And the service says the unit "RT-01" at "WH1" is "IN_USE" at version 2
    And the events are "SignedOn, AvailabilityChanged"

  Scenario: The same associate on the same unit twice is one session
    Given "A-1" signs on to "RT-01" at "WH1"
    And the use cases' events so far are forgotten
    When "A-1" signs on to "RT-01" at "WH1"
    Then the sign-on answered the session that exists already
    And the use cases raised no event
    And the service says the unit "RT-01" at "WH1" is "IN_USE" at version 2

  Scenario: Two associates cannot share a unit
    Given "A-1" signs on to "RT-01" at "WH1"
    When "A-2" signs on to "RT-01" at "WH1"
    Then the sign-on is refused as "unit-in-use"

  Scenario: One associate cannot be on two units
    Given "A-1" signs on to "RT-01" at "WH1"
    When "A-1" signs on to "RT-02" at "WH1"
    Then the sign-on is refused as "associate-already-signed-on"

  Scenario Outline: A unit that is not available refuses the sign-on with its own refusal
    Given the unit "RT-01" at "WH1" is <state>
    And the use cases' events so far are forgotten
    When "A-1" signs on to "RT-01" at "WH1"
    Then the sign-on is refused as "<refusal>"
    And the use cases raised no event

    Examples:
      | state                 | refusal             |
      | taken out of service  | unit-out-of-service |
      | put on its charger    | unit-not-available  |

  Scenario: A unit out of service is refused before the associate's other unit is looked at
    Given "A-1" signs on to "RT-01" at "WH1"
    And the unit "RT-02" at "WH1" is taken out of service
    When "A-1" signs on to "RT-02" at "WH1"
    Then the sign-on is refused as "unit-out-of-service"

  Scenario: A unit in use by another is refused before the associate's other unit is looked at
    Given "A-1" signs on to "RT-01" at "WH1"
    And "A-2" signs on to "RT-02" at "WH1"
    When "A-1" signs on to "RT-02" at "WH1"
    Then the sign-on is refused as "unit-in-use"

  Scenario: A unit that does not exist is not found
    When "A-1" signs on to "RT-99" at "WH1"
    Then the sign-on is refused as "not-found"

  Scenario: A malformed associate is refused before anything is read
    When " " signs on to "RT-99" at "WH1"
    Then the sign-on is refused as "invalid-associate-id"

  Scenario: Signing off releases the unit and raises the end and then the unit's change
    Given "A-1" signs on to "RT-01" at "WH1"
    And the use cases' events so far are forgotten
    When the newest session of "A-1" at "WH1" is signed off
    Then the newest session of "A-1" at "WH1" is "ENDED"
    And the newest session of "A-1" at "WH1" ended for "OPERATOR"
    And the service says the unit "RT-01" at "WH1" is "AVAILABLE" at version 3
    And the events are "SignedOff, AvailabilityChanged"

  Scenario: Signing off twice answers the first end and raises nothing
    Given "A-1" signs on to "RT-01" at "WH1"
    And the supervisor ends the newest session of "A-1" at "WH1" for "SESSION_EXPIRED"
    And the use cases' events so far are forgotten
    When the newest session of "A-1" at "WH1" is signed off
    Then the newest session of "A-1" at "WH1" ended for "SESSION_EXPIRED"
    And the use cases raised no event

  Scenario: Signing on after a sign-off is a new session, whatever was asked before
    Given "A-1" signs on to "RT-01" at "WH1"
    And the newest session of "A-1" at "WH1" is signed off
    When "A-1" signs on to "RT-01" at "WH1"
    Then the sign-on made a new session
    And the newest session of "A-1" at "WH1" is "ACTIVE"

  Scenario: Taking a unit in use out of service ends its session first
    Given "A-1" signs on to "RT-01" at "WH1"
    And the use cases' events so far are forgotten
    When the unit "RT-01" at "WH1" is taken out of service for "REPAIR"
    Then the newest session of "A-1" at "WH1" ended for "UNIT_OUT_OF_SERVICE"
    And the service says the unit "RT-01" at "WH1" is "OUT_OF_SERVICE" at version 3
    And the events are "SignedOff, AvailabilityChanged"

  Scenario: A defect reported on a unit in use ends its session and takes the unit out of service
    Given "A-1" signs on to "RT-01" at "WH1"
    And the use cases' events so far are forgotten
    When a defect is reported on the unit "RT-01" at "WH1"
    Then the newest session of "A-1" at "WH1" ended for "UNIT_OUT_OF_SERVICE"
    And the service says the unit "RT-01" at "WH1" is "OUT_OF_SERVICE" at version 3
    And the events are "SignedOff, AvailabilityChanged"
    When "A-2" signs on to "RT-01" at "WH1"
    Then the sign-on is refused as "unit-out-of-service"

  Scenario: The sweep ends a session at the cap of the site and not before
    Given the site "WH1" caps a session at 2 hours
    And "A-1" signs on to "RT-01" at "WH1"
    When 1 hours pass
    And the sweep runs
    Then the sweep ended 0 sessions
    When 1 hours pass
    And the sweep runs
    Then the sweep ended 1 sessions
    And the newest session of "A-1" at "WH1" ended for "SESSION_EXPIRED"
    And the service says the unit "RT-01" at "WH1" is "AVAILABLE" at version 3

  Scenario: A failed inspection takes the unit out of service whatever the policy, and nobody signs on to it
    Given the site "WH1" has its pre-use gate on
    And the unit "RT-03" is registered at "WH1"
    When "A-7" submits an inspection of "RT-03" at "WH1" on checklist version 1 with "horn=DEFECT brakes=OK"
    And "A-1" signs on to "RT-03" at "WH1"
    Then the sign-on is refused as "unit-out-of-service"

  Scenario: With the gate on, a fresh pass signs on and a stale one does not
    Given the site "WH1" has its pre-use gate on
    And the unit "RT-03" is registered at "WH1"
    And "A-7" submits an inspection of "RT-03" at "WH1" on checklist version 1 with "horn=OK brakes=OK"
    When "A-1" signs on to "RT-03" at "WH1"
    Then the sign-on made a new session
    When the newest session of "A-1" at "WH1" is signed off
    And 9 hours pass
    And "A-1" signs on to "RT-03" at "WH1"
    Then the sign-on is refused as "inspection-required"

  Scenario: A unit that awaits its first pass is not signed on to while the gate is on
    Given the site "WH1" has its pre-use gate on
    And the unit "RT-03" is registered at "WH1"
    When "A-1" signs on to "RT-03" at "WH1"
    Then the sign-on is refused as "inspection-required"

  Scenario: A site that sets nothing is not asked for a pass
    Given the unit "RT-03" is registered at "WH1"
    When "A-1" signs on to "RT-03" at "WH1"
    Then the sign-on made a new session
