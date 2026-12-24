Feature: The REST surface keeps the promises of the checklists, the inspections, the sessions and the site policy
  Over HTTP, a checklist version is published once, a pre-use inspection records codes and nothing else, a unit is
  signed on by one associate at a time, a sign-off is idempotent by state, the sweep ends a session that outlived its
  cap, and a site that sets no policy behaves exactly as before. Every refusal is a problem document named by a slug,
  and a request retried under one Idempotency-Key is answered once.

  Background:
    Given the checklist "pre-use" is published over HTTP
    And the reach truck type is defined over HTTP

  Scenario: A site with no policy signs a unit on with no licence copy and no inspection
    Given the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    When I GET "/sites/WH1/equipment-policy"
    Then the HTTP answer is 200
    And the body member "version" is "0"
    And the body member "pre_use_gate" is "false"
    And the body member "licence_check" is "false"
    When I POST to "/sites/WH1/equipment-units/RT-01/sessions" under a fresh key:
      """
      {"associate_id":"A-1"}
      """
    Then the HTTP answer is 201
    And the body member "status" is "ACTIVE"
    When I GET "/sites/WH1/equipment-units/RT-01"
    Then the body member "status" is "IN_USE"
    And the body has no member "last_pass_at"

  Scenario: There is no endpoint that writes the licence copy
    When I POST to "/equipment-licences" under a fresh key:
      """
      {"associate_id":"A-1","qualification":"reach-truck"}
      """
    Then the HTTP answer is 404 "not-found"
    When I PUT "/equipment-licences/A-1" under a fresh key:
      """
      {"qualification":"reach-truck"}
      """
    Then the HTTP answer is 404 "not-found"
    When I GET "/sites/WH1/equipment-licences"
    Then the HTTP answer is 404 "not-found"

  Scenario: With the gate on a unit that awaits its inspection refuses the sign-on until it passes
    Given the site "WH1" sets its policy over HTTP: gate on, validity 8 hours, cap 12 hours
    And the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    When I GET "/sites/WH1/equipment-units/RT-01"
    Then the body member "status" is "AWAITING_INSPECTION"
    When I POST to "/sites/WH1/equipment-units/RT-01/sessions" under a fresh key:
      """
      {"associate_id":"A-1"}
      """
    Then the HTTP answer is 409 "inspection-required"
    When I POST to "/sites/WH1/equipment-units/RT-01/inspections" under a fresh key:
      """
      {"associate_id":"A-1","template_version":1,"answers":{"horn":"OK","brakes":"OK","mirror":"OK"}}
      """
    Then the HTTP answer is 201
    And the body member "result" is "PASS"
    And the body member "unit_status" is "AVAILABLE"
    And the HTTP answer header "Location" is "/equipment-inspections/"
    When I POST to "/sites/WH1/equipment-units/RT-01/sessions" under a fresh key:
      """
      {"associate_id":"A-1"}
      """
    Then the HTTP answer is 201

  Scenario: A pass that is stale refuses the sign-on and a fresh one signs on
    Given the site "WH1" sets its policy over HTTP: gate on, validity 8 hours, cap 12 hours
    And the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    And the unit "RT-02" of type "reach-truck" is registered at "WH1" over HTTP
    And the unit "RT-01" at "WH1" passes its inspection over HTTP
    And the unit "RT-02" at "WH1" passes its inspection over HTTP
    When the clock moves on by 7 hours
    And I POST to "/sites/WH1/equipment-units/RT-01/sessions" under a fresh key:
      """
      {"associate_id":"A-1"}
      """
    Then the HTTP answer is 201
    When the clock moves on by 2 hours
    And I POST to "/sites/WH1/equipment-units/RT-02/sessions" under a fresh key:
      """
      {"associate_id":"A-2"}
      """
    Then the HTTP answer is 409 "inspection-required"
    And the body has the member "inspection_valid_until"

  Scenario: A failed inspection takes the unit out of service and refuses the sign-on, and a unit in use is not inspected
    Given the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    And the unit "RT-02" of type "reach-truck" is registered at "WH1" over HTTP
    When I POST to "/sites/WH1/equipment-units/RT-01/inspections" under a fresh key:
      """
      {"associate_id":"A-1","template_version":1,"answers":{"horn":"DEFECT","brakes":"OK"}}
      """
    Then the HTTP answer is 201
    And the body member "result" is "FAIL"
    And the body member "failed_item_codes" is "[horn]"
    And the body member "unit_status" is "OUT_OF_SERVICE"
    When I POST to "/sites/WH1/equipment-units/RT-01/sessions" under a fresh key:
      """
      {"associate_id":"A-1"}
      """
    Then the HTTP answer is 409 "unit-out-of-service"
    Given "A-2" is signed on to "RT-02" at "WH1" over HTTP
    When I POST to "/sites/WH1/equipment-units/RT-02/inspections" under a fresh key:
      """
      {"associate_id":"A-2","template_version":1,"answers":{"horn":"OK","brakes":"OK"}}
      """
    Then the HTTP answer is 409 "unit-in-use"

  Scenario: One associate signs on to one unit at a time
    Given the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    And the unit "RT-02" of type "reach-truck" is registered at "WH1" over HTTP
    And "A-1" is signed on to "RT-01" at "WH1" over HTTP
    When I POST to "/sites/WH1/equipment-units/RT-02/sessions" under a fresh key:
      """
      {"associate_id":"A-1"}
      """
    Then the HTTP answer is 409 "associate-already-signed-on"
    When I GET "/sites/WH1/equipment-units/RT-02"
    Then the body member "status" is "AVAILABLE"

  Scenario: Two associates cannot share a unit
    Given the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    And "A-1" is signed on to "RT-01" at "WH1" over HTTP
    When I POST to "/sites/WH1/equipment-units/RT-01/sessions" under a fresh key:
      """
      {"associate_id":"A-2"}
      """
    Then the HTTP answer is 409 "unit-in-use"
    When I GET "/sites/WH1/equipment-sessions?status=ACTIVE"
    Then the list holds 1 items

  Scenario: The same associate on the same unit twice is one session
    Given the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    When I POST to "/sites/WH1/equipment-units/RT-01/sessions" under a fresh key:
      """
      {"associate_id":"A-1"}
      """
    Then the HTTP answer is 201
    And I remember the body member "session_id" as "s1"
    When I POST to "/sites/WH1/equipment-units/RT-01/sessions" under a fresh key:
      """
      {"associate_id":"A-1"}
      """
    Then the HTTP answer is 200
    And the body member "session_id" is "{s1}"
    When I GET "/sites/WH1/equipment-sessions"
    Then the list holds 1 items

  Scenario: A sign-off ends the session once, whoever asks again and whatever they say
    Given the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    And "A-1" is signed on to "RT-01" at "WH1" over HTTP
    When I POST to "/equipment-sessions/{session-A-1}/sign-offs" with no body under a fresh key
    Then the HTTP answer is 200
    And the body member "status" is "ENDED"
    And the body member "ended_reason" is "OPERATOR"
    When I GET "/sites/WH1/equipment-units/RT-01"
    Then the body member "status" is "AVAILABLE"
    When I POST to "/equipment-sessions/{session-A-1}/sign-offs" under a fresh key:
      """
      {"reason_code":"SUPERVISOR"}
      """
    Then the HTTP answer is 200
    And the body member "ended_reason" is "OPERATOR"
    When I POST to "/equipment-sessions/{session-A-1}/sign-offs" under a fresh key:
      """
      {"reason_code":"SESSION_EXPIRED"}
      """
    Then the HTTP answer is 422 "invalid-reason-code"

  Scenario: A replay of a sign-on after the sign-off does not sign the associate on again
    Given the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    When I POST to "/sites/WH1/equipment-units/RT-01/sessions" under key "signon-episode-1":
      """
      {"associate_id":"A-1"}
      """
    Then the HTTP answer is 201
    And I remember the body member "session_id" as "s1"
    When I POST to "/equipment-sessions/{s1}/sign-offs" with no body under a fresh key
    Then the HTTP answer is 200
    When I POST to "/sites/WH1/equipment-units/RT-01/sessions" under key "signon-episode-1":
      """
      {"associate_id":"A-1"}
      """
    Then the HTTP answer is 201
    And the HTTP answer header "Idempotency-Replayed" is "true"
    And the body member "session_id" is "{s1}"
    When I GET "/equipment-sessions/{s1}"
    Then the body member "status" is "ENDED"
    When I GET "/sites/WH1/equipment-sessions?associate_id=A-1&status=ACTIVE"
    Then the list holds 0 items
    When I POST to "/sites/WH1/equipment-units/RT-01/sessions" under key "signon-episode-2":
      """
      {"associate_id":"A-1"}
      """
    Then the HTTP answer is 201
    And the body member "status" is "ACTIVE"

  Scenario: The sweep ends a session that reached the cap of its site
    Given the site "WH1" sets its policy over HTTP: gate off, validity 8 hours, cap 2 hours
    And the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    And "A-1" is signed on to "RT-01" at "WH1" over HTTP
    When the clock moves on by 1 hour
    And the session sweep runs
    Then the pass of the sweep ended 0 sessions
    When the clock moves on by 2 hours
    And the session sweep runs
    Then the pass of the sweep ended 1 sessions
    When I GET "/equipment-sessions/{session-A-1}"
    Then the body member "status" is "ENDED"
    And the body member "ended_reason" is "SESSION_EXPIRED"
    When I GET "/sites/WH1/equipment-units/RT-01"
    Then the body member "status" is "AVAILABLE"
    When the session sweep runs
    Then the pass of the sweep ended 0 sessions

  Scenario: With no policy the sweep ends the session past twelve hours and leaves the younger one
    Given the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    And the unit "RT-02" of type "reach-truck" is registered at "WH1" over HTTP
    And "A-1" is signed on to "RT-01" at "WH1" over HTTP
    And the clock moves on by 6 hours
    And "A-2" is signed on to "RT-02" at "WH1" over HTTP
    When the clock moves on by 7 hours
    And the session sweep runs
    Then the pass of the sweep ended 1 sessions
    When I GET "/equipment-sessions/{session-A-1}"
    Then the body member "ended_reason" is "SESSION_EXPIRED"
    When I GET "/equipment-sessions/{session-A-2}"
    Then the body member "status" is "ACTIVE"

  Scenario: A defect report on a unit in use ends its session, and on any other unit is an illegal transition
    Given the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    When I POST to "/sites/WH1/equipment-units/RT-01/defect-reports" with no body under a fresh key
    Then the HTTP answer is 409 "illegal-transition"
    Given "A-1" is signed on to "RT-01" at "WH1" over HTTP
    When I POST to "/sites/WH1/equipment-units/RT-01/defect-reports" with no body under a fresh key
    Then the HTTP answer is 200
    And the body member "status" is "OUT_OF_SERVICE"
    And the body member "out_of_service.reason" is "DEFECT_REPORTED"
    When I GET "/equipment-sessions/{session-A-1}"
    Then the body member "status" is "ENDED"
    And the body member "ended_reason" is "UNIT_OUT_OF_SERVICE"

  Scenario: A site replaces its policy under the version it read, within its ranges
    When I PUT "/sites/WH1/equipment-policy" under a fresh key:
      """
      {"licence_check":false,"pre_use_gate":true,"inspection_validity_hours":10,"session_max_hours":14,"version":0}
      """
    Then the HTTP answer is 200
    And the body member "version" is "1"
    When I PUT "/sites/WH1/equipment-policy" under a fresh key:
      """
      {"licence_check":false,"pre_use_gate":false,"inspection_validity_hours":8,"session_max_hours":12,"version":0}
      """
    Then the HTTP answer is 409 "concurrent-update"
    When I PUT "/sites/WH1/equipment-policy" under a fresh key:
      """
      {"licence_check":false,"pre_use_gate":false,"inspection_validity_hours":0,"session_max_hours":12,"version":1}
      """
    Then the HTTP answer is 422 "invalid-policy"
    When I PUT "/sites/WH1/equipment-policy" under a fresh key:
      """
      {"licence_check":false,"pre_use_gate":false,"inspection_validity_hours":8,"session_max_hours":25,"version":1}
      """
    Then the HTTP answer is 422 "invalid-policy"
    When I PUT "/sites/WH1/equipment-policy" under a fresh key:
      """
      {"licence_check":true,"pre_use_gate":false,"inspection_validity_hours":8,"session_max_hours":12,"version":1}
      """
    Then the HTTP answer is 409 "licence-feed-not-live"
    When I PUT "/sites/WH1/equipment-policy" under a fresh key:
      """
      {"licence_check":false,"pre_use_gate":false,"inspection_validity_hours":8,"session_max_hours":12}
      """
    Then the HTTP answer is 400 "malformed-request-body"
    When I GET "/sites/WH1/equipment-policy"
    Then the body member "version" is "1"
    And the body member "pre_use_gate" is "true"

  Scenario: A checklist version is published once and its mistakes are refused
    When I PUT "/equipment-checklist-templates/pre-use/versions/1" under a fresh key:
      """
      {"title":"Pre-use check","items":[{"item_code":"horn","text":"The horn sounds","required":true},{"item_code":"brakes","text":"The brakes hold","required":true,"allow_not_applicable":true},{"item_code":"mirror","text":"The mirror is clean","allow_not_applicable":true}]}
      """
    Then the HTTP answer is 200
    When I PUT "/equipment-checklist-templates/pre-use/versions/1" under a fresh key:
      """
      {"title":"Pre-use check","items":[{"item_code":"horn","text":"Another wording","required":true}]}
      """
    Then the HTTP answer is 409 "template-version-immutable"
    When I PUT "/equipment-checklist-templates/pre-use/versions/3" under a fresh key:
      """
      {"title":"Pre-use check","items":[{"item_code":"horn","text":"The horn sounds","required":true}]}
      """
    Then the HTTP answer is 409 "template-version-gap"
    When I PUT "/equipment-checklist-templates/pre-use/versions/2" under a fresh key:
      """
      {"title":"Pre-use check","items":[]}
      """
    Then the HTTP answer is 422 "invalid-template"
    When I PUT "/equipment-checklist-templates/pre-use/versions/2" under a fresh key:
      """
      {"title":"Pre-use check, second","items":[{"item_code":"horn","text":"The horn sounds","required":true}]}
      """
    Then the HTTP answer is 201
    And the HTTP answer header "Location" is "/equipment-checklist-templates/pre-use/versions/2"
    When I GET "/equipment-checklist-templates/pre-use"
    Then the body member "version" is "2"
    When I GET "/equipment-checklist-templates/pre-use/versions/1"
    Then the body member "title" is "Pre-use check"
    When I GET "/equipment-checklist-templates"
    Then the list holds 1 items
    When I GET "/equipment-checklist-templates/ghost"
    Then the HTTP answer is 404 "not-found"
    When I GET "/equipment-checklist-templates/pre-use/versions/0"
    Then the HTTP answer is 400 "invalid-path-parameter"

  Scenario: A retried inspection, sign-on, sign-off, publication and policy are answered once
    Given the site "WH1" sets its policy over HTTP: gate on, validity 8 hours, cap 12 hours
    And the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    When I POST to "/sites/WH1/equipment-units/RT-01/inspections" under key "inspect-1":
      """
      {"associate_id":"A-1","template_version":1,"answers":{"horn":"OK","brakes":"OK"}}
      """
    Then the HTTP answer is 201
    When I send the same request again under key "inspect-1"
    Then the HTTP answer is a replay of the first, byte for byte
    When I GET "/sites/WH1/equipment-units/RT-01/inspections"
    Then the list holds 1 items
    When I POST to "/sites/WH1/equipment-units/RT-01/sessions" under key "signon-1":
      """
      {"associate_id":"A-1"}
      """
    Then the HTTP answer is 201
    And I remember the body member "session_id" as "s1"
    When I send the same request again under key "signon-1"
    Then the HTTP answer is a replay of the first, byte for byte
    When I POST to "/equipment-sessions/{s1}/sign-offs" with no body under key "signoff-1"
    Then the HTTP answer is 200
    When I send the same request again under key "signoff-1"
    Then the HTTP answer is a replay of the first, byte for byte
    When I PUT "/equipment-checklist-templates/lift-check/versions/1" under key "publish-1":
      """
      {"title":"Lift check","items":[{"item_code":"chains","text":"The chains are intact","required":true}]}
      """
    Then the HTTP answer is 201
    When I send the same request again under key "publish-1"
    Then the HTTP answer is a replay of the first, byte for byte
    When I PUT "/sites/WH2/equipment-policy" under key "policy-1":
      """
      {"licence_check":false,"pre_use_gate":true,"inspection_validity_hours":8,"session_max_hours":12,"version":0}
      """
    Then the HTTP answer is 200
    When I send the same request again under key "policy-1"
    Then the HTTP answer is a replay of the first, byte for byte
    When I POST to "/sites/WH1/equipment-units/RT-01/sessions" under key "signon-2":
      """
      {"associate_id":"A-2"}
      """
    Then the HTTP answer is 201
    When I POST to "/sites/WH1/equipment-units/RT-01/sessions" under key "signon-3":
      """
      {"associate_id":"A-3"}
      """
    Then the HTTP answer is 409 "unit-in-use"
    And the HTTP answer is not a replay

  Scenario: Inspections and sessions are listed newest first, in pages, with the filters the floor client uses
    Given the unit "RT-01" of type "reach-truck" is registered at "WH1" over HTTP
    And the unit "RT-02" of type "reach-truck" is registered at "WH1" over HTTP
    And the unit "RT-03" of type "reach-truck" is registered at "WH1" over HTTP
    And the unit "RT-01" at "WH1" passes its inspection over HTTP
    And the clock moves on by 1 minute
    And the unit "RT-01" at "WH1" passes its inspection over HTTP
    And the clock moves on by 1 minute
    And the unit "RT-01" at "WH1" passes its inspection over HTTP
    When I GET "/sites/WH1/equipment-units/RT-01/inspections?limit=2"
    Then the list holds 2 items
    And the list has a next page
    When I follow the next page
    Then the list holds 1 items
    And the list has no next page
    Given "A-1" is signed on to "RT-01" at "WH1" over HTTP
    And the clock moves on by 1 minute
    And "A-2" is signed on to "RT-02" at "WH1" over HTTP
    When I GET "/sites/WH1/equipment-sessions?associate_id=A-1&status=ACTIVE"
    Then the list holds 1 items
    When I GET "/sites/WH1/equipment-sessions?unit_code=RT-02"
    Then the list holds 1 items
    When I GET "/sites/WH1/equipment-sessions?limit=1"
    Then the list holds 1 items
    And the list has a next page
    When I GET "/sites/WH1/equipment-sessions?status=PAUSED"
    Then the HTTP answer is 400 "invalid-query"
