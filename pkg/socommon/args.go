package socommon

import (
	"os"
	"slices"
)

// PeekFlag before flag.Parse runs.
// caller required to either remove arg or flag must exist for flag.Parse
//
// this implementation does not support --bool=val format.
func PeekFlag(name string) (got string, ok bool) {
	l := len(os.Args)
	i := slices.Index(os.Args, name)
	if i < 0 {
		i = slices.Index(os.Args, "-"+name) // handle double dash
	}
	ok = i >= 0
	if !ok || i == l-1 {
		return "", false
	}
	got = os.Args[i+1]
	return
}
