// i18n-pack 在仓库根目录生成页面词包。程序运行和构建均不需要此命令。
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"minedeck/tools/i18n-pack/pack"
)

func main() {
	files, err := pack.Build(".")
	if err != nil {
		log.Fatal(err)
	}
	for name, data := range files {
		path := filepath.Join(pack.Dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			log.Fatal(err)
		}
	}
	total, first, err := pack.Verify(".")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%d 个词包，共 %d B，首屏最大 %d B\n", len(files), total, first)
}
