Feature: A pre-use inspection is a whole record of answer codes, judged against an immutable checklist
  A checklist version never changes once it is published. An inspection answers every required item with a code
  (OK, DEFECT or NOT_APPLICABLE) and is submitted whole: a required DEFECT fails it, an optional one is only
  advisory, and nothing but a code can be said. A pass covers a sign-on for a number of hours from the pass, judged
  at the moment of sign-on.

  Background:
    Given the checklist "pre-use-reach" version 1 is published with the items:
      | code   | required | not applicable |
      | brakes | yes      | no             |
      | horn   | yes      | yes            |
      | lights | no       | yes            |
      | mirror | no       | no             |

  Scenario: Publishing the same content again is a repeat
    When I publish the checklist "pre-use-reach" version 1 again with the same items
    Then the publication is a repeat and stores nothing new

  Scenario: Publishing other content under a published version is refused
    When I publish the checklist "pre-use-reach" version 1 again with the item "mirror" required
    Then the publication is refused as "template-version-immutable"

  Scenario: A version above 1 needs the version before it
    When I publish the checklist "pre-use-reach" version 3 with no earlier version
    Then the publication is refused as "template-version-gap"

  Scenario: Every required item must be answered
    When I submit an inspection answering "brakes" OK
    Then the inspection is refused as "required-item-unanswered"

  Scenario: Every required item answered OK passes
    When I submit an inspection answering "brakes" OK and "horn" OK
    Then the result is "PASS"
    And no item failed

  Scenario: A DEFECT on a required item fails the inspection and names the item
    When I submit an inspection answering "brakes" DEFECT and "horn" OK
    Then the result is "FAIL"
    And the failed items are "brakes"

  Scenario: A DEFECT on an optional item is advisory and never fails
    When I submit an inspection answering "brakes" OK, "horn" OK and "mirror" DEFECT
    Then the result is "PASS"
    And the advisory items are "mirror"

  Scenario: NOT_APPLICABLE goes only where the item allows it
    When I submit an inspection answering "brakes" NOT_APPLICABLE and "horn" OK
    Then the inspection is refused as "not-applicable-not-allowed"

  Scenario: NOT_APPLICABLE on an item that allows it passes
    When I submit an inspection answering "brakes" OK and "horn" NOT_APPLICABLE
    Then the result is "PASS"

  Scenario: An item the checklist does not list is refused
    When I submit an inspection answering "brakes" OK, "horn" OK and "wheels" OK
    Then the inspection is refused as "unknown-item"

  Scenario Outline: An answer is a code and never text
    When I submit an inspection answering "brakes" "<answer>" and "horn" OK
    Then the inspection is refused as "invalid-answer"

    Examples:
      | answer              |
      | the brake is soft   |
      | ok                  |
      | PASS                |
      |                     |

  Scenario: A failing inspection is recorded and says the unit is out of service
    When I submit an inspection answering "brakes" DEFECT and "horn" OK
    Then the recorded event is for the unit "OUT_OF_SERVICE" at version 5 and lists the failed items "brakes"

  Scenario: A passing inspection says when its pass runs out
    When I submit an inspection answering "brakes" OK and "horn" OK
    Then the recorded event is for the unit "AVAILABLE" at version 5 and is valid for 8 hours

  Scenario Outline: A pass covers a sign-on until its window ends
    Given a unit passed an inspection and its site allows <hours> hours
    Then a sign-on <minutes> minutes after the pass is <outcome>

    Examples:
      | hours | minutes | outcome |
      | 8     | 0       | fresh   |
      | 8     | 479     | fresh   |
      | 8     | 480     | stale   |
      | 8     | 481     | stale   |
      | 1     | 59      | fresh   |
      | 1     | 60      | stale   |
      | 24    | 1439    | fresh   |
      | 24    | 1440    | stale   |

  Scenario: A unit that never passed is not fresh
    Given a unit that never passed an inspection
    Then a sign-on is stale

  Scenario: A site that sets no window gets eight hours
    Given a unit passed an inspection and its site sets no window
    Then a sign-on 479 minutes after the pass is fresh
    And a sign-on 480 minutes after the pass is stale
