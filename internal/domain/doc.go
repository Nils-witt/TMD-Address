// Package domain holds tmd-address's entities: streets, house numbers, geo
// objects, collectors and their runs, the export document, the inputs and
// filters of the lookups, and the errors the layers share. Validation that
// needs no database lives here too. It imports no other package of the
// module except contract, the collectors' wire format.
//
// The entities keep their db tags: the postgres adapter scans rows straight
// into them.
package domain
