Feature: An equipment type is a complete, closed definition
  A type is the kind of equipment: its class, the capabilities every unit grants, its limits, the licence a
  driver needs and whether a pre-use check is required. Every type grants its own equip capability, a powered
  truck always needs a check and a licence, and a type that has units never changes class.

  Scenario: A powered truck requires a pre-use check and names a licence
    When I define the type "reach-truck" of class "POWERED_TRUCK" with pre-use check "true" and licence "reach-truck"
    Then the type is defined at version 1
    When I define the type "tugger" of class "POWERED_TRUCK" with pre-use check "false" and licence "tugger"
    Then the command is refused as "invalid-type"
    When I define the type "tugger" of class "POWERED_TRUCK" with pre-use check "true" and licence ""
    Then the command is refused as "invalid-type"

  Scenario: Every type grants its own equip capability and nothing else it was not given
    When I define the type "picking-cart" of class "MOBILE_AID" with pre-use check "false" and licence ""
    Then the type grants exactly "equip:picking-cart"
    When I define the type "reach-truck" of class "POWERED_TRUCK" with pre-use check "true" and licence "reach-truck" granting "hu:pallet" and "access:LIFT_HIGH"
    Then the type grants exactly "access:LIFT_HIGH, equip:reach-truck, hu:pallet"

  Scenario: A type cannot grant the equip capability of another type
    When I define the type "picking-cart" of class "MOBILE_AID" with pre-use check "false" and licence "" granting "equip:reach-truck"
    Then the command is refused as "invalid-capability"

  Scenario Outline: An access class is written as the vocabulary owner writes it
    When I define the type "picking-cart" of class "MOBILE_AID" with pre-use check "false" and licence "" granting "<grant>"
    Then <outcome>

    Examples:
      | grant            | outcome                                                 |
      | access:FLOOR     | the type grants exactly "access:FLOOR, equip:picking-cart" |
      | access:STEP      | the type grants exactly "access:STEP, equip:picking-cart"  |
      | access:LIFT_LOW  | the type grants exactly "access:LIFT_LOW, equip:picking-cart" |
      | access:LIFT_HIGH | the type grants exactly "access:LIFT_HIGH, equip:picking-cart" |
      | access:VNA       | the type grants exactly "access:VNA, equip:picking-cart"   |
      | access:lift-high | the command is refused as "invalid-capability"          |
      | access:Lift_High | the command is refused as "invalid-capability"          |
      | hu:PALLET        | the command is refused as "invalid-capability"          |

  Scenario: A grant outside the three namespaces is refused
    When I define the type "picking-cart" of class "MOBILE_AID" with pre-use check "false" and licence "" granting "skill:pick"
    Then the command is refused as "invalid-capability"

  Scenario: A type grants at most eight capabilities besides its own
    When I define the type "picking-cart" of class "MOBILE_AID" with pre-use check "false" and licence "" granting 9 distinct capabilities
    Then the command is refused as "invalid-capability"
    When I define the type "picking-cart" of class "MOBILE_AID" with pre-use check "false" and licence "" granting 8 distinct capabilities
    Then the type is defined at version 1

  Scenario: Redefining a type raises its version and says so
    Given the type "picking-cart" of class "MOBILE_AID" with no check and no licence is defined
    When I rename the type to "Cart with a shelf"
    Then the type is at version 2
    And the last event is "TypeDefined" at version 2

  Scenario: Redefining a type to what it already is changes nothing
    Given the type "picking-cart" of class "MOBILE_AID" with no check and no licence is defined
    When I redefine the type exactly as it is
    Then the command is refused as "no-change"
    And the type is at version 1

  Scenario: A type that has units never changes class
    Given the type "picking-cart" of class "MOBILE_AID" with no check and no licence is defined
    When I redefine the type as class "DEVICE" while it has units
    Then the command is refused as "type-has-units"
    When I redefine the type as class "DEVICE" while it has no units
    Then the type is at version 2

  Scenario: A limit outside its range is refused
    When I define the type "picking-cart" of class "MOBILE_AID" with pre-use check "false" and licence "" and a load limit of 100001 kg
    Then the command is refused as "invalid-limits"
