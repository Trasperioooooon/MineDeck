//go:build !darwin || !cgo

package machost

func (Native) Run(Config, Handler) bool { return false }
func (Native) Post(string, string)      {}
func HandlesScheme(string) bool         { return false }
func Alert(string)                      {}
