Feature: The commands publish their facts, keyed by the unit and in the order they happened
  Every command that changes a type, a unit, a session or an inspection publishes what it did in the same unit of
  work. An event about a unit is keyed by the unit id and carries the version and the status the unit has after the
  command; the events of one command carry the same version. Whatever ends a person's use of a unit, a sign-off, the
  cap, a supervisor, a defect or taking the unit out of service, publishes EquipmentSignedOff.

  Background:
    Given the checklist "pre-use" is published over HTTP
    And the reach truck type is defined over HTTP

  Scenario: Defining a type publishes the type, keyed by its code
    When I look at what has been published
    And the type "tote-cart" of class "DEVICE" is defined over HTTP
    Then these events were published since the last look:
      | event                | unit | status | reason |
      | EquipmentTypeDefined | -    | -      | -      |
    And the published events carry the type code as the key

  Scenario: A sign-on publishes the sign-on and then the unit in use, at one version
    Given the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    When I look at what has been published
    And "A-1" is signed on to "RT-01" at "WH1" over HTTP
    Then these events were published since the last look:
      | event                        | unit  | status | reason |
      | EquipmentSignedOn            | RT-01 | IN_USE | -      |
      | EquipmentAvailabilityChanged | RT-01 | IN_USE | -      |
    And the published events of the unit carry its id as the key and one version, the version of the unit "RT-01" at "WH1"

  Scenario: A site with no policy publishes exactly the two events of a sign-on and nothing else
    Given the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    When I look at what has been published
    And I POST to "/sites/WH1/equipment-units/RT-01/sessions" under a fresh key:
      """
      {"associate_id":"A-1"}
      """
    Then the HTTP answer is 201
    And these events were published since the last look:
      | event                        | unit  | status | reason |
      | EquipmentSignedOn            | RT-01 | IN_USE | -      |
      | EquipmentAvailabilityChanged | RT-01 | IN_USE | -      |
    And the body member "status" is "ACTIVE"

  Scenario Outline: Whatever ends a person's use of a unit publishes EquipmentSignedOff and then the unit's change
    Given the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    And "A-1" is signed on to "RT-01" at "WH1" over HTTP
    When I look at what has been published
    And the session of "RT-01" at "WH1" is ended by "<how>"
    Then these events were published since the last look:
      | event                        | unit  | status   | reason   |
      | EquipmentSignedOff           | RT-01 | <status> | <ended>  |
      | EquipmentAvailabilityChanged | RT-01 | <status> | <reason> |
    And the published events of the unit carry its id as the key and one version, the version of the unit "RT-01" at "WH1"

    Examples:
      | how                           | status         | ended               | reason            |
      | an operator sign-off          | AVAILABLE      | OPERATOR            | -                 |
      | a supervisor sign-off         | AVAILABLE      | SUPERVISOR          | -                 |
      | the sweep past the cap        | AVAILABLE      | SESSION_EXPIRED     | -                 |
      | a defect report               | OUT_OF_SERVICE | UNIT_OUT_OF_SERVICE | DEFECT_REPORTED   |
      | taking the unit out of service | OUT_OF_SERVICE | UNIT_OUT_OF_SERVICE | REPAIR            |

  Scenario: A failed inspection publishes the inspection and the unit out of service at one version
    Given the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    When I look at what has been published
    And I POST to "/sites/WH1/equipment-units/RT-01/inspections" under a fresh key:
      """
      {"associate_id":"A-1","template_version":1,"answers":{"horn":"DEFECT","brakes":"OK","mirror":"OK"}}
      """
    Then the HTTP answer is 201
    And these events were published since the last look:
      | event                        | unit  | status         | reason            |
      | PreUseInspectionRecorded     | RT-01 | OUT_OF_SERVICE | -                 |
      | EquipmentAvailabilityChanged | RT-01 | OUT_OF_SERVICE | FAILED_INSPECTION |
    And the published events of the unit carry its id as the key and one version, the version of the unit "RT-01" at "WH1"

  Scenario: A passed inspection of an available unit publishes only the inspection
    Given the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    When I look at what has been published
    And the unit "RT-01" at "WH1" passes its inspection over HTTP
    Then these events were published since the last look:
      | event                    | unit  | status    | reason |
      | PreUseInspectionRecorded | RT-01 | AVAILABLE | -      |
    And the published events of the unit carry its id as the key and one version, the version of the unit "RT-01" at "WH1"

  Scenario: A command that is refused publishes nothing
    Given the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    And "A-1" is signed on to "RT-01" at "WH1" over HTTP
    When I look at what has been published
    And I POST to "/sites/WH1/equipment-units/RT-01/sessions" under a fresh key:
      """
      {"associate_id":"A-2"}
      """
    Then the HTTP answer is 409 "unit-in-use"
    And nothing was published since the last look

  Scenario: A retry of a command under the same key publishes nothing again
    Given the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    When I POST to "/sites/WH1/equipment-units/RT-01/sessions" under key "signon-1":
      """
      {"associate_id":"A-1"}
      """
    Then the HTTP answer is 201
    When I look at what has been published
    And I send the same request again under key "signon-1"
    Then the HTTP answer is a replay of the first, byte for byte
    And nothing was published since the last look
