Feature: A unit is in exactly one status and says where it ended up
  A unit moves through one closed status machine. It is out of service for a stated reason exactly while it is out
  of service, a person cannot name the reasons the inspection and the defect report set, and every change of
  status publishes the version and the status after it. A site with no policy has its pre-use gate off.

  Background:
    Given the type "reach-truck" of class "POWERED_TRUCK" with a pre-use check and the licence "reach-truck" is defined
    And the type "picking-cart" of class "MOBILE_AID" with no check and no licence is defined

  Scenario: A site with no policy registers a truck as available
    When I register a "reach-truck" unit "RT-01" at a site with no policy
    Then the unit is "AVAILABLE" at version 1

  Scenario: With the pre-use gate on a truck that requires a check starts awaiting its first one
    When I register a "reach-truck" unit "RT-01" at a site whose pre-use gate is on
    Then the unit is "AWAITING_INSPECTION" at version 1

  Scenario: With the pre-use gate on a cart that requires no check is available
    When I register a "picking-cart" unit "PC-01" at a site whose pre-use gate is on
    Then the unit is "AVAILABLE" at version 1

  Scenario: A unit is out of service for a stated reason exactly while it is out of service
    Given a "picking-cart" unit "PC-01" is registered at a site with no policy
    Then the unit is not out of service
    When I take the unit out of service for "DAMAGE"
    Then the unit is "OUT_OF_SERVICE" at version 2
    And the unit is out of service for "DAMAGE"
    When I return the unit to service
    Then the unit is "AVAILABLE" at version 3
    And the unit is not out of service

  Scenario: A person cannot name the reasons the inspection and the defect report set
    Given a "picking-cart" unit "PC-01" is registered at a site with no policy
    When I take the unit out of service for "FAILED_INSPECTION"
    Then the command is refused as "invalid-reason"
    When I take the unit out of service for "DEFECT_REPORTED"
    Then the command is refused as "invalid-reason"
    And the unit is "AVAILABLE" at version 1

  Scenario: A unit that is out of service cannot be taken out of service again
    Given a "picking-cart" unit "PC-01" is registered at a site with no policy
    And I take the unit out of service for "REPAIR"
    When I take the unit out of service for "DAMAGE"
    Then the command is refused as "already-out-of-service"
    And the unit is out of service for "REPAIR"

  Scenario: A unit that is not out of service cannot be returned to service
    Given a "picking-cart" unit "PC-01" is registered at a site with no policy
    When I return the unit to service
    Then the command is refused as "not-out-of-service"

  Scenario: Returning a truck to service with the gate on sends it back to be inspected
    Given a "reach-truck" unit "RT-01" is registered at a site whose pre-use gate is on
    And I take the unit out of service for "MAINTENANCE"
    When I return the unit to service with the pre-use gate on
    Then the unit is "AWAITING_INSPECTION" at version 3

  Scenario: A charging unit is not available and cannot start charging again
    Given a "picking-cart" unit "PC-01" is registered at a site with no policy
    When I start charging the unit
    Then the unit is "CHARGING" at version 2
    When I start charging the unit
    Then the command is refused as "illegal-transition"
    When I end charging the unit
    Then the unit is "AVAILABLE" at version 3

  Scenario: Every status change publishes the version and the status after it
    Given a "picking-cart" unit "PC-01" is registered at a site with no policy
    When I take the unit out of service for "REPAIR"
    Then the last event is "AvailabilityChanged" at version 2
    And the last event says the status is "OUT_OF_SERVICE" after "AVAILABLE" with reason "REPAIR"
    When I return the unit to service
    Then the last event is "AvailabilityChanged" at version 3
    And the last event says the status is "AVAILABLE" after "OUT_OF_SERVICE" with reason ""

  Scenario: A refused command raises no event and leaves the version alone
    Given a "picking-cart" unit "PC-01" is registered at a site with no policy
    And the events so far are forgotten
    When I return the unit to service
    Then the command is refused as "not-out-of-service"
    And no event was raised
    And the unit is "AVAILABLE" at version 1

  Scenario: A passed inspection makes an awaiting unit available and records the pass
    Given a "reach-truck" unit "RT-01" is registered at a site whose pre-use gate is on
    When a passed inspection is applied to the unit
    Then the unit is "AVAILABLE" at version 2
    And the unit holds a pass
    And the last event says the status is "AVAILABLE" after "AWAITING_INSPECTION" with reason ""

  Scenario: A passed inspection on an available unit refreshes the pass and changes no status
    Given a "reach-truck" unit "RT-01" is registered at a site with no policy
    And the events so far are forgotten
    When a passed inspection is applied to the unit
    Then the unit is "AVAILABLE" at version 2
    And the unit holds a pass
    And no event was raised

  Scenario Outline: A failed inspection takes the unit out of service whatever the policy says
    Given a "reach-truck" unit "RT-01" is registered at a site <policy>
    When a failed inspection is applied to the unit
    Then the unit is "OUT_OF_SERVICE" at version 2
    And the unit is out of service for "FAILED_INSPECTION"
    And the unit holds no pass
    And the last event says the status is "OUT_OF_SERVICE" after "<before>" with reason "FAILED_INSPECTION"

    Examples:
      | policy                     | before              |
      | with no policy             | AVAILABLE           |
      | whose pre-use gate is on   | AWAITING_INSPECTION |

  Scenario: A repair clears the old pass
    Given a "reach-truck" unit "RT-01" is registered at a site with no policy
    And a passed inspection is applied to the unit
    And a failed inspection is applied to the unit
    When I return the unit to service
    Then the unit is "AVAILABLE" at version 4
    And the unit holds no pass

  Scenario: A unit that is in use, charging or out of service cannot be inspected
    Given a "reach-truck" unit "RT-01" is registered at a site with no policy
    And I sign the unit on
    When a passed inspection is applied to the unit
    Then the command is refused as "illegal-transition"
    When a failed inspection is applied to the unit
    Then the command is refused as "illegal-transition"
    And the unit is "IN_USE" at version 2
