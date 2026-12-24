Feature: The licence copy and the site policy
  The licence check is off by default and cannot be turned on before the licence feed delivered. A site that checks
  licences refuses an associate whose copy says the licence is missing, revoked, over or not begun, and the copy is
  kept by the highest version of each event whatever the order they arrive in. A revoke, or a grant that no longer
  covers now, ends the session it breaks in the transaction that applied it.

  Background:
    Given the checklist "pre-use" version 1 is published
    And a powered truck type "reach-truck" pinning the checklist "pre-use" version 1 is defined
    And the unit "RT-01" is registered at "WH1"
    And the use cases' events so far are forgotten

  Scenario: A site that stored nothing has the default policy
    Then the policy of "WH1" is the default

  Scenario: The licence check cannot be turned on before the licence feed delivered
    When the site "WH1" is told to check licences
    Then the policy change is refused as "licence-feed-not-live"
    And the policy of "WH1" is the default

  Scenario: Once the feed delivered the site may check licences
    Given the licence feed has delivered
    When the site "WH1" is told to check licences
    Then the policy of "WH1" checks licences at version 1

  Scenario: Hours outside one to twenty-four are refused
    When the site "WH1" caps a session at 25 hours
    Then the policy change is refused as "invalid-policy"

  Scenario Outline: A site that checks licences refuses an associate whose copy does not say the licence is valid
    Given the licence feed has delivered
    And the site "WH1" checks licences
    And <copy>
    When "A-1" signs on to "RT-01" at "WH1"
    Then the sign-on is refused as "<refusal>"
    And the use cases raised no event

    Examples:
      | copy                                                         | refusal               |
      | nobody holds a licence "reach-truck"                         | licence-missing       |
      | "A-1" holds the licence "reach-truck" that ended an hour ago | licence-expired       |
      | "A-1" holds the licence "reach-truck" that starts in an hour | licence-not-yet-valid |
      | "A-1" holds the licence "reach-truck" that was revoked       | licence-missing       |
      | "A-1" holds the licence "forklift"                           | licence-missing       |

  Scenario: The licence is refused before the pass is asked for
    Given the licence feed has delivered
    And the site "WH1" checks licences
    And the site "WH1" has its pre-use gate on
    When "A-1" signs on to "RT-01" at "WH1"
    Then the sign-on is refused as "licence-missing"
    When "A-1" holds the licence "reach-truck"
    And "A-1" signs on to "RT-01" at "WH1"
    Then the sign-on is refused as "inspection-required"

  Scenario: A valid licence signs on, and the sign-on says it was checked
    Given the licence feed has delivered
    And the site "WH1" checks licences
    And "A-1" holds the licence "reach-truck"
    When "A-1" signs on to "RT-01" at "WH1"
    Then the sign-on made a new session
    And the sign-on says the licence was checked

  Scenario: A site that does not check licences ignores the copy
    Given the licence feed has delivered
    When "A-1" signs on to "RT-01" at "WH1"
    Then the sign-on made a new session
    And the sign-on says the licence was not checked

  Scenario: A revoke ends the session it breaks
    Given the licence feed has delivered
    And the site "WH1" checks licences
    And "A-1" holds the licence "reach-truck"
    And "A-1" signs on to "RT-01" at "WH1"
    And the use cases' events so far are forgotten
    When the licence "reach-truck" of "A-1" is revoked
    Then the newest session of "A-1" at "WH1" ended for "LICENCE_REVOKED"
    And the service says the unit "RT-01" at "WH1" is "AVAILABLE" at version 3
    And the events are "SignedOff, AvailabilityChanged"

  Scenario: A grant that no longer covers now ends the session as an expiry
    Given the licence feed has delivered
    And the site "WH1" checks licences
    And "A-1" holds the licence "reach-truck"
    And "A-1" signs on to "RT-01" at "WH1"
    When "A-1" is granted the licence "reach-truck" again with an end an hour ago
    Then the newest session of "A-1" at "WH1" ended for "LICENCE_EXPIRED"

  Scenario: A revoke leaves alone a site that does not check licences
    Given the licence feed has delivered
    And "A-1" holds the licence "reach-truck"
    And "A-1" signs on to "RT-01" at "WH1"
    When the licence "reach-truck" of "A-1" is revoked
    Then the newest session of "A-1" at "WH1" is "ACTIVE"

  Scenario Outline: The copy keeps the highest version whatever the order the events arrive in
    When the events <order> are applied for the licence "reach-truck" of "A-1"
    Then the outcomes are "<outcomes>"

    Examples:
      | order | outcomes                           |
      | 1 2 3 | APPLIED APPLIED APPLIED            |
      | 3 2 1 | APPLIED STALE_IGNORED STALE_IGNORED |
      | 2 1 3 | TOMBSTONED STALE_IGNORED APPLIED   |
      | 3 3 3 | APPLIED STALE_IGNORED STALE_IGNORED |
