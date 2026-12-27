//go:build !darwin || !cgo

package machost

func (Native) Run(Config, Handler) bool { return false }
func (Native) Post(string, string)      {}
func Alert(string)                      {}
