Feature: The REST surface keeps the promises of the types and the units
  Over HTTP, an equipment type is defined once and replaced under the version the caller read, a unit is registered
  once for ever, its availability commands refuse the transitions its status does not allow, and a request retried
  under one Idempotency-Key is answered once. Every refusal is a problem document named by a slug.

  Scenario: A type is defined, read back and replaced under its version
    When I POST to "/equipment-types" under a fresh key:
      """
      {"code":"pallet-jack","name":"Pallet jack","class":"MOBILE_AID","capabilities":["hu:pallet"],"limits":{"max_load_kg":2000,"positions":2}}
      """
    Then the HTTP answer is 201
    And the HTTP answer header "Location" is "/equipment-types/pallet-jack"
    And the body member "version" is "1"
    And the body member "capabilities" is "[equip:pallet-jack hu:pallet]"
    When I GET "/equipment-types/pallet-jack"
    Then the HTTP answer is 200
    And the body member "limits.max_load_kg" is "2000"
    When I PUT "/equipment-types/pallet-jack" under a fresh key:
      """
      {"name":"Hand pallet jack","class":"MOBILE_AID","capabilities":["hu:pallet"],"limits":{"max_load_kg":2200},"version":1}
      """
    Then the HTTP answer is 200
    And the body member "version" is "2"
    And the body member "name" is "Hand pallet jack"
    When I PUT "/equipment-types/pallet-jack" under a fresh key:
      """
      {"name":"Pallet jack again","class":"MOBILE_AID","limits":{"max_load_kg":2200},"version":1}
      """
    Then the HTTP answer is 409 "concurrent-update"
    When I PUT "/equipment-types/pallet-jack" under a fresh key:
      """
      {"name":"Hand pallet jack","class":"MOBILE_AID","capabilities":["hu:pallet"],"limits":{"max_load_kg":2200},"version":2}
      """
    Then the HTTP answer is 409 "no-change"

  Scenario: A type is defined once and its definition is closed
    Given the type "pallet-jack" of class "MOBILE_AID" is defined over HTTP
    When I POST to "/equipment-types" under a fresh key:
      """
      {"code":"pallet-jack","name":"Another","class":"MOBILE_AID"}
      """
    Then the HTTP answer is 409 "type-already-defined"
    When I POST to "/equipment-types" under a fresh key:
      """
      {"code":"hoverboard","name":"Hoverboard","class":"HOVERBOARD"}
      """
    Then the HTTP answer is 422 "invalid-type"
    When I POST to "/equipment-types" under a fresh key:
      """
      {"code":"tugger","name":"Tugger","class":"POWERED_TRUCK","licence_qualification":"tugger"}
      """
    Then the HTTP answer is 422 "invalid-type"
    When I POST to "/equipment-types" under a fresh key:
      """
      {"code":"cart","name":"Cart","class":"MOBILE_AID","limits":{"max_load_kg":0}}
      """
    Then the HTTP answer is 422 "invalid-limits"
    When I POST to "/equipment-types" under a fresh key:
      """
      {"code":"cart","name":"Cart","class":"MOBILE_AID","capabilities":["equip:something-else"]}
      """
    Then the HTTP answer is 422 "invalid-capability"
    When I POST to "/equipment-types" under a fresh key:
      """
      {"code":"cart","name":"Cart","class":"MOBILE_AID","capabilities":["access:lift-high"]}
      """
    Then the HTTP answer is 422 "invalid-capability"
    When I POST to "/equipment-types" under a fresh key:
      """
      {"code":"reach-truck","name":"Reach truck","class":"POWERED_TRUCK","requires_pre_use_check":true,"licence_qualification":"reach-truck","checklist_template_id":"pre-use","checklist_template_version":1}
      """
    Then the HTTP answer is 422 "unknown-template"
    When I GET "/equipment-types/ghost"
    Then the HTTP answer is 404 "not-found"

  Scenario: A type that has units never changes class
    Given the type "pallet-jack" of class "MOBILE_AID" is defined over HTTP
    And the unit "PJ-01" of type "pallet-jack" is registered at "WH1" over HTTP
    When I PUT "/equipment-types/pallet-jack" under a fresh key:
      """
      {"name":"Pallet jack","class":"DEVICE","version":1}
      """
    Then the HTTP answer is 409 "type-has-units"

  Scenario: A unit is registered once, for a type that exists, and read back
    Given the type "pallet-jack" of class "MOBILE_AID" is defined over HTTP
    When I POST to "/sites/WH1/equipment-units" under a fresh key:
      """
      {"unit_code":"PJ-01","type_code":"pallet-jack"}
      """
    Then the HTTP answer is 201
    And the HTTP answer header "Location" is "/sites/WH1/equipment-units/PJ-01"
    And the body member "status" is "AVAILABLE"
    When I POST to "/sites/WH1/equipment-units" under a fresh key:
      """
      {"unit_code":"PJ-01","type_code":"pallet-jack"}
      """
    Then the HTTP answer is 409 "unit-already-registered"
    When I POST to "/sites/WH1/equipment-units" under a fresh key:
      """
      {"unit_code":"PJ-02","type_code":"ghost"}
      """
    Then the HTTP answer is 404 "type-not-found"
    When I POST to "/sites/WH1/equipment-units" under a fresh key:
      """
      {"unit_code":"bad code!","type_code":"pallet-jack"}
      """
    Then the HTTP answer is 422 "invalid-unit"
    When I GET "/sites/WH1/equipment-units/PJ-01"
    Then the HTTP answer is 200
    And the body member "type_code" is "pallet-jack"
    When I GET "/sites/WH2/equipment-units/PJ-01"
    Then the HTTP answer is 404 "not-found"

  Scenario: The availability of a unit follows its status machine
    Given the type "pallet-jack" of class "MOBILE_AID" is defined over HTTP
    And the unit "PJ-01" of type "pallet-jack" is registered at "WH1" over HTTP
    When I POST to "/sites/WH1/equipment-units/PJ-01/charging-starts" with no body under a fresh key
    Then the HTTP answer is 200
    And the body member "status" is "CHARGING"
    When I POST to "/sites/WH1/equipment-units/PJ-01/charging-starts" with no body under a fresh key
    Then the HTTP answer is 409 "illegal-transition"
    When I POST to "/sites/WH1/equipment-units/PJ-01/charging-ends" with no body under a fresh key
    Then the body member "status" is "AVAILABLE"
    When I POST to "/sites/WH1/equipment-units/PJ-01/charging-ends" with no body under a fresh key
    Then the HTTP answer is 409 "illegal-transition"
    When I POST to "/sites/WH1/equipment-units/PJ-01/returns-to-service" with no body under a fresh key
    Then the HTTP answer is 409 "not-out-of-service"
    When I POST to "/sites/WH1/equipment-units/PJ-01/out-of-service-periods" under a fresh key:
      """
      {"reason":"FAILED_INSPECTION"}
      """
    Then the HTTP answer is 422 "unknown-out-of-service-reason"
    When I POST to "/sites/WH1/equipment-units/PJ-01/out-of-service-periods" under a fresh key:
      """
      {"reason":"REPAIR"}
      """
    Then the HTTP answer is 200
    And the body member "status" is "OUT_OF_SERVICE"
    And the body member "out_of_service.reason" is "REPAIR"
    When I POST to "/sites/WH1/equipment-units/PJ-01/out-of-service-periods" under a fresh key:
      """
      {"reason":"DAMAGE"}
      """
    Then the HTTP answer is 409 "already-out-of-service"
    When I POST to "/sites/WH1/equipment-units/PJ-01/returns-to-service" with no body under a fresh key
    Then the HTTP answer is 200
    And the body member "status" is "AVAILABLE"

  Scenario: A defect can only be reported on a unit in use
    Given the type "pallet-jack" of class "MOBILE_AID" is defined over HTTP
    And the unit "PJ-01" of type "pallet-jack" is registered at "WH1" over HTTP
    When I POST to "/sites/WH1/equipment-units/PJ-01/defect-reports" with no body under a fresh key
    Then the HTTP answer is 409 "illegal-transition"
    When I POST to "/sites/WH1/equipment-units/PJ-01/charging-starts" with a body under a fresh key
    Then the HTTP answer is 400 "malformed-request-body"

  Scenario: A request retried under one key is answered once
    Given the type "pallet-jack" of class "MOBILE_AID" is defined over HTTP
    When I POST to "/sites/WH1/equipment-units" under key "registration-1":
      """
      {"unit_code":"PJ-01","type_code":"pallet-jack"}
      """
    And I send the same request again under key "registration-1"
    Then the HTTP answer is 201
    And the HTTP answer is a replay of the first, byte for byte
    When I POST to "/sites/WH1/equipment-units" under key "registration-1":
      """
      {"unit_code":"PJ-02","type_code":"pallet-jack"}
      """
    Then the HTTP answer is 409 "idempotency-key-reused"
    When I GET "/sites/WH1/equipment-units"
    Then the list holds 1 items

  Scenario: A refusal that may pass with time is not stored under its key
    When I POST to "/sites/WH1/equipment-units" under key "registration-2":
      """
      {"unit_code":"PJ-01","type_code":"pallet-jack"}
      """
    Then the HTTP answer is 404 "type-not-found"
    Given the type "pallet-jack" of class "MOBILE_AID" is defined over HTTP
    When I send the same request again under key "registration-2"
    Then the HTTP answer is 201
    And the HTTP answer is not a replay

  Scenario: A refusal that does not pass is stored and replayed
    When I POST to "/equipment-types" under key "definition-1":
      """
      {"code":"hoverboard","name":"Hoverboard","class":"HOVERBOARD"}
      """
    And I send the same request again under key "definition-1"
    Then the HTTP answer is 422 "invalid-type"
    And the HTTP answer is a replay of the first, byte for byte

  Scenario: A command without its key or with a bad one is refused before it runs
    When I POST to "/equipment-types" without a key:
      """
      {"code":"pallet-jack","name":"Pallet jack","class":"MOBILE_AID"}
      """
    Then the HTTP answer is 400 "idempotency-key-required"
    When I POST to "/equipment-types" under key "café-1":
      """
      {"code":"pallet-jack","name":"Pallet jack","class":"MOBILE_AID"}
      """
    Then the HTTP answer is 400 "idempotency-key-invalid"
    When I GET "/equipment-types/pallet-jack"
    Then the HTTP answer is 404 "not-found"

  Scenario: A list is paged by keyset from the first page to the last
    Given the type "pallet-jack" of class "MOBILE_AID" is defined over HTTP
    And the unit "PJ-01" of type "pallet-jack" is registered at "WH1" over HTTP
    And the unit "PJ-02" of type "pallet-jack" is registered at "WH1" over HTTP
    And the unit "PJ-03" of type "pallet-jack" is registered at "WH1" over HTTP
    When I GET "/sites/WH1/equipment-units?limit=2"
    Then the list holds 2 items
    And the list has a next page
    When I follow the next page
    Then the list holds 1 items
    And the list has no next page
    When I GET "/sites/WH1/equipment-units?limit=0"
    Then the HTTP answer is 400 "invalid-query"
    When I GET "/sites/WH1/equipment-units?colour=red"
    Then the HTTP answer is 400 "unknown-query-parameter"

  Scenario: Every refusal is a problem document with its own type
    When I GET "/equipment-types/ghost"
    Then the HTTP answer is 404 "not-found"
    And the problem type is "https://errors.equipment-management.warehouse-systems.dev/not-found"
    And the HTTP answer header "Content-Type" is "application/problem+json"
