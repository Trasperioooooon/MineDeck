//go:build !windows && (!darwin || !cgo)

package music

import "errors"

var errUnsupported = errors.New("当前构建不支持音频采集")

// Detect 在没有采集后端时返回零值。
func Detect() Capability { return Capability{} }

func ListSources() ([]Source, error) { return nil, errUnsupported }

func ListDevices() ([]Device, error) { return nil, errUnsupported }

func Start(opts Options) (*Capture, error) {
	if err := validate(opts); err != nil {
		return nil, err
	}
	return nil, errUnsupported
}
