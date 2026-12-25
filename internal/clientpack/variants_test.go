package clientpack

import (
	"archive/zip"
	"bytes"
	"context"
	"testing"
)

func TestStandaloneAndPrism(t *testing.T) {
	for _, tc := range []struct {
		title            string
		files            map[string]string
		mc, core, loader string
	}{
		{"Prism", map[string]string{
			"整合包/instance.cfg":         "name=Prism",
			"整合包/mmc-pack.json":        `{"components":[{"uid":"net.minecraft","version":"1.21.1"},{"uid":"net.fabricmc.fabric-loader","version":"0.16.9"}]}`,
			"整合包/minecraft/mods/a.jar": "a",
		}, "1.21.1", "fabric", "0.16.9"},
		{"单独版本", map[string]string{
			"冒险 V3.2.1.json": `{"clientVersion":"1.20.1","libraries":[{"name":"net.minecraftforge:forge:1.20.1-47.4.29"}]}`,
			"mods/a.jar":     "a",
		}, "1.20.1", "forge", "47.4.29"},
		{"旧版模组子目录", map[string]string{
			"versions/旧版/旧版.json":           `{"patches":[{"id":"game","version":"1.12.2"},{"id":"forge","version":"14.23.5.2860"}]}`,
			"versions/旧版/mods/1.12.2/a.jar": "a",
			"versions/旧版/mods/1.10.2/b.jar": "b",
		}, "1.12.2", "forge", "14.23.5.2860"},
	} {
		t.Run(tc.title, func(t *testing.T) {
			_, file := fixture(t, tc.files, false)
			got, err := Discover(context.Background(), file, false)
			if err != nil || len(got) != 1 || got[0].MC != tc.mc || string(got[0].Core) != tc.core || got[0].Loader != tc.loader || got[0].ModCount != 1 {
				t.Fatalf("识别结果 %+v %v", got, err)
			}
		})
	}
}

func TestDependencyRangeIsNotExact(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("fabric.mod.json")
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte(`{"schemaVersion":1,"id":"sample","version":"1.0","depends":{"minecraft":">=1.20.1"}}`))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_, file := fixture(t, map[string]string{"mods/a.jar": buf.String()}, false)
	got, err := Discover(context.Background(), file, false)
	if err != nil || len(got) != 1 || got[0].MC != "" || got[0].Core != "fabric" {
		t.Fatalf("范围不是游戏版本 %+v %v", got, err)
	}
}
