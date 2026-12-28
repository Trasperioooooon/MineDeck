//go:build !darwin || !cgo

package machost

import "os"

func NewSplash() Splash                 { return nil }
func (Native) Run(Config, Handler) bool { return false }
func (Native) Post(string, string)      {}
func HandlesScheme(string) bool         { return false }
func Executable() (string, error)       { return os.Executable() }
func Alert(string)                      {}
