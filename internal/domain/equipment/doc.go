// Package equipment is the model of operator-handled equipment: the Type of a kind of truck, aid or device
// and the Unit of that type kept at one site, with its status machine. Commands take the time as an argument
// and return domain events as values that carry the aggregate version and the status AFTER the command; the
// package never reads a clock and does no I/O.
package equipment
