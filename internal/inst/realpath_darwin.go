package inst

import (
	"minedeck/internal/macpath"
	"os"
)

var ErrRealPath = macpath.ErrRealPath
var ErrOutside = macpath.ErrOutside

func realPath(p string) string                    { return macpath.RealPath(p) }
func RealPathStrict(p string) (string, error)     { return macpath.RealPathStrict(p) }
func OpenReal(p string) (*os.File, string, error) { return macpath.OpenReal(p) }
func InsideReal(root, real string) bool           { return macpath.InsideReal(root, real) }
