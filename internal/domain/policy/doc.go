// Package policy is the per-site policy of equipment management: whether a sign-on checks the associate's
// licence, whether it needs a fresh pre-use inspection, how long an inspection stays fresh and how long a
// session may last. A site with no stored policy has the defaults, which change nothing about how a site worked
// before the policy existed. The package never reads a clock and does no I/O.
package policy
