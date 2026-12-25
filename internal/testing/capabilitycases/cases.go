// Package capabilitycases lists capabilities the grammar accepts and refuses, so the tests that compare a published
// pattern (the REST and the event spec) with the domain rule use one list.
package capabilitycases

import "strings"

// Accepted are capabilities every layer must accept: the access classes of the vocabulary owner and the other two
// namespaces at their edges.
func Accepted() []string {
	return []string{
		"access:FLOOR", "access:STEP", "access:LIFT_LOW", "access:LIFT_HIGH", "access:VNA", "access:A", "access:" + strings.Repeat("A", 40),
		"hu:pallet", "hu:a", "hu:0-9", "equip:reach-truck", "equip:" + strings.Repeat("a", 40),
	}
}

// Refused are capabilities every layer must refuse: the old lower-case spelling of an access class, an access class
// with a digit or a hyphen, upper case in the lower-case namespaces, a foreign namespace and the length limits.
func Refused() []string {
	return []string{
		"", "lift-high", "access:", "access:lift-high", "access:lift-low", "access:floor", "access:Floor", "access:LIFT-HIGH", "access:LIFT HIGH",
		"access:A1", "access:_A", "access:" + strings.Repeat("A", 41), "hu:PALLET", "hu:Pallet", "hu:LIFT_HIGH", "equip:Reach-Truck", "equip:a_b",
		"equip:" + strings.Repeat("a", 41), "skill:pick", "Access:FLOOR", "access:FLOOR\n",
	}
}
