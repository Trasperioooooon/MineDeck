//go:build !darwin || !cgo

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "验证应用需要在 Mac 上启用 cgo 构建。")
	os.Exit(1)
}
