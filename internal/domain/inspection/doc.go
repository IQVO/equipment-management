// Package inspection is the model of the pre-use inspection of a unit of equipment: the versioned checklist
// Template, which is immutable once published; the Answer codes and Evaluate, which turn a template and a set of
// answers into PASS or FAIL; the PreUseInspection record, which is submitted whole and never changes; and Fresh,
// which says whether a pass still covers a sign-on. An inspection holds answer codes only: no note, no free text,
// no photo. Commands take the time as an argument and the package never reads a clock or does I/O.
package inspection
