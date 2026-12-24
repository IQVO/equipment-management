Feature: The use cases keep the unit, the inspection and the events together
  A pre-use inspection is recorded and applied to its unit in one unit of work, and the events leave in a fixed
  order. A site that set nothing sees no new refusal, and a failed inspection takes the unit out of service whatever
  the site's policy says.

  Background:
    Given the checklist "pre-use" version 1 is published
    And a powered truck type "reach-truck" pinning the checklist "pre-use" version 1 is defined

  Scenario: A site with no policy registers a powered truck as available and raises one event
    When the unit "RT-01" is registered at "WH1"
    Then the service says the unit "RT-01" at "WH1" is "AVAILABLE" at version 1
    And the events are "UnitRegistered"

  Scenario: A pass on a gated site makes the unit available, and both events carry the same version
    Given the site "WH1" has its pre-use gate on
    And the unit "RT-01" is registered at "WH1"
    When "A-7" submits an inspection of "RT-01" at "WH1" on checklist version 1 with "horn=OK brakes=OK"
    Then the recorded result is "PASS"
    And the service says the unit "RT-01" at "WH1" is "AVAILABLE" at version 2
    And the events are "UnitRegistered, PreUseInspectionRecorded, AvailabilityChanged"
    And the unit "RT-01" at "WH1" holds a pass

  Scenario Outline: A failed inspection always takes the unit out of service, policy or not
    Given the site "WH1" has its pre-use gate <gate>
    And the unit "RT-01" is registered at "WH1"
    When "A-7" submits an inspection of "RT-01" at "WH1" on checklist version 1 with "horn=DEFECT brakes=OK"
    Then the recorded result is "FAIL"
    And the service says the unit "RT-01" at "WH1" is "OUT_OF_SERVICE" at version 2
    And the unit "RT-01" at "WH1" holds no pass

    Examples:
      | gate |
      | off  |
      | on   |

  Scenario: A repair clears the old pass
    Given the unit "RT-01" is registered at "WH1"
    And "A-7" submits an inspection of "RT-01" at "WH1" on checklist version 1 with "horn=OK brakes=OK"
    And the unit "RT-01" at "WH1" is taken out of service for "REPAIR"
    When the unit "RT-01" at "WH1" is returned to service
    Then the service says the unit "RT-01" at "WH1" is "AVAILABLE" at version 4
    And the unit "RT-01" at "WH1" holds no pass

  Scenario: An inspection that is refused records nothing and raises nothing
    Given the unit "RT-01" is registered at "WH1"
    And the unit "RT-01" at "WH1" is taken out of service for "DAMAGE"
    And the use cases' events so far are forgotten
    When "A-7" submits an inspection of "RT-01" at "WH1" on checklist version 1 with "horn=OK brakes=OK"
    Then the use case refuses the inspection as "unit-out-of-service"
    And the use cases raised no event
    And the service says the unit "RT-01" at "WH1" is "OUT_OF_SERVICE" at version 2

  Scenario Outline: The refusals of an inspection come in a fixed order
    Given the unit "RT-01" is registered at "WH1"
    When "A-7" submits an inspection of "RT-01" at "WH1" on checklist version <version> with "<answers>"
    Then the use case refuses the inspection as "<refusal>"

    Examples:
      | version | answers                    | refusal                    |
      | 2       | horn=OK brakes=OK          | template-version-stale     |
      | 2       | horn=MAYBE                 | template-version-stale     |
      | 1       | horn=OK                    | required-item-unanswered   |
      | 1       | horn=OK brakes=OK wheel=OK | unknown-item               |
      | 1       | horn=NOT_APPLICABLE brakes=OK | not-applicable-not-allowed |
      | 1       | horn=MAYBE brakes=OK       | invalid-answer             |

  Scenario: A published checklist version never changes
    When the checklist "pre-use" version 1 is published again with the same items
    Then the use case answers a repeat
    When the checklist "pre-use" version 1 is published again with the item "mirror" required
    Then the use case refuses the publication as "template-version-immutable"

  Scenario: The class of a type with a unit cannot change
    Given the unit "RT-01" is registered at "WH1"
    When the type "reach-truck" is redefined as a mobile aid
    Then the use case refuses the type as "type-has-units"
